package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/git/gittest"
	"github.com/yeasy/ask/internal/repository"
)

// project sets up an isolated project directory and HOME and returns install
// options for it.
func project(t *testing.T) InstallOptions {
	t.Helper()
	setHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	if err := config.CreateDefaultConfig(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return InstallOptions{Config: cfg, Context: context.Background(), MinScore: "F"}
}

// skillRepo creates a remote with skills/pdf at v1.0.0 and returns it with
// the v1.0.0 commit.
func skillRepo(t *testing.T) (*gittest.Repo, string) {
	t.Helper()
	r := gittest.New(t)
	r.Skill("skills/pdf", "pdf", "work with PDF files")
	r.Write("skills/pdf/scripts/readme.txt", "v1 helper")
	r.Skill("skills/docx", "docx", "work with Word documents")
	r.Write("README.md", "skills")
	c1 := r.Commit("v1")
	r.Tag("v1.0.0")
	return r, c1
}

// setHome points the home directory at dir on every platform (os.UserHomeDir
// reads USERPROFILE on Windows).
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func request(t *testing.T, url, path, ref string) Request {
	t.Helper()
	src, err := repository.SourceFromRecord(config.SourceGit, url, path, ref)
	if err != nil {
		t.Fatal(err)
	}
	return Request{Source: src, Input: src.Display()}
}

func installOne(t *testing.T, opts InstallOptions, req Request) (*Result, error) {
	t.Helper()
	out := InstallMany([]Request{req}, opts)
	return out[0].Result, out[0].Err
}

func lockEntry(t *testing.T, name string) *config.LockEntry {
	t.Helper()
	lf, err := config.LoadLockFile()
	if err != nil {
		t.Fatal(err)
	}
	return lf.GetEntry(name)
}

func TestInstall_InvalidInput(t *testing.T) {
	opts := InstallOptions{Resolver: &repository.Resolver{}}
	if err := Install("", opts); err == nil || !strings.Contains(err.Error(), "could not determine skill name") {
		t.Fatalf("expected empty-input error, got %v", err)
	}
	for _, in := range []string{"/", "../../etc/passwd", strings.Repeat("a", 600), "bad name!"} {
		if err := Install(in, opts); err == nil {
			t.Errorf("Install(%q) should fail", in)
		}
	}
}

func TestLockRoundTrip_ReproducesLockedCommit(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t)

	// Install at a tag: the lock records the tag, its commit and a content hash.
	res, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "v1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit != c1 {
		t.Fatalf("installed commit %s, want %s", res.Commit, c1)
	}
	e := lockEntry(t, "pdf")
	if e == nil || e.Commit != c1 || e.Ref != "v1.0.0" || e.Path != "skills/pdf" || e.URL != remote.URL() || !strings.HasPrefix(e.Integrity, "h1:") {
		t.Fatalf("unexpected lock entry: %+v", e)
	}
	cfg, _ := config.LoadConfig()
	if si := cfg.GetSkillInfo("pdf"); si == nil || si.URL != remote.URL() || si.Path != "skills/pdf" || si.Ref != "v1.0.0" {
		t.Fatalf("ask.yaml not recorded canonically: %+v", si)
	}
	if _, err := os.Stat(filepath.Join(".agents/skills/pdf/.git")); !os.IsNotExist(err) {
		t.Error(".git must never be installed")
	}

	// Upstream moves on, even rewriting the tag.
	remote.Write("skills/pdf/scripts/readme.txt", "v2 helper")
	remote.Commit("v2")
	remote.Git("tag", "-f", "-a", "v1.0.0", "-m", "moved")

	// Delete the skill and restore from the lock: same commit, same bytes.
	if err := os.RemoveAll(".agents/skills/pdf"); err != nil {
		t.Fatal(err)
	}
	req, err := LockRequest(context.Background(), *e, &repository.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	res, err = installOne(t, opts, req)
	if err != nil {
		t.Fatalf("restore from lock: %v", err)
	}
	if res.Commit != c1 {
		t.Fatalf("restored commit %s, want locked %s", res.Commit, c1)
	}
	data, _ := os.ReadFile(".agents/skills/pdf/scripts/readme.txt")
	if string(data) != "v1 helper" {
		t.Fatalf("restored content %q, want the locked version", data)
	}
	if h, _ := filesystem.HashDir(".agents/skills/pdf"); h != e.Integrity {
		t.Fatal("restored files do not match the locked integrity")
	}
}

func TestLockInstall_IntegrityMismatchFails(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t)
	req := request(t, remote.URL(), "skills/pdf", "v1.0.0")
	req.Name, req.Commit, req.Integrity = "pdf", c1, "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	_, err := installOne(t, opts, req)
	if err == nil || !strings.Contains(err.Error(), "integrity check failed") {
		t.Fatalf("expected integrity failure, got %v", err)
	}
	assertNothingInstalled(t, "pdf")
}

func TestInstall_MissingVersionIsErrorAndLeavesNothing(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	_, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "v9.9.9"))
	if err == nil || !strings.Contains(err.Error(), "v9.9.9") {
		t.Fatalf("expected missing-version error, got %v", err)
	}
	assertNothingInstalled(t, "pdf")
	if lockEntry(t, "pdf") != nil {
		t.Fatal("a failed install must not touch ask.lock")
	}
}

func assertNothingInstalled(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(".agents/skills", name)); !os.IsNotExist(err) {
		t.Errorf("%s should not be installed (err=%v)", name, err)
	}
	entries, _ := os.ReadDir(filepath.Join(".agents", "skills", stagingDirName))
	if len(entries) != 0 {
		t.Errorf("staging directory not cleaned up: %v", entries)
	}
}

func TestInstall_SameSourceIsNoop(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	before := lockEntry(t, "pdf")
	remote.Write("skills/pdf/new.md", "x")
	remote.Commit("upstream change")

	res, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusUnchanged {
		t.Fatalf("expected a no-op, got status %v", res.Status)
	}
	after := lockEntry(t, "pdf")
	if after.Commit != before.Commit || !after.InstalledAt.Equal(before.InstalledAt) {
		t.Fatal("a no-op install must not rewrite the lock entry")
	}
}

func TestInstall_NameConflictAndVersionChange(t *testing.T) {
	opts := project(t)
	remoteA, _ := skillRepo(t)
	remoteB := gittest.New(t)
	remoteB.Skill("pdf", "pdf", "a different pdf skill")
	remoteB.Commit("b")

	if _, err := installOne(t, opts, request(t, remoteA.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	original := lockEntry(t, "pdf")

	// Different source, same name.
	_, err := installOne(t, opts, request(t, remoteB.URL(), "pdf", ""))
	var conflict *ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected a name conflict suggesting --force, got %v", err)
	}
	// Different version, same source.
	_, err = installOne(t, opts, request(t, remoteA.URL(), "skills/pdf", "v1.0.0"))
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected a version-change conflict, got %v", err)
	}
	if e := lockEntry(t, "pdf"); e.URL != original.URL || e.Commit != original.Commit {
		t.Fatal("conflicting installs must not modify ask.lock")
	}

	// --force replaces atomically and records the new source.
	opts.Force = true
	res, err := installOne(t, opts, request(t, remoteB.URL(), "pdf", ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusUpdated || lockEntry(t, "pdf").URL != remoteB.URL() {
		t.Fatalf("force install did not replace the skill: %+v", res)
	}
	data, _ := os.ReadFile(".agents/skills/pdf/SKILL.md")
	if !strings.Contains(string(data), "a different pdf skill") {
		t.Fatal("replaced skill content not installed")
	}
}

func TestInstall_UnmanagedDirectoryConflict(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	if err := os.MkdirAll(".agents/skills/pdf", 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", ""))
	if err == nil || !strings.Contains(err.Error(), "not recorded in ask.lock") {
		t.Fatalf("expected unmanaged-directory conflict, got %v", err)
	}
}

func TestInstall_SymlinkEscapeRejected(t *testing.T) {
	opts := project(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("---\nname: stolen\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := gittest.New(t)
	r.Skill("skills/ok", "ok", "fine")
	if err := os.Symlink(outside, filepath.Join(r.Dir, "skills", "evil")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	r.Commit("evil link")

	_, err := installOne(t, opts, request(t, r.URL(), "skills/evil", ""))
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("expected symlink escape to be rejected, got %v", err)
	}
	assertNothingInstalled(t, "evil")
	assertNothingInstalled(t, "stolen")
}

func TestInstall_NotASkillSuggestsNested(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	_, err := installOne(t, opts, request(t, remote.URL(), "", ""))
	if err == nil || !strings.Contains(err.Error(), "no SKILL.md") || !strings.Contains(err.Error(), "skills/pdf") {
		t.Fatalf("expected a not-a-skill error listing nested skills, got %v", err)
	}
}

func TestInstallMany_OneFetchPerRepository(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t)
	out := InstallMany([]Request{
		request(t, remote.URL(), "skills/pdf", "v1.0.0"),
		request(t, remote.URL(), "skills/docx", "v1.0.0"),
	}, opts)
	for _, o := range out {
		if o.Err != nil {
			t.Fatal(o.Err)
		}
		if o.Result.Commit != c1 {
			t.Fatalf("%s installed at %s", o.Result.Name, o.Result.Commit)
		}
	}
	for _, n := range []string{"pdf", "docx"} {
		if _, err := os.Stat(filepath.Join(".agents/skills", n, "SKILL.md")); err != nil {
			t.Fatalf("%s not installed: %v", n, err)
		}
	}
}

func TestInstall_LinksIntoAgentDirs(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(".claude", "skills", "pdf")
	if !filesystem.IsSymlink(link) {
		t.Fatalf("%s should be a symlink", link)
	}
	if _, err := os.Stat(filepath.Join(link, "SKILL.md")); err != nil {
		t.Fatalf("link does not resolve: %v", err)
	}
}

func TestInstall_CancelledContextCleansUp(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.Context = ctx
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err == nil {
		t.Fatal("expected cancellation error")
	}
	assertNothingInstalled(t, "pdf")
}

func TestInstall_RemoteSourceNeedsConfirmation(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	req := request(t, remote.URL(), "skills/pdf", "")
	req.Source.Remote, req.Source.Origin = true, "SkillHub (pdf)"

	if _, err := installOne(t, opts, req); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("non-interactive install of a remote-resolved name must require --yes, got %v", err)
	}
	opts.Confirm = func(string) bool { return false }
	if _, err := installOne(t, opts, req); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("declined confirmation must cancel, got %v", err)
	}
	opts.Confirm = nil
	opts.Yes = true
	if _, err := installOne(t, opts, req); err != nil {
		t.Fatalf("--yes should install: %v", err)
	}
}

func TestInstall_EnterpriseAllowedSources(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	opts.Config.Enterprise = &config.EnterpriseConfig{AllowedSources: []string{"trusted-org/*"}}
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err == nil || !strings.Contains(err.Error(), "enterprise policy") {
		t.Fatalf("expected policy rejection, got %v", err)
	}
}

func TestCheckUpdatesAndUpdate(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/docx", "v1.0.0")); err != nil {
		t.Fatal(err)
	}
	remote.Write("skills/pdf/new.md", "x")
	c2 := remote.Commit("v2")
	remote.Tag("v2.0.0")

	lf, _ := config.LoadLockFile()
	infos := CheckUpdates(context.Background(), lf.Skills, &repository.Resolver{})
	byName := map[string]UpdateInfo{}
	for _, i := range infos {
		if i.Err != nil {
			t.Fatalf("%s: %v", i.Entry.Name, i.Err)
		}
		byName[i.Entry.Name] = i
	}
	pdf, docx := byName["pdf"], byName["docx"]
	if ref, commit, ok := pdf.Target(false); !ok || commit != c2 || ref != "" {
		t.Fatalf("default-branch skill should update to %s, got %s %s %v", c2, ref, commit, ok)
	}
	if _, _, ok := docx.Target(false); ok {
		t.Fatal("tag-pinned skill must not update without --latest")
	}
	if ref, commit, ok := docx.Target(true); !ok || ref != "v2.0.0" || commit != c2 {
		t.Fatalf("--latest should move to v2.0.0, got %s %s %v", ref, commit, ok)
	}
	if docx.Latest != "v2.0.0" || docx.Entry.Commit != c1 {
		t.Fatalf("unexpected latest info: %+v", docx)
	}

	// Update through the normal pipeline.
	src := pdf.Source
	out := InstallMany([]Request{{Source: src, Name: "pdf", Commit: c2, Force: true}}, opts)
	if out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	if e := lockEntry(t, "pdf"); e.Commit != c2 {
		t.Fatalf("lock not updated: %+v", e)
	}
	if _, err := os.Stat(".agents/skills/pdf/new.md"); err != nil {
		t.Fatal("updated content missing")
	}
}

func TestLegacyLockEntryIsReResolved(t *testing.T) {
	project(t)
	cfg := &config.Config{Repos: []config.Repo{{Name: "anthropics", Type: "dir", URL: "anthropics/skills/skills"}}}
	r := &repository.Resolver{Config: cfg, ListSkillDirs: func(context.Context, string, string, string) ([]string, error) {
		return []string{"skills/pdf"}, nil
	}}
	// v1 recorded skills installed via a configured repo as github.com/<repo-name>/<skill>.
	v1 := "version: 1\nskills:\n  - name: pdf\n    url: https://github.com/anthropics/pdf\n    installed_at: 2025-01-01T00:00:00Z\n"
	if err := os.WriteFile(config.LockFileName, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, _ := config.LoadLockFile()
	req, err := LockRequest(context.Background(), loaded.Skills[0], r)
	if err != nil {
		t.Fatal(err)
	}
	if req.Source.URL != "https://github.com/anthropics/skills.git" || req.Source.Path != "skills/pdf" || !req.Force {
		t.Fatalf("legacy entry resolved to %+v", req.Source)
	}
}

func TestSemver(t *testing.T) {
	if !SemverLess("v1.2.0", "v1.10.0") || SemverLess("v2.0.0", "v1.9.9") || !SemverLess("v1.0.0-rc1", "v1.0.0") {
		t.Error("SemverLess ordering wrong")
	}
	tags := map[string]string{"v1.0.0": "a", "v1.10.0": "b", "v2.0.0-beta": "c", "latest": "d"}
	if got := LatestSemverTag(tags); got != "v1.10.0" {
		t.Errorf("LatestSemverTag = %s", got)
	}
}

// TestCheckUpdates_CommitPinOnlyMovesToNewerTag: --latest moves a commit pin
// only to a tag whose commit descends from the pinned commit — never to an
// older tag, one on another line of history, or one that cannot be verified.
func TestCheckUpdates_CommitPinOnlyMovesToNewerTag(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t) // c1 is tagged v1.0.0
	remote.Write("skills/pdf/new.md", "x")
	c2 := remote.Commit("c2")
	for _, name := range []string{"pdf", "docx"} {
		if _, err := installOne(t, opts, request(t, remote.URL(), "skills/"+name, c2)); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	orig := tagContains
	tagContains = func(ctx context.Context, url, tag, commit string, creds *git.Credentials) (bool, error) {
		calls++
		return orig(ctx, url, tag, commit, creds)
	}
	t.Cleanup(func() { tagContains = orig })

	check := func(label string, want TagRelation, wantMove bool) {
		t.Helper()
		lf, _ := config.LoadLockFile()
		for _, info := range CheckUpdates(context.Background(), lf.Skills, &repository.Resolver{}) {
			if info.Err != nil {
				t.Fatalf("%s %s: %v", label, info.Entry.Name, info.Err)
			}
			if info.Kind != git.RefCommit || info.LatestRelation != want {
				t.Errorf("%s %s: kind %v relation %v (%v), want %v", label, info.Entry.Name, info.Kind, info.LatestRelation, info.RelationErr, want)
			}
			if _, _, ok := info.Target(false); ok {
				t.Errorf("%s %s: a commit pin must not move without --latest", label, info.Entry.Name)
			}
			if ref, _, ok := info.Target(true); ok != wantMove {
				t.Errorf("%s %s: Target(--latest) = %q, %v; want move %v", label, info.Entry.Name, ref, ok, wantMove)
			}
		}
	}

	// v1.0.0 (c1) is older than the pinned c2.
	check("older tag", TagRelationNotNewer, false)
	if calls != 1 {
		t.Errorf("two skills pinned to one commit should share one history check, got %d", calls)
	}

	// A higher tag on a branch forked before the pin is not newer either.
	remote.Git("checkout", "-q", "-b", "maint", c1)
	remote.Write("hotfix.txt", "fix\n")
	remote.Commit("hotfix")
	remote.Tag("v1.5.0")
	remote.Git("checkout", "-q", "main")
	check("diverged tag", TagRelationNotNewer, false)

	// A tag on a descendant of the pin is newer.
	remote.Write("skills/pdf/more.md", "y")
	remote.Commit("c3")
	remote.Tag("v2.0.0")
	check("newer tag", TagRelationNewer, true)

	// When ancestry cannot be determined the tag is not claimed newer.
	tagContains = func(context.Context, string, string, string, *git.Credentials) (bool, error) {
		return false, errors.New("network down")
	}
	check("unknown", TagRelationUnknown, false)
}
