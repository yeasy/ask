package skill

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// discoverySkipDirs are heavy or generated directories that are never searched
// when LOOKING FOR skills inside a project. This is the single source of truth
// for discovery; it is NOT applied inside a skill, where every file except
// .git is scanned.
var discoverySkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true, "venv": true,
	"__pycache__": true, ".next": true, ".nuxt": true, "dist": true, "build": true,
	".cache": true, ".gradle": true, ".cargo": true, "target": true, ".tox": true,
}

// SkipDuringDiscovery reports whether a directory name is skipped while
// searching a project for skills.
func SkipDuringDiscovery(name string) bool { return discoverySkipDirs[name] }

// DiscoveredSkill is a skill directory found by DiscoverSkills.
type DiscoveredSkill struct {
	// Path is where the skill was found (may be a symlink).
	Path string
	// Resolved is the symlink-resolved absolute path (used for deduplication).
	Resolved string
}

// BrokenLink is a symlink in a searched directory whose target is missing.
type BrokenLink struct {
	Path   string
	Target string
}

// DiscoverSkills searches roots (recursively, skipping SkipDuringDiscovery
// directories) for directories containing SKILL.md. Symlinked skill
// directories — the normal layout of agent skill dirs created by the
// installer — are followed one level and deduplicated by resolved path.
// Nested skills inside a found skill are not reported separately (they are
// scanned as part of the parent). Missing roots are ignored.
func DiscoverSkills(roots []string) ([]DiscoveredSkill, []BrokenLink) {
	d := DiscoverSkillsDetailed(roots)
	return d.Skills, d.Broken
}

// Discovery is the result of DiscoverSkillsDetailed.
type Discovery struct {
	Skills []DiscoveredSkill
	Broken []BrokenLink
	// Unreadable lists directories that could not be searched (e.g.
	// permission denied). A skill could hide there, so callers that must
	// fail closed treat them as scan errors.
	Unreadable []string
}

// DiscoverSkillsDetailed is DiscoverSkills that also reports directories
// that could not be read.
func DiscoverSkillsDetailed(roots []string) Discovery {
	var unreadable []string
	var skills []DiscoveredSkill
	var broken []BrokenLink
	seen := make(map[string]bool)
	seenBroken := make(map[string]bool)

	addSkill := func(path string) bool {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return false
		}
		if abs, err := filepath.Abs(resolved); err == nil {
			resolved = abs
		}
		if seen[resolved] {
			return true
		}
		seen[resolved] = true
		skills = append(skills, DiscoveredSkill{Path: path, Resolved: resolved})
		return true
	}

	for _, root := range roots {
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				unreadable = append(unreadable, path)
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				fi, statErr := os.Stat(path)
				if statErr != nil {
					if !seenBroken[path] {
						seenBroken[path] = true
						target, _ := os.Readlink(path)
						broken = append(broken, BrokenLink{Path: path, Target: target})
					}
					return nil
				}
				if fi.IsDir() && FindSkillMD(path) {
					addSkill(path)
				}
				return nil // never descend through links (avoids cycles)
			}
			if !d.IsDir() {
				return nil
			}
			if path != root && SkipDuringDiscovery(d.Name()) {
				return filepath.SkipDir
			}
			if FindSkillMD(path) {
				addSkill(path)
				return filepath.SkipDir
			}
			return nil
		})
	}
	sort.SliceStable(skills, func(i, j int) bool { return skills[i].Path < skills[j].Path })
	return Discovery{Skills: skills, Broken: broken, Unreadable: dedupeStrings(unreadable)}
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// IsDirFollow reports whether path is a directory, following symlinks.
func IsDirFollow(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}
