// Package config handles configuration loading and management.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AgentType represents a supported AI coding agent
type AgentType string

const (
	// AgentClaude represents the Claude agent
	AgentClaude AgentType = "claude"
	// AgentCursor represents the Cursor agent
	AgentCursor AgentType = "cursor"
	// AgentCodex represents the OpenAI Codex agent
	AgentCodex AgentType = "codex"
	// AgentOpenCode represents the OpenCode agent
	AgentOpenCode AgentType = "opencode"
	// AgentAntigravity represents the Antigravity agent
	AgentAntigravity AgentType = "antigravity"
	// AgentGemini represents the Gemini CLI agent
	AgentGemini AgentType = "gemini"
	// AgentCopilot represents the GitHub Copilot agent
	AgentCopilot AgentType = "copilot"
	// AgentWindsurf represents the Windsurf agent
	AgentWindsurf AgentType = "windsurf"
	// AgentAmp represents the Amp agent
	AgentAmp AgentType = "amp"
	// AgentGoose represents the Goose agent
	AgentGoose AgentType = "goose"
	// AgentKilo represents the Kilo agent
	AgentKilo AgentType = "kilo"
	// AgentKiro represents the Kiro agent
	AgentKiro AgentType = "kiro"
	// AgentRoo represents the Roo agent
	AgentRoo AgentType = "roo"
	// AgentTrae represents the Trae agent
	AgentTrae AgentType = "trae"
	// AgentDroid represents the Droid agent
	AgentDroid AgentType = "droid"
	// AgentClawdBot represents the ClawdBot agent
	AgentClawdBot AgentType = "clawdbot"
	// AgentNeovate represents the Neovate agent
	AgentNeovate AgentType = "neovate"
	// AgentCodeBuddy represents the CodeBuddy agent
	AgentCodeBuddy AgentType = "codebuddy"
	// AgentOpenClaw represents the OpenClaw agent
	AgentOpenClaw AgentType = "openclaw"
)

// AgentConfig holds directory paths for an agent
type AgentConfig struct {
	Name       string   // Display name with the product's own capitalization (see DisplayName)
	ProjectDir string   // Project-level skills directory (e.g., ".claude/skills")
	GlobalDir  string   // User-level skills directory (e.g., "~/.claude/skills")
	Aliases    []string // Alternative names for this agent
	// ReadsShared marks agents that also read the project's .agents/skills
	// themselves, according to their vendor's documentation (checked
	// 2026-12). They need no link when that directory is the store.
	ReadsShared bool
}

// SupportedAgents maps agent types to their configurations
var SupportedAgents = map[AgentType]AgentConfig{
	AgentClaude: {
		Name:       "Claude Code",
		ProjectDir: ".claude/skills",
		GlobalDir:  ".claude/skills", // Will be prefixed with home dir
		Aliases:    []string{"claude-code"},
	},
	AgentCursor: {
		Name:        "Cursor",
		ProjectDir:  ".cursor/skills",
		GlobalDir:   ".cursor/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentCodex: {
		Name:        "Codex",
		ProjectDir:  ".codex/skills",
		GlobalDir:   ".codex/skills",
		Aliases:     []string{"openai-codex"},
		ReadsShared: true,
	},
	AgentOpenCode: {
		Name:        "OpenCode",
		ProjectDir:  ".opencode/skills",
		GlobalDir:   ".config/opencode/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentAntigravity: {
		Name:        "Antigravity",
		ProjectDir:  ".agent/skills",
		GlobalDir:   ".gemini/antigravity/skills",
		Aliases:     []string{"gemini-antigravity"},
		ReadsShared: true,
	},
	AgentGemini: {
		Name:        "Gemini CLI",
		ProjectDir:  ".gemini/skills",
		GlobalDir:   ".gemini/skills",
		Aliases:     []string{"gemini-cli"},
		ReadsShared: true,
	},
	AgentCopilot: {
		Name:        "GitHub Copilot",
		ProjectDir:  ".github/skills",
		GlobalDir:   ".copilot/skills",
		Aliases:     []string{"github-copilot"},
		ReadsShared: true,
	},
	AgentWindsurf: {
		Name:        "Windsurf",
		ProjectDir:  ".windsurf/skills",
		GlobalDir:   ".codeium/windsurf/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentAmp: {
		Name:        "Amp",
		ProjectDir:  ".agents/skills",
		GlobalDir:   ".config/agents/skills",
		Aliases:     []string{"agents"},
		ReadsShared: true,
	},
	AgentGoose: {
		Name:        "Goose",
		ProjectDir:  ".goose/skills",
		GlobalDir:   ".config/goose/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentKilo: {
		Name:        "Kilo Code",
		ProjectDir:  ".kilocode/skills",
		GlobalDir:   ".kilocode/skills",
		Aliases:     []string{"kilocode"},
		ReadsShared: true,
	},
	AgentKiro: {
		Name:        "Kiro",
		ProjectDir:  ".kiro/skills",
		GlobalDir:   ".kiro/skills",
		Aliases:     []string{"kiro-cli"},
		ReadsShared: true,
	},
	AgentRoo: {
		Name:        "Roo Code",
		ProjectDir:  ".roo/skills",
		GlobalDir:   ".roo/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentTrae: {
		Name:       "Trae",
		ProjectDir: ".trae/skills",
		GlobalDir:  ".trae/skills",
		Aliases:    []string{},
	},
	AgentDroid: {
		Name:        "Factory Droid",
		ProjectDir:  ".factory/skills",
		GlobalDir:   ".factory/skills",
		Aliases:     []string{},
		ReadsShared: true,
	},
	AgentClawdBot: {
		Name:       "Clawdbot",
		ProjectDir: "skills",
		GlobalDir:  ".clawdbot/skills",
		Aliases:    []string{},
	},
	AgentNeovate: {
		Name:       "Neovate",
		ProjectDir: ".neovate/skills",
		GlobalDir:  ".neovate/skills",
		Aliases:    []string{},
	},
	AgentCodeBuddy: {
		Name:       "CodeBuddy",
		ProjectDir: ".codebuddy/skills",
		GlobalDir:  ".codebuddy/skills",
		Aliases:    []string{},
	},
	AgentOpenClaw: {
		Name:        "OpenClaw",
		ProjectDir:  ".openclaw/skills",
		GlobalDir:   ".openclaw/workspace/skills",
		Aliases:     []string{"openclaw-ai"},
		ReadsShared: true,
	},
}

// StoreTargetName is the tool-target name ask.yaml uses for the shared
// project skills store (see StoreDir). It is not an
// agent: every installed skill lives there and agent directories link to it.
const StoreTargetName = "agent"

// StoreDisplayName is how the shared project skills store is shown to users.
const StoreDisplayName = "Project store"

// DisplayName returns the human-readable name for an agent or tool-target
// name as stored in ask.yaml or typed on the command line: agent keys and
// aliases map to the product name with its own capitalization ("claude" and
// "claude-code" -> "Claude Code", "copilot" -> "GitHub Copilot"), and the
// shared store target "agent" maps to StoreDisplayName. Matching is
// case-insensitive; unknown names are returned unchanged.
func DisplayName(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == StoreTargetName {
		return StoreDisplayName
	}
	if t, ok := ResolveAgentType(key); ok {
		return SupportedAgents[t].Name
	}
	return name
}

// DisplayNames maps DisplayName over names, preserving order.
func DisplayNames(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = DisplayName(n)
	}
	return out
}

// AgentProjectDir returns the project directory that agent reads skills from
// when the project's store is store: the store itself if the agent reads it,
// else the agent's own directory, which gets a link.
func AgentProjectDir(agent AgentType, store string) string {
	ac := SupportedAgents[agent]
	if ac.ReadsShared && store == DefaultSkillsDir {
		return store
	}
	return ac.ProjectDir
}

// UsesStore reports whether agent reads the project store itself, so it
// never needs a link of its own.
func UsesStore(agent AgentType, store string) bool {
	_, ok := SupportedAgents[agent]
	return ok && AgentProjectDir(agent, store) == store
}

// GetSupportedAgentNames returns a list of all supported agent type names
func GetSupportedAgentNames() []string {
	names := make([]string, 0, len(SupportedAgents))
	for agent := range SupportedAgents {
		names = append(names, string(agent))
	}
	sort.Strings(names)
	return names
}

// IsValidAgent checks if the given agent name is supported
func IsValidAgent(name string) bool {
	// Check direct match
	if _, ok := SupportedAgents[AgentType(name)]; ok {
		return true
	}
	// Check aliases
	for _, config := range SupportedAgents {
		for _, alias := range config.Aliases {
			if alias == name {
				return true
			}
		}
	}
	return false
}

// ResolveAgentType resolves an agent name (including aliases) to its AgentType
func ResolveAgentType(name string) (AgentType, bool) {
	// Check direct match
	if _, ok := SupportedAgents[AgentType(name)]; ok {
		return AgentType(name), true
	}
	// Check aliases
	for agentType, config := range SupportedAgents {
		for _, alias := range config.Aliases {
			if alias == name {
				return agentType, true
			}
		}
	}
	return "", false
}

// GetAgentSkillsDir returns the skills directory for a specific agent
// If global is true, returns the user-level directory (e.g., ~/.claude/skills)
// Otherwise returns the project-level directory (e.g., .claude/skills)
func GetAgentSkillsDir(agent AgentType, global bool) (string, error) {
	config, ok := SupportedAgents[agent]
	if !ok {
		return "", fmt.Errorf("unsupported agent type: %s", string(agent))
	}

	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, config.GlobalDir), nil
	}

	return AgentProjectDir(agent, StoreDir(".")), nil
}
