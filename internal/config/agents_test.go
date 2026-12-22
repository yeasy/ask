package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetSupportedAgentNames(t *testing.T) {
	names := GetSupportedAgentNames()

	if len(names) == 0 {
		t.Fatal("Expected non-empty list of agent names")
	}

	// Should contain all supported agents
	knownAgents := []string{
		"amp", "antigravity", "claude", "clawdbot", "codebuddy",
		"codex", "copilot", "cursor", "droid", "gemini",
		"goose", "kilo", "kiro", "neovate", "openclaw",
		"opencode", "roo", "trae", "windsurf",
	}
	for _, known := range knownAgents {
		found := false
		for _, name := range names {
			if name == known {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected agent '%s' in supported names list", known)
		}
	}

	// Should be sorted
	for i := 1; i < len(names); i++ {
		if names[i] < names[i-1] {
			t.Errorf("Agent names not sorted: '%s' before '%s'", names[i-1], names[i])
		}
	}

	// Count should match SupportedAgents map
	if len(names) != len(SupportedAgents) {
		t.Errorf("Expected %d agent names, got %d", len(SupportedAgents), len(names))
	}
}

func TestIsValidAgent(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{"direct agent claude", "claude", true},
		{"direct agent cursor", "cursor", true},
		{"direct agent codex", "codex", true},
		{"direct agent gemini", "gemini", true},
		{"direct agent copilot", "copilot", true},
		{"direct agent windsurf", "windsurf", true},
		{"alias claude-code", "claude-code", true},
		{"alias openai-codex", "openai-codex", true},
		{"alias gemini-cli", "gemini-cli", true},
		{"alias github-copilot", "github-copilot", true},
		{"alias kilocode", "kilocode", true},
		{"alias openclaw-ai", "openclaw-ai", true},
		{"alias agents", "agents", true},
		{"invalid agent", "nonexistent-agent", false},
		{"empty string", "", false},
		{"uppercase agent", "Claude", false},
		{"partial name", "clau", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsValidAgent(tt.input)
			if result != tt.expected {
				t.Errorf("IsValidAgent(%q) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestResolveAgentType(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		expectedType AgentType
		expectedOk   bool
	}{
		{"direct name claude", "claude", AgentClaude, true},
		{"direct name cursor", "cursor", AgentCursor, true},
		{"direct name codex", "codex", AgentCodex, true},
		{"direct name gemini", "gemini", AgentGemini, true},
		{"alias claude-code", "claude-code", AgentClaude, true},
		{"alias openai-codex", "openai-codex", AgentCodex, true},
		{"alias gemini-cli", "gemini-cli", AgentGemini, true},
		{"alias github-copilot", "github-copilot", AgentCopilot, true},
		{"alias gemini-antigravity", "gemini-antigravity", AgentAntigravity, true},
		{"alias kiro-cli", "kiro-cli", AgentKiro, true},
		{"alias openclaw-ai", "openclaw-ai", AgentOpenClaw, true},
		{"alias agents", "agents", AgentAmp, true},
		{"invalid name", "nonexistent", "", false},
		{"empty string", "", "", false},
		{"uppercase", "Claude", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agentType, ok := ResolveAgentType(tt.input)
			if ok != tt.expectedOk {
				t.Errorf("ResolveAgentType(%q) ok = %v, want %v", tt.input, ok, tt.expectedOk)
			}
			if agentType != tt.expectedType {
				t.Errorf("ResolveAgentType(%q) type = %q, want %q", tt.input, agentType, tt.expectedType)
			}
		})
	}
}

func TestGetAgentSkillsDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("Failed to get home dir: %v", err)
	}

	t.Run("project dir for claude", func(t *testing.T) {
		dir, err := GetAgentSkillsDir(AgentClaude, false)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		if dir != ".claude/skills" {
			t.Errorf("Expected '.claude/skills', got %q", dir)
		}
	})

	t.Run("global dir for claude", func(t *testing.T) {
		dir, err := GetAgentSkillsDir(AgentClaude, true)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		expected := filepath.Join(home, ".claude/skills")
		if dir != expected {
			t.Errorf("Expected %q, got %q", expected, dir)
		}
	})

	t.Run("shared project dir", func(t *testing.T) {
		t.Chdir(t.TempDir())
		for agent, want := range map[AgentType]string{AgentCursor: ".agents/skills", AgentClaude: ".claude/skills"} {
			if dir, err := GetAgentSkillsDir(agent, false); err != nil || dir != want {
				t.Errorf("%s: got %q, %v; want %q", agent, dir, err, want)
			}
		}
		if err := os.MkdirAll(LegacySkillsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if dir, _ := GetAgentSkillsDir(AgentCursor, false); dir != ".cursor/skills" {
			t.Errorf("legacy store: got %q", dir)
		}
	})

	t.Run("global dir for cursor", func(t *testing.T) {
		dir, err := GetAgentSkillsDir(AgentCursor, true)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		expected := filepath.Join(home, ".cursor/skills")
		if dir != expected {
			t.Errorf("Expected %q, got %q", expected, dir)
		}
	})

	t.Run("global dir for windsurf", func(t *testing.T) {
		dir, err := GetAgentSkillsDir(AgentWindsurf, true)
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		expected := filepath.Join(home, ".codeium/windsurf/skills")
		if dir != expected {
			t.Errorf("Expected %q, got %q", expected, dir)
		}
	})

	t.Run("unsupported agent", func(t *testing.T) {
		_, err := GetAgentSkillsDir(AgentType("nonexistent"), false)
		if err == nil {
			t.Error("Expected error for unsupported agent, got nil")
		}
	})

	t.Run("unsupported agent global", func(t *testing.T) {
		_, err := GetAgentSkillsDir(AgentType("nonexistent"), true)
		if err == nil {
			t.Error("Expected error for unsupported agent, got nil")
		}
	})
}

func TestDisplayName(t *testing.T) {
	cases := map[string]string{
		"claude":             "Claude Code",
		"claude-code":        "Claude Code",
		"CLAUDE":             "Claude Code",
		"copilot":            "GitHub Copilot",
		"github-copilot":     "GitHub Copilot",
		"gemini":             "Gemini CLI",
		"antigravity":        "Antigravity",
		"gemini-antigravity": "Antigravity",
		"opencode":           "OpenCode",
		"openclaw":           "OpenClaw",
		"codebuddy":          "CodeBuddy",
		"kilo":               "Kilo Code",
		"roo":                "Roo Code",
		"agents":             "Amp",
		StoreTargetName:      StoreDisplayName,
		"my-custom-target":   "my-custom-target",
	}
	for in, want := range cases {
		if got := DisplayName(in); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", in, got, want)
		}
	}
	if StoreDisplayName != "Project store" {
		t.Errorf("StoreDisplayName = %q", StoreDisplayName)
	}
	if got := DisplayNames([]string{"cursor", "windsurf"}); len(got) != 2 || got[0] != "Cursor" || got[1] != "Windsurf" {
		t.Errorf("DisplayNames = %v", got)
	}
	// Every agent has a display name.
	for name, ac := range SupportedAgents {
		if strings.TrimSpace(ac.Name) == "" {
			t.Errorf("agent %s has no display name", name)
		}
	}
}

func TestUsesStore(t *testing.T) {
	for name, agent := range SupportedAgents {
		if got, want := UsesStore(name, LegacySkillsDir), name == AgentAntigravity; got != want {
			t.Errorf("%s: UsesStore(legacy) = %v", name, got)
		}
		if got := UsesStore(name, DefaultSkillsDir); got != agent.ReadsShared {
			t.Errorf("%s: UsesStore = %v", name, got)
		}
	}
	if UsesStore(AgentClaude, DefaultSkillsDir) || !UsesStore(AgentCodex, DefaultSkillsDir) {
		t.Error("Claude Code needs links; Codex does not")
	}
	// The default tool target is the store and is labeled consistently.
	if dt := DefaultToolTargets(); len(dt) != 1 || dt[0].Name != StoreTargetName || dt[0].SkillsDir != DefaultSkillsDir {
		t.Errorf("DefaultToolTargets = %+v", dt)
	}
}
