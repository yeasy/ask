package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
)

// The server never changes the process working directory. The project root is
// held in server state and passed explicitly to everything that needs it:
// config files are read from <root>/ask.yaml, relative skill directories are
// resolved against <root>, and CLI subprocesses run with cmd.Dir = <root>.
//
// Config and lock files are loaded with internal/config's directory-based
// APIs, so symlink/size guards, default merging and secret stripping are
// identical to the CLI.

// ProjectRoot returns the directory the server currently operates on.
func (s *Server) ProjectRoot() string {
	s.rootMu.RLock()
	defer s.rootMu.RUnlock()
	return s.root
}

// SetProjectRoot changes the directory the server operates on. The path is
// made absolute; it must be an existing directory.
func (s *Server) SetProjectRoot(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("invalid project root: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("invalid project root: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid project root: %s is not a directory", abs)
	}
	s.rootMu.Lock()
	s.root = abs
	s.rootMu.Unlock()
	s.invalidateCaches()
	return nil
}

// loadProjectConfig loads <root>/ask.yaml. When the file does not exist it
// returns the default configuration and exists=false; it never creates it.
func loadProjectConfig(root string) (cfg *config.Config, exists bool, err error) {
	cfg, exists, err = storedProjectConfig(root)
	if err == nil {
		cfg.ToolTargets = cfg.ProjectTargets(root)
	}
	return cfg, exists, err
}

// Keep auto-detected agents out of unrelated edits to ask.yaml.
func storedProjectConfig(root string) (cfg *config.Config, exists bool, err error) {
	cfg, err = config.LoadConfigFrom(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			def := config.DefaultConfigFor(root)
			return &def, false, nil
		}
		return nil, true, fmt.Errorf("load %s: %w", config.ConfigFileName, err)
	}
	return cfg, true, nil
}

// saveProjectConfig atomically writes cfg to <root>/ask.yaml.
func saveProjectConfig(root string, cfg *config.Config) error {
	return cfg.SaveTo(root)
}

// loadProjectLock loads <root>/ask.lock, returning nil if it is missing or
// unreadable (the lock file only provides optional metadata to the UI).
func loadProjectLock(root string) *config.LockFile {
	lock, err := config.LoadLockFileFrom(root)
	if err != nil {
		return nil
	}
	return lock
}

// resolveIn resolves a configured directory against the project root. Paths
// may be absolute, home-relative ("~/..."), or relative to the project root.
func resolveIn(root, p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(root, p)
}

// realPath resolves symlinks in p, falling back to the cleaned absolute path
// when p does not exist.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

// isWithin reports whether path equals base or is located inside it. Both
// arguments must already be clean absolute paths.
func isWithin(path, base string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// skillRoots returns the resolved (symlink-free) directories that may hold
// skill folders for a project: every configured tool target, the central
// project store (.agents/skills) and the global store (~/.ask/skills).
// The installer links agent directories to the central store, so a skill
// folder that is a symlink is accepted if its target lies inside one of these.
func skillRoots(root string, cfg *config.Config) []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(dir string) {
		r := realPath(dir)
		if !seen[r] {
			seen[r] = true
			roots = append(roots, r)
		}
	}
	for _, t := range cfg.GetToolTargets() {
		add(resolveIn(root, t.SkillsDir))
	}
	add(resolveIn(root, config.StoreDir(root)))
	add(resolveIn(root, cfg.GetSkillsDir()))
	if g, err := config.GetGlobalSkillsDir(); err == nil {
		add(g)
	}
	return roots
}

// resolveSkillDir validates a candidate skill directory and returns its real
// path. Plain directories are accepted as-is; symlinked directories are
// accepted only when their target resolves inside one of roots.
func resolveSkillDir(p string, roots []string) (string, bool) {
	linfo, err := os.Lstat(p)
	if err != nil {
		return "", false
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		if !linfo.IsDir() {
			return "", false
		}
		return realPath(p), true
	}
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return "", false
	}
	for _, r := range roots {
		if isWithin(target, r) {
			return target, true
		}
	}
	return "", false
}

// errSkillNotFound is returned by findSkillPath when no installed copy exists.
var errSkillNotFound = errors.New("skill not found")

// findSkillPath locates an installed skill by name, checking the enabled tool
// targets first and then the global store. It returns the real (symlink
// resolved) directory of the skill.
func findSkillPath(root string, cfg *config.Config, name string) (string, error) {
	roots := skillRoots(root, cfg)
	var dirs []string
	for _, t := range cfg.GetEnabledToolTargets() {
		dirs = append(dirs, resolveIn(root, t.SkillsDir))
	}
	if g, err := config.GetGlobalSkillsDir(); err == nil {
		dirs = append(dirs, g)
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		if !isWithin(p, filepath.Clean(dir)) || p == filepath.Clean(dir) {
			continue
		}
		resolved, ok := resolveSkillDir(p, roots)
		if !ok || !skill.FindSkillMD(resolved) {
			continue
		}
		return resolved, nil
	}
	return "", errSkillNotFound
}
