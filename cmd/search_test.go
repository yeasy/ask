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
	e.Write("ask.yaml", `version: '1.2'
repos:
  - {name: one, type: dir, url: acme/root-skill}
  - {name: two, type: dir, url: acme/two}
skills: [pdf]
skills_info:
  - name: pdf
    url: https://github.com/acme/root-skill.git
    path: b/pdf
`)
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

func TestE2E_SearchConfiguredCache(t *testing.T) {
	e := newE2E(t)
	e.Write("ask.yaml", `version: '1.2'
repos:
  - {name: acme/tools, type: dir, url: acme/tools/skills}
  - {name: changed, type: dir, url: acme/new}
disabled_default_repos: [anthropics]
`)
	for _, p := range []string{"acme-tools/skills/pdf", "acme-tools/skills-old/sample", "anthropics/skills/docx", "removed/old", "changed/unrelated"} {
		e2eWriteFile(t, filepath.Join(cache.GetReposCacheDir(), p, "SKILL.md"), "# Skill")
	}
	r := e.MustRun(0, "search", "pdf", "--local", "--json")
	var preview []searchRow
	if err := json.Unmarshal([]byte(r.Stdout), &preview); err != nil || len(preview) != 1 || preview[0].InstallRef != "" {
		t.Fatalf("a cached skill without an origin must be browse-only: %v, %s", err, r)
	}
	if got, _ := completeSkillNames(installCmd, nil, ""); len(got) != 0 {
		t.Errorf("unexpected install suggestions without an origin: %v", got)
	}
	e2eWriteFile(t, filepath.Join(cache.GetReposCacheDir(), "index.json"), `[
		{"name":"acme-tools","url":"https://github.com/Acme/tools.git"},
		{"name":"changed","url":"https://github.com/acme/old.git"}
	]`)
	for _, mode := range []string{"--offline", "--local"} {
		r := e.MustRun(0, "search", mode, "--json")
		var rows []searchRow
		if err := json.Unmarshal([]byte(r.Stdout), &rows); err != nil || len(rows) != 1 ||
			rows[0].Source != "acme/tools" || rows[0].InstallRef != "github.com/Acme/tools/skills/pdf" {
			t.Fatalf("search must use the configured directory and alias: %v, %s", err, r)
		}
	}
	for prefix, want := range map[string]string{"": "pdf acme/tools/pdf", "acme/to": "acme/tools/pdf"} {
		got, _ := completeSkillNames(installCmd, nil, prefix)
		if strings.Join(got, " ") != want {
			t.Errorf("completion for %q = %v, want %s", prefix, got, want)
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

func TestE2E_SearchWordsLimitAndSuggestions(t *testing.T) {
	e := newE2E(t)
	e.Write("ask.yaml", `version: '1.2'
repos:
  - {name: tools, type: dir, url: acme/tools}
disabled_default_repos: [featured, anthropics, openai, composio, vercel, openclaw]
`)
	for _, name := range []string{"react-best-practices", "react-native", "webapp-testing"} {
		e2eWriteFile(t, filepath.Join(cache.GetReposCacheDir(), "tools", name, "SKILL.md"), "---\ndescription: Guide\n---\n")
	}
	r := e.MustRun(0, "search", "practices", "react", "--local")
	if !strings.Contains(r.Stdout, "react-best-practices") || !strings.Contains(r.Stdout, "Found 1 skill.") {
		t.Errorf("words should match in any order: %s", r)
	}
	r = e.MustRun(0, "search", "react", "--local", "--limit", "1")
	if strings.Contains(r.Stdout, "react-native") || !strings.Contains(r.Stdout, "Showing 1 of 2 skills.") {
		t.Errorf("--limit not applied: %s", r)
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", "0", "--json"}, {"--json"}} {
		r = e.MustRun(0, append([]string{"search", "--local"}, args...)...)
		if !strings.Contains(r.Stdout, "react-native") || !strings.Contains(r.Stdout, "webapp-testing") {
			t.Errorf("%v should print everything: %s", args, r)
		}
	}
	e.MustRun(1, "search", "--limit", "-1")
	r = e.MustRun(0, "search", "webapp tsting", "--local")
	if !strings.Contains(r.Stdout, "Did you mean: webapp-testing?") {
		t.Errorf("missing suggestion: %s", r)
	}
}

func TestSearchCards(t *testing.T) {
	got := searchCards([]searchRow{
		{Name: "pdf", InstallRef: "github.com/acme/tools/pdf", Stars: 12, Installed: true, Description: strings.Repeat("文档", 30)},
		{Name: "bare", Source: "tools"},
	}, 40, false)
	if tableWidth(got) > 40 {
		t.Errorf("cards exceed the terminal width:\n%s", got)
	}
	for _, s := range []string{"pdf  ★ 12  ✓ installed\n", "  github.com/acme/tools/pdf\n\nbare\n  tools\n"} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
}

func TestPromptSelection(t *testing.T) {
	rows := []searchRow{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	for _, tt := range []struct{ in, want, message string }{
		{"\n", "", ""},
		{"", "", ""},
		{"2\n", "b", ""},
		{" 3, 1 3\n", "ca", ""},
		{"4\n1\n", "a", `"4" is not a number from 1 to 3`},
		{"x\x1b[2J\n", "", `is not a number`},
	} {
		var out strings.Builder
		got := ""
		for _, r := range promptSelection(strings.NewReader(tt.in), &out, rows) {
			got += r.Name
		}
		if got != tt.want || !strings.Contains(out.String(), tt.message) || strings.Contains(out.String(), "\x1b") {
			t.Errorf("%q: got %q\n%s", tt.in, got, out.String())
		}
	}
	if table := searchTable(rows, true); !strings.HasPrefix(table, "#  NAME") || !strings.Contains(table, "\n2  b") {
		t.Errorf("numbered table:\n%s", table)
	}
	if cards := searchCards(rows, 40, true); !strings.HasPrefix(cards, "1. a\n") {
		t.Errorf("numbered cards:\n%s", cards)
	}
}
