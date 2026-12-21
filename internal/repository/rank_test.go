package repository

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skillhub"
)

func TestMatchSearch(t *testing.T) {
	for _, tt := range []struct {
		keyword string
		want    bool
	}{
		{"", true},
		{"react best practices", true},
		{"Practices REACT", true},
		{"react-best", true},
		{"react performance", true}, // name + description
		{"react vue", false},
	} {
		if got := MatchSearch(tt.keyword, "react-best-practices", "Performance guide"); got != tt.want {
			t.Errorf("MatchSearch(%q) = %v", tt.keyword, got)
		}
	}
}

func TestSearchRank(t *testing.T) {
	// Best first for "code review".
	names := []string{"code-review", "code-review-pro", "auto-code-review", "review-my-code", "code-style", "security"}
	for want, name := range names {
		if got := SearchRank(name, "code review"); got != want {
			t.Errorf("SearchRank(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestClosestNames(t *testing.T) {
	names := []string{"pdf", "docx", "webapp-testing", "pdf", "pptx"}
	for name, want := range map[string]string{
		"pfd": "pdf", "PDF2": "pdf", "webap-testin": "webapp-testing", "dcox": "docx", "kubernetes": "", "ptx": "pptx",
	} {
		if got := strings.Join(ClosestNames(name, names, 3), ","); got != want {
			t.Errorf("ClosestNames(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestResolve_NotFoundSuggestsSimilarNames(t *testing.T) {
	r := testResolver(t)
	if _, err := r.Resolve(t.Context(), "git-comit"); err == nil || !strings.Contains(err.Error(), "did you mean git-commit?") {
		t.Errorf("missing suggestion: %v", err)
	}
}

func TestResolve_SkillHubDown(t *testing.T) {
	r := testResolver(t)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer hub.Close()
	r.SkillHub = &skillhub.Client{HTTPClient: hub.Client(), BaseURL: hub.URL}
	_, err := r.Resolve(t.Context(), "unknown-skill")
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "not found in the local index") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCacheScope_Unsearched(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	repos := []config.Repo{
		{Name: "fresh", Type: "dir", URL: "acme/fresh"},
		{Name: "stale", Type: "dir", URL: "acme/stale"},
		{Name: "moved", Type: "dir", URL: "acme/new"},
		{Name: "missing", Type: "dir", URL: "acme/missing"},
		{Name: "registry", Type: "registry", URL: "acme/registry/index.json"},
	}
	index := map[string]cache.RepoInfo{
		"fresh":   {URL: "https://github.com/acme/fresh.git", LastSyncedAt: time.Now()},
		"stale":   {URL: "https://github.com/acme/stale.git", LastSyncedAt: time.Now().Add(-2 * cacheStaleAfter)},
		"moved":   {URL: "https://github.com/acme/old.git", LastSyncedAt: time.Now()},
		"missing": {URL: "https://github.com/acme/missing.git", LastSyncedAt: time.Now()},
	}
	for _, dir := range []string{"fresh", "stale", "moved"} {
		if err := os.MkdirAll(filepath.Join(cache.GetReposCacheDir(), dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, r := range NewCacheScope(repos, index).Unsearched(repos, index) {
		got = append(got, r.Name)
	}
	if want := []string{"stale", "moved", "missing", "registry"}; !slices.Equal(got, want) {
		t.Errorf("Unsearched = %v, want %v", got, want)
	}
}
