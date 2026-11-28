package server

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/skill"
	"gopkg.in/yaml.v3"
)

// The server never changes the process working directory. The project root is
// held in server state and passed explicitly to everything that needs it:
// config files are read from <root>/ask.yaml, relative skill directories are
// resolved against <root>, and CLI subprocesses run with cmd.Dir = <root>.
//
// internal/config only exposes cwd-relative LoadConfig/Save, so the small
// helpers below mirror its behavior (symlink and size guards, default
// merging, atomic writes) for an explicit directory.

const (
	projectConfigFile = "ask.yaml"
	maxProjectFile    = 1 << 20 // 1MB, same limit as internal/config
)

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

// readRegularFile reads a regular (non-symlink) file with a size limit.
func readRegularFile(path string, maxSize int64) ([]byte, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}
	if info.Size() > maxSize {
		return nil, fmt.Errorf("file too large: %s", path)
	}
	return io.ReadAll(io.LimitReader(f, maxSize))
}

// loadProjectConfig loads <root>/ask.yaml. When the file does not exist it
// returns the default configuration and exists=false; it never creates it.
func loadProjectConfig(root string) (cfg *config.Config, exists bool, err error) {
	data, err := readRegularFile(filepath.Join(root, projectConfigFile), maxProjectFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			def := config.DefaultConfig()
			return &def, false, nil
		}
		return nil, false, err
	}
	var c config.Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", projectConfigFile, err)
	}
	mergeConfigDefaults(&c)
	return &c, true, nil
}

// mergeConfigDefaults mirrors config.mergeDefaults: default repositories and
// tool targets are added when missing.
func mergeConfigDefaults(cfg *config.Config) {
	have := make(map[string]bool, len(cfg.Repos))
	for _, r := range cfg.Repos {
		have[r.Name] = true
	}
	for _, r := range config.DefaultConfig().Repos {
		if !have[r.Name] {
			cfg.Repos = append(cfg.Repos, r)
		}
	}
	haveTarget := make(map[string]bool, len(cfg.ToolTargets))
	for _, t := range cfg.ToolTargets {
		haveTarget[t.Name] = true
	}
	for _, t := range config.DefaultToolTargets() {
		if !haveTarget[t.Name] {
			cfg.ToolTargets = append(cfg.ToolTargets, t)
		}
	}
}

// saveProjectConfig atomically writes cfg to <root>/ask.yaml.
func saveProjectConfig(root string, cfg *config.Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return filesystem.AtomicWriteFile(filepath.Join(root, projectConfigFile), data, 0600)
}

// loadProjectLock loads <root>/ask.lock, returning nil if it is missing or
// unreadable (the lock file only provides optional metadata to the UI).
func loadProjectLock(root string) *config.LockFile {
	data, err := readRegularFile(filepath.Join(root, config.LockFileName), maxProjectFile)
	if err != nil {
		return nil
	}
	var lock config.LockFile
	if err := yaml.Unmarshal(data, &lock); err != nil {
		return nil
	}
	return &lock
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
// project store (.agent/skills) and the global store (~/.ask/skills).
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
	add(resolveIn(root, config.DefaultSkillsDir))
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
