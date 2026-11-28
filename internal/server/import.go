package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/skill"
)

// errSkillExists is returned by importLocalSkill when the target name is
// already installed in the project.
var errSkillExists = errors.New("skill already installed")

// isSafeSkillDirName reports whether name can be used as a single directory
// name inside a skills directory.
func isSafeSkillDirName(name string) bool {
	return !strings.HasPrefix(name, ".") && isSlugSegment(name)
}

// importLocalSkill installs the skill folder src into the project like
// `ask skill install` does for remote skills: it is copied into the central
// store (<root>/.agent/skills/<name>), linked into every enabled agent
// directory, and recorded in ask.yaml when that file exists.
//
// The CLI installer only understands remote sources, so local imports are
// handled here using the same filesystem primitives.
func importLocalSkill(root, src string) (string, error) {
	if !skill.FindSkillMD(src) {
		return "", fmt.Errorf("%s does not contain a SKILL.md", src)
	}

	name := filepath.Base(src)
	description := ""
	if meta, err := skill.ParseSkillMD(src); err == nil && meta != nil {
		if isSafeSkillDirName(meta.Name) {
			name = meta.Name
		}
		description = meta.Description
	}
	if !isSafeSkillDirName(name) {
		return "", fmt.Errorf("%q is not a valid skill name; rename the folder", name)
	}

	cfg, cfgExists, err := loadProjectConfig(root)
	if err != nil {
		return "", fmt.Errorf("load ask.yaml: %w", err)
	}

	central := resolveIn(root, config.DefaultSkillsDir)
	if isWithin(realPath(src), realPath(central)) {
		return "", fmt.Errorf("%s is already in the project's skills directory", src)
	}
	dest := filepath.Join(central, name)
	if _, err := os.Lstat(dest); err == nil {
		return name, errSkillExists
	}

	if err := os.MkdirAll(central, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", central, err)
	}
	// Copy into a temporary sibling first so a failed copy never leaves a
	// half-written skill behind.
	tmp, err := os.MkdirTemp(central, ".import-"+name+"-")
	if err != nil {
		return "", fmt.Errorf("create staging directory: %w", err)
	}
	staged := filepath.Join(tmp, name)
	if err := filesystem.CopyDir(src, staged); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("copy skill: %w", err)
	}
	if err := os.Rename(staged, dest); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("install skill: %w", err)
	}
	_ = os.RemoveAll(tmp)

	// Link into the other enabled agent directories.
	centralReal := realPath(central)
	for _, t := range cfg.GetEnabledToolTargets() {
		dir := resolveIn(root, t.SkillsDir)
		if realPath(dir) == centralReal {
			continue
		}
		link := filepath.Join(dir, name)
		if _, err := os.Lstat(link); err == nil {
			continue // something is already there; leave it alone
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return name, fmt.Errorf("create %s: %w", dir, err)
		}
		if err := filesystem.CreateSymlinkOrCopy(dest, link); err != nil {
			return name, fmt.Errorf("link into %s: %w", t.SkillsDir, err)
		}
	}

	if cfgExists {
		cfg.AddSkillInfo(config.SkillInfo{Name: name, Description: description})
		if err := saveProjectConfig(root, cfg); err != nil {
			return name, fmt.Errorf("update ask.yaml: %w", err)
		}
	}
	return name, nil
}
