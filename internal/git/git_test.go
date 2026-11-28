package git_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/git/gittest"
)

func TestValidateRef(t *testing.T) {
	tests := []struct {
		ref     string
		wantErr bool
	}{
		{"main", false},
		{"v1.0.0", false},
		{"feature/branch-name", false},
		{"abc123def456", false},
		{"refs/heads/main", false},
		{"", true},
		{"main..dev", true},
		{"ref name", true},
		{"-flag", true},
		{"--exec=malicious", true},
		{"/leading", true},
		{"trailing/", true},
		{"ref\ttab", true},
		{"ref~1", true},
		{"ref^2", true},
		{"ref:path", true},
		{"ref?glob", true},
		{"ref*glob", true},
		{"ref[0]", true},
		{"ref\\esc", true},
		{"ref@{1}", true},
		{"name.lock", true},
		{"..", true},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			if err := git.ValidateRef(tt.ref); (err != nil) != tt.wantErr {
				t.Errorf("ValidateRef(%q) err=%v, wantErr=%v", tt.ref, err, tt.wantErr)
			}
		})
	}
}

func TestValidateRemoteURL(t *testing.T) {
	tests := []struct {
		url     string
		wantErr bool
	}{
		{"https://github.com/owner/repo.git", false},
		{"http://github.com/owner/repo", true},
		{"git://github.com/owner/repo", true},
		{"ssh://git@github.com/owner/repo", true},
		{"/local/path", true},
		{"file:///tmp/repo", true}, // only allowed in tests via AllowLocalURLsForTesting
		{"https://user:token@github.com/owner/repo", true},
		{"-uhttps://github.com/x/y", true},
		{"", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			if err := git.ValidateRemoteURL(tt.url); (err != nil) != tt.wantErr {
				t.Errorf("ValidateRemoteURL(%q) err=%v, wantErr=%v", tt.url, err, tt.wantErr)
			}
		})
	}
}

func TestValidateSubdir(t *testing.T) {
	for _, ok := range []string{"", "skills/pdf", "skills/.curated/pdf", "a"} {
		if err := git.ValidateSubdir(ok); err != nil {
			t.Errorf("ValidateSubdir(%q) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []string{"../x", "a/../b", "/abs", "a//b", "./a", "a/.git", `a\b`, "-x"} {
		if err := git.ValidateSubdir(bad); err == nil {
			t.Errorf("ValidateSubdir(%q) should fail", bad)
		}
	}
}

// newRemote builds a repository with two tagged versions of skills/pdf and
// returns it with the commit of each tag.
func newRemote(t *testing.T) (*gittest.Repo, string, string) {
	t.Helper()
	r := gittest.New(t)
	r.Skill("skills/pdf", "pdf", "handle PDFs")
	r.Skill("skills/docx", "docx", "handle documents")
	r.Write("README.md", "root")
	c1 := r.Commit("v1")
	r.Tag("v1.0.0")
	r.Write("skills/pdf/extra.md", "new in v2")
	c2 := r.Commit("v2")
	r.Tag("v2.0.0")
	return r, c1, c2
}

func TestFetch_RefKinds(t *testing.T) {
	r, c1, c2 := newRemote(t)
	ctx := context.Background()

	tests := []struct {
		name, ref, want string
	}{
		{"default branch", "", c2},
		{"branch", "main", c2},
		{"annotated tag", "v1.0.0", c1},
		{"full sha of old commit", c1, c1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "co")
			got, err := git.Fetch(ctx, git.FetchOptions{URL: r.URL(), Ref: tt.ref, Paths: []string{"skills/pdf"}, Dest: dest})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if got != tt.want {
				t.Fatalf("commit = %s, want %s", got, tt.want)
			}
			if _, err := os.Stat(filepath.Join(dest, "skills/pdf/SKILL.md")); err != nil {
				t.Fatalf("sparse path missing: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dest, "skills/docx")); !os.IsNotExist(err) {
				t.Errorf("sparse checkout should not materialize skills/docx (err=%v)", err)
			}
			_, extraErr := os.Stat(filepath.Join(dest, "skills/pdf/extra.md"))
			if (tt.want == c1) != os.IsNotExist(extraErr) {
				t.Errorf("checked out wrong content for %s", tt.ref)
			}
		})
	}
}

func TestFetch_MissingRefIsError(t *testing.T) {
	r, _, _ := newRemote(t)
	_, err := git.Fetch(context.Background(), git.FetchOptions{URL: r.URL(), Ref: "v9.9.9", Dest: filepath.Join(t.TempDir(), "co")})
	if err == nil {
		t.Fatal("expected an error for a missing tag")
	}
	if !strings.Contains(err.Error(), "v9.9.9") || !strings.Contains(err.Error(), "not found") {
		t.Errorf("error should name the missing version: %v", err)
	}
}

func TestFetch_UnknownSHAIsError(t *testing.T) {
	r, _, _ := newRemote(t)
	_, err := git.Fetch(context.Background(), git.FetchOptions{URL: r.URL(), Ref: strings.Repeat("ab", 20), Dest: filepath.Join(t.TempDir(), "co")})
	if err == nil {
		t.Fatal("expected an error for an unknown commit")
	}
}

func TestFetch_RejectsNonHTTPS(t *testing.T) {
	for _, u := range []string{"http://github.com/o/r", "git://github.com/o/r", "/local/path", ""} {
		if _, err := git.Fetch(context.Background(), git.FetchOptions{URL: u, Dest: t.TempDir()}); err == nil {
			t.Errorf("Fetch(%q) should fail", u)
		}
	}
	if err := git.Clone(context.Background(), "http://github.com/o/r", t.TempDir()); err == nil {
		t.Error("Clone should reject http://")
	}
}

func TestFetch_RejectsTraversalPaths(t *testing.T) {
	r, _, _ := newRemote(t)
	for _, p := range []string{"../etc", "/abs", "a/../../b"} {
		if _, err := git.Fetch(context.Background(), git.FetchOptions{URL: r.URL(), Paths: []string{p}, Dest: t.TempDir()}); err == nil {
			t.Errorf("Fetch with path %q should fail", p)
		}
	}
}

func TestRemoteRefsAndResolveRef(t *testing.T) {
	r, c1, c2 := newRemote(t)
	ctx := context.Background()
	refs, err := git.RemoteRefs(ctx, r.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if git.ClassifyRef("v1.0.0", refs) != git.RefTag || git.ClassifyRef("main", refs) != git.RefBranch ||
		git.ClassifyRef("", refs) != git.RefDefault || git.ClassifyRef(c1, refs) != git.RefCommit ||
		git.ClassifyRef("nope", refs) != git.RefUnknown {
		t.Error("ClassifyRef misclassified a ref")
	}
	tags := git.Tags(refs)
	if tags["v1.0.0"] != c1 || tags["v2.0.0"] != c2 {
		t.Errorf("Tags should map to peeled commits: %v", tags)
	}
	for ref, want := range map[string]string{"": c2, "main": c2, "v1.0.0": c1, c1: c1} {
		got, err := git.ResolveRef(ctx, r.URL(), ref, nil)
		if err != nil || got != want {
			t.Errorf("ResolveRef(%q) = %s, %v; want %s", ref, got, err, want)
		}
	}
	if _, err := git.ResolveRef(ctx, r.URL(), "missing", nil); err == nil {
		t.Error("ResolveRef should fail for a missing ref")
	}
}

func TestContainedPath_SymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "skills", "ok"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "a")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := git.ContainedPath(root, "a/x"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Errorf("expected symlink escape to be rejected, got %v", err)
	}
	if _, err := git.ContainedPath(root, "skills/ok"); err != nil {
		t.Errorf("legitimate path rejected: %v", err)
	}
	if _, err := git.ContainedPath(root, "../x"); err == nil {
		t.Error("expected traversal to be rejected")
	}
}

func TestErrorIncludesStderr(t *testing.T) {
	_, err := git.Run(context.Background(), t.TempDir(), nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err == nil {
		t.Fatal("expected failure outside a repository")
	}
	if !strings.Contains(err.Error(), "git rev-parse failed:") || len(err.Error()) < len("git rev-parse failed: x") {
		t.Errorf("error should carry git's stderr: %q", err)
	}
}

func TestFetch_ByteExactCheckoutDespiteUserConfig(t *testing.T) {
	r := gittest.New(t)
	r.Write(".gitattributes", "* text=auto\n")
	r.Skill("skills/pdf", "pdf", "handle PDFs")
	r.Write("skills/pdf/script.sh", "line1\nline2\n")
	r.Commit("lf files")

	// A user configuration that would convert line endings on checkout.
	home := t.TempDir()
	global := filepath.Join(home, "gitconfig")
	attrs := filepath.Join(home, "attributes")
	if err := os.WriteFile(attrs, []byte("* text eol=crlf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\tautocrlf = true\n\teol = crlf\n\tattributesFile = " + filepath.ToSlash(attrs) + "\n"
	if err := os.WriteFile(global, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	dest := filepath.Join(t.TempDir(), "co")
	if _, err := git.Fetch(context.Background(), git.FetchOptions{URL: r.URL(), Paths: []string{"skills/pdf"}, Dest: dest}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "skills", "pdf", "script.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "line1\nline2\n" {
		t.Fatalf("checkout converted line endings: %q", data)
	}
}

func TestFetch_SymlinksAreNeverMaterialized(t *testing.T) {
	r := gittest.New(t)
	r.Skill("skills/pdf", "pdf", "handle PDFs")
	r.Write("README.md", "root")
	if err := os.Symlink("../../README.md", filepath.Join(r.Dir, "skills", "pdf", "link.md")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.Symlink(filepath.Join(r.Dir, "skills", "pdf"), filepath.Join(r.Dir, "skills", "alias")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	r.Commit("links")

	dest := filepath.Join(t.TempDir(), "co")
	if _, err := git.Fetch(context.Background(), git.FetchOptions{URL: r.URL(), Dest: dest}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"skills/pdf/link.md", "skills/alias"} {
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Errorf("%s: symlink (or its placeholder) must not be checked out (err=%v)", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatalf("regular files must be checked out: %v", err)
	}
	links, err := git.SymlinkEntries(context.Background(), dest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(links, ",") != "skills/alias,skills/pdf/link.md" {
		t.Errorf("SymlinkEntries = %v", links)
	}
}

func TestVersionRequirements(t *testing.T) {
	r, _, c2 := newRemote(t)
	ctx := context.Background()

	t.Cleanup(git.SetVersionForTesting(&git.Version{Major: 2, Minor: 20, Raw: "2.20.1"}))
	_, err := git.Fetch(ctx, git.FetchOptions{URL: r.URL(), Dest: filepath.Join(t.TempDir(), "co")})
	if err == nil || !strings.Contains(err.Error(), "git 2.25+ is required") || !strings.Contains(err.Error(), "found 2.20.1") {
		t.Fatalf("expected a clear minimum-version error, got %v", err)
	}

	// 2.30: installs work (whole tree instead of a sparse checkout), but
	// credentials need GIT_CONFIG_COUNT (2.31).
	git.SetVersionForTesting(&git.Version{Major: 2, Minor: 30, Raw: "2.30.9"})
	dest := filepath.Join(t.TempDir(), "co")
	got, err := git.Fetch(ctx, git.FetchOptions{URL: r.URL(), Paths: []string{"skills/pdf"}, Dest: dest})
	if err != nil || got != c2 {
		t.Fatalf("fetch with git 2.30: %s, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	_, err = git.RemoteRefs(ctx, r.URL(), &git.Credentials{Host: "github.com", Token: "t"})
	if err == nil || !strings.Contains(err.Error(), "git 2.31+ is required for private repositories (found 2.30.9)") {
		t.Fatalf("expected the private-repository version error, got %v", err)
	}
}

func TestTagContains(t *testing.T) {
	r := gittest.New(t)
	r.Write("a.txt", "1\n")
	c1 := r.Commit("c1")
	r.Tag("v1.0.0")
	r.Write("a.txt", "2\n")
	c2 := r.Commit("c2")
	r.Write("a.txt", "3\n")
	c3 := r.Commit("c3")
	r.Tag("v2.0.0")
	// v0.9.1 is on a side branch forked from c1: it does not contain c2.
	r.Git("checkout", "-q", "-b", "maint", c1)
	r.Write("b.txt", "fix\n")
	r.Commit("fix")
	r.Tag("v0.9.1")
	r.Git("checkout", "-q", "main")

	ctx := context.Background()
	tests := []struct {
		tag, commit string
		want        bool
	}{
		{"v2.0.0", c2, true},  // descends from the pin
		{"v2.0.0", c3, true},  // the pin itself
		{"v1.0.0", c2, false}, // older than the pin
		{"v0.9.1", c2, false}, // another line of history
		{"v0.9.1", c1, true},
	}
	for _, tt := range tests {
		got, err := git.TagContains(ctx, r.URL(), tt.tag, tt.commit, nil)
		if err != nil || got != tt.want {
			t.Errorf("TagContains(%s, %s) = %v, %v; want %v", tt.tag, tt.commit[:7], got, err, tt.want)
		}
	}
	if _, err := git.TagContains(ctx, r.URL(), "v9.9.9", c2, nil); err == nil {
		t.Error("a missing tag must be an error, not a negative answer")
	}
	if _, err := git.TagContains(ctx, r.URL(), "v2.0.0", c2[:7], nil); err == nil {
		t.Error("an abbreviated commit must be rejected")
	}
	if _, err := git.TagContains(ctx, r.URL(), "--upload-pack=x", c2, nil); err == nil {
		t.Error("an option-like tag must be rejected")
	}
}
