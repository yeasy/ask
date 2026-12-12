package repository

import (
	"path/filepath"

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
