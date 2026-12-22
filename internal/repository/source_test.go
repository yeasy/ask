package repository

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/skillhub"
)

func writeSkill(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(dir)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// testResolver builds a resolver with configured repos, a local index, a
// stubbed GitHub tree listing and a stubbed SkillHub — no network access.
func testResolver(t *testing.T) *Resolver {
	t.Helper()
	cacheDir := t.TempDir()
	rc, err := cache.NewReposCacheAt(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	// Local index: the "anthropics" repo with pdf and git-commit, plus a
	// second repo that also has "dup".
	writeSkill(t, filepath.Join(cacheDir, "anthropics", "skills", "pdf"))
	writeSkill(t, filepath.Join(cacheDir, "anthropics", "skills", "git-commit"))
	writeSkill(t, filepath.Join(cacheDir, "anthropics", "skills", "dup"))
	writeSkill(t, filepath.Join(cacheDir, "vercel", "skills", "dup"))
	writeSkill(t, filepath.Join(cacheDir, "vercel", "skills", "github-pr-review"))

	cfg := &config.Config{Repos: []config.Repo{
		{Name: "anthropics", Type: "dir", URL: "anthropics/skills/skills"},
		{Name: "openai", Type: "dir", URL: "openai/skills/skills"},
		{Name: "vercel", Type: "dir", URL: "vercel-labs/agent-skills/skills"},
		// Repo named by repo part only (old `repo add` naming): "skills/<x>"
		// must resolve to it, never to github.com/skills/<x>.
		{Name: "skills", Type: "dir", URL: "acme/skills"},
		{Name: "my-org/agent-skills", Type: "dir", URL: "my-org/agent-skills/skills"},
		{Name: "featured", Type: "registry", URL: "yeasy/awesome-agent-skills/registry/index.json"},
	}}

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/skills/remote-only":
			_, _ = w.Write([]byte(`{"skill":{"name":"remote-only","slug":"remote-only","repo_url":"https://github.com/hub/repo#skills-remote-only"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/skills/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(`{"skills":[]}`))
		}
	}))
	t.Cleanup(hub.Close)
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/yeasy/awesome-agent-skills/main/registry/index.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"skills":[
			{"name":"listed","url":"https://github.com/acme/tools/tree/main/skills/listed"},
			{"name":"twice","url":"https://github.com/acme/tools/tree/main/skills/twice"},
			{"name":"twice","url":"https://github.com/other/tools/tree/main/twice"},
			{"name":"broken","url":"not a url"}]}`))
	}))
	t.Cleanup(registry.Close)
	origBase := rawBaseURL
	rawBaseURL = registry.URL
	t.Cleanup(func() { rawBaseURL = origBase })

	return &Resolver{
		Config:      cfg,
		Cache:       rc,
		AllowRemote: true,
		SkillHub:    &skillhub.Client{HTTPClient: hub.Client(), BaseURL: hub.URL},
		ListSkillDirs: func(_ context.Context, owner, repo, _ string) ([]string, error) {
			switch owner + "/" + repo {
			case "openai/skills":
				return []string{"skills/.curated/pdf", "skills/.system/skill-creator"}, nil
			case "hub/repo":
				return []string{"skills/remote-only", "skills/other"}, nil
			case "my-org/agent-skills":
				return []string{"skills/foo"}, nil
			case "acme/skills":
				return []string{"pdf"}, nil
			}
			return nil, nil
		},
	}
}

func TestResolve(t *testing.T) {
	setHome(t, t.TempDir())
	r := testResolver(t)
	localSkill := filepath.Join(t.TempDir(), "my-local-skill")
	writeSkill(t, localSkill)
	notASkill := t.TempDir()

	type want struct {
		url, path, ref, name string
		remote, local        bool
	}
	tests := []struct {
		in      string
		want    want
		wantErr string
	}{
		{in: "owner/repo", want: want{url: "https://github.com/owner/repo.git", name: "repo"}},
		{in: "owner/repo/skills/pdf", want: want{url: "https://github.com/owner/repo.git", path: "skills/pdf", name: "pdf"}},
		{in: "owner/repo@v1.2.0", want: want{url: "https://github.com/owner/repo.git", ref: "v1.2.0", name: "repo"}},
		{in: "owner/repo/skills/pdf@v1.2.0", want: want{url: "https://github.com/owner/repo.git", path: "skills/pdf", ref: "v1.2.0", name: "pdf"}},
		{in: "https://github.com/owner/repo", want: want{url: "https://github.com/owner/repo.git", name: "repo"}},
		{in: "https://github.com/owner/repo.git", want: want{url: "https://github.com/owner/repo.git", name: "repo"}},
		{in: "https://github.com/owner/repo/tree/v2/skills/pdf", want: want{url: "https://github.com/owner/repo.git", path: "skills/pdf", ref: "v2", name: "pdf"}},
		{in: "git@github.com:owner/repo.git", want: want{url: "https://github.com/owner/repo.git", name: "repo"}},
		// Configured repository + skill, located via the local index.
		{in: "anthropics/pdf", want: want{url: "https://github.com/anthropics/skills.git", path: "skills/pdf", name: "pdf"}},
		{in: "anthropics/pdf@v1", want: want{url: "https://github.com/anthropics/skills.git", path: "skills/pdf", ref: "v1", name: "pdf"}},
		// Configured repository + skill, located via the GitHub tree (nested).
		{in: "openai/pdf", want: want{url: "https://github.com/openai/skills.git", path: "skills/.curated/pdf", name: "pdf"}},
		// Repo named by its repo part only: never github.com/skills/pdf.
		{in: "skills/pdf", want: want{url: "https://github.com/acme/skills.git", path: "pdf", name: "pdf"}},
		// Repo named owner/repo.
		{in: "my-org/agent-skills/foo", want: want{url: "https://github.com/my-org/agent-skills.git", path: "skills/foo", name: "foo"}},
		// Bare names from the local index, including names starting with "git".
		{in: "pdf", want: want{url: "https://github.com/anthropics/skills.git", path: "skills/pdf", name: "pdf"}},
		{in: "git-commit", want: want{url: "https://github.com/anthropics/skills.git", path: "skills/git-commit", name: "git-commit"}},
		{in: "github-pr-review", want: want{url: "https://github.com/vercel-labs/agent-skills.git", path: "skills/github-pr-review", name: "github-pr-review"}},
		{in: "pdf@v3", want: want{url: "https://github.com/anthropics/skills.git", path: "skills/pdf", ref: "v3", name: "pdf"}},
		// Bare names resolved only through SkillHub are flagged as remote.
		{in: "remote-only", want: want{url: "https://github.com/hub/repo.git", path: "skills/remote-only", name: "remote-only", remote: true}},
		// Local directories.
		{in: localSkill, want: want{url: localSkill, name: "my-local-skill", local: true}},

		{in: "dup", wantErr: "ambiguous"},
		{in: "openai/missing", wantErr: "not found in repo"},
		{in: "typo-skill", wantErr: "not found"},
		{in: "../../etc/passwd", wantErr: "not a directory"},
		{in: notASkill, wantErr: "no SKILL.md"},
		{in: "owner/repo/../../x", wantErr: "traversal"},
		{in: "https://user:pw@github.com/o/r", wantErr: "credentials"},
		{in: "file:///tmp/x", wantErr: "only https"},
		{in: "", wantErr: "no skill"},
		{in: "bad name!", wantErr: "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := r.Resolve(context.Background(), tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Resolve(%q) error = %v, want containing %q (got %+v)", tt.in, err, tt.wantErr, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tt.in, err)
			}
			if got.URL != tt.want.url || got.Path != tt.want.path || got.Ref != tt.want.ref ||
				got.Name != tt.want.name || got.Remote != tt.want.remote || got.IsLocal() != tt.want.local {
				t.Fatalf("Resolve(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolve_RemoteDisabled(t *testing.T) {
	setHome(t, t.TempDir())
	r := testResolver(t)
	r.AllowRemote = false
	if _, err := r.Resolve(context.Background(), "remote-only"); err == nil || !strings.Contains(err.Error(), "ask repo sync") {
		t.Fatalf("expected a local-only not-found error, got %v", err)
	}
}

func TestResolve_FileURLsOnlyInTests(t *testing.T) {
	r := &Resolver{}
	t.Cleanup(git.AllowLocalURLsForTesting())
	got, err := r.Resolve(context.Background(), "file:///tmp/repo//skills/pdf@v1")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "file:///tmp/repo" || got.Path != "skills/pdf" || got.Ref != "v1" || got.Name != "pdf" {
		t.Fatalf("unexpected source %+v", got)
	}
}

func TestSourceFromRecord(t *testing.T) {
	src, err := SourceFromRecord(config.SourceGit, "https://github.com/anthropics/skills.git", "skills/pdf", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if src.Display() != "github.com/anthropics/skills/skills/pdf@v1" || src.PolicyPath() != "anthropics/skills/skills/pdf" {
		t.Fatalf("unexpected rendering: %s / %s", src.Display(), src.PolicyPath())
	}
	other, _ := SourceFromRecord(config.SourceGit, "https://github.com/Anthropics/Skills", "skills/pdf", "")
	if !src.SameLocation(other) {
		t.Error("same repository and path (different case/form) should be the same location")
	}
	diff, _ := SourceFromRecord(config.SourceGit, "https://github.com/evil/skills.git", "skills/pdf", "")
	if src.SameLocation(diff) {
		t.Error("different owners must not be the same location")
	}
	if _, err := SourceFromRecord(config.SourceGit, "https://github.com/a/b.git", "../x", ""); err == nil {
		t.Error("traversal in recorded path must be rejected")
	}
	if _, err := SourceFromRecord(config.SourceLocal, "relative/dir", "", ""); err == nil {
		t.Error("local sources must be absolute")
	}
}

func TestScanSkills_SymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	writeSkill(t, filepath.Join(outside, "x", "evil"))
	if err := os.Symlink(outside, filepath.Join(base, "a")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := ScanSkills(base, "a/x", "o", "r"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected symlink escape to be rejected, got %v", err)
	}
	if _, err := ScanSkills(base, "../x", "o", "r"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}

// setHome points the home directory at dir on every platform (os.UserHomeDir
// reads USERPROFILE on Windows).
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestResolveThroughRegistry(t *testing.T) {
	setHome(t, t.TempDir())
	r := testResolver(t)
	src, err := r.Resolve(context.Background(), "listed")
	if err != nil || src.URL != "https://github.com/acme/tools.git" || src.Path != "skills/listed" || src.Ref != "main" || src.Remote || src.Origin != `registry "featured"` {
		t.Errorf("listed = %+v, %v", src, err)
	}
	if src, err = r.Resolve(context.Background(), "listed@v2"); err != nil || src.Ref != "v2" {
		t.Errorf("listed@v2 = %+v, %v", src, err)
	}
	if _, err = r.Resolve(context.Background(), "twice"); err == nil || !strings.Contains(err.Error(), "ambiguous") || !strings.Contains(err.Error(), "other/tools/twice") {
		t.Errorf("twice: %v", err)
	}
	// Unusable entries and unreachable registries fall through to SkillHub.
	if _, err = r.Resolve(context.Background(), "broken"); !errors.Is(err, ErrNotFound) {
		t.Errorf("broken: %v", err)
	}
	r.Config.Repos = append(r.Config.Repos, config.Repo{Name: "gone", Type: "registry", URL: "acme/gone/index.json"})
	if src, err = r.Resolve(context.Background(), "remote-only"); err != nil || !src.Remote {
		t.Errorf("remote-only = %+v, %v", src, err)
	}
	// Without AllowRemote (such as ask check --remote), nothing is looked up.
	r.AllowRemote = false
	if _, err = r.Resolve(context.Background(), "listed"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no remote lookups: %v", err)
	}
}
