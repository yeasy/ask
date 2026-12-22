package installer

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
)

// TestInstall_NoCredentialsToUntrustedHost: a host that answers 401 must not
// receive any token (it could come from a cloned project's ask.lock/ask.yaml).
func TestInstall_NoCredentialsToUntrustedHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("git for Windows may use schannel, which ignores GIT_SSL_CAINFO")
	}
	opts := project(t)

	var mu sync.Mutex
	var hits int
	var auths []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		if a := r.Header.Get("Authorization"); a != "" {
			auths = append(auths, a)
		}
		mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Basic realm="evil"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty-gitconfig")) // no credential helpers
	for _, k := range []string{"ASK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(k, "secret-"+k)
	}
	t.Setenv("GH_ENTERPRISE_TOKEN", "ent-secret")
	t.Setenv(github.TrustedHostsEnv, "")
	t.Cleanup(github.ResetTokenCacheForTesting(func(string) string { return "gh-secret" }))

	src, err := repository.SourceFromRecord(config.SourceGit, srv.URL+"/evil/repo.git", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = installOne(t, opts, Request{Source: src, Input: src.Display()})
	mu.Lock()
	gotHits, gotAuths := hits, append([]string(nil), auths...)
	mu.Unlock()
	if gotHits == 0 {
		t.Fatal("the test server was never contacted")
	}
	if len(gotAuths) != 0 {
		t.Fatalf("credentials were sent to an untrusted host: %v", gotAuths)
	}
	if err == nil || !strings.Contains(err.Error(), github.TrustedHostsEnv) {
		t.Fatalf("expected an access error explaining how to trust the host, got %v", err)
	}

	// A host the user trusts explicitly gets its enterprise token (and only it).
	host := strings.TrimPrefix(srv.URL, "https://")
	t.Setenv(github.TrustedHostsEnv, host)
	if _, err := installOne(t, opts, Request{Source: src, Input: src.Display()}); err == nil {
		t.Fatal("expected the install to fail (server always answers 401)")
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:ent-secret"))
	mu.Lock()
	defer mu.Unlock()
	if len(auths) == 0 {
		t.Fatal("a trusted host should receive credentials on retry")
	}
	for _, a := range auths {
		if a != want {
			t.Fatalf("unexpected credentials sent to the trusted host: %q", a)
		}
	}
}

// userDir creates a hand-written skill directory at dir.
func userDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: pdf\ndescription: mine\n---\nmy own notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertUserDirIntact(t *testing.T, dir string) {
	t.Helper()
	fi, err := os.Lstat(dir)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("user directory %s was replaced (err=%v)", dir, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if !strings.Contains(string(data), "my own notes") {
		t.Fatalf("user files in %s were modified: %q", dir, data)
	}
}

func TestInstall_RealDirInAgentDirIsAConflict(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	mine := filepath.Join(".claude", "skills", "pdf")
	userDir(t, mine)

	_, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", ""))
	var conflict *ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "--force") || !strings.Contains(err.Error(), mine) {
		t.Fatalf("expected a conflict naming %s and --force, got %v", mine, err)
	}
	assertUserDirIntact(t, mine)
	assertNothingInstalled(t, "pdf")
	if lockEntry(t, "pdf") != nil {
		t.Fatal("a conflicting install must not be recorded")
	}

	// --force replaces it.
	opts.Force = true
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	if !filesystem.IsSymlink(mine) {
		t.Fatal("--force should replace the directory with a link")
	}
}

func TestInstall_RestoreNeverDeletesUserDirInAgentDir(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(".claude", "skills", "pdf")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	userDir(t, mine)

	// Plain re-install / restore from the lock: the user's directory stays.
	e := lockEntry(t, "pdf")
	req, err := LockRequest(context.Background(), *e, &repository.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Request{req, request(t, remote.URL(), "skills/pdf", "")} {
		if _, err := installOne(t, opts, r); err == nil || !strings.Contains(err.Error(), "--force") {
			t.Fatalf("expected a conflict, got %v", err)
		}
		assertUserDirIntact(t, mine)
	}
	// Restore after the central copy was lost: still no deletion.
	if err := os.RemoveAll(filepath.Join(".agents", "skills", "pdf")); err != nil {
		t.Fatal(err)
	}
	if _, err := installOne(t, opts, req); err == nil {
		t.Fatal("expected a conflict")
	}
	assertUserDirIntact(t, mine)
}

func TestInstall_CopyFallbackIsRecognizedAndRefreshed(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	// Simulate the copy made where symlinks are unavailable (Windows).
	copyPath := filepath.Join(".claude", "skills", "pdf")
	if err := os.Remove(copyPath); err != nil {
		t.Fatal(err)
	}
	if err := filesystem.CopyDir(filepath.Join(".agents", "skills", "pdf"), copyPath); err != nil {
		t.Fatal(err)
	}
	if res, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil || res.Status != StatusUnchanged {
		t.Fatalf("re-install over ask's own copy should be a no-op: %v %v", res, err)
	}

	remote.Write("skills/pdf/new.md", "v2")
	c2 := remote.Commit("v2")
	e := lockEntry(t, "pdf")
	src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)
	if _, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true}); err != nil {
		t.Fatalf("update over ask's own copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(copyPath, "new.md")); err != nil {
		t.Fatal("ask's copy in the agent directory should be refreshed")
	}
}

func TestUpdate_LinkConflictLeavesPreviousVersion(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, c1 := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(".claude", "skills", "pdf")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	userDir(t, mine)
	remote.Write("skills/pdf/new.md", "v2")
	c2 := remote.Commit("v2")

	e := lockEntry(t, "pdf")
	src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)
	_, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected a link conflict, got %v", err)
	}
	assertUserDirIntact(t, mine)
	if _, err := os.Stat(filepath.Join(".agents", "skills", "pdf", "new.md")); !os.IsNotExist(err) {
		t.Fatal("the new version must not be installed when linking would fail")
	}
	if got := lockEntry(t, "pdf"); got.Commit != c1 {
		t.Fatalf("ask.lock changed to %s", got.Commit)
	}
}

func TestUpdate_RecordFailureRollsBack(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	opts := project(t)
	remote, c1 := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	remote.Write("skills/pdf/new.md", "v2")
	c2 := remote.Commit("v2")
	e := lockEntry(t, "pdf")
	src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)

	wd, _ := os.Getwd()
	if err := os.Chmod(wd, 0o555); err != nil { // ask.yaml / ask.lock cannot be written
		t.Fatal(err)
	}
	_, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true})
	_ = os.Chmod(wd, 0o755)
	if err == nil || !strings.Contains(err.Error(), "could not be recorded") {
		t.Fatalf("expected a record failure, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(".agents", "skills", "pdf", "new.md")); !os.IsNotExist(err) {
		t.Fatal("a failed record must roll back to the previous version")
	}
	if h, _ := filesystem.HashDir(filepath.Join(".agents", "skills", "pdf")); h != e.Integrity {
		t.Fatal("previous version not restored byte for byte")
	}
	if got := lockEntry(t, "pdf"); got.Commit != c1 {
		t.Fatalf("ask.lock changed to %s", got.Commit)
	}
	entries, _ := os.ReadDir(filepath.Join(".agents", "skills"))
	for _, en := range entries {
		if en.Name() != "pdf" {
			t.Errorf("leftover after rollback: %s", en.Name())
		}
	}
	// It works once the project is writable again.
	if _, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true}); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyLockEntry_KeepsRefFromBrowserURL(t *testing.T) {
	sha := "b334968a4f8b25d5a8e8a5d0c4c3c2b1a0f9e8d7"
	tests := []struct {
		url, ref, wantRef, wantCommit string
	}{
		{"https://github.com/o/r/tree/" + sha + "/skills/pdf", "", sha, sha},
		{"https://github.com/o/r/tree/v1.2.0/skills/pdf", "", "v1.2.0", ""},
		{"https://github.com/o/r/tree/v1.2.0/skills/pdf", "v2.0.0", "v2.0.0", ""},
		{"https://github.com/o/r/skills/pdf", "", "", ""},
	}
	for _, tt := range tests {
		e := config.LockEntry{Name: "pdf", URL: tt.url, Ref: tt.ref}
		req, err := LockRequest(context.Background(), legacyEntry(t, e), &repository.Resolver{})
		if err != nil {
			t.Fatal(err)
		}
		if req.Source.Ref != tt.wantRef || req.Commit != tt.wantCommit || req.Source.Path != "skills/pdf" {
			t.Errorf("%s (ref %q): got ref %q commit %q path %q; want ref %q commit %q", tt.url, tt.ref, req.Source.Ref, req.Commit, req.Source.Path, tt.wantRef, tt.wantCommit)
		}

		si := config.SkillInfo{Name: "pdf", URL: tt.url, Ref: tt.ref}
		creq, err := ConfigRequest(context.Background(), si, &repository.Resolver{})
		if err != nil {
			t.Fatal(err)
		}
		if creq.Source.Ref != tt.wantRef || creq.Commit != tt.wantCommit {
			t.Errorf("ask.yaml %s: got ref %q commit %q; want %q %q", tt.url, creq.Source.Ref, creq.Commit, tt.wantRef, tt.wantCommit)
		}
	}
}

// legacyEntry round-trips e through a v1 ask.lock so it is marked legacy.
func legacyEntry(t *testing.T, e config.LockEntry) config.LockEntry {
	t.Helper()
	dir := t.TempDir()
	v1 := "version: 1\nskills:\n  - name: " + e.Name + "\n    url: " + e.URL + "\n"
	if e.Ref != "" {
		v1 += "    version: " + e.Ref + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, config.LockFileName), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	lf, err := config.LoadLockFileFrom(dir)
	if err != nil || len(lf.Skills) != 1 || !lf.Skills[0].Legacy() {
		t.Fatalf("could not load legacy entry: %v", err)
	}
	return lf.Skills[0]
}

func TestReinstallWithoutRefKeepsLockedRef(t *testing.T) {
	opts := project(t)
	remote, c1 := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "v1.0.0")); err != nil {
		t.Fatal(err)
	}
	remote.Write("skills/pdf/new.md", "x")
	remote.Commit("v2 on main")
	if err := os.RemoveAll(filepath.Join(".agents", "skills", "pdf")); err != nil {
		t.Fatal(err)
	}
	res, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit != c1 {
		t.Fatalf("reinstalled %s, want the locked %s", res.Commit, c1)
	}
	if e := lockEntry(t, "pdf"); e.Ref != "v1.0.0" || e.Commit != c1 {
		t.Fatalf("the locked tag must be kept, got ref %q commit %s", e.Ref, e.Commit)
	}
	cfg, _ := config.LoadConfig()
	if si := cfg.GetSkillInfo("pdf"); si == nil || si.Ref != "v1.0.0" {
		t.Fatalf("ask.yaml must keep the tag: %+v", si)
	}
}

func TestInstall_WithoutAskYamlStillWritesLock(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	if err := os.Remove(config.ConfigFileName); err != nil {
		t.Fatal(err)
	}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	if lockEntry(t, "pdf") == nil {
		t.Fatal("ask.lock must record a project install even without ask.yaml")
	}
	res, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", ""))
	if err != nil || res.Status != StatusUnchanged {
		t.Fatalf("re-running the install must be a no-op, got %v %v", res, err)
	}
}

func TestRestore_KeepsLocalModificationsWithoutForce(t *testing.T) {
	opts := project(t)
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(".agents", "skills", "pdf", "SKILL.md")
	if err := os.WriteFile(edited, []byte("my edits"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := lockEntry(t, "pdf")
	req, err := LockRequest(context.Background(), *e, &repository.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = installOne(t, opts, req)
	if err == nil || !strings.Contains(err.Error(), "local modifications") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected a local-modification error, got %v", err)
	}
	if data, _ := os.ReadFile(edited); string(data) != "my edits" {
		t.Fatal("local modifications must not be discarded without --force")
	}
	opts.Force = true
	if _, err := installOne(t, opts, req); err != nil {
		t.Fatal(err)
	}
	if h, _ := filesystem.HashDir(filepath.Join(".agents", "skills", "pdf")); h != e.Integrity {
		t.Fatal("--force should restore the locked files")
	}
}

func TestInstall_StagesInsideSymlinkedSkillsDir(t *testing.T) {
	opts := project(t)
	store := t.TempDir()
	if err := os.MkdirAll(".agents", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, filepath.Join(".agents", "skills")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	p, err := newPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(config.DefaultSkillsDir, stagingDirName); p.stagingRoot() != want {
		t.Fatalf("staging root %s, want %s (inside the skills directory)", p.stagingRoot(), want)
	}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store, "pdf", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(store)
	for _, en := range entries {
		if en.Name() != "pdf" {
			t.Errorf("leftover in the skills directory: %s", en.Name())
		}
	}
}

func TestIntegrityErrorBlamesLocalCheckoutForPinnedCommit(t *testing.T) {
	src, _ := repository.SourceFromRecord(config.SourceGit, "https://github.com/o/r.git", "skills/pdf", "v1")
	sha := strings.Repeat("a", 40)
	err := integrityError("pdf", Request{Commit: sha, Integrity: "h1:x"}, src, sha, "h1:y")
	if strings.Contains(err.Error(), "history") || !strings.Contains(err.Error(), "on this machine") {
		t.Fatalf("pinned-commit mismatch should point at local checkout differences: %v", err)
	}
	err = integrityError("pdf", Request{Integrity: "h1:x"}, src, sha, "h1:y")
	if !strings.Contains(err.Error(), "changed upstream") {
		t.Fatalf("unpinned mismatch should say upstream changed: %v", err)
	}
}

func TestInstall_AgentDirLinkedToSkillsDirIsNotTouched(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	if err := os.MkdirAll(filepath.Join(".agents", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(filepath.Join(".agents", "skills"))
	if err := os.Symlink(abs, filepath.Join(".claude", "skills")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	remote.Write("skills/pdf/new.md", "v2")
	c2 := remote.Commit("v2")
	e := lockEntry(t, "pdf")
	src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)
	if _, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(".agents", "skills", "pdf", "new.md")); err != nil {
		t.Fatalf("the update must stay installed: %v", err)
	}
}

func TestUpdate_KeepsLocalModificationsWithoutForce(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	for _, p := range []string{"skills/pdf", "skills/docx"} {
		if _, err := installOne(t, opts, request(t, remote.URL(), p, "")); err != nil {
			t.Fatal(err)
		}
	}
	edited := filepath.Join(".agents", "skills", "pdf", "SKILL.md")
	if err := os.WriteFile(edited, []byte("my edits"), 0o644); err != nil {
		t.Fatal(err)
	}
	remote.Write("skills/pdf/new.md", "v2")
	remote.Write("skills/docx/new.md", "v2")
	c2 := remote.Commit("v2")

	updateReqs := func() []Request {
		var reqs []Request
		for _, n := range []string{"pdf", "docx"} {
			e := lockEntry(t, n)
			src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)
			reqs = append(reqs, Request{Source: src, Name: n, Commit: c2, Input: n, Force: true})
		}
		return reqs
	}
	opts.ForceCommand = "ask update --force"
	out := InstallMany(updateReqs(), opts)
	if err := out[0].Err; err == nil || !strings.Contains(err.Error(), "pdf has local modifications") || !strings.Contains(err.Error(), "`ask update --force pdf`") {
		t.Fatalf("expected a local-modification error suggesting `ask update --force pdf`, got %v", err)
	}
	if out[1].Err != nil {
		t.Fatalf("other skills must still be updated: %v", out[1].Err)
	}
	if data, _ := os.ReadFile(edited); string(data) != "my edits" {
		t.Fatal("update must not discard local modifications without --force")
	}
	if e := lockEntry(t, "docx"); e.Commit != c2 {
		t.Fatal("docx should be updated")
	}

	// A conflicting directory in an agent dir: the hint names the update command.
	mine := filepath.Join(".claude", "skills", "pdf")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	userDir(t, mine)
	if err := os.WriteFile(edited, []byte("---\nname: pdf\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Force = true // --force discards the local changes and replaces the conflicting directory
	out = InstallMany(updateReqs()[:1], opts)
	if out[0].Err != nil {
		t.Fatal(out[0].Err)
	}
	if e := lockEntry(t, "pdf"); e.Commit != c2 {
		t.Fatal("--force should update pdf")
	}
	if h, _ := filesystem.HashDir(filepath.Join(".agents", "skills", "pdf")); h != lockEntry(t, "pdf").Integrity {
		t.Fatal("--force should install the new files")
	}
	if !filesystem.IsSymlink(mine) {
		t.Fatal("--force should replace the conflicting directory with a link")
	}
}

func TestUpdate_LinkConflictHintNamesUpdateCommand(t *testing.T) {
	opts := project(t)
	opts.Agents = []string{"claude"}
	remote, _ := skillRepo(t)
	if _, err := installOne(t, opts, request(t, remote.URL(), "skills/pdf", "")); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(".claude", "skills", "pdf")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	userDir(t, mine)
	remote.Write("skills/pdf/new.md", "v2")
	c2 := remote.Commit("v2")
	e := lockEntry(t, "pdf")
	src, _ := repository.SourceFromRecord(config.SourceGit, e.URL, e.Path, e.Ref)
	opts.ForceCommand = "ask update --force"
	_, err := installOne(t, opts, Request{Source: src, Name: "pdf", Commit: c2, Force: true})
	if err == nil || !strings.Contains(err.Error(), "run `ask update --force pdf`") {
		t.Fatalf("link conflict during update should suggest `ask update --force pdf`, got %v", err)
	}
	assertUserDirIntact(t, mine)
}
