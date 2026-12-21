package repository

import (
	"os"
	"path/filepath"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
)

// CacheScope maps shared on-disk checkouts to this project's configured sources.
type CacheScope map[string]cachedSource

type cachedSource struct {
	alias, root, base, repoName string
}

// NewCacheScope limits discovery to configured folders in the shared cache.
func NewCacheScope(repos []config.Repo, index map[string]cache.RepoInfo) CacheScope {
	scope := make(CacheScope)
	root := cache.GetReposCacheDir()
	for _, repo := range repos {
		if repo.Type != "dir" {
			continue
		}
		spec, err := RepoSpec(repo)
		if err != nil {
			continue
		}
		dir := cache.RepoDirName(CacheName(repo))
		// A checkout remains browsable without index.json. When the origin
		// is recorded, reject stale clones from a different use of the alias.
		if origin := index[dir].URL; origin != "" && github.NormalizeRepoURL(origin) != spec.RepoKey() {
			continue
		}
		scope[dir] = cachedSource{alias: repo.Name, root: filepath.Join(root, dir), base: spec.Subdir, repoName: spec.Repo}
	}
	return scope
}

// Unsearched returns the repositories a local search did not cover: those
// that are not "dir" sources, not cached for this project, or cached too long
// ago. Querying the others again online could only repeat the local answer.
func (scope CacheScope) Unsearched(repos []config.Repo, index map[string]cache.RepoInfo) []config.Repo {
	var rest []config.Repo
	for _, repo := range repos {
		dir := cache.RepoDirName(CacheName(repo))
		source, cached := scope[dir]
		if repo.Type == "dir" && cached && source.alias == repo.Name && time.Since(index[dir].LastSyncedAt) <= cacheStaleAfter {
			if fi, err := os.Stat(source.root); err == nil && fi.IsDir() {
				continue
			}
		}
		rest = append(rest, repo)
	}
	return rest
}

// Skill returns a copy with the configured alias and a repository-relative
// path. Do not mutate the shared web search snapshot when switching projects.
func (scope CacheScope) Skill(e cache.SkillEntry) (cache.SkillEntry, string, bool) {
	source, ok := scope[e.RepoName]
	if !ok {
		return e, "", false
	}
	rel, err := filepath.Rel(source.root, e.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return e, "", false
	}
	if rel == "." {
		rel = ""
		e.Name = source.repoName
	}
	e.RepoName = source.alias
	rel = filepath.ToSlash(rel)
	return e, rel, underBase(rel, source.base)
}
