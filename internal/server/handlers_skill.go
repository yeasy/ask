package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
)

// maxSkillFileSize is the maximum file size allowed when reading skill file content (1MB)
const maxSkillFileSize = 1024 * 1024

// readFileNoSymlink safely reads a file, rejecting symlinks and enforcing a size limit.
// It uses O_NOFOLLOW on Unix and Lstat on Windows to prevent symlink-based path traversal.
func readFileNoSymlink(path string, maxSize int64) ([]byte, error) {
	// Pre-open Lstat check covers Windows where O_NOFOLLOW is unavailable.
	if isSymlink(path) {
		return nil, fmt.Errorf("symlink rejected: %w", os.ErrPermission)
	}

	f, err := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		if os.IsPermission(err) || isSymlinkError(err) {
			return nil, fmt.Errorf("symlink rejected: %w", os.ErrPermission)
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat failed: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %w", os.ErrPermission)
	}
	if info.Size() > maxSize {
		return nil, fmt.Errorf("file too large (%d bytes)", info.Size())
	}

	return io.ReadAll(io.LimitReader(f, maxSize))
}

// SkillInfo represents a skill for API responses
type SkillInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	URL         string   `json:"url,omitempty"`
	Version     string   `json:"version,omitempty"`
	Path        string   `json:"path,omitempty"`
	Agents      []string `json:"agents,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	IconURL     string   `json:"icon_url,omitempty"`
	// Install is a reference that reinstalls exactly this skill (same
	// repository, directory and version) through POST /api/skills/install,
	// or "" when it was not installed from a remote source.
	Install string `json:"install,omitempty"`
}

func getRepoFromGitConfig(path string) string {
	// Only check the skill's own .git directory
	gitConfigPath := filepath.Join(path, ".git", "config")
	return parseGitConfigForRepo(gitConfigPath)
}

// parseGitConfigForRepo returns the owner/repo slug of the "origin" remote in
// a git config file, or "" if it is missing or not hosted on GitHub.
func parseGitConfigForRepo(gitConfigPath string) string {
	// readFileNoSymlink opens without following symlinks (no TOCTOU window).
	data, err := readFileNoSymlink(gitConfigPath, 1024*1024)
	if err != nil {
		return ""
	}
	inOrigin := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inOrigin = line == `[remote "origin"]`
			continue
		}
		if !inOrigin {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "url" {
			if slug, ok := githubRepoSlug(strings.TrimSpace(value)); ok {
				return slug
			}
			return ""
		}
	}
	return ""
}

// collectSkills returns every skill known to the project — from ask.yaml and
// from the enabled agent directories — sorted by name.
func collectSkills(root string, cfg *config.Config) []SkillInfo {
	skillMap := make(map[string]*SkillInfo)
	getOrCreate := func(name string) *SkillInfo {
		if info, ok := skillMap[name]; ok {
			return info
		}
		info := &SkillInfo{Name: name, Agents: []string{}}
		skillMap[name] = info
		return info
	}

	lockURLs := make(map[string]string)
	lockRefs := make(map[string]string)
	if lock := loadProjectLock(root); lock != nil {
		for _, entry := range lock.Skills {
			entry.URL = repository.PublicSource(entry.URL)
			lockURLs[entry.Name] = lockBrowseURL(entry)
			lockRefs[entry.Name] = lockInstallRef(entry)
		}
	}

	// 1. Skills recorded in ask.yaml provide base metadata.
	for _, si := range cfg.SkillsInfo {
		info := getOrCreate(si.Name)
		info.Description = si.Description
		info.URL = repository.PublicSource(si.URL)
		info.Install = skillInstallRef(info.URL, si.Path, si.Ref, "")
		if slug, ok := githubRepoSlug(si.URL); ok && strings.Contains(strings.ToLower(si.URL), "github.com") {
			info.Repo = slug
		}
	}
	for _, name := range cfg.Skills {
		getOrCreate(name)
	}

	// 2. Scan each enabled agent directory for installed skills. Entries may
	// be real directories or symlinks into the central store.
	roots := skillRoots(root, cfg)
	var storeReaders []string // enabled agents that need no link
	for _, target := range cfg.GetEnabledToolTargets() {
		if readsStore(target.Name, cfg.Store()) {
			storeReaders = append(storeReaders, target.Name)
		}
	}
	for _, target := range cfg.GetEnabledToolTargets() {
		dir := resolveIn(root, target.SkillsDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // missing or unreadable directory
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			skillPath, ok := resolveSkillDir(filepath.Join(dir, name), roots)
			if !ok || !skill.FindSkillMD(skillPath) {
				// Only folders with SKILL.md are skills; this also skips
				// repository roots and dangling or escaping symlinks.
				continue
			}

			info := getOrCreate(name)
			readers := []string{target.Name}
			if resolveIn(root, cfg.Store()) == dir {
				readers = append(readers, storeReaders...)
			}
			for _, reader := range readers {
				if !containsString(info.Agents, reader) {
					info.Agents = append(info.Agents, reader)
				}
			}
			if info.Path == "" {
				info.Path = skillPath
			}
			if info.Repo == "" {
				info.Repo = getRepoFromGitConfig(skillPath)
			}
			if info.Repo == "" && info.URL == "" {
				info.URL = lockURLs[name]
			}
			if info.Repo == "" && strings.Contains(strings.ToLower(info.URL), "github.com") {
				if slug, ok := githubRepoSlug(info.URL); ok {
					info.Repo = slug
				}
			}
			if info.Version == "" || info.Description == "" {
				if meta, err := skill.ParseSkillMD(skillPath); err == nil && meta != nil {
					if info.Version == "" {
						info.Version = meta.Version
					}
					if info.Description == "" {
						info.Description = meta.Description
					}
				}
			}
		}
	}

	skills := make([]SkillInfo, 0, len(skillMap))
	for name, info := range skillMap {
		// ask.lock pins the installed commit; prefer it over ask.yaml.
		if ref := lockRefs[name]; ref != "" {
			info.Install = ref
		}
		info.Repo = canonicalRepoName(cfg, info.Repo)
		skills = append(skills, *info)
	}
	sort.Slice(skills, func(i, j int) bool {
		a, b := strings.ToLower(skills[i].Name), strings.ToLower(skills[j].Name)
		if a != b {
			return a < b
		}
		return skills[i].Name < skills[j].Name
	})
	return skills
}

// lockBrowseURL turns a lock entry (clone URL + path + commit/ref) into a URL
// that opens the exact installed skill directory in a browser.
func lockBrowseURL(e config.LockEntry) string {
	if e.IsLocal() || e.URL == "" {
		return ""
	}
	base := strings.TrimSuffix(strings.TrimSuffix(e.URL, "/"), ".git")
	if e.Path == "" && e.Commit == "" && e.Ref == "" {
		return base
	}
	rev := e.Commit
	if rev == "" {
		rev = e.Ref
	}
	if rev == "" {
		rev = "HEAD"
	}
	u := base + "/tree/" + rev
	if p := strings.Trim(e.Path, "/"); p != "" {
		u += "/" + p
	}
	return u
}

// canonicalRepoName maps an owner/repo slug to the configured repository
// name (e.g. "anthropics/skills" -> "anthropics") so the UI can filter by it.
func canonicalRepoName(cfg *config.Config, repo string) string {
	if repo == "" {
		return ""
	}
	for _, r := range cfg.Repos {
		if strings.EqualFold(repo, r.Name) {
			return r.Name
		}
		if slug, ok := githubRepoSlug(r.URL); ok && strings.EqualFold(repo, slug) {
			return r.Name
		}
	}
	return repo
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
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
	jsonResponse(w, collectSkills(root, cfg))
}

// SearchResult represents a search result
type SearchResult struct {
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	Stars       int    `json:"stars"`
	URL         string `json:"url"`
	// Source is "local" for the synced repository cache or "remote" for a
	// live query against the configured sources.
	Source   string `json:"source"`
	RepoName string `json:"repo,omitempty"`
	// Install is empty if a cached skill's origin is unknown. The caller
	// should offer a sync instead of installing a name from another source.
	Install string `json:"install"`
}

// SearchResponse is the body of GET /api/skills/search.
type SearchResponse struct {
	Results []SearchResult `json:"results"`
	// Source is "local" when results came from the synced repository cache,
	// "remote" when the configured sources were queried, or "" when neither
	// was searched.
	Source   string   `json:"source"`
	Warnings []string `json:"warnings,omitempty"`
}

const (
	remoteSearchTimeout     = 25 * time.Second
	maxConcurrentRemoteRepo = 5
)

// remoteSearch queries the configured sources. It is a variable so tests can
// run without network access.
var remoteSearch = searchConfiguredRepos

// handleSkillSearch mirrors `ask skill search`: the synced repository cache
// is searched first; only when it has no matches are the configured sources
// (cfg.Repos) queried live. A repo filter applies to both. Source failures are
// reported as warnings; the request itself still succeeds.
func (s *Server) handleSkillSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 255 {
		jsonError(w, "Query too long (max 255 characters)", http.StatusBadRequest)
		return
	}
	repoFilter := strings.TrimSpace(r.URL.Query().Get("repo"))
	if len(repoFilter) > 255 {
		jsonError(w, "Repo filter too long (max 255 characters)", http.StatusBadRequest)
		return
	}

	resp := SearchResponse{Results: []SearchResult{}}
	cfg, _, err := storedProjectConfig(s.ProjectRoot())
	if err != nil {
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return
	}

	// 1. Local cache (in-memory snapshot of ~/.ask/repos).
	skills, repoInfos, err := s.index.snapshot()
	if err != nil {
		log.Printf("local skill index unavailable: %v", err)
	}
	reposDir := cache.GetReposCacheDir()
	scope := repository.NewCacheScope(cfg.Repos, repoInfos)
	for _, e := range skills {
		repo := repoInfos[e.RepoName]
		e, _, ok := scope.Skill(e)
		if !ok || !matchSkill(e, query, repoFilter) {
			continue
		}
		resp.Results = append(resp.Results, localSearchResult(e, repo, reposDir))
	}
	if len(resp.Results) > 0 {
		resp.Source = "local"
		sortResults(resp.Results, query)
		jsonResponse(w, resp)
		return
	}

	// 2. Live search of the configured sources.
	if config.IsOffline() {
		resp.Warnings = append(resp.Warnings, "Offline mode: only synced repositories were searched.")
		jsonResponse(w, resp)
		return
	}
	var repos []config.Repo
	for _, repo := range scope.Unsearched(cfg.Repos, repoInfos) {
		if repoFilter == "" || strings.EqualFold(repo.Name, repoFilter) {
			repos = append(repos, repo)
		}
	}
	if len(repos) == 0 {
		jsonResponse(w, resp)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), remoteSearchTimeout)
	defer cancel()
	results, warnings := remoteSearch(ctx, repos, query)
	resp.Source = "remote"
	resp.Results = append(resp.Results, results...)
	sortResults(resp.Results, query)
	resp.Warnings = append(resp.Warnings, warnings...)
	jsonResponse(w, resp)
}

func sortResults(results []SearchResult, query string) {
	slices.SortFunc(results, func(a, b SearchResult) int {
		return cmp.Or(cmp.Compare(repository.SearchRank(a.Name, query), repository.SearchRank(b.Name, query)),
			cmp.Compare(b.Stars, a.Stars), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.RepoName, b.RepoName), cmp.Compare(a.Install, b.Install))
	})
}

// localSearchResult converts a cached skill into a search result with a
// precise install reference (owner/repo/path) and browser URL.
func localSearchResult(e cache.SkillEntry, repo cache.RepoInfo, reposDir string) SearchResult {
	res := SearchResult{
		Name:        e.Name,
		FullName:    e.Name,
		Description: e.Description,
		Stars:       repo.Stars,
		Source:      "local",
		RepoName:    e.RepoName,
	}
	rel, err := filepath.Rel(filepath.Join(reposDir, cache.RepoDirName(e.RepoName)), e.Path)
	if err != nil || !filepath.IsLocal(rel) {
		rel = ""
	}
	rel = filepath.ToSlash(rel)
	if slug, ok := githubRepoSlug(repo.URL); ok {
		res.URL = "https://github.com/" + slug
		if rel == "." {
			res.FullName = slug
			res.Install = res.URL + "/tree/HEAD"
		} else if rel != "" {
			res.URL += "/tree/HEAD/" + rel
			res.FullName = slug + "/" + rel
			res.Install = res.FullName
		}
	} else if repo.URL != "" && rel != "" {
		// Other hosts use the verified project's alias, never the bare name.
		res.Install = e.RepoName + "/" + e.Name
	}
	return res
}

// searchConfiguredRepos queries each configured source concurrently, like
// `ask skill search --remote`.
func searchConfiguredRepos(ctx context.Context, repos []config.Repo, keyword string) ([]SearchResult, []string) {
	type outcome struct {
		repo    config.Repo
		results []github.Repository
		err     error
	}
	ch := make(chan outcome, len(repos)) // buffered: late goroutines never block
	sem := make(chan struct{}, maxConcurrentRemoteRepo)
	for _, repo := range repos {
		go func(rp config.Repo) {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				ch <- outcome{repo: rp, err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			found, err := searchRepo(rp, keyword)
			ch <- outcome{repo: rp, results: found, err: err}
		}(repo)
	}

	var results []SearchResult
	var warnings []string
	for i := 0; i < len(repos); i++ {
		select {
		case o := <-ch:
			if o.err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %s", o.repo.Name, summarizeOutput(o.err.Error())))
				continue
			}
			for _, item := range o.results {
				install := item.FullName
				if install == "" {
					install = item.Name
				}
				browse := item.HTMLURL
				if o.repo.Type == "registry" {
					install = registryInstallRef(browse)
					if install == "" {
						warnings = append(warnings, fmt.Sprintf("%s: skipped %q (invalid skill URL)", o.repo.Name, item.Name))
						continue
					}
				}
				if o.repo.Type == "dir" {
					browse = githubBrowseURL(item.FullName, false)
					if item.Path == "" && browse != "" {
						install = browse + "/tree/HEAD"
					}
				}
				results = append(results, SearchResult{
					Name:        item.Name,
					FullName:    item.FullName,
					Description: item.Description,
					Stars:       item.StargazersCount,
					URL:         browse,
					Source:      "remote",
					RepoName:    o.repo.Name,
					Install:     install,
				})
			}
		case <-ctx.Done():
			warnings = append(warnings, fmt.Sprintf("Search timed out; %d source(s) did not respond.", len(repos)-i))
			return results, warnings
		}
	}
	return results, warnings
}

// searchRepo searches a single configured source for keyword.
func searchRepo(r config.Repo, keyword string) ([]github.Repository, error) {
	switch r.Type {
	case "topic":
		return github.SearchTopic(r.URL, keyword)
	case "dir":
		spec, err := repository.RepoSpec(r)
		if err != nil || !spec.IsGitHub() {
			return nil, fmt.Errorf("remote search requires a GitHub repository, sync this source to search locally")
		}
		found, err := github.SearchDir(spec.Owner, spec.Repo, spec.Subdir)
		if err != nil || keyword == "" {
			return found, err
		}
		var filtered []github.Repository
		for _, f := range found {
			if repository.MatchSearch(keyword, f.Name, f.Description) {
				filtered = append(filtered, f)
			}
		}
		return filtered, nil
	case "registry":
		return repository.FetchSkillsFromRegistry(r.URL, keyword)
	case "skillhub":
		return repository.FetchSkillsFromSkillHub(keyword, "")
	default:
		return nil, fmt.Errorf("unsupported repository type %q", r.Type)
	}
}

// InstallRequest represents an install request
type InstallRequest struct {
	Name  string `json:"name"`
	Agent string `json:"agent,omitempty"`
	// Confirm is set after the user agreed to install a skill that was
	// resolved through a remote registry (passed to the CLI as --yes).
	Confirm bool `json:"confirm,omitempty"`
}

func (s *Server) handleSkillInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req InstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	root := s.ProjectRoot()
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		cfg = nil // only github.com URLs are accepted below
	}
	if err := validateInstallRef(req.Name, installHosts(cfg)); err != nil {
		jsonError(w, "Invalid skill reference: "+err.Error(), http.StatusBadRequest)
		return
	}

	args := []string{"skill", "install"}
	if req.Agent != "" {
		if _, ok := config.ResolveAgentType(req.Agent); !ok {
			jsonError(w, "Invalid agent name", http.StatusBadRequest)
			return
		}
		args = append(args, "--agent", req.Agent)
	}
	if req.Confirm {
		args = append(args, "--yes")
	}
	args = append(args, "--", req.Name)

	extendWriteDeadline(w)
	args = append(args[:2], append([]string{"--json"}, args[2:]...)...)
	doc, _, err := runCLIJSON(r, root, args...)
	if err != nil {
		if o, ok := parseInstallDoc(doc); ok && !req.Confirm && o.Code == cliCodeConfirmationRequired {
			writeConfirmationRequired(w, o.Message)
			return
		}
		writeCLIError(w, fmt.Sprintf("Failed to install %s", req.Name), err)
		return
	}
	resp := map[string]any{"status": "success", "message": "Installed " + req.Name}
	// A configured repository can expand to several skills. Only offer a
	// shortcut to the installed skill when the command resolved a single one.
	var report cliInstallDoc
	if json.Unmarshal(doc, &report) == nil && len(report.Skills) == 1 {
		o := report.Skills[0]
		resp["name"], resp["outcome"] = o.Name, o.Status
		if isGrade(o.Grade) {
			resp["grade"] = o.Grade
		}
		addWarnings(resp, o)
		if o.Status == cliStatusUnchanged {
			resp["message"] = o.Name + " is already installed"
		}
	}
	jsonResponse(w, resp)
}

func (s *Server) handleSkillUninstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if err := validateSkillName(req.Name); err != nil {
		jsonError(w, "Invalid skill name", http.StatusBadRequest)
		return
	}

	root := s.ProjectRoot()
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		log.Printf("failed to load configuration in %s: %v", root, err)
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return
	}
	if !isSkillInstalled(root, cfg, req.Name) {
		jsonError(w, fmt.Sprintf("%s is not installed in this project", req.Name), http.StatusNotFound)
		return
	}

	extendWriteDeadline(w)
	if _, err := runCLI(r, root, "skill", "uninstall", "--", req.Name); err != nil {
		writeCLIError(w, fmt.Sprintf("Failed to uninstall %s", req.Name), err)
		return
	}
	jsonResponse(w, map[string]string{
		"status":  "success",
		"message": fmt.Sprintf("Uninstalled %s", req.Name),
	})
}

// isSkillInstalled reports whether the project knows a skill called name:
// it is recorded in ask.yaml or ask.lock, present in an enabled agent
// directory, or in the project's central store.
func isSkillInstalled(root string, cfg *config.Config, name string) bool {
	if lock := loadProjectLock(root); lock != nil && lock.GetEntry(name) != nil {
		return true
	}
	for _, info := range collectSkills(root, cfg) {
		if info.Name == name {
			return true
		}
	}
	if isSafeSkillDirName(name) {
		if _, err := os.Lstat(filepath.Join(resolveIn(root, config.StoreDir(root)), name)); err == nil {
			return true
		}
	}
	return false
}

func (s *Server) handleSkillScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if req.Path == "" {
		jsonError(w, "Path is required", http.StatusBadRequest)
		return
	}

	cleanPath, err := sanitizeAndRestrictPath(req.Path, s.ProjectRoot())
	if err != nil {
		log.Printf("path validation failed: %v", err)
		jsonError(w, "Invalid path: it must be inside your home or project directory", http.StatusBadRequest)
		return
	}
	info, err := os.Stat(cleanPath)
	if err != nil {
		jsonError(w, "Path does not exist or is not accessible", http.StatusBadRequest)
		return
	}
	if !info.IsDir() {
		jsonError(w, "Path is not a directory", http.StatusBadRequest)
		return
	}

	// Limit depth to 3 for performance.
	results, err := skill.ScanDirectory(cleanPath, 3)
	if err != nil {
		log.Printf("skill scan failed: %v", err)
		jsonError(w, "Scan failed", http.StatusInternalServerError)
		return
	}
	if results == nil {
		results = []skill.ScanResult{}
	}
	jsonResponse(w, results)
}

// FileNode represents a file or directory in the file tree
type FileNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"` // Relative path from root
	Type     string      `json:"type"` // "file", "dir" or "symlink"
	Size     int64       `json:"size,omitempty"`
	Children []*FileNode `json:"children,omitempty"`
}

// lookupInstalledSkill validates the skill name and returns its real path
// and project config. On failure it writes an error and returns a nil config.
func lookupInstalledSkill(w http.ResponseWriter, root, name string) (string, *config.Config) {
	if err := validateSkillName(name); err != nil {
		jsonError(w, "Invalid skill name", http.StatusBadRequest)
		return "", nil
	}
	cfg, _, err := loadProjectConfig(root)
	if err != nil {
		jsonError(w, "Failed to load configuration (ask.yaml)", http.StatusInternalServerError)
		return "", nil
	}
	skillPath, err := findSkillPath(root, cfg, name)
	if err != nil {
		jsonError(w, "Skill not found", http.StatusNotFound)
		return "", nil
	}
	return skillPath, cfg
}

// resolveSkillFile resolves a path relative to a skill directory, following
// symlinks, and rejects anything that ends up outside the skill.
func resolveSkillFile(skillPath, relPath string) (string, error) {
	if relPath == "" || len(relPath) > 1024 || !filepath.IsLocal(filepath.FromSlash(relPath)) {
		return "", os.ErrPermission
	}
	base := realPath(skillPath)
	target, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	if !isWithin(target, base) || target == base {
		return "", os.ErrPermission
	}
	return target, nil
}

func (s *Server) handleSkillFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	mode := r.URL.Query().Get("mode")
	if mode != "" && mode != "tree" && mode != "content" {
		jsonError(w, "Invalid mode: must be 'tree' or 'content'", http.StatusBadRequest)
		return
	}
	skillName := r.URL.Query().Get("skill")
	if skillName == "" {
		jsonError(w, "Skill name is required", http.StatusBadRequest)
		return
	}
	skillPath, cfg := lookupInstalledSkill(w, s.ProjectRoot(), skillName)
	if cfg == nil {
		return
	}

	if mode == "content" {
		relPath := r.URL.Query().Get("path")
		if relPath == "" {
			jsonError(w, "File path is required", http.StatusBadRequest)
			return
		}
		target, err := resolveSkillFile(skillPath, relPath)
		if err != nil {
			switch {
			case errors.Is(err, os.ErrNotExist):
				jsonError(w, "File not found", http.StatusNotFound)
			default:
				jsonError(w, "Access denied: the file is outside the skill directory", http.StatusForbidden)
			}
			return
		}
		data, err := readFileNoSymlink(target, maxSkillFileSize)
		if err != nil {
			switch {
			case errors.Is(err, os.ErrPermission):
				jsonError(w, "Access denied", http.StatusForbidden)
			case errors.Is(err, os.ErrNotExist):
				jsonError(w, "File not found", http.StatusNotFound)
			default:
				jsonError(w, "Could not read file (it may be too large)", http.StatusUnprocessableEntity)
			}
			return
		}
		jsonResponse(w, map[string]string{"content": string(data)})
		return
	}

	rootNode, err := buildFileTree(skillPath, "", 0)
	if err != nil {
		log.Printf("file tree build failed for %s: %v", skillName, err)
		jsonError(w, "Failed to build file tree", http.StatusInternalServerError)
		return
	}
	jsonResponse(w, rootNode)
}

// maxTreeDepth limits directory recursion in buildFileTree to prevent
// stack overflow or excessive memory use from deeply nested directories.
const maxTreeDepth = 10

// maxTreeNodes limits the total number of nodes returned by buildFileTree
// to prevent excessive memory and bandwidth usage from large directories.
const maxTreeNodes = 1000

func buildFileTree(basePath string, relPath string, depth int) (*FileNode, error) {
	nodeCount := 0
	return buildFileTreeInner(basePath, relPath, depth, &nodeCount)
}

func buildFileTreeInner(basePath string, relPath string, depth int, nodeCount *int) (*FileNode, error) {
	if *nodeCount >= maxTreeNodes {
		return nil, fmt.Errorf("too many files (max %d)", maxTreeNodes)
	}
	*nodeCount++
	absPath := filepath.Join(basePath, relPath)
	info, err := os.Lstat(absPath) // Use Lstat to detect symlinks
	if err != nil {
		return nil, err
	}

	node := &FileNode{
		Name: info.Name(),
		Path: filepath.ToSlash(relPath), // relative path for frontend requests
		Type: "file",
		Size: info.Size(),
	}

	// Never recurse into symlinks, to avoid escaping the skill directory.
	if info.Mode()&os.ModeSymlink != 0 {
		node.Type = "symlink"
		return node, nil
	}

	if info.IsDir() {
		node.Type = "dir"
		node.Size = 0
		if depth >= maxTreeDepth {
			return node, nil
		}
		entries, err := os.ReadDir(absPath)
		if err != nil {
			return node, nil // Return empty dir if read fails
		}

		children := make([]*FileNode, 0, len(entries))
		for _, entry := range entries {
			if entry.Name() == ".git" {
				continue
			}
			childNode, err := buildFileTreeInner(basePath, filepath.Join(relPath, entry.Name()), depth+1, nodeCount)
			if err == nil {
				children = append(children, childNode)
			}
		}
		// Directories first, then files, each alphabetically.
		sort.SliceStable(children, func(i, j int) bool {
			di, dj := children[i].Type == "dir", children[j].Type == "dir"
			if di != dj {
				return di
			}
			return strings.ToLower(children[i].Name) < strings.ToLower(children[j].Name)
		})
		node.Children = children
	}

	return node, nil
}

func (s *Server) handleSkillReadme(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	root, name := s.ProjectRoot(), r.URL.Query().Get("name")
	skillPath, cfg := lookupInstalledSkill(w, root, name)
	if cfg == nil {
		return
	}

	// Find SKILL.md (case-insensitive).
	readmePath := ""
	if entries, err := os.ReadDir(skillPath); err == nil {
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.EqualFold(entry.Name(), "SKILL.md") {
				readmePath = filepath.Join(skillPath, entry.Name())
				break
			}
		}
	}
	if readmePath == "" {
		jsonError(w, "Documentation not found (SKILL.md)", http.StatusNotFound)
		return
	}

	content, err := readFileNoSymlink(readmePath, maxSkillFileSize)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			jsonError(w, "Access denied", http.StatusForbidden)
		} else {
			jsonError(w, "Failed to read documentation", http.StatusInternalServerError)
		}
		return
	}

	// findSkillPath may have found a global skill. Never attribute it to
	// a same-named lock entry from the open project.
	globalDir, err := config.GetGlobalSkillsDir()
	global := err == nil && skillPath == realPath(filepath.Join(globalDir, name))
	var lock *config.LockFile
	if global {
		cfg, _ = config.LoadGlobalConfig()
		lock, _ = config.LoadGlobalLockFile()
	} else {
		lock = loadProjectLock(root)
	}
	jsonResponse(w, struct {
		Content string `json:"content"`
		repository.Provenance
	}{string(content), repository.InspectSource(skillPath, name, lock, cfg, global)})
}
