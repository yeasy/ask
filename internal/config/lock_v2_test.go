package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/ask/internal/filesystem"
)

func chdirTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}

func TestLockV1_ReadAsLegacy(t *testing.T) {
	chdirTemp(t)
	v1 := `version: 1
skills:
  - name: pdf
    url: https://github.com/anthropics/pdf
    installed_at: 2025-01-01T00:00:00Z
  - name: browser-use
    url: https://github.com/browser-use/browser-use
    commit: 0123456789abcdef0123456789abcdef01234567
    version: v0.1.0
    installed_at: 2025-01-01T00:00:00Z
`
	if err := os.WriteFile(LockFileName, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	lf, err := LoadLockFile()
	if err != nil {
		t.Fatal(err)
	}
	if lf.Version != 1 {
		t.Fatalf("version = %d, want 1", lf.Version)
	}
	for _, e := range lf.Skills {
		if !e.Legacy() {
			t.Errorf("%s should be marked legacy", e.Name)
		}
	}
	if got := lf.GetEntry("browser-use").Ref; got != "v0.1.0" {
		t.Errorf("v1 version should be folded into Ref, got %q", got)
	}

	// Saving while legacy entries remain keeps format v1 so they stay flagged.
	if err := lf.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := LoadLockFile()
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != 1 || !again.GetEntry("pdf").Legacy() {
		t.Fatal("legacy entries must survive a save")
	}

	// Once every entry is replaced by a v2 entry, the file is written as v2.
	for _, name := range []string{"pdf", "browser-use"} {
		again.AddEntry(LockEntry{Name: name, Source: SourceGit, URL: "https://github.com/anthropics/skills.git", Path: "skills/" + name,
			Commit: strings.Repeat("a", 40), Integrity: "h1:abc", InstalledAt: time.Now()})
	}
	if err := again.Save(); err != nil {
		t.Fatal(err)
	}
	final, err := LoadLockFile()
	if err != nil {
		t.Fatal(err)
	}
	if final.Version != LockVersion {
		t.Fatalf("version = %d, want %d", final.Version, LockVersion)
	}
	if final.GetEntry("pdf").Legacy() {
		t.Fatal("upgraded entry must not be legacy")
	}
}

func TestLockV2_RoundTrip(t *testing.T) {
	chdirTemp(t)
	now := time.Now().UTC().Truncate(time.Second)
	lf := NewLockFile()
	lf.AddEntry(LockEntry{
		Name: "pdf", Source: SourceGit, URL: "https://github.com/anthropics/skills.git",
		Path: "skills/pdf", Ref: "v1.0.0", Commit: strings.Repeat("b", 40), Integrity: "h1:xyz=", InstalledAt: now,
	})
	if err := lf.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(LockFileName)
	for _, want := range []string{"version: 2", "path: skills/pdf", "ref: v1.0.0", "integrity: h1:xyz="} {
		if !strings.Contains(string(data), want) {
			t.Errorf("lock file missing %q:\n%s", want, data)
		}
	}
	got, err := LoadLockFile()
	if err != nil {
		t.Fatal(err)
	}
	e := got.GetEntry("pdf")
	if e == nil || e.Legacy() || e.Path != "skills/pdf" || e.Ref != "v1.0.0" || e.Integrity != "h1:xyz=" || !e.InstalledAt.Equal(now) {
		t.Fatalf("round trip mismatch: %+v", e)
	}
}

func TestLock_FutureVersionRejected(t *testing.T) {
	chdirTemp(t)
	if err := os.WriteFile(LockFileName, []byte("version: 99\nskills: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLockFile(); err == nil || !strings.Contains(err.Error(), "upgrade ask") {
		t.Fatalf("expected an upgrade hint, got %v", err)
	}
}

func TestConfig_TokenNeverSaved(t *testing.T) {
	chdirTemp(t)
	yml := "version: \"1.2\"\nrepos:\n  - name: private\n    type: dir\n    url: org/private\n    token: ghp_secret\n    private: true\n"
	if err := os.WriteFile("ask.yaml", []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FindRepo("private").Token != "ghp_secret" {
		t.Fatal("legacy token should still be readable for this process")
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile("ask.yaml")
	if strings.Contains(string(data), "ghp_secret") || strings.Contains(string(data), "token:") {
		t.Fatalf("token was written back:\n%s", data)
	}
	if !strings.Contains(string(data), "private: true") {
		t.Fatal("private flag should be preserved")
	}
}

func TestConfig_RemovedDefaultRepoStaysRemoved(t *testing.T) {
	chdirTemp(t)
	cfg := DefaultConfig()
	var kept []Repo
	for _, r := range cfg.Repos {
		if r.Name != "openai" {
			kept = append(kept, r)
		}
	}
	cfg.Repos = kept
	cfg.DisableDefaultRepo("openai")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.FindRepo("openai") != nil {
		t.Fatal("removed default repo was re-added on load")
	}
	if loaded.FindRepo("anthropics") == nil {
		t.Fatal("other defaults must still be merged")
	}
	loaded.EnableDefaultRepo("openai")
	if len(loaded.DisabledDefaultRepos) != 0 {
		t.Fatal("EnableDefaultRepo should clear the entry")
	}
}

func TestValidateSkillName(t *testing.T) {
	for _, ok := range []string{"pdf", "mcp-builder", "skill_1", "a.b"} {
		if err := ValidateSkillName(ok); err != nil {
			t.Errorf("ValidateSkillName(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, ".hidden", "-flag", "a\x00b", strings.Repeat("x", 300)} {
		if err := ValidateSkillName(bad); err == nil {
			t.Errorf("ValidateSkillName(%q) should fail", bad)
		}
	}
}

func TestLockScope_Serializes(t *testing.T) {
	setHome(t, t.TempDir())
	chdirTemp(t)
	unlock, err := LockScope(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := LocksDir()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "project-") {
		t.Fatalf("expected one project lock in %s, got %v", dir, entries)
	}
	unlock()
	unlock() // idempotent
	_, err = os.Stat(filepath.Join(dir, entries[0].Name()))
	if filesystem.LockFileRemovedOnUnlock {
		// Exclusive-create locks (Windows): the file is the lock itself.
		if !os.IsNotExist(err) {
			t.Fatalf("lock file should be removed on unlock, stat err = %v", err)
		}
	} else if err != nil {
		// flock: the file is kept so a waiter never locks an unlinked inode.
		t.Fatal(err)
	}
	// The scope can be locked again after release.
	unlock2, err := LockScope(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	unlock2()
}
