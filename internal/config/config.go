package config

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/yeasy/ask/internal/filesystem"
	"gopkg.in/yaml.v3"
)

// offlineMode indicates if the application is running in offline mode (atomic for thread safety)
var offlineMode atomic.Bool

// IsOffline returns whether the application is in offline mode (thread-safe)
func IsOffline() bool {
	return offlineMode.Load()
}

// SetOffline sets the offline mode (thread-safe)
func SetOffline(offline bool) {
	offlineMode.Store(offline)
}

// Repo represents a skill repository
type Repo struct {
	Name string `yaml:"name"`
	Type string `yaml:"type"` // "topic", "dir", "registry", or "skillhub"
	URL  string `yaml:"url"`  // GitHub topic or "owner/repo/path"
	// Token is a legacy plaintext per-repo token. It is still read from old
	// ask.yaml files (and used for the current process), but never written
	// back: tokens are resolved at runtime from GITHUB_TOKEN / GH_TOKEN or
	// `gh auth token`.
	Token   string `yaml:"token,omitempty" json:"-"`
	BaseURL string `yaml:"base_url,omitempty"` // GitHub Enterprise API base URL (e.g. https://ghe.example.com/api/v3)
	Private bool   `yaml:"private,omitempty"`  // Private repository: authenticate from the first request
}

// ToolTarget represents a supported AI coding tool
type ToolTarget struct {
	Name      string `yaml:"name" json:"name"`
	SkillsDir string `yaml:"skills_dir" json:"skills_dir"`
	Enabled   bool   `yaml:"enabled" json:"enabled"`
}

// DefaultToolTargets returns the minimal default tool targets.
// It is intentionally pure (no filesystem or offline checks) so that
// config loading remains deterministic. Filesystem-based detection is
// handled explicitly by DetectExistingToolDirs and the installer layer.
func DefaultToolTargets() []ToolTarget {
	return []ToolTarget{
		{
			Name:      StoreTargetName,
			SkillsDir: DefaultSkillsDir,
			Enabled:   true,
		},
	}
}

// SkillInfo represents an installed skill with metadata. URL, Path and Ref
// record the requested source (the "manifest" constraint); the resolved
// commit and content hash live in ask.lock.
type SkillInfo struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	URL         string `yaml:"url,omitempty"`  // canonical clone URL (or local directory)
	Path        string `yaml:"path,omitempty"` // skill directory inside the repository
	Ref         string `yaml:"ref,omitempty"`  // requested tag/branch/commit ("" = default branch)
}

// EnterpriseConfig holds enterprise-level policy enforcement settings
type EnterpriseConfig struct {
	AllowedSources  []string `yaml:"allowed_sources,omitempty"`  // Glob patterns for allowed skill sources
	RequireCheck    bool     `yaml:"require_check,omitempty"`    // Require security check before/after install
	RequireLock     bool     `yaml:"require_lock,omitempty"`     // Require ask.lock for all installs
	PrivateRegistry string   `yaml:"private_registry,omitempty"` // GitHub Enterprise API base URL
}

// Config represents the structure of ask.yaml
type Config struct {
	Version         string            `yaml:"version"`
	SkillsDir       string            `yaml:"skills_dir,omitempty"`   // Skills installation directory
	ToolTargets     []ToolTarget      `yaml:"tool_targets,omitempty"` // Target AI tools
	Skills          []string          `yaml:"skills,omitempty"`       // Legacy: simple list of skill names
	SkillsInfo      []SkillInfo       `yaml:"skills_info,omitempty"`  // Skills with metadata
	Repos           []Repo            `yaml:"repos,omitempty"`
	Enterprise      *EnterpriseConfig `yaml:"enterprise,omitempty"`
	LastProjectRoot string            `yaml:"last_project_root,omitempty"`
	// DisabledDefaultRepos lists built-in default repositories the user
	// removed with `ask repo remove`, so they are not re-added on load.
	DisabledDefaultRepos []string `yaml:"disabled_default_repos,omitempty"`
}

// ValidateSkillName checks that a skill name (as stored in ask.yaml/ask.lock
// or typed by the user) is a single safe path segment, so joining it to a
// skills directory can never escape that directory.
func ValidateSkillName(name string) error {
	if name == "" || name == "." || name == ".." || len(name) > 255 ||
		strings.ContainsAny(name, "/\\:\x00") || strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid skill name %q", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid skill name %q", name)
		}
	}
	return nil
}

// FindRepo returns the configured repository with exactly the given name.
func (c *Config) FindRepo(name string) *Repo {
	if c == nil {
		return nil
	}
	for i := range c.Repos {
		if c.Repos[i].Name == name {
			return &c.Repos[i]
		}
	}
	return nil
}

// IsDefaultRepoName reports whether name is one of the built-in default repositories.
func IsDefaultRepoName(name string) bool {
	for _, r := range DefaultConfig().Repos {
		if r.Name == name {
			return true
		}
	}
	return false
}

// DisableDefaultRepo records that a built-in default repository was removed.
func (c *Config) DisableDefaultRepo(name string) {
	if !IsDefaultRepoName(name) {
		return
	}
	for _, n := range c.DisabledDefaultRepos {
		if n == name {
			return
		}
	}
	c.DisabledDefaultRepos = append(c.DisabledDefaultRepos, name)
}

// EnableDefaultRepo clears a previous DisableDefaultRepo.
func (c *Config) EnableDefaultRepo(name string) {
	out := c.DisabledDefaultRepos[:0]
	for _, n := range c.DisabledDefaultRepos {
		if n != name {
			out = append(out, n)
		}
	}
	c.DisabledDefaultRepos = out
	if len(c.DisabledDefaultRepos) == 0 {
		c.DisabledDefaultRepos = nil
	}
}

// GetAllSkillNames returns a deduplicated list of skill names from both
// the legacy Skills list and the SkillsInfo list.
func (c *Config) GetAllSkillNames() []string {
	if c == nil {
		return nil
	}
	allSkills := make([]string, 0, len(c.Skills)+len(c.SkillsInfo))
	seen := make(map[string]bool)
	for _, s := range c.Skills {
		if !seen[s] {
			seen[s] = true
			allSkills = append(allSkills, s)
		}
	}
	for _, si := range c.SkillsInfo {
		if !seen[si.Name] {
			seen[si.Name] = true
			allSkills = append(allSkills, si.Name)
		}
	}
	return allSkills
}

// IsSourceAllowed checks if a URL matches any of the allowed source patterns.
// Patterns support glob-style matching (e.g. "anthropics/*", "company-org/*").
func IsSourceAllowed(sourceURL string, allowedPatterns []string) bool {
	if len(allowedPatterns) == 0 {
		return true
	}
	// Normalize URL: strip https://github.com/ prefix and lowercase for case-insensitive matching
	normalized := strings.TrimPrefix(sourceURL, "https://github.com/")
	normalized = strings.TrimPrefix(normalized, "http://github.com/")
	normalized = strings.TrimSuffix(normalized, ".git")
	normalized = strings.ToLower(normalized)

	for _, pattern := range allowedPatterns {
		lowerPattern := strings.ToLower(pattern)
		if matched, err := filepath.Match(lowerPattern, normalized); err == nil && matched {
			return true
		}
		// Handle wildcard suffixes "/*" and "/**" as recursive prefix matches.
		// Require exact prefix or prefix+"/" to avoid matching "org-evil" when
		// pattern is "org/*".
		if strings.HasSuffix(lowerPattern, "/*") {
			prefix := strings.TrimSuffix(lowerPattern, "/*")
			if normalized == prefix || strings.HasPrefix(normalized, prefix+"/") {
				return true
			}
		}
		if strings.HasSuffix(lowerPattern, "/**") {
			prefix := strings.TrimSuffix(lowerPattern, "/**")
			if normalized == prefix || strings.HasPrefix(normalized, prefix+"/") {
				return true
			}
		}
	}
	return false
}

// GlobalConfigDirName is the name of the global config directory
// Global installation paths
const GlobalConfigDirName = ".ask"

// GlobalConfigFileName is the name of the global config file
const GlobalConfigFileName = "config.yaml"

// GlobalSkillsDirName is the name of the global skills directory
const GlobalSkillsDirName = "skills"

// GlobalLockFileName is the name of the global lock file.
// Same as LockFileName; kept as a separate alias for readability in global-path helpers.
const GlobalLockFileName = LockFileName

// GetGlobalConfigDir returns the global config directory path (~/.ask).
// Returns an error if the user's home directory cannot be determined.
func GetGlobalConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("could not determine home directory: %w", err)
	}
	return filepath.Join(home, GlobalConfigDirName), nil
}

// GetGlobalConfigPath returns the global config file path (~/.ask/config.yaml).
// Returns an error if the user's home directory cannot be determined.
func GetGlobalConfigPath() (string, error) {
	dir, err := GetGlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GlobalConfigFileName), nil
}

// GetGlobalSkillsDir returns the global skills directory path (~/.ask/skills).
// Returns an error if the user's home directory cannot be determined.
func GetGlobalSkillsDir() (string, error) {
	dir, err := GetGlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GlobalSkillsDirName), nil
}

// GetGlobalLockPath returns the global lock file path (~/.ask/ask.lock).
// Returns an error if the user's home directory cannot be determined.
func GetGlobalLockPath() (string, error) {
	dir, err := GetGlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GlobalLockFileName), nil
}

// EnsureGlobalDirExists creates the global config directory if it doesn't exist
func EnsureGlobalDirExists() error {
	globalDir, err := GetGlobalConfigDir()
	if err != nil {
		return err
	}
	return os.MkdirAll(globalDir, 0755)
}

// GetSkillsDirByScope returns the skills directory based on global flag
func GetSkillsDirByScope(global bool) (string, error) {
	if global {
		return GetGlobalSkillsDir()
	}
	return StoreDir("."), nil
}

// GetSkillsDir returns the skills directory, using default if not set
func (c *Config) GetSkillsDir() string {
	if c.SkillsDir != "" {
		return c.SkillsDir
	}
	return c.Store()
}

// OptionalRepos returns a list of optional repositories that are not enabled by default
var OptionalRepos = []Repo{
	{
		Name: "community",
		Type: "topic",
		URL:  "agent-skill OR topic:agent-skills",
	},
}

// DefaultConfig returns the default configuration
func DefaultConfig() Config {
	return Config{
		Version: "1.2",
		Skills:  []string{},
		Repos: []Repo{
			{
				Name: "featured",
				Type: "registry",
				URL:  "yeasy/awesome-agent-skills/registry/index.json",
			},
			{
				Name: "anthropics",
				Type: "dir",
				URL:  "anthropics/skills/skills",
			},
			{
				Name: "openai",
				Type: "dir",
				URL:  "openai/skills/skills",
			},
			{
				Name: "composio",
				Type: "dir",
				URL:  "ComposioHQ/awesome-claude-skills",
			},
			{
				Name: "vercel",
				Type: "dir",
				URL:  "vercel-labs/agent-skills",
			},
			{
				Name: "openclaw",
				Type: "dir",
				URL:  "openclaw/openclaw/skills",
			},
		},
	}
}

// maxConfigFileSize limits the config file size to prevent OOM on malformed files
const maxConfigFileSize = 1024 * 1024 // 1MB

// loadConfigFromPath loads and merges a config from the given file path.
// Uses Lstat pre-check for symlinks, then open-then-fstat for size validation.
// readConfigFile reads a configuration file, which may come from an untrusted
// project: links, special files and oversized files are refused.
func readConfigFile(path string) ([]byte, error) {
	// Pre-check for symlinks (Lstat does not follow symlinks)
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
	if info.Size() > maxConfigFileSize {
		return nil, fmt.Errorf("config file too large: %d bytes (max %d)", info.Size(), maxConfigFileSize)
	}
	return io.ReadAll(io.LimitReader(f, maxConfigFileSize))
}

func loadConfigFromPath(path string) (*Config, error) {
	data, err := readConfigFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		return nil, err
	}

	warnLegacyTokens(path, &cfg)
	mergeDefaults(&cfg, filepath.Dir(path))
	return &cfg, nil
}

// legacyTokenWarned ensures the plaintext-token warning is printed once.
var legacyTokenWarned atomic.Bool

// warnLegacyTokens warns about plaintext tokens stored by older versions of
// `ask repo add --private`. They are kept in memory for this run but are
// dropped the next time the file is saved.
func warnLegacyTokens(path string, cfg *Config) {
	var names []string
	for _, r := range cfg.Repos {
		if r.Token != "" {
			names = append(names, r.Name)
		}
	}
	if len(names) == 0 || !legacyTokenWarned.CompareAndSwap(false, true) {
		return
	}
	fmt.Fprintf(os.Stderr, "Warning: %s contains a plaintext access token for repo(s) %s.\n"+
		"  Tokens are no longer stored in config files; it will be removed the next time ask saves %s.\n"+
		"  Revoke it if this file was ever shared, and provide credentials via GITHUB_TOKEN or `gh auth login` instead.\n",
		path, strings.Join(names, ", "), filepath.Base(path))
}

// marshalConfig serializes a config, never writing secrets.
func marshalConfig(c *Config) ([]byte, error) {
	out := *c
	out.Repos = make([]Repo, len(c.Repos))
	for i, r := range c.Repos {
		r.Token = ""
		out.Repos[i] = r
	}
	return yaml.Marshal(&out)
}

// mergeDefaults merges default repos and tool targets into the config.
// Default repositories the user explicitly removed are not re-added.
func mergeDefaults(cfg *Config, root string) {
	defaultRepos := DefaultConfig().Repos
	existingNames := make(map[string]bool)
	for _, r := range cfg.Repos {
		existingNames[r.Name] = true
	}
	for _, n := range cfg.DisabledDefaultRepos {
		existingNames[n] = true
	}
	for _, dr := range defaultRepos {
		if !existingNames[dr.Name] {
			cfg.Repos = append(cfg.Repos, dr)
		}
	}

	// Merge default tool targets with existing
	defaultTargets := DefaultToolTargets()
	defaultTargets[0].SkillsDir = storeOnDisk(root)
	existingTargets := make(map[string]bool)
	for _, t := range cfg.ToolTargets {
		existingTargets[t.Name] = true
	}
	for _, dt := range defaultTargets {
		if !existingTargets[dt.Name] {
			cfg.ToolTargets = append(cfg.ToolTargets, dt)
		}
	}
}

// ConfigFileName is the project configuration file name.
const ConfigFileName = "ask.yaml"

// LoadConfig loads the current ask.yaml configuration
func LoadConfig() (*Config, error) {
	return LoadConfigFrom(".")
}

// LoadConfigFrom loads <dir>/ask.yaml with the same validation, legacy-token
// handling and default merging as LoadConfig. A missing file is reported as
// an error wrapping os.ErrNotExist so callers can fall back to DefaultConfig.
func LoadConfigFrom(dir string) (*Config, error) {
	return loadConfigFromPath(filepath.Join(dir, ConfigFileName))
}

// Save saves the configuration to ask.yaml atomically
func (c *Config) Save() error {
	return c.SaveTo(".")
}

// SaveTo atomically writes the configuration to <dir>/ask.yaml, never
// persisting secrets.
func (c *Config) SaveTo(dir string) error {
	data, err := marshalConfig(c)
	if err != nil {
		return err
	}
	return filesystem.AtomicWriteFile(filepath.Join(dir, ConfigFileName), data, 0600)
}

// RemoveSkill removes a skill from the configuration
func (c *Config) RemoveSkill(skillName string) {
	for i, s := range c.Skills {
		if s == skillName {
			c.Skills = append(c.Skills[:i], c.Skills[i+1:]...)
			return
		}
	}
}

// RemoveSkillInfo removes skill metadata from the configuration
func (c *Config) RemoveSkillInfo(skillName string) {
	for i, s := range c.SkillsInfo {
		if s.Name == skillName {
			c.SkillsInfo = append(c.SkillsInfo[:i], c.SkillsInfo[i+1:]...)
			return
		}
	}
}

// AddSkill adds a skill to the configuration if it doesn't exist
func (c *Config) AddSkill(skillName string) {
	for _, s := range c.Skills {
		if s == skillName {
			return
		}
	}
	c.Skills = append(c.Skills, skillName)
}

// AddSkillInfo adds a skill with metadata to the configuration
func (c *Config) AddSkillInfo(info SkillInfo) {
	// Check if skill already exists
	for i, s := range c.SkillsInfo {
		if s.Name == info.Name {
			// Update existing
			c.SkillsInfo[i] = info
			return
		}
	}
	c.SkillsInfo = append(c.SkillsInfo, info)

	// Also add to legacy Skills list for backward compatibility
	c.AddSkill(info.Name)
}

// GetSkillInfo returns skill info by name
func (c *Config) GetSkillInfo(name string) *SkillInfo {
	for i := range c.SkillsInfo {
		if c.SkillsInfo[i].Name == name {
			return &c.SkillsInfo[i]
		}
	}
	return nil
}

// CreateDefaultConfig creates a new ask.yaml in the current directory
func CreateDefaultConfig() error {
	config := DefaultConfigFor(".")
	return config.Save()
}

// DefaultConfigFor returns the default configuration for the project at root,
// which has no ask.yaml yet.
func DefaultConfigFor(root string) Config {
	cfg := DefaultConfig()
	cfg.ToolTargets = projectToolTargets(root)
	return cfg
}

// Store returns the project skills store this configuration records.
func (c *Config) Store() string {
	return cmp.Or(storeTarget(c.GetToolTargets()), DefaultSkillsDir)
}

// projectToolTargets is DefaultToolTargets with the store that the project at
// root uses.
func projectToolTargets(root string) []ToolTarget {
	targets := DefaultToolTargets()
	targets[0].SkillsDir = StoreDir(root)
	return targets
}

// CreateConfigWithAgents creates ask.yaml with specific agents enabled
func CreateConfigWithAgents(agents []string) error {
	cfg := DefaultConfig()
	cfg.ToolTargets = projectToolTargets(".")
	for _, name := range agents {
		if agentType, ok := ResolveAgentType(name); ok && cfg.GetToolTargetByName(string(agentType)) == nil {
			cfg.ToolTargets = append(cfg.ToolTargets, ToolTarget{
				Name:      string(agentType),
				SkillsDir: SupportedAgents[agentType].ProjectDir,
				Enabled:   true,
			})
		}
	}
	// Detected agents were preselected in the wizard. Remember explicit
	// opt-outs without disabling agents that may appear later.
	for _, t := range DetectExistingToolDirs(".") {
		if cfg.GetToolTargetByName(t.Name) == nil {
			t.Enabled = false
			cfg.ToolTargets = append(cfg.ToolTargets, t)
		}
	}
	return cfg.Save()
}

// LoadGlobalConfig loads the global config file (~/.ask/config.yaml)
func LoadGlobalConfig() (*Config, error) {
	path, err := GetGlobalConfigPath()
	if err != nil {
		return nil, err
	}
	cfg, err := loadConfigFromPath(path)
	if err != nil {
		if os.IsNotExist(err) {
			// Return default config if doesn't exist
			def := DefaultConfig()
			return &def, nil
		}
		return nil, err
	}
	return cfg, nil
}

// SaveGlobal saves the configuration to the global config file (~/.ask/config.yaml) atomically
func (c *Config) SaveGlobal() error {
	if err := EnsureGlobalDirExists(); err != nil {
		return err
	}

	path, err := GetGlobalConfigPath()
	if err != nil {
		return err
	}

	data, err := marshalConfig(c)
	if err != nil {
		return err
	}
	return filesystem.AtomicWriteFile(path, data, 0600)
}

// LoadConfigByScope loads config based on global flag
func LoadConfigByScope(global bool) (*Config, error) {
	if global {
		return LoadGlobalConfig()
	}
	return LoadConfig()
}

// SaveByScope saves config based on global flag
func (c *Config) SaveByScope(global bool) error {
	if global {
		return c.SaveGlobal()
	}
	return c.Save()
}

// GetToolTargets returns the configured tool targets, or defaults if none configured
func (c *Config) GetToolTargets() []ToolTarget {
	if len(c.ToolTargets) > 0 {
		return c.ToolTargets
	}
	return DefaultToolTargets()
}

// GetEnabledToolTargets returns only the enabled tool targets
func (c *Config) GetEnabledToolTargets() []ToolTarget {
	var enabled []ToolTarget
	for _, t := range c.GetToolTargets() {
		if t.Enabled {
			enabled = append(enabled, t)
		}
	}
	return enabled
}

// GetEnabledSkillsDirs returns all enabled skill directories
func (c *Config) GetEnabledSkillsDirs() []string {
	var dirs []string
	for _, t := range c.GetEnabledToolTargets() {
		dirs = append(dirs, t.SkillsDir)
	}
	return dirs
}

// DetectExistingToolDirs detects which AI tool directories already exist in the project
func DetectExistingToolDirs(projectDir string) []ToolTarget {
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()

	// Only infer destinations inside this project. A skills directory may
	// still need to be created, but neither level may link outside the root.
	detect := func(dir string) bool {
		parent, err := root.Stat(filepath.Dir(dir))
		if err != nil || !parent.IsDir() {
			return false
		}
		info, err := root.Stat(dir)
		return os.IsNotExist(err) || (err == nil && info.IsDir())
	}
	var detected []ToolTarget
	seenDirs := make(map[string]bool)
	store := StoreDir(projectDir)
	addUnique := func(t ToolTarget) {
		if !seenDirs[t.SkillsDir] {
			seenDirs[t.SkillsDir] = true
			detected = append(detected, t)
		}
	}

	// Check for default agent directory
	if detect(store) {
		addUnique(ToolTarget{
			Name:      StoreTargetName,
			SkillsDir: store,
			Enabled:   true,
		})
	}

	// Collect agent names and sort for deterministic output
	agentNames := make([]string, 0, len(SupportedAgents))
	for name := range SupportedAgents {
		agentNames = append(agentNames, string(name))
	}
	sort.Strings(agentNames)

	// Check for each supported agent's directory
	for _, nameStr := range agentNames {
		agentConfig := SupportedAgents[AgentType(nameStr)]
		// Skip bare directories like "skills" (e.g. ClawdBot's "skills") to avoid
		// false positives: many projects have a generic top-level "skills/" folder
		// that is unrelated to ClawdBot. Such agents must be opted-in via
		// ask.yaml or --agent instead of auto-detection.
		if !strings.Contains(agentConfig.ProjectDir, "/") {
			continue
		}
		if detect(agentConfig.ProjectDir) {
			addUnique(ToolTarget{
				Name:      nameStr,
				SkillsDir: agentConfig.ProjectDir,
				Enabled:   true,
			})
		}
	}
	return detected
}

// ExplicitTargets omits v1.0's automatically generated list of every
// supported agent. Those entries never meant "create every agent folder".
// Preserve opt-outs, the store and any custom paths.
func (c *Config) ExplicitTargets() []ToolTarget {
	var targets []ToolTarget
	for _, t := range c.GetToolTargets() {
		if c.Version == "1.0" && t.Enabled {
			if a, ok := SupportedAgents[AgentType(t.Name)]; ok && t.SkillsDir == a.ProjectDir {
				continue
			}
		}
		targets = append(targets, t)
	}
	return targets
}

// ProjectTargets returns a copy of the configured targets plus any newly
// detected agents. Explicit settings, including disabled aliases, take priority.
func (c *Config) ProjectTargets(root string) []ToolTarget {
	targets := c.ExplicitTargets()
	configured := make(map[string]bool)
	for _, t := range targets {
		name := t.Name
		if agent, ok := ResolveAgentType(name); ok {
			name = string(agent)
		}
		configured[name] = true
	}
	for _, t := range DetectExistingToolDirs(root) {
		if !configured[t.Name] {
			targets = append(targets, t)
		}
	}
	return targets
}

// GetActiveSkillsDirs selects project install destinations by agent identity.
// Never use a project-supplied path as a link destination.
func (c *Config) GetActiveSkillsDirs(projectDir string) []string {
	store := StoreDir(projectDir)
	dirs := []string{store}
	seen := map[string]bool{store: true}
	for _, t := range c.ProjectTargets(projectDir) {
		agent, ok := ResolveAgentType(t.Name)
		if !t.Enabled || !ok {
			continue
		}
		dir := AgentProjectDir(agent, store)
		if !seen[dir] {
			dirs = append(dirs, dir)
			seen[dir] = true
		}
	}
	return dirs
}

// GetToolTargetByName returns a tool target by name
func (c *Config) GetToolTargetByName(name string) *ToolTarget {
	targets := c.GetToolTargets()
	for i := range targets {
		if targets[i].Name == name {
			return &targets[i]
		}
	}
	return nil
}

// ParseToolTargetFlags parses a comma-separated list of tool names into directories
func (c *Config) ParseToolTargetFlags(targetFlags string) []string {
	if targetFlags == "" {
		return nil
	}
	var dirs []string
	for _, name := range splitAndTrim(targetFlags, ",") {
		if t := c.GetToolTargetByName(name); t != nil && t.Enabled {
			dirs = append(dirs, t.SkillsDir)
		}
	}
	return dirs
}

// splitAndTrim splits a string and trims whitespace from each part
func splitAndTrim(s, sep string) []string {
	parts := strings.Split(s, sep)
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
