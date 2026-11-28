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

func TestParseVersion(t *testing.T) {
	tests := map[string]string{
		"git version 2.39.3 (Apple Git-145)\n": "2.39.3",
		"git version 2.45.1.windows.1":         "2.45.1",
		"git version 2.31":                     "2.31.0",
	}
	for in, want := range tests {
		v, err := parseVersion(in)
		if err != nil || v.String() != want {
			t.Errorf("parseVersion(%q) = %v, %v; want %s", in, v, err, want)
		}
	}
	if _, err := parseVersion("hello"); err == nil {
		t.Error("expected a parse error")
	}
	v := Version{Major: 2, Minor: 31}
	if !v.AtLeast(2, 31) || !v.AtLeast(1, 99) || v.AtLeast(2, 32) || v.AtLeast(3, 0) {
		t.Error("AtLeast is wrong")
	}
}

func TestHardeningArgs_PlatformIndependentCheckout(t *testing.T) {
	joined := strings.Join(hardeningArgs(), " ")
	for _, want := range []string{"core.autocrlf=false", "core.eol=lf", "core.symlinks=false", "core.attributesFile="} {
		if !strings.Contains(joined, want) {
			t.Errorf("hardening args should set %s", want)
		}
	}
}
