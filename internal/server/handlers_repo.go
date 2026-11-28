package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
)

// RepoInfo represents a repository for API responses
type RepoInfo struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	URL   string `json:"url"`
	Stars int    `json:"stars"`
	// LastSynced is when `ask repo sync` last fetched the repository (from
	// the repository index); omitted when it was never synced.
	LastSynced *time.Time `json:"last_synced,omitempty"`
}

func (s *Server) handleRepos(w http.ResponseWriter, r *http.Request) {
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

	// Star counts and sync times come from the repository index written by
	// `ask repo sync`.
	indexed := loadRepoIndex()

	repos := make([]RepoInfo, 0, len(cfg.Repos))
	for _, repo := range cfg.Repos {
		displayURL := repo.URL
		if repo.Type != "topic" && !strings.HasPrefix(repo.URL, "https://") {
			// owner/repo[/path] shorthand -> its page on github.com
			if web := githubBrowseURL(repo.URL, repo.Type == "registry"); web != "" {
				displayURL = web
			} else if web := githubRepoWebURL(repo.URL); web != "" {
				displayURL = web
			}
		}
		info := RepoInfo{Name: repo.Name, Type: repo.Type, URL: displayURL}
		if ri, ok := indexed.lookup(repo.Name); ok {
			info.Stars = ri.Stars
			if !ri.LastSyncedAt.IsZero() {
				t := ri.LastSyncedAt.UTC()
				info.LastSynced = &t
			}
		}
		repos = append(repos, info)
	}

	jsonResponse(w, repos)
}

// repoIndex is the repository index written by `ask repo sync`, keyed by
// the entry name (the repository's on-disk cache directory name).
type repoIndex map[string]cache.RepoInfo

// loadRepoIndex reads the repository index; a missing or unreadable index
// yields an empty one (nothing has been synced yet).
func loadRepoIndex() repoIndex {
	idx := make(repoIndex)
	rc, err := cache.NewReposCache()
	if err != nil {
		return idx
	}
	infos, _ := rc.LoadIndex() // the index may not exist yet
	for _, ri := range infos {
		idx[ri.Name] = ri
	}
	return idx
}

// lookup finds the index entry of a configured repository. Entries are keyed
// by the sanitized cache directory name, which differs from the configured
// name when that contains "/" or "..".
func (idx repoIndex) lookup(name string) (cache.RepoInfo, bool) {
	if ri, ok := idx[name]; ok {
		return ri, true
	}
	ri, ok := idx[cache.RepoDirName(name)]
	return ri, ok
}

// isLiveRepo reports whether a repository type is queried live (registries
// and topic searches) rather than cloned into the cache by `ask repo sync`.
// Live repositories have nothing to sync, so they are never "unsynced".
func isLiveRepo(repoType string) bool {
	return repoType != "" && repoType != "dir"
}

// countSyncedRepos returns how many configured repositories have a recorded
// sync: cloned ("dir") repositories whose index entry carries a last-sync
// time. This is exactly the set the Repositories page shows with a
// "Last synced" time; leftover clones of repositories no longer in ask.yaml
// and live registries/searches are not counted.
func countSyncedRepos(repos []config.Repo, idx repoIndex) int {
	n := 0
	for _, repo := range repos {
		if isLiveRepo(repo.Type) {
			continue
		}
		if ri, ok := idx.lookup(repo.Name); ok && !ri.LastSyncedAt.IsZero() {
			n++
		}
	}
	return n
}

func (s *Server) handleRepoAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	var req struct {
		URL  string `json:"url"`
		Sync bool   `json:"sync"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	req.URL = strings.TrimSpace(req.URL)

	switch {
	case req.URL == "":
		jsonError(w, "Repository URL is required", http.StatusBadRequest)
		return
	case len(req.URL) > 2048:
		jsonError(w, "Repository URL too long", http.StatusBadRequest)
		return
	case strings.HasPrefix(req.URL, "-"), strings.ContainsAny(req.URL, " \t\r\n"):
		jsonError(w, "Invalid repository URL", http.StatusBadRequest)
		return
	case strings.HasPrefix(req.URL, "http://"):
		jsonError(w, "Repository URL must use HTTPS, not HTTP", http.StatusBadRequest)
		return
	}
	if !strings.HasPrefix(req.URL, "https://") {
		// owner/repo[/path] shorthand (e.g. "yeasy/awesome-agent-skills")
		if strings.Contains(req.URL, "..") {
			jsonError(w, "Invalid repository URL", http.StatusBadRequest)
			return
		}
		if _, ok := githubRepoSlug(req.URL); !ok {
			jsonError(w, "Repository URL must be an HTTPS URL or owner/repo format", http.StatusBadRequest)
			return
		}
	}

	args := []string{"repo", "add"}
	if req.Sync {
		args = append(args, "--sync")
	}
	args = append(args, "--", req.URL)

	extendWriteDeadline(w)
	_, err := runCLI(r, s.ProjectRoot(), args...)
	s.invalidateCaches()
	if err != nil {
		writeCLIError(w, "Failed to add repository", err)
		return
	}
	jsonResponse(w, map[string]string{
		"status":  "success",
		"message": fmt.Sprintf("Added repository %s", req.URL),
	})
}

func (s *Server) handleRepoRemove(w http.ResponseWriter, r *http.Request) {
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
		jsonError(w, "Invalid repository name", http.StatusBadRequest)
		return
	}

	extendWriteDeadline(w)
	_, err := runCLI(r, s.ProjectRoot(), "repo", "remove", "--", req.Name)
	s.invalidateCaches()
	if err != nil {
		writeCLIError(w, fmt.Sprintf("Failed to remove repository %s", req.Name), err)
		return
	}
	jsonResponse(w, map[string]string{
		"status":  "success",
		"message": fmt.Sprintf("Removed repository %s", req.Name),
	})
}

func (s *Server) handleRepoSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limitRequestBody(w, r)
	if !requireJSONContentType(w, r) {
		return
	}

	// Optional body {"name": "..."}; an empty body syncs everything.
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		jsonError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	args := []string{"repo", "sync"}
	if req.Name != "" {
		if err := validateSkillName(req.Name); err != nil {
			jsonError(w, "Invalid repository name", http.StatusBadRequest)
			return
		}
		args = append(args, "--", req.Name)
	}

	extendWriteDeadline(w)
	_, err := runCLI(r, s.ProjectRoot(), args...)
	s.invalidateCaches()
	if err != nil {
		label := "repositories"
		if req.Name != "" {
			label = req.Name
		}
		writeCLIError(w, fmt.Sprintf("Failed to sync %s", label), err)
		return
	}

	msg := "Repositories synced"
	if req.Name != "" {
		msg = fmt.Sprintf("Repository %s synced", req.Name)
	}
	jsonResponse(w, map[string]string{"status": "success", "message": msg})
}
