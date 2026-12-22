package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInitHonorsSelectedAndDeselectedAgents(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, d := range []string{".agent", ".claude", ".cursor"} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := CreateConfigWithAgents([]string{"codex", "openai-codex", "claude", "antigravity"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cursor := cfg.GetToolTargetByName("cursor"); cursor == nil || cursor.Enabled {
		t.Errorf("deselected Cursor should remain disabled in ask.yaml, got %+v", cursor)
	}
	if len(cfg.ToolTargets) != 5 {
		t.Errorf("expected the store, three selections and one opt-out, got %+v", cfg.ToolTargets)
	}
	// A new agent appearing after init should still be detected automatically.
	if err := os.Mkdir(".trae", 0o755); err != nil {
		t.Fatal(err)
	}
	want := []string{DefaultSkillsDir, ".claude/skills", ".trae/skills"} // Codex reads the store
	if got := cfg.GetActiveSkillsDirs("."); !slices.Equal(got, want) {
		t.Errorf("first install targets = %v, want %v", got, want)
	}
}

func TestActiveSkillsDirsUseBuiltInPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		SkillsDir: "../outside",
		ToolTargets: []ToolTarget{
			{Name: "claude-code", SkillsDir: ".claude/skills", Enabled: false},
			{Name: "codex", SkillsDir: "../external", Enabled: true},
			{Name: "trae", SkillsDir: "../external", Enabled: true},
			{Name: "custom", SkillsDir: "../custom", Enabled: true},
		},
	}
	if got := cfg.GetActiveSkillsDirs(root); !slices.Equal(got, []string{DefaultSkillsDir, ".trae/skills"}) {
		t.Errorf("install should only link enabled built-in directories, got %v", got)
	}
}

func TestProjectTargetsPreserveConfiguration(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".claude", ".codex"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{ToolTargets: []ToolTarget{
		{Name: "claude", SkillsDir: "custom", Enabled: false},
		{Name: "editor", SkillsDir: "editor/skills", Enabled: true},
	}}
	want := append(slices.Clone(cfg.ToolTargets), ToolTarget{Name: "codex", SkillsDir: ".codex/skills", Enabled: true})
	got := cfg.ProjectTargets(root)
	if !slices.Equal(got, want) {
		t.Fatalf("project targets = %+v, want %+v", got, want)
	}
	got[0].Enabled = true
	if !slices.Equal(cfg.ToolTargets, want[:2]) {
		t.Errorf("detected targets must not mutate ask.yaml settings: %+v", cfg.ToolTargets)
	}
}

func TestDetectedTargetsStayInsideProject(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".claude", ".codex/skills"} {
		if err := os.Symlink(outside, filepath.Join(root, dir)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	cfg := DefaultConfig()
	if got := cfg.ProjectTargets(root); !slices.Equal(got, DefaultToolTargets()) {
		t.Errorf("must not auto-detect external targets: %+v", got)
	}
	if got := cfg.GetActiveSkillsDirs(root); !slices.Equal(got, []string{DefaultSkillsDir}) {
		t.Errorf("must not auto-link outside the project: %v", got)
	}
	cfg.ToolTargets = []ToolTarget{{Name: "claude", SkillsDir: ".claude/skills", Enabled: true}}
	if got := cfg.ProjectTargets(root); !slices.Equal(got, cfg.ToolTargets) {
		t.Errorf("explicit targets must be preserved: %+v", got)
	}
}

func TestLegacyDefaultTargetsDoNotCreateEveryAgentFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Version: "1.0", ToolTargets: DefaultToolTargets()}
	for name, a := range SupportedAgents {
		cfg.ToolTargets = append(cfg.ToolTargets, ToolTarget{Name: string(name), SkillsDir: a.ProjectDir, Enabled: true})
	}
	if got := cfg.GetActiveSkillsDirs(root); !slices.Equal(got, []string{DefaultSkillsDir, ".claude/skills"}) {
		t.Errorf("v1.0 generated targets must still use detection: %v", got)
	}
}
