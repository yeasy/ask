package github

import (
	"strings"
	"testing"
)

// withTrustedHosts replaces the ~/.ask/config.yaml host lookup for a test.
func withTrustedHosts(t *testing.T, hosts ...string) {
	t.Helper()
	prev := configuredHostsLookup
	configuredHostsLookup = func() []string { return hosts }
	t.Cleanup(func() { configuredHostsLookup = prev })
	t.Setenv(TrustedHostsEnv, "")
}

func TestClassifyCredentialHost(t *testing.T) {
	trusted := []string{"ghe.example.com", "git.corp.example:8443", "GitHub.com", "bad host", "evil@x.com"}
	tests := []struct {
		host string
		want credentialKind
	}{
		{"github.com", credGitHub},
		{"GitHub.COM", credGitHub},
		{"github.com.", credGitHub},
		{"api.github.com", credGitHub},
		{"raw.githubusercontent.com", credGitHub},
		{"www.github.com", credNone},
		{"github.com.evil.com", credNone},
		{"evilgithub.com", credNone},
		{"github.com:443", credNone},
		{"github.com:8443", credNone},
		{"user@github.com", credNone},
		{"github.com@evil.com", credNone},
		{"evil.com/github.com", credNone},
		{"github.com/evil", credNone},
		{"github.com#x", credNone},
		{"*.github.com", credNone},
		{"", credNone},
		{" ", credNone},
		{"localhost:8443", credNone},
		{"127.0.0.1", credNone},
		{"[::1]:8443", credNone},
		{"ghe.example.com", credEnterprise},
		{"GHE.Example.com", credEnterprise},
		{"ghe.example.com.", credEnterprise},
		{"ghe.example.com:443", credNone},
		{"x.ghe.example.com", credNone},
		{"ghe.example.com.evil.com", credNone},
		{"example.com", credNone},
		{"git.corp.example:8443", credEnterprise},
		{"git.corp.example", credNone},
		{"x.com", credNone},
		{"bad host", credNone},
		{"ghe..example.com", credNone},
	}
	for _, tt := range tests {
		if got := classifyCredentialHost(tt.host, trusted); got != tt.want {
			t.Errorf("classifyCredentialHost(%q) = %v, want %v", tt.host, got, tt.want)
		}
	}
}

func TestToken_NeverSentToUntrustedHosts(t *testing.T) {
	restore := ResetTokenCacheForTesting(func(host string) string { return "gh-" + host })
	defer restore()
	withTrustedHosts(t)
	for _, k := range []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(k, "secret-"+k)
	}
	for _, h := range []string{"localhost:8443", "evil.com", "github.com.evil.com", "ghe.example.com", "127.0.0.1:443"} {
		if got := Token(h); got != "" {
			t.Errorf("Token(%q) = %q; credentials must not be sent to untrusted hosts", h, got)
		}
		if c := CredentialsFor(h); c != nil {
			t.Errorf("CredentialsFor(%q) = %+v, want nil", h, c)
		}
		if IsCredentialHost(h) {
			t.Errorf("IsCredentialHost(%q) = true", h)
		}
		if hint := CredentialHint(h); !strings.Contains(hint, TrustedHostsEnv) {
			t.Errorf("hint for untrusted host should explain how to trust it: %q", hint)
		}
	}
	if got := Token("github.com"); got != "secret-ASK_GITHUB_TOKEN" {
		t.Errorf("github.com should get ASK_GITHUB_TOKEN, got %q", got)
	}

	// Trusting a host explicitly enables enterprise tokens for it only.
	t.Setenv(TrustedHostsEnv, "ghe.example.com, other.example:8443")
	if got := Token("ghe.example.com"); got != "secret-GH_ENTERPRISE_TOKEN" {
		t.Errorf("trusted host should get GH_ENTERPRISE_TOKEN, got %q", got)
	}
	if c := CredentialsFor("GHE.example.com"); c == nil || c.Host != "ghe.example.com" {
		t.Errorf("credentials must be scoped to the normalized host, got %+v", c)
	}
	if got := Token("other.example:8443"); got == "" {
		t.Error("trusted host with port should get credentials")
	}
	if got := Token("evil.com"); got != "" {
		t.Errorf("untrusted host got %q", got)
	}
	t.Setenv("GH_ENTERPRISE_TOKEN", "")
	t.Setenv("GITHUB_ENTERPRISE_TOKEN", "")
	if got := Token("ghe.example.com"); got != "gh-ghe.example.com" {
		t.Errorf("gh auth token --hostname should be used for trusted hosts, got %q", got)
	}
}

func TestProcessTokenAndTrust(t *testing.T) {
	restore := ResetTokenCacheForTesting(func(string) string { return "" })
	defer restore()
	withTrustedHosts(t)
	for _, k := range []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(k, "")
	}
	SetProcessToken("ghe.example.com", "cli-token")
	if got := Token("ghe.example.com"); got != "cli-token" {
		t.Errorf("process token for its host: got %q", got)
	}
	if got := Token("github.com"); got != "" {
		t.Errorf("a token given for one host must not be used for another: got %q", got)
	}
	SetProcessToken("github.com", "gh-cli")
	if got := Token("api.github.com"); got != "gh-cli" {
		t.Errorf("github.com process token for the API host: got %q", got)
	}
	TrustHostForProcess("evil@x")
	if IsCredentialHost("x") {
		t.Error("invalid hosts must not become trusted")
	}
}

func TestEnterpriseHost(t *testing.T) {
	tests := map[string]string{
		"https://ghe.example.com/api/v3":      "ghe.example.com",
		"https://API.ghe.example.com":         "ghe.example.com",
		"https://ghe.example.com:8443/api/v3": "ghe.example.com:8443",
		"https://user:pw@ghe.example.com/api": "ghe.example.com",
		"ghe.example.com/api/v3":              "ghe.example.com",
		"":                                    DefaultHost,
	}
	for in, want := range tests {
		if got := EnterpriseHost(in); got != want {
			t.Errorf("EnterpriseHost(%q) = %q, want %q", in, got, want)
		}
	}
}
