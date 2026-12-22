package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
)

// uninstallProject sets up a project with pdf installed in the store,
// linked for Claude Code and copied (symlink fallback) for Cursor.
func uninstallProject(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	if err := config.CreateDefaultConfig(); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(config.DefaultSkillsDir, "pdf")
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "SKILL.md"), []byte("---\nname: pdf\ndescription: PDFs\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := filesystem.HashDir(store)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AddSkillInfo(config.SkillInfo{Name: "pdf", URL: "https://github.com/o/r.git", Path: "skills/pdf"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	lf := config.NewLockFile()
	lf.AddEntry(config.LockEntry{Name: "pdf", URL: "https://github.com/o/r.git", Path: "skills/pdf", Integrity: h})
	if err := lf.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", ".agents", "skills", "pdf"), filepath.Join(".claude", "skills", "pdf")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := filesystem.CopyDir(store, filepath.Join(".cursor", "skills", "pdf")); err != nil {
		t.Fatal(err)
	}
}

func runUninstallForTest(t *testing.T, o uninstallOptions) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runUninstall(o, &out, &errOut)
	return code, out.String(), errOut.String()
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestUninstallRemovesEverything(t *testing.T) {
	uninstallProject(t)
	code, out, errOut := runUninstallForTest(t, uninstallOptions{name: "pdf"})
	if code != 0 || !strings.Contains(out, "Removed pdf (source + 2 links: Claude Code, Cursor)") {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	for _, p := range []string{".agents/skills/pdf", ".claude/skills/pdf", ".cursor/skills/pdf"} {
		if exists(p) {
			t.Errorf("%s still exists", p)
		}
	}
	cfg, _ := config.LoadConfig()
	lf, _ := config.LoadLockFile()
	if cfg.GetSkillInfo("pdf") != nil || containsName(cfg.Skills, "pdf") || (lf != nil && lf.GetEntry("pdf") != nil) {
		t.Error("pdf left in ask.yaml or ask.lock")
	}
	// Idempotent.
	code, out, _ = runUninstallForTest(t, uninstallOptions{name: "pdf"})
	if code != 0 || !strings.Contains(out, "pdf is not installed in this project") {
		t.Errorf("second uninstall: exit %d, %s", code, out)
	}
}

func TestUninstallAgentKeepsSourceWhileUsed(t *testing.T) {
	uninstallProject(t)
	code, out, errOut := runUninstallForTest(t, uninstallOptions{name: "pdf", agents: []string{"claude"}})
	if code != 0 || !strings.Contains(out, "Unlinked pdf from Claude Code") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	if exists(".claude/skills/pdf") || !exists(".cursor/skills/pdf") || !exists(".agents/skills/pdf/SKILL.md") {
		t.Fatal("--agent claude must remove only the Claude Code link")
	}
	if !strings.Contains(out, "kept the source") {
		t.Errorf("output: %s", out)
	}
	// Cursor reads the store, so only a complete uninstall affects it.
	code, _, errOut = runUninstallForTest(t, uninstallOptions{name: "pdf", agents: []string{"cursor"}})
	if code != 1 || !strings.Contains(errOut, "reads the skills store") || !exists(".agents/skills/pdf") {
		t.Fatalf("store reader: exit %d, %s", code, errOut)
	}
}

func TestUninstallNeverDeletesUnmanagedWithoutForce(t *testing.T) {
	uninstallProject(t)
	mine := filepath.Join(".cursor", "skills", "pdf", "SKILL.md")
	if err := os.WriteFile(mine, []byte("---\nname: pdf\ndescription: my own\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runUninstallForTest(t, uninstallOptions{name: "pdf"})
	if code != 1 || !strings.Contains(errOut, "refusing to uninstall pdf; nothing was changed") || !strings.Contains(errOut, "--force") {
		t.Fatalf("exit %d, stderr %s", code, errOut)
	}
	if !exists(mine) || !exists(".claude/skills/pdf") || !exists(".agents/skills/pdf") {
		t.Fatal("a refused uninstall must change nothing")
	}
	if code, _, _ := runUninstallForTest(t, uninstallOptions{name: "pdf", force: true}); code != 0 || exists(mine) {
		t.Fatal("--force should delete the unmanaged folder")
	}
}

func TestUninstallRefusesUnrecordedStoreCopy(t *testing.T) {
	uninstallProject(t)
	if err := os.MkdirAll(filepath.Join(config.DefaultSkillsDir, "manual"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runUninstallForTest(t, uninstallOptions{name: "manual"})
	if code != 1 || !strings.Contains(errOut, "was not installed by ask") || !exists(filepath.Join(config.DefaultSkillsDir, "manual")) {
		t.Fatalf("exit %d, stderr %s", code, errOut)
	}
	code, _, errOut = runUninstallForTest(t, uninstallOptions{name: "pdf", agents: []string{"antigravity"}})
	if code != 1 || !strings.Contains(errOut, "reads the skills store") {
		t.Fatalf("--agent antigravity: exit %d, stderr %s", code, errOut)
	}
	code, _, errOut = runUninstallForTest(t, uninstallOptions{name: "pdf", agents: []string{"nope"}})
	if code != 1 || !strings.Contains(errOut, `unknown agent "nope"`) {
		t.Fatalf("unknown agent: exit %d, stderr %s", code, errOut)
	}
}

func TestListHelpers(t *testing.T) {
	for _, tc := range []struct {
		e    config.LockEntry
		want string
	}{
		{config.LockEntry{Ref: "v1.2.0", Commit: strings.Repeat("a", 40)}, "v1.2.0"},
		{config.LockEntry{Commit: "e4bb5d9c1a2b3c4d5e6f"}, "e4bb5d9"},
		{config.LockEntry{Version: "1.0"}, "1.0"},
		{config.LockEntry{}, ""},
	} {
		if got := versionLabelFor(tc.e); got != tc.want {
			t.Errorf("versionLabelFor(%+v) = %q, want %q", tc.e, got, tc.want)
		}
	}
	for _, tc := range []struct{ url, path, want string }{
		{"https://github.com/anthropics/skills.git", "skills/pdf", "anthropics/skills/skills/pdf"},
		{"https://ghe.example.com/team/skills.git", "", "ghe.example.com/team/skills"},
		{"git@github.com:o/r.git", "x", "o/r/x"},
		{"", "", ""},
	} {
		if got := sourceLabel(tc.url, tc.path); got != tc.want {
			t.Errorf("sourceLabel(%q, %q) = %q, want %q", tc.url, tc.path, got, tc.want)
		}
	}
	if got := storeLess([]string{"antigravity", "claude"}, false); len(got) != 1 || got[0] != "claude" {
		t.Errorf("storeLess = %v", got)
	}
	if got := storeLess([]string{"antigravity"}, true); len(got) != 1 {
		t.Errorf("global scope keeps Antigravity (its own directory): %v", got)
	}
	if got := ellipsize("héllo wörld", 6); got != "héllo…" {
		t.Errorf("ellipsize = %q", got)
	}
}

func TestFetchPublisherInfoUnavailable(t *testing.T) {
	config.SetOffline(true)
	defer config.SetOffline(false)
	if p := fetchPublisherInfo("anthropics/skills"); p != nil {
		t.Errorf("without the GitHub API the publisher must be unknown (nil), got %+v", p)
	}
	if p := fetchPublisherInfo("/"); p != nil {
		t.Errorf("empty owner/repo: %+v", p)
	}
}
