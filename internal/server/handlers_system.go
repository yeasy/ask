package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/ui"
)

// ConfigInfo represents configuration for API responses
type ConfigInfo struct {
	Version     string              `json:"version"`
	SkillsDir   string              `json:"skills_dir"`
	Agents      []string            `json:"agents"`
	ToolTargets []config.ToolTarget `json:"tool_targets"`
	// AgentTargets lists every agent the UI can toggle: the configured tool
	// targets (in config order) followed by the remaining supported agents.
	AgentTargets []AgentTarget `json:"agent_targets"`
	// DisplayNames maps agent and tool-target names (as used in "agents"
	// fields) to their human-readable names, e.g. "copilot" -> "GitHub
	// Copilot" and the shared store "agent" -> "Project store".
	DisplayNames map[string]string `json:"display_names"`
	// StoreTarget is the tool-target name of the shared project store,
	// which holds every installed skill and is not an agent.
	StoreTarget string `json:"store_target"`
	GlobalDir   string `json:"global_dir"`
	ProjectRoot string `json:"project_root"`
	// ProjectRootDisplay is ProjectRoot abbreviated for display ("~/x"
	// under the home directory); the server accepts it back as input.
	ProjectRootDisplay string `json:"project_root_display"`
	Initialized        bool   `json:"initialized"`
}

// AgentTarget describes an agent integration and whether it is enabled.
type AgentTarget struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	SkillsDir   string `json:"skills_dir"`
	Enabled     bool   `json:"enabled"`
	Configured  bool   `json:"configured"`
	// SharedWith lists the display names of other supported agents that
	// read the same directory (e.g. Antigravity reads the project store),
	// which therefore have no entry of their own.
	SharedWith []string `json:"shared_with,omitempty"`
	// ReadsStore means the agent reads every skill in the project store
	// itself: it needs no links and cannot be switched off.
	ReadsStore bool `json:"reads_store,omitempty"`
}

// readsStore reports whether the agent called name reads the project store.
func readsStore(name, store string) bool {
	agent, ok := config.ResolveAgentType(name)
	return ok && config.UsesStore(agent, store)
}

// linkDir returns the directory that needs a link for target: the store when
// the agent reads it, else the configured directory.
func linkDir(target config.ToolTarget, store string) string {
	if readsStore(target.Name, store) {
		return store
	}
	return target.SkillsDir
}

// agentTargets merges the configured tool targets with every supported
// agent, one entry per skills directory.
func agentTargets(cfg *config.Config, targets []config.ToolTarget) []AgentTarget {
	var out []AgentTarget
	seenName := make(map[string]bool)
	byDir := make(map[string]int) // cleaned skills dir -> index in out
	add := func(t AgentTarget) {
		seenName[t.Name] = true
		dir := filepath.ToSlash(filepath.Clean(t.SkillsDir))
		if i, ok := byDir[dir]; ok {
			if !containsString(out[i].SharedWith, t.DisplayName) && out[i].DisplayName != t.DisplayName {
				out[i].SharedWith = append(out[i].SharedWith, t.DisplayName)
			}
			return
		}
		byDir[dir] = len(out)
		t.ReadsStore = readsStore(t.Name, cfg.Store())
		out = append(out, t)
	}
	for _, t := range targets {
		if seenName[t.Name] {
			continue
		}
		add(AgentTarget{Name: t.Name, DisplayName: config.DisplayName(t.Name), SkillsDir: t.SkillsDir, Enabled: t.Enabled, Configured: cfg.GetToolTargetByName(t.Name) != nil})
	}
	for _, name := range config.GetSupportedAgentNames() {
		if seenName[name] {
			continue
		}
		ac := config.SupportedAgents[config.AgentType(name)]
		add(AgentTarget{Name: name, DisplayName: config.DisplayName(name), SkillsDir: ac.ProjectDir})
	}
	return out
}

// displayNames maps every supported agent and configured tool target to its
// display name.
func displayNames(cfg *config.Config) map[string]string {
	names := map[string]string{config.StoreTargetName: config.DisplayName(config.StoreTargetName)}
	for _, n := range config.GetSupportedAgentNames() {
		names[n] = config.DisplayName(n)
	}
	for _, t := range cfg.GetToolTargets() {
		names[t.Name] = config.DisplayName(t.Name)
	}
	return names
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	root := s.ProjectRoot()
	cfg, exists, err := storedProjectConfig(root)
	if err != nil {
		log.Printf("failed to load configuration in %s: %v", root, err)
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return
	}

	globalSkillsDir, _ := config.GetGlobalSkillsDir()
	targets := cfg.ProjectTargets(root)
	jsonResponse(w, ConfigInfo{
		Version:            s.version,
		SkillsDir:          cfg.GetSkillsDir(),
		Agents:             config.GetSupportedAgentNames(),
		ToolTargets:        targets,
		AgentTargets:       agentTargets(cfg, targets),
		DisplayNames:       displayNames(cfg),
		StoreTarget:        config.StoreTargetName,
		GlobalDir:          globalSkillsDir,
		ProjectRoot:        root,
		ProjectRootDisplay: ui.TildePath(root),
		Initialized:        exists,
	})
}

// handleCacheClear clears ASK's cached data: GitHub API/search responses
// (~/.ask/cache) and the repository index (~/.ask/repos/*.json), plus the
// server's in-memory caches. Cloned repositories are kept; use Sync to
// refresh them.
func (s *Server) handleCacheClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	defer s.invalidateCaches()

	apiCache, err := cache.New("", cache.DefaultTTL)
	if err == nil {
		err = apiCache.Clear()
	}
	if err != nil {
		log.Printf("failed to clear API cache: %v", err)
		jsonError(w, "Failed to clear the search cache", http.StatusInternalServerError)
		return
	}

	reposCache, err := cache.New(cache.GetReposCacheDir(), 0)
	if err == nil {
		err = reposCache.Clear()
	}
	if err != nil {
		log.Printf("failed to clear repository index: %v", err)
		jsonError(w, "Failed to clear the repository index", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, map[string]string{
		"status":  "success",
		"message": "Cleared cached search results and the repository index",
	})
}

// configUpdateRequest is the body of POST /api/config/update.
type configUpdateRequest struct {
	Agent       string `json:"agent"`
	Enabled     bool   `json:"enabled"`
	SkillsDir   string `json:"skills_dir"`
	ProjectRoot string `json:"project_root"`
}

// handleConfigUpdate switches the project root and/or edits ask.yaml.
//
// Every input is validated before anything changes. Config edits are written
// to the (new) project root first; the root switch is applied only after that
// succeeds. Switching to a directory without ask.yaml does not create one —
// the file is written only when a setting is actually changed.
func (s *Server) handleConfigUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req configUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	currentRoot := s.ProjectRoot()
	targetRoot := currentRoot
	rootChanged := false

	// 1. Validate the project root.
	if req.ProjectRoot != "" {
		cleanRoot, err := sanitizeAndRestrictPath(req.ProjectRoot, currentRoot)
		if err != nil {
			log.Printf("project root validation failed: %v", err)
			jsonError(w, "Invalid project root: it must be inside your home or current project directory", http.StatusBadRequest)
			return
		}
		info, err := os.Stat(cleanRoot)
		if err != nil || !info.IsDir() {
			jsonError(w, "Invalid project root: not an existing directory", http.StatusBadRequest)
			return
		}
		targetRoot = cleanRoot
		rootChanged = cleanRoot != realPath(currentRoot)
	}

	// 2. Validate the skills directory against the target root.
	if req.SkillsDir != "" {
		cleanSkillsDir, err := sanitizeAndRestrictPath(req.SkillsDir, targetRoot)
		if err != nil {
			log.Printf("skills dir validation failed: %v", err)
			jsonError(w, "Invalid skills directory: it must be inside your home or project directory", http.StatusBadRequest)
			return
		}
		req.SkillsDir = projectRelativeDir(targetRoot, cleanSkillsDir)
	}

	// 3. Load the target config and validate the agent against it.
	cfg, _, err := storedProjectConfig(targetRoot)
	if err != nil {
		log.Printf("failed to load configuration in %s: %v", targetRoot, err)
		jsonError(w, "Failed to load configuration (ask.yaml) in the project root", http.StatusInternalServerError)
		return
	}
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	if req.Agent != "" {
		if !isKnownAgent(cfg, agent) {
			jsonError(w, fmt.Sprintf("Unknown agent: %s", req.Agent), http.StatusBadRequest)
			return
		}
	}

	// 4. Apply config edits (in memory), then persist once.
	changedConfig := false
	if req.SkillsDir != "" {
		cfg.SkillsDir = req.SkillsDir
		changedConfig = true
	}
	if agent != "" {
		setAgentEnabled(cfg, agent, req.Enabled)
		changedConfig = true
	}
	if changedConfig {
		if err := saveProjectConfig(targetRoot, cfg); err != nil {
			log.Printf("failed to save configuration in %s: %v", targetRoot, err)
			jsonError(w, "Failed to save configuration (ask.yaml)", http.StatusInternalServerError)
			return
		}
	}

	// 5. Switch the project root last.
	if rootChanged {
		if err := s.SetProjectRoot(targetRoot); err != nil {
			jsonError(w, "Failed to change project root", http.StatusInternalServerError)
			return
		}
		if globalCfg, err := config.LoadGlobalConfig(); err == nil {
			globalCfg.LastProjectRoot = targetRoot
			if err := globalCfg.SaveGlobal(); err != nil {
				log.Printf("failed to remember project root: %v", err)
			}
		}
	}

	jsonResponse(w, map[string]string{
		"status":               "success",
		"message":              "Configuration updated",
		"project_root":         s.ProjectRoot(),
		"project_root_display": ui.TildePath(s.ProjectRoot()),
	})
}

// projectRelativeDir returns dir relative to the project root (with forward
// slashes, as ask.yaml is shared across platforms) when it lies inside the
// project, so the configuration keeps working when the project is moved or
// checked out elsewhere. Directories outside the project stay absolute.
func projectRelativeDir(root, dir string) string {
	rel, err := filepath.Rel(realPath(root), dir)
	if err != nil || !filepath.IsLocal(rel) {
		return dir
	}
	return filepath.ToSlash(rel)
}

// isKnownAgent reports whether name is an existing tool target or a supported
// agent (including aliases).
func isKnownAgent(cfg *config.Config, name string) bool {
	if name == "" {
		return false
	}
	for _, t := range cfg.GetToolTargets() {
		if t.Name == name {
			return true
		}
	}
	return config.IsValidAgent(name)
}

// setAgentEnabled enables or disables a tool target. It starts from the
// effective target list (which falls back to the defaults when none are
// configured) so enabling an agent never silently drops the default
// store target.
func setAgentEnabled(cfg *config.Config, name string, enabled bool) {
	targets := cfg.ExplicitTargets()
	if cfg.Version == "1.0" {
		cfg.Version = config.DefaultConfig().Version
	}
	for i := range targets {
		if targets[i].Name == name {
			targets[i].Enabled = enabled
			cfg.ToolTargets = targets
			return
		}
	}
	dir := ""
	if agentType, ok := config.ResolveAgentType(name); ok {
		dir = config.SupportedAgents[agentType].ProjectDir
	}
	if dir == "" {
		return
	}
	cfg.ToolTargets = append(targets, config.ToolTarget{Name: name, SkillsDir: dir, Enabled: enabled})
}

// StatsInfo represents dashboard statistics
type StatsInfo struct {
	InstalledSkills int `json:"installed_skills"`
	ConfiguredRepos int `json:"configured_repos"`
	// SyncedRepos counts configured repositories with a recorded sync (see
	// countSyncedRepos); it matches the "Last synced" column of /api/repos.
	SyncedRepos int `json:"synced_repos"`
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	root := s.ProjectRoot()
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		log.Printf("failed to load configuration in %s: %v", root, err)
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, StatsInfo{
		InstalledSkills: len(collectSkills(root, cfg)),
		ConfiguredRepos: len(cfg.Repos),
		SyncedRepos:     countSyncedRepos(cfg.Repos, loadRepoIndex()),
	})
}
