package github

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
)

// ghTokenTimeout bounds the `gh auth token` lookup.
const ghTokenTimeout = 5 * time.Second

// TrustedHostsEnv lists additional GitHub Enterprise / git hosts (comma or
// space separated, host[:port]) that may receive GH_ENTERPRISE_TOKEN,
// GITHUB_ENTERPRISE_TOKEN and `gh auth token --hostname <host>` credentials.
const TrustedHostsEnv = "ASK_GIT_HOSTS"

// githubCredentialHosts are the only hosts that receive GitHub tokens
// (ASK_GITHUB_TOKEN, GITHUB_TOKEN, GH_TOKEN, `gh auth token`): the git host
// and the API / raw-content hosts ASK talks to.
var githubCredentialHosts = map[string]bool{
	DefaultHost:                 true,
	"api.github.com":            true,
	"raw.githubusercontent.com": true,
}

// credentialKind says which credentials may be sent to a host.
type credentialKind int

const (
	credNone       credentialKind = iota // never send credentials
	credGitHub                           // GitHub tokens
	credEnterprise                       // enterprise tokens for an explicitly trusted host
)

// hostPattern is a bare DNS name or IP literal with an optional port: no
// userinfo, path, query, wildcard or whitespace can pass.
var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)

// normalizeHost lower-cases host and strips a trailing dot of the name. It
// rejects anything that is not a plain host[:port].
func normalizeHost(host string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(host))
	name, port, hasPort := strings.Cut(h, ":")
	name = strings.TrimSuffix(name, ".")
	if hasPort {
		h = name + ":" + port
	} else {
		h = name
	}
	if h == "" || !hostPattern.MatchString(h) || strings.Contains(name, "..") {
		return "", false
	}
	return h, true
}

// classifyCredentialHost is the single rule deciding which credentials may
// be attached to requests for host. GitHub tokens go only to github.com and
// its API/raw hosts; enterprise tokens only to hosts in trusted (hosts the
// user configured explicitly). Matching is exact and case-insensitive, port
// included: "github.com.evil.com", "evil.com/github.com", "user@github.com"
// and "github.com:8443" receive nothing.
func classifyCredentialHost(host string, trusted []string) credentialKind {
	h, ok := normalizeHost(host)
	if !ok {
		return credNone
	}
	if githubCredentialHosts[h] {
		return credGitHub
	}
	for _, t := range trusted {
		if th, ok := normalizeHost(t); ok && th == h && !githubCredentialHosts[th] {
			return credEnterprise
		}
	}
	return credNone
}

// ghTokenLookup fetches a token from the GitHub CLI. Tests replace it.
var ghTokenLookup = func(host string) string {
	if os.Getenv("ASK_NO_GH_AUTH") != "" {
		return ""
	}
	path, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTokenTimeout)
	defer cancel()
	// #nosec G204 -- fixed binary from PATH; host passed classifyCredentialHost.
	cmd := exec.CommandContext(ctx, path, "auth", "token", "--hostname", host)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// configuredHostsLookup returns the enterprise hosts configured in the
// user's global config (~/.ask/config.yaml): the hosts of repositories'
// base_url and of enterprise.private_registry. A project's ask.yaml is
// deliberately NOT consulted: it may come from a cloned repository and must
// not be able to direct the user's tokens to a host of its choosing. Tests
// replace it.
var configuredHostsLookup = func() []string {
	cfg, err := config.LoadGlobalConfig()
	if err != nil || cfg == nil {
		return nil
	}
	var hosts []string
	for _, r := range cfg.Repos {
		if r.BaseURL != "" {
			hosts = append(hosts, EnterpriseHost(r.BaseURL))
		}
	}
	if cfg.Enterprise != nil && cfg.Enterprise.PrivateRegistry != "" {
		hosts = append(hosts, EnterpriseHost(cfg.Enterprise.PrivateRegistry))
	}
	return hosts
}

var (
	tokenMu      sync.Mutex
	tokenCache   = map[string]string{}
	processHosts = map[string]bool{}   // trusted for this process (explicit CLI input)
	processToken = map[string]string{} // tokens given on the command line, per host
)

// TrustHostForProcess marks host as trusted for enterprise credentials for
// the rest of this process. It is meant for hosts the user typed on the
// command line (e.g. `ask repo add --base-url`), never for hosts read from
// files.
func TrustHostForProcess(host string) {
	h, ok := normalizeHost(host)
	if !ok || githubCredentialHosts[h] {
		return
	}
	tokenMu.Lock()
	processHosts[h] = true
	tokenMu.Unlock()
}

// SetProcessToken uses token for host (only) for the rest of this process.
// It is never persisted. The host becomes trusted for this process.
func SetProcessToken(host, token string) {
	h, ok := normalizeHost(host)
	if !ok || token == "" {
		return
	}
	TrustHostForProcess(h)
	if githubCredentialHosts[h] {
		h = DefaultHost
	}
	tokenMu.Lock()
	processToken[h] = token
	tokenMu.Unlock()
}

// TrustedEnterpriseHosts returns the hosts that may receive enterprise
// credentials: hosts configured in ~/.ask/config.yaml, hosts listed in
// $ASK_GIT_HOSTS, and hosts trusted for this process.
func TrustedEnterpriseHosts() []string {
	hosts := configuredHostsLookup()
	hosts = append(hosts, strings.FieldsFunc(os.Getenv(TrustedHostsEnv), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == ';'
	})...)
	tokenMu.Lock()
	for h := range processHosts {
		hosts = append(hosts, h)
	}
	tokenMu.Unlock()
	return hosts
}

// IsCredentialHost reports whether ASK may send credentials to host.
func IsCredentialHost(host string) bool {
	if classifyCredentialHost(host, nil) == credGitHub {
		return true
	}
	return classifyCredentialHost(host, TrustedEnterpriseHosts()) != credNone
}

// Token returns a token for host (default github.com), resolved at runtime and
// never persisted, or "" when credentials must not be sent to host.
//
//   - github.com, api.github.com, raw.githubusercontent.com: ASK_GITHUB_TOKEN,
//     GITHUB_TOKEN, GH_TOKEN, then `gh auth token --hostname github.com`.
//   - an explicitly trusted enterprise host (see TrustedEnterpriseHosts):
//     GH_ENTERPRISE_TOKEN, GITHUB_ENTERPRISE_TOKEN, then
//     `gh auth token --hostname <host>`.
//   - any other host: nothing, ever.
//
// gh lookups are cached per process.
func Token(host string) string {
	if host == "" {
		host = DefaultHost
	}
	kind := classifyCredentialHost(host, nil)
	if kind == credNone {
		kind = classifyCredentialHost(host, TrustedEnterpriseHosts())
	}
	h, _ := normalizeHost(host)
	var envKeys []string
	switch kind {
	case credGitHub:
		h = DefaultHost
		envKeys = []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"}
	case credEnterprise:
		envKeys = []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
	default:
		return ""
	}

	tokenMu.Lock()
	if t := processToken[h]; t != "" {
		tokenMu.Unlock()
		return t
	}
	tokenMu.Unlock()
	for _, k := range envKeys {
		if t := os.Getenv(k); t != "" {
			return t
		}
	}
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if t, ok := tokenCache[h]; ok {
		return t
	}
	t := ghTokenLookup(h)
	tokenCache[h] = t
	return t
}

// CredentialHint explains how to provide credentials for host, for error
// messages about private or inaccessible repositories.
func CredentialHint(host string) string {
	if classifyCredentialHost(host, nil) == credGitHub || host == "" {
		return "for private repositories set GITHUB_TOKEN or run `gh auth login`"
	}
	h, ok := normalizeHost(host)
	if !ok {
		h = host
	}
	if classifyCredentialHost(h, TrustedEnterpriseHosts()) == credEnterprise {
		return "for private repositories set GH_ENTERPRISE_TOKEN or run `gh auth login --hostname " + h + "`"
	}
	return "ASK sends credentials only to github.com and to hosts you trust explicitly; to use GH_ENTERPRISE_TOKEN or `gh auth login --hostname " + h +
		"` with " + h + ", add it to " + TrustedHostsEnv + " or configure a repository with base_url for it in ~/.ask/config.yaml"
}

// ResetTokenCacheForTesting clears cached and process-scoped tokens and
// optionally replaces the gh lookup. It returns a function restoring the
// previous lookup.
func ResetTokenCacheForTesting(lookup func(host string) string) (restore func()) {
	tokenMu.Lock()
	prev := ghTokenLookup
	tokenCache = map[string]string{}
	processHosts = map[string]bool{}
	processToken = map[string]string{}
	if lookup != nil {
		ghTokenLookup = lookup
	}
	tokenMu.Unlock()
	return func() {
		tokenMu.Lock()
		ghTokenLookup = prev
		tokenCache = map[string]string{}
		processHosts = map[string]bool{}
		processToken = map[string]string{}
		tokenMu.Unlock()
	}
}

// RepoHost returns the git host for a configured repository: the host of its
// GitHub Enterprise base_url if set, otherwise github.com.
func RepoHost(repo config.Repo) string {
	if repo.BaseURL == "" {
		return DefaultHost
	}
	return EnterpriseHost(repo.BaseURL)
}

// EnterpriseHost extracts the web/git host (host[:port], lower-case, without
// any userinfo) from a GitHub Enterprise API base URL such as
// https://ghe.example.com/api/v3 or https://api.ghe.example.com.
func EnterpriseHost(baseURL string) string {
	raw := strings.TrimSpace(baseURL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return DefaultHost
	}
	h := strings.TrimPrefix(strings.ToLower(u.Host), "api.")
	if h == "" {
		return DefaultHost
	}
	return h
}

// GetTokenForRepo returns the token to use for a configured repository.
// A legacy plaintext token loaded from an old ask.yaml is honored for the
// current process only (it is never written back); otherwise the token is
// resolved at runtime via Token.
func GetTokenForRepo(repo config.Repo) string {
	if repo.Token != "" {
		return repo.Token
	}
	return Token(RepoHost(repo))
}

// CredentialsFor returns git credentials for host, or nil if no token is
// available or credentials must not be sent to host (see Token).
func CredentialsFor(host string) *git.Credentials {
	t := Token(host)
	if t == "" {
		return nil
	}
	h, ok := normalizeHost(host)
	if !ok {
		return nil
	}
	return &git.Credentials{Host: h, Token: t}
}
