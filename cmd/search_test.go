package cmd

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
)

func TestSearchConfiguration(t *testing.T) {
	if searchCmd.Flags().Lookup("local") == nil {
		t.Error("searchCmd missing 'local' flag")
	}
	if searchCmd.Flags().Lookup("remote") == nil {
		t.Error("searchCmd missing 'remote' flag")
	}
	if searchCmd.Flags().Lookup("min-stars") == nil {
		t.Error("searchCmd missing 'min-stars' flag")
	}

	if searchRootCmd.Flags().Lookup("local") == nil {
		t.Error("searchRootCmd missing 'local' flag")
	}
}

func TestSearchRootCommand(t *testing.T) {
	if searchRootCmd.Use != "search [keyword]" {
		t.Errorf("Expected use 'search [keyword]', got '%s'", searchRootCmd.Use)
	}
	// Note: We can't easily compare function pointers in Go for Run,
	// but we can assume it's wired if the object exists.
}

func TestE2E_SearchCacheOnly(t *testing.T) {
	e := newE2E(t)
	for _, args := range [][]string{
		{"search", "pdf", "--local", "--json"},
		{"skill", "search", "pdf", "--offline", "--json"},
	} {
		r := e.MustRun(0, args...)
		if strings.TrimSpace(r.Stdout) != "[]" || r.Stderr != "" {
			t.Errorf("expected just an empty array without syncing or remote queries: %s", r)
		}
	}
	e.MustRun(1, "search", "--local", "--remote")
	e.MustRun(1, "search", "--offline", "--remote")

	// Exercise the automatic first sync without using a real remote.
	cfg := config.DefaultConfig()
	for _, repo := range cfg.Repos {
		cfg.DisableDefaultRepo(repo.Name)
	}
	cfg.Repos = nil
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	r := e.MustRun(0, "search", "--json")
	if strings.TrimSpace(r.Stdout) != "[]" {
		t.Errorf("first sync polluted JSON: %s", r)
	}
}

func TestE2E_SearchResults(t *testing.T) {
	e := newE2E(t)
	rc, err := cache.NewReposCache()
	if err != nil {
		t.Fatal(err)
	}
	e2eWriteFile(t, filepath.Join(rc.RepoPath("one"), "SKILL.md"), "# Repository skill")
	for _, p := range []string{"one/a/pdf", "one/b/pdf", "two/pdf", "two/pdf-tools", "two/read-pdf", "two/reader"} {
		e2eWriteFile(t, filepath.Join(cache.GetReposCacheDir(), p, "SKILL.md"), "---\ndescription: Work with PDFs\n---\n")
	}
	if err := rc.SaveIndexWithStars(map[string]int{"one": 2, "two": 9}, map[string]string{
		"one": "https://github.com/acme/root-skill.git", "two": "https://github.com/acme/two.git",
	}, nil); err != nil {
		t.Fatal(err)
	}
	e.Write("ask.yaml", "version: '1.2'\nskills: [pdf]\nskills_info:\n  - name: pdf\n    url: https://github.com/acme/root-skill.git\n    path: b/pdf\n")
	r := e.MustRun(0, "skill", "search", "PDF", "--local", "--json")
	var rows []struct {
		Name       string
		Installed  bool
		Stars      int
		InstallRef string `json:"install_ref"`
	}
	want := []string{"two/pdf", "root-skill/a/pdf", "root-skill/b/pdf", "two/pdf-tools", "two/read-pdf", "two/reader"}
	if err := json.Unmarshal([]byte(r.Stdout), &rows); err != nil || len(rows) != len(want) {
		t.Fatalf("search JSON: %v, %s", err, r)
	}
	for i, path := range want {
		if rows[i].InstallRef != "github.com/acme/"+path || rows[i].Installed != (path == "root-skill/b/pdf") {
			t.Errorf("wrong result for %s: %+v", path, rows[i])
		}
	}
	r = e.MustRun(0, "search", "--local", "root-skill")
	if !strings.Contains(r.Stdout, "ask install github.com/acme/root-skill") {
		t.Errorf("cache alias hid the repository root skill: %s", r)
	}
	r = e.MustRun(0, "search", "--min-stars", "5", "--json")
	if err := json.Unmarshal([]byte(r.Stdout), &rows); err != nil || len(rows) != 4 || rows[0].Stars != 9 {
		t.Errorf("unfiltered or invalid overview: %s", r)
	}
	r = e.MustRun(0, "search", "pdf", "--local")
	for _, s := range []string{"ask install github.com/acme/two/pdf", "github.com/acme/root-skill/a/pdf", "github.com/acme/root-skill/b/pdf"} {
		if !strings.Contains(r.Stdout, s) {
			t.Errorf("missing %q: %s", s, r)
		}
	}
}

func TestSearchInstallRef(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Repos = []config.Repo{{Name: "tools", Type: "dir", URL: "acme/tools"}}
	for _, tt := range []struct {
		repo github.Repository
		want string
	}{
		{github.Repository{CloneURL: "https://github.com/acme/tools.git"}, "github.com/acme/tools@HEAD"},
		{github.Repository{HTMLURL: "https://github.com/acme/tools/tree/main/nested/pdf"}, "github.com/acme/tools/nested/pdf@main"},
		{github.Repository{CloneURL: "https://github.com/acme/tools.git", Path: "pdf;echo"}, ""},
		{github.Repository{CloneURL: "https://github.com/acme/tools.git", Path: "pdf@branch"}, ""},
		{github.Repository{HTMLURL: "https://github.com/acme/tools/tree/v1$(cmd)/foo"}, ""},
		{github.Repository{HTMLURL: "https://example.com/acme/tools"}, ""},
	} {
		row := searchRows([]github.Repository{tt.repo}, &cfg, "", 0)[0]
		if row.InstallRef != tt.want {
			t.Errorf("install_ref for %+v = %q, want %q", tt.repo, row.InstallRef, tt.want)
		}
		if row.InstallRef != "" {
			resolver := repository.Resolver{Config: &cfg}
			src, err := resolver.Resolve(t.Context(), row.InstallRef)
			if err != nil || src.Display() != tt.want || matchRepoExactly(&cfg, row.InstallRef) != nil {
				t.Errorf("install_ref %q did not resolve to one skill: %+v, %v", row.InstallRef, src, err)
			}
		}
	}
}
