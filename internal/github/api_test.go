package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// isolate points the API at srv, disables the disk cache and token lookup.
func isolate(t *testing.T, srv *httptest.Server) {
	t.Helper()
	for _, k := range []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		t.Setenv(k, "")
	}
	t.Cleanup(ResetTokenCacheForTesting(func(string) string { return "" }))
	prevAPI, prevRaw := apiBaseURL, rawBaseURL
	apiBaseURL, rawBaseURL = srv.URL, srv.URL+"/raw"
	cacheMu.Lock()
	prevCache := searchCache
	searchCache = nil
	cacheMu.Unlock()
	t.Cleanup(func() {
		apiBaseURL, rawBaseURL = prevAPI, prevRaw
		cacheMu.Lock()
		searchCache = prevCache
		cacheMu.Unlock()
	})
}

func TestRateLimitErrorIsActionable(t *testing.T) {
	reset := time.Now().Add(30 * time.Minute).Unix()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset, 10))
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	isolate(t, srv)

	_, err := ListSkillDirs(context.Background(), "o", "r", "")
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("expected RateLimitError, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "rate limit") || !strings.Contains(msg, "GITHUB_TOKEN") || !strings.Contains(msg, "resets at") {
		t.Errorf("message not actionable: %q", msg)
	}
}

func TestNotFoundIsReported(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	isolate(t, srv)
	_, err := ListSkillDirs(context.Background(), "o", "missing", "")
	if !IsNotFound(err) {
		t.Fatalf("expected a not-found error, got %v", err)
	}
}

func TestListSkillDirsUnder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/git/trees/release/v1:skills/.curated":
			_, _ = w.Write([]byte(`{"tree":[{"path":"pdf/SKILL.md","type":"blob"},{"path":"SKILL.md","type":"blob"}]}`))
		case "/repos/o/r/git/trees/HEAD":
			_, _ = w.Write([]byte(`{"truncated":true,"tree":[{"path":"SKILL.md","type":"blob"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	isolate(t, srv)

	dirs, err := ListSkillDirsUnder(t.Context(), "o", "r", "release/v1", "skills/.curated")
	if err != nil || !slices.Equal(dirs, []string{"skills/.curated", "skills/.curated/pdf"}) {
		t.Fatalf("skill paths must be relative to the repository: %v, %v", dirs, err)
	}
	if _, err := ListSkillDirsUnder(t.Context(), "o", "r", "", "missing"); !IsNotFound(err) {
		t.Fatalf("expected a missing subtree to report 404, got %v", err)
	}
	if dirs, err := ListSkillDirs(t.Context(), "o", "r", ""); err == nil || len(dirs) != 0 {
		t.Fatalf("must not accept truncated tree: %v, %v", dirs, err)
	}
}

func TestSearchDir_OneTreeCall(t *testing.T) {
	var treeCalls, rawCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/git/trees/HEAD:skills" && r.URL.Query().Get("recursive") == "1":
			treeCalls.Add(1)
			_, _ = w.Write([]byte(`{"truncated":false,"tree":[
				{"path":"README.md","type":"blob"},
				{"path":"pdf/SKILL.md","type":"blob"},
				{"path":".curated/docx/SKILL.md","type":"blob"},
				{"path":"too/deep/to/index/SKILL.md","type":"blob"}]}`))
		case r.URL.Path == "/repos/o/r":
			_, _ = w.Write([]byte(`{"stargazers_count": 42}`))
		case strings.HasPrefix(r.URL.Path, "/raw/o/r/HEAD/skills/"):
			rawCalls.Add(1)
			_, _ = w.Write([]byte("---\nname: x\ndescription: Handles files\n---\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	isolate(t, srv)

	skills, err := SearchDir("o", "r", "skills")
	if err != nil {
		t.Fatal(err)
	}
	if treeCalls.Load() != 1 {
		t.Errorf("expected exactly one trees API call, got %d", treeCalls.Load())
	}
	if len(skills) != 2 || rawCalls.Load() != 2 {
		t.Fatalf("expected 2 skills under skills/, got %d (raw calls %d)", len(skills), rawCalls.Load())
	}
	for i, s := range skills {
		wantPath := []string{"skills/.curated/docx", "skills/pdf"}[i]
		if s.StargazersCount != 42 || s.Description != "Handles files" || s.HTMLURL != "o/r/"+wantPath || s.Path != wantPath {
			t.Errorf("unexpected skill entry: %+v", s)
		}
	}
}

func TestToken_ResolutionOrder(t *testing.T) {
	restore := ResetTokenCacheForTesting(func(host string) string { return "gh-" + host })
	defer restore()
	withTrustedHosts(t, "ghe.example.com")
	for _, k := range []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(k, "")
	}
	if got := Token(""); got != "gh-github.com" {
		t.Errorf("fallback to gh auth token: got %q", got)
	}
	t.Setenv("GH_TOKEN", "env-gh")
	if got := Token("github.com"); got != "env-gh" {
		t.Errorf("GH_TOKEN should win over gh: got %q", got)
	}
	t.Setenv("GITHUB_TOKEN", "env-github")
	if got := Token("github.com"); got != "env-github" {
		t.Errorf("GITHUB_TOKEN should win over GH_TOKEN: got %q", got)
	}
	if got := Token("api.github.com"); got != "env-github" {
		t.Errorf("the GitHub API host uses GitHub tokens: got %q", got)
	}
	if got := Token("ghe.example.com"); got != "gh-ghe.example.com" {
		t.Errorf("github.com tokens must not be sent to other hosts: got %q", got)
	}
	t.Setenv("GH_ENTERPRISE_TOKEN", "env-ghe")
	if got := Token("GHE.example.com"); got != "env-ghe" {
		t.Errorf("trusted enterprise host should get GH_ENTERPRISE_TOKEN: got %q", got)
	}
	if EnterpriseHost("https://ghe.example.com/api/v3") != "ghe.example.com" {
		t.Error("EnterpriseHost should extract the host")
	}
}
