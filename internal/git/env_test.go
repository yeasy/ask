package git

import (
	"strings"
	"testing"
)

func TestFilteredEnv_NonInteractive(t *testing.T) {
	t.Setenv("GIT_ASKPASS", "/usr/bin/some-gui-askpass")
	t.Setenv("SSH_ASKPASS", "/usr/bin/ssh-askpass")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_TRACE_CURL", "1")
	t.Setenv("GIT_DIR", "/tmp/elsewhere")

	env := filteredEnv()
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, banned := range []string{"GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_TRACE_CURL=", "GIT_DIR=", "GIT_TERMINAL_PROMPT=1"} {
		if strings.Contains(joined, "\n"+banned) {
			t.Errorf("environment should not contain %s", banned)
		}
	}
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never"} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Errorf("environment should contain %s", want)
		}
	}
}

func TestAuthEnv_ScopedToHostAndNotInArgs(t *testing.T) {
	env := authEnv(&Credentials{Host: "github.com", Token: "tok123"})
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "GIT_CONFIG_KEY_0=http.https://github.com/.extraheader") {
		t.Errorf("auth header must be scoped to the host: %v", env)
	}
	if strings.Contains(joined, "tok123") {
		t.Error("token must be base64-encoded in the header, not present verbatim")
	}
	for _, a := range hardeningArgs() {
		if strings.Contains(a, "tok123") || strings.Contains(strings.ToLower(a), "authorization") {
			t.Error("credentials must never appear in command-line arguments")
		}
	}
	if authEnv(nil) != nil || authEnv(&Credentials{Host: "github.com"}) != nil {
		t.Error("no credentials should produce no auth environment")
	}
}

func TestRedact(t *testing.T) {
	got := redact("fatal: bad token tok123 here", &Credentials{Host: "h", Token: "tok123"})
	if strings.Contains(got, "tok123") {
		t.Errorf("redact left the token: %q", got)
	}
}
