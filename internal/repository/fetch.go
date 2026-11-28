// Package repository manages skill repositories and sources.
package repository

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/skillhub"
	"github.com/yeasy/ask/internal/ui"
)

// FetchSkills returns a list of skills available in the given repository
func FetchSkills(repo config.Repo) ([]github.Repository, error) {
	switch repo.Type {
	case "topic":
		return github.SearchTopic(repo.URL, "")
	case "dir":
		// Prefer the local cache clone (no API rate limits, finds nested skills).
		skills, gitErr := FetchSkillsViaGit(repo)
		if gitErr == nil && len(skills) > 0 {
			return skills, nil
		}
		spec, err := RepoSpec(repo)
		if err != nil {
			return nil, err
		}
		if !spec.IsGitHub() {
			if gitErr != nil {
				return nil, gitErr
			}
			return skills, nil
		}
		apiSkills, apiErr := github.SearchDir(spec.Owner, spec.Repo, spec.Subdir)
		if apiErr != nil && gitErr != nil {
			return nil, fmt.Errorf("%w (git: %v)", apiErr, gitErr)
		}
		return apiSkills, apiErr
	case "registry":
		return FetchSkillsFromRegistry(repo.URL, "")
	case "skillhub":
		return FetchSkillsFromSkillHub("", "")
	default:
		return nil, fmt.Errorf("unknown repository type: %s", repo.Type)
	}
}

// FetchSkillsViaGit discovers skills in a "dir" repository from its clone in
// the local repository cache (~/.ask/repos), cloning or refreshing it first
// when missing or stale. Only one clone is made per repository, shared with
// `ask repo sync` and name resolution.
func FetchSkillsViaGit(repo config.Repo) ([]github.Repository, error) {
	if repo.Type != "dir" {
		return nil, fmt.Errorf("git fetch only supports 'dir' type repos")
	}
	spec, err := RepoSpec(repo)
	if err != nil {
		return nil, err
	}
	rc, err := cache.NewReposCache()
	if err != nil {
		return nil, err
	}
	name := CacheName(repo)
	if !rc.HasRepo(name) || (!config.IsOffline() && rc.IsStale(name, cacheStaleAfter)) {
		if config.IsOffline() {
			return nil, fmt.Errorf("repository %q is not cached and ask is offline; run `ask repo sync %s` when online", repo.Name, repo.Name)
		}
		ctx, cancel := context.WithTimeout(context.Background(), git.CloneTimeout)
		defer cancel()
		var creds *git.Credentials
		if repo.Private {
			creds = github.CredentialsFor(spec.Host)
		}
		url := spec.CloneURL()
		err := rc.CloneOrPullAuth(ctx, url, name, creds)
		if err != nil && creds == nil && git.IsAuthError(err) {
			if creds = github.CredentialsFor(spec.Host); creds != nil {
				err = rc.CloneOrPullAuth(ctx, url, name, creds)
			}
		}
		if err != nil {
			if !rc.HasRepo(name) {
				if git.IsAuthError(err) {
					return nil, fmt.Errorf("clone %s: %w (%s)", spec.CloneURL(), err, github.CredentialHint(spec.Host))
				}
				return nil, fmt.Errorf("clone %s: %w", spec.CloneURL(), err)
			}
			ui.Debug(fmt.Sprintf("refresh of %q failed, using cached copy: %v", name, err))
		} else if err := rc.MarkSynced(name, url); err != nil {
			ui.Debug(fmt.Sprintf("could not update repository index: %v", err))
		}
	}
	return ScanSkills(rc.RepoPath(name), spec.Subdir, spec.Owner, spec.Repo)
}

// ScanSkills scans a directory recursively for skills
func ScanSkills(baseDir, subPath, owner, repoName string) ([]github.Repository, error) {
	baseSearchPath := baseDir
	if subPath != "" {
		// Resolve symlinks and require the search root to stay inside baseDir.
		p, err := git.ContainedPath(baseDir, subPath)
		if err != nil {
			return nil, err
		}
		baseSearchPath = p
		if resolved, err := filepath.EvalSymlinks(baseDir); err == nil {
			baseDir = resolved
		}
	}

	// Helper to create a repository entry from a skill path
	createSkillRepo := func(fullPath string) (github.Repository, bool) {
		if !skill.FindSkillMD(fullPath) {
			return github.Repository{}, false
		}

		var desc string
		if meta, err := skill.ParseSkillMD(fullPath); err == nil && meta != nil {
			desc = meta.Description
		}

		// Rel path from baseDir (root of repo)
		relPathFromRoot, err := filepath.Rel(baseDir, fullPath)
		if err != nil {
			relPathFromRoot = ""
		}
		if relPathFromRoot == "." {
			relPathFromRoot = ""
		}
		// Normalize to forward slashes for URL-like install arguments
		relPathFromRoot = filepath.ToSlash(relPathFromRoot)

		installArg := fmt.Sprintf("%s/%s", owner, repoName)
		if relPathFromRoot != "" {
			installArg = fmt.Sprintf("%s/%s/%s", owner, repoName, relPathFromRoot)
		}

		// Skill name is the directory name
		name := filepath.Base(fullPath)
		// If base path is root, name might be repoName
		if fullPath == baseDir {
			name = repoName
		}

		return github.Repository{
			Name:        name,
			Description: desc,
			HTMLURL:     installArg,
			Path:        relPathFromRoot,
		}, true
	}

	// 1. Check if the root search path itself is a skill
	if repo, ok := createSkillRepo(baseSearchPath); ok {
		return []github.Repository{repo}, nil
	}

	// 2. If not, scan subdirectories recursively
	var findSkillsRecursive func(currentPath string, depth int) ([]github.Repository, error)
	findSkillsRecursive = func(currentPath string, depth int) ([]github.Repository, error) {
		if depth > 2 { // Max recursion depth
			return nil, nil
		}

		entries, err := os.ReadDir(currentPath)
		if err != nil {
			return nil, err
		}

		var foundSkills []github.Repository

		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}

			// Skip symlinks to prevent following links outside intended directory
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}

			// Skip hidden dirs (except .curated/.experimental if we want to be specific, but general skip is usually .git)
			if strings.HasPrefix(entry.Name(), ".") &&
				entry.Name() != ".curated" &&
				entry.Name() != ".experimental" {
				continue
			}

			fullPath := filepath.Join(currentPath, entry.Name())

			if repo, ok := createSkillRepo(fullPath); ok {
				foundSkills = append(foundSkills, repo)
			} else {
				// Not a skill, recurse if depth allows
				nestedSkills, err := findSkillsRecursive(fullPath, depth+1)
				if err == nil {
					foundSkills = append(foundSkills, nestedSkills...)
				}
			}
		}
		return foundSkills, nil
	}

	return findSkillsRecursive(baseSearchPath, 0)
}

// FetchSkillsFromSkillHub searches SkillHub and converts results to internal format
func FetchSkillsFromSkillHub(query string, _ string) ([]github.Repository, error) {
	client := skillhub.NewClient()
	skills, err := client.Search(query)
	if err != nil {
		return nil, err
	}

	var repos []github.Repository
	for _, s := range skills {
		desc := s.Description
		// Use slug as the install argument for now.
		// Install command needs to detect if it's a slug and resolve it.
		repo := github.Repository{
			Name:            s.Name,
			FullName:        s.Slug, // Storing slug in FullName for easier access
			Description:     desc,
			HTMLURL:         s.Slug, // Using Slug as the "URL" that install command receives
			StargazersCount: s.Stars,
			Source:          "skillhub",
		}
		repos = append(repos, repo)
	}
	return repos, nil
}
