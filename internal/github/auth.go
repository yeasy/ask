package github

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
)

// ghTokenTimeout bounds the `gh auth token` lookup.
const ghTokenTimeout = 5 * time.Second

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
	// #nosec G204 -- fixed binary from PATH, host is validated by the caller.
	cmd := exec.CommandContext(ctx, path, "auth", "token", "--hostname", host)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var (
	tokenMu    sync.Mutex
	tokenCache = map[string]string{}
)

// Token returns a token for host (default github.com), resolved at runtime and
// never persisted. Order: ASK_GITHUB_TOKEN, GITHUB_TOKEN, GH_TOKEN (github.com)
// or GH_ENTERPRISE_TOKEN, GITHUB_ENTERPRISE_TOKEN (other hosts), then
// `gh auth token --hostname <host>`. The result is cached per process.
func Token(host string) string {
	if host == "" {
		host = DefaultHost
	}
	host = strings.ToLower(host)
	if t := os.Getenv("ASK_GITHUB_TOKEN"); t != "" {
		return t
	}
	if host == DefaultHost {
		for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
			if t := os.Getenv(k); t != "" {
				return t
			}
		}
	} else {
		for _, k := range []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
			if t := os.Getenv(k); t != "" {
				return t
			}
		}
	}
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if t, ok := tokenCache[host]; ok {
		return t
	}
	t := ghTokenLookup(host)
	tokenCache[host] = t
	return t
}

// ResetTokenCacheForTesting clears cached tokens and optionally replaces the
// gh lookup. It returns a function restoring the previous lookup.
func ResetTokenCacheForTesting(lookup func(host string) string) (restore func()) {
	tokenMu.Lock()
	prev := ghTokenLookup
	tokenCache = map[string]string{}
	if lookup != nil {
		ghTokenLookup = lookup
	}
	tokenMu.Unlock()
	return func() {
		tokenMu.Lock()
		ghTokenLookup = prev
		tokenCache = map[string]string{}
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

// EnterpriseHost extracts the web/git host from a GitHub Enterprise API base
// URL such as https://ghe.example.com/api/v3.
func EnterpriseHost(baseURL string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://")
	h, _, _ := strings.Cut(s, "/")
	h = strings.TrimPrefix(strings.ToLower(h), "api.")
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

// CredentialsFor returns git credentials for host, or nil if no token is available.
func CredentialsFor(host string) *git.Credentials {
	t := Token(host)
	if t == "" {
		return nil
	}
	return &git.Credentials{Host: strings.ToLower(host), Token: t}
}
