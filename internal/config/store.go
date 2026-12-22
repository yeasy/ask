package config

import (
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultSkillsDir is the project skills store: the directory that holds
	// every installed skill. Most agents read it without any link.
	DefaultSkillsDir = ".agents/skills"
	// LegacySkillsDir is the store of projects created before ASK 1.15.
	// They keep using it until `ask migrate` is run.
	LegacySkillsDir = ".agent/skills"
)

// StoreDir returns the skills store of the project at root, relative to root:
// the one recorded in ask.yaml, else the one in use on disk.
func StoreDir(root string) string {
	if data, err := readConfigFile(filepath.Join(root, ConfigFileName)); err == nil {
		var cfg struct {
			ToolTargets []ToolTarget `yaml:"tool_targets"`
		}
		if yaml.Unmarshal(data, &cfg) == nil {
			if dir := storeTarget(cfg.ToolTargets); dir != "" {
				return dir
			}
		}
	}
	return storeOnDisk(root)
}

// storeTarget returns the store named by targets, or "". Only the two known
// locations count: a project file must not redirect installs elsewhere.
func storeTarget(targets []ToolTarget) string {
	for _, t := range targets {
		if t.Name != StoreTargetName {
			continue
		}
		switch dir := filepath.ToSlash(filepath.Clean(t.SkillsDir)); dir {
		case DefaultSkillsDir, LegacySkillsDir:
			return dir
		}
	}
	return ""
}

func storeOnDisk(root string) string {
	if fi, err := os.Stat(filepath.Join(root, LegacySkillsDir)); err != nil || !fi.IsDir() {
		return DefaultSkillsDir
	}
	entries, err := os.ReadDir(filepath.Join(root, DefaultSkillsDir))
	if err != nil {
		return LegacySkillsDir
	}
	// Both exist. Older releases linked .agents/skills (for Amp) to the store.
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join(root, DefaultSkillsDir, e.Name()))
		if err == nil && strings.Contains(filepath.ToSlash(target), LegacySkillsDir+"/") {
			return LegacySkillsDir
		}
	}
	return DefaultSkillsDir
}
