package server

import (
	"strings"
	"testing"
)

func TestGithubRepoSlug(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"owner/repo", "owner/repo", true},
		{"owner/repo/skills/pdf", "owner/repo", true},
		{"github.com/owner/repo", "owner/repo", true},
		{"https://github.com/owner/repo", "owner/repo", true},
		{"https://github.com/owner/repo.git", "owner/repo", true},
		{"https://github.com/owner/repo/", "owner/repo", true},
		{"http://github.com/owner/repo", "owner/repo", true},
		{"https://www.github.com/owner/repo", "owner/repo", true},
		{"https://github.com/owner/repo/tree/main/skills/pdf", "owner/repo", true},
		{"https://github.com/owner/repo?tab=readme#top", "owner/repo", true},
		{"git@github.com:owner/repo.git", "owner/repo", true},
		{"ssh://git@github.com/owner/repo.git", "owner/repo", true},
		{"  https://GitHub.com/Owner/Repo  ", "Owner/Repo", true},
		{"https://gitlab.com/owner/repo", "", false},
		{"https://github.com.evil.com/owner/repo", "", false},
		{"https://evil.com/github.com/owner/repo", "", false},
		{"git@gitlab.com:owner/repo.git", "", false},
		{"ftp://github.com/owner/repo", "", false},
		{"https://github.com/owner", "", false},
		{"agent-skill OR topic:agent-skills", "", false},
		{"../etc/passwd", "", false},
		{"owner/..", "", false},
		{"own er/repo", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got, ok := githubRepoSlug(tt.in)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("githubRepoSlug(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestGithubRepoWebURL(t *testing.T) {
	if got := githubRepoWebURL("anthropics/skills/skills"); got != "https://github.com/anthropics/skills" {
		t.Errorf("got %q", got)
	}
	if got := githubRepoWebURL("agent-skill OR topic:agent-skills"); got != "" {
		t.Errorf("topic query should not map to a URL, got %q", got)
	}
}

func TestSummarizeOutput(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20; i++ {
		b.WriteString("progress line\n")
	}
	b.WriteString("\x1b[31mError:\x1b[0m clone https://user:hunter2@github.com/o/r failed\n")
	b.WriteString("Authorization: Bearer abcdefghijklmnopqrstuvwxyz\n")
	b.WriteString("GITHUB_TOKEN=github_pat_" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ012345\n")
	b.WriteString("Usage:\n")
	got := summarizeOutput(b.String())

	if strings.Count(got, "\n")+1 > errorDetailLines {
		t.Errorf("summary has too many lines:\n%s", got)
	}
	for _, secret := range []string{"hunter2", "abcdefghijklmnopqrstuvwxyz", "github_pat_", "\x1b["} {
		if strings.Contains(got, secret) {
			t.Errorf("summary leaks %q:\n%s", secret, got)
		}
	}
	if !strings.Contains(got, "Error: clone https://***@github.com/o/r failed") {
		t.Errorf("summary lost the useful error line:\n%s", got)
	}
	if strings.Contains(got, "Usage:") {
		t.Errorf("usage noise should be dropped:\n%s", got)
	}

	long := strings.Repeat("é", errorDetailChars)
	if s := summarizeOutput(long); len(s) > errorDetailChars+len("…") || !strings.HasPrefix(s, "…") {
		t.Errorf("long output not truncated safely: len %d", len(s))
	}
}

func TestCappedBuffer(t *testing.T) {
	c := &cappedBuffer{limit: 10}
	_, _ = c.Write([]byte("0123456789"))
	_, _ = c.Write([]byte("abc"))
	if got := c.String(); got != "3456789abc" {
		t.Errorf("got %q, want the last 10 bytes", got)
	}
	_, _ = c.Write([]byte("ABCDEFGHIJKLMNOP"))
	if got := c.String(); got != "GHIJKLMNOP" {
		t.Errorf("got %q", got)
	}
}
