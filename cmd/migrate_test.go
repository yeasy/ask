package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
)

// legacyProject installs a skill for three agents in a project of an earlier
// release, whose store is .agent/skills.
func legacyProject(t *testing.T) *e2e {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("relies on symlinks")
	}
	e := newE2E(t)
	e.Write("sample/SKILL.md", "---\nname: sample\ndescription: A local skill\n---\n")
	e.MustRun(0, "install", "./sample", "--agent", "claude", "--agent", "codex", "--agent", "amp")
	for _, p := range []string{".claude/skills/sample", ".codex/skills/sample", ".agents/skills/sample"} {
		if target, err := os.Readlink(e.Path(p)); err != nil || target != "../../.agent/skills/sample" {
			t.Fatalf("%s -> %q, %v", p, target, err)
		}
	}
	return e
}

func TestE2E_Migrate(t *testing.T) {
	e := legacyProject(t)
	e.Write(".agent/skills/mine/SKILL.md", "# Mine")
	e.Write(".codex/config.toml", "")
	e2eContains(t, "doctor", e.MustRun(0, "doctor").Stdout, "ask migrate")
	before := e2eReadFile(t, e.Path("ask.yaml"))

	e2eContains(t, "dry run", e.MustRun(0, "migrate", "--dry-run").Stdout, "Would move", "  sample\n", "Nothing was changed", "  mine\n")
	if e2eReadFile(t, e.Path("ask.yaml")) != before || !e2eExists(e.Path(".agent/skills/sample/SKILL.md")) {
		t.Fatal("--dry-run changed the project")
	}

	e2eContains(t, "migrate", e.MustRun(0, "migrate").Stdout, "Moved", ".claude/skills/sample", ".codex/skills/sample", "✓")
	if fi, err := os.Lstat(e.Path(".agents/skills/sample")); err != nil || !fi.IsDir() {
		t.Fatalf("store copy: %v", err)
	}
	if target, _ := os.Readlink(e.Path(".claude/skills/sample")); target != "../../.agents/skills/sample" {
		t.Errorf("Claude Code link -> %q", target)
	}
	if e2eExists(e.Path(".codex/skills")) || !e2eExists(e.Path(".codex/config.toml")) || !e2eExists(e.Path(".agent/skills/mine/SKILL.md")) {
		t.Error("only redundant links may be removed")
	}
	cfg := e.Config()
	if store := cfg.Store(); store != config.DefaultSkillsDir {
		t.Errorf("ask.yaml store = %s", store)
	}
	hidden, _ := filepath.Glob(e.Path(".*/skills/.*old*"))
	if len(hidden) > 0 {
		t.Errorf("leftovers: %v", hidden)
	}
	// Later commands use the new store.
	e2eContains(t, "list", e.MustRun(0, "list").Stdout, "Shared, Claude Code")
	e2eContains(t, "restore", e.MustRun(0, "install").Stdout, "sample")
	e2eContains(t, "again", e.MustRun(0, "migrate").Stdout, "already uses")
	e.MustRun(0, "uninstall", "sample")
	if e2eExists(e.Path(".agents/skills/sample")) || e2eExists(e.Path(".claude/skills/sample")) {
		t.Error("uninstall left files")
	}
}

func TestE2E_MigrateConflictChangesNothing(t *testing.T) {
	e := legacyProject(t)
	if err := os.Remove(e.Path(".agents/skills/sample")); err != nil {
		t.Fatal(err)
	}
	e.Write(".agents/skills/sample/SKILL.md", "# Something else")
	e2eContains(t, "conflict", e.MustRun(1, "migrate").Stderr, "nothing was changed", ".agents/skills/sample")
	if e2eReadFile(t, e.Path(".agents/skills/sample/SKILL.md")) != "# Something else" || !e2eExists(e.Path(".agent/skills/sample/SKILL.md")) ||
		config.StoreDir(e.Project) != config.LegacySkillsDir {
		t.Error("a conflict must change nothing")
	}
}

func TestMigrateRollsBack(t *testing.T) {
	e := legacyProject(t)
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	m, err := planMigration(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.move = append(m.move, "vanished") // fails after the first skill moved
	if err := m.apply(cfg); err == nil || !strings.Contains(err.Error(), "vanished") {
		t.Fatalf("apply = %v", err)
	}
	for _, p := range []string{".claude/skills/sample", ".codex/skills/sample", ".agents/skills/sample"} {
		if target, _ := os.Readlink(e.Path(p)); target != "../../.agent/skills/sample" {
			t.Errorf("%s -> %q", p, target)
		}
	}
	if !e2eExists(e.Path(".agent/skills/sample/SKILL.md")) || config.StoreDir(".") != config.LegacySkillsDir {
		t.Error("the store was not restored")
	}
}
