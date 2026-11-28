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
	indexed := make(map[string]cache.RepoInfo)
	if rc, err := cache.NewReposCache(); err == nil {
		infos, _ := rc.LoadIndex() // the index may not exist yet
		for _, ri := range infos {
			indexed[ri.Name] = ri
		}
	}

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
		if ri, ok := indexed[repo.Name]; ok {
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
