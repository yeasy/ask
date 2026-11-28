package server

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/ask/internal/cache"
)

// localIndexTTL bounds how long the in-memory view of the repository cache is
// reused. Mutating endpoints (sync, add/remove repo, cache clear) invalidate
// it immediately; the TTL only covers changes made outside the server, such
// as running `ask repo sync` in a terminal.
const localIndexTTL = 2 * time.Minute

// localIndex is an in-memory snapshot of every skill found in the synced
// repository cache (~/.ask/repos). Walking every cached repository and
// parsing every SKILL.md on each search keystroke is expensive; the snapshot
// lets searches filter in memory instead.
type localIndex struct {
	mu       sync.Mutex
	loadedAt time.Time
	skills   []cache.SkillEntry
	repos    map[string]cache.RepoInfo
	err      error

	// load is overridable in tests.
	load func() ([]cache.SkillEntry, map[string]cache.RepoInfo, error)
}

func loadLocalIndex() ([]cache.SkillEntry, map[string]cache.RepoInfo, error) {
	rc, err := cache.NewReposCache()
	if err != nil {
		return nil, nil, err
	}
	repos := make(map[string]cache.RepoInfo)
	if infos, err := rc.LoadIndex(); err == nil {
		for _, info := range infos {
			repos[info.Name] = info
		}
	}
	skills, err := rc.SearchSkills("")
	if err != nil {
		return nil, repos, err
	}
	sort.SliceStable(skills, func(i, j int) bool {
		if skills[i].RepoName != skills[j].RepoName {
			return skills[i].RepoName < skills[j].RepoName
		}
		return skills[i].Name < skills[j].Name
	})
	return skills, repos, nil
}

// snapshot returns the cached skills and repository metadata, reloading them
// if the snapshot is missing or older than localIndexTTL.
func (li *localIndex) snapshot() ([]cache.SkillEntry, map[string]cache.RepoInfo, error) {
	li.mu.Lock()
	defer li.mu.Unlock()
	if li.loadedAt.IsZero() || time.Since(li.loadedAt) > localIndexTTL {
		load := li.load
		if load == nil {
			load = loadLocalIndex
		}
		li.skills, li.repos, li.err = load()
		li.loadedAt = time.Now()
	}
	return li.skills, li.repos, li.err
}

// invalidate drops the snapshot so the next search reloads it.
func (li *localIndex) invalidate() {
	li.mu.Lock()
	li.loadedAt = time.Time{}
	li.skills, li.repos, li.err = nil, nil, nil
	li.mu.Unlock()
}

// matchSkill reports whether a cached skill matches a keyword and an optional
// repository filter (both case-insensitive), mirroring ReposCache.SearchSkills.
func matchSkill(e cache.SkillEntry, keyword, repo string) bool {
	if repo != "" && !strings.EqualFold(e.RepoName, repo) {
		return false
	}
	if keyword == "" {
		return true
	}
	kw := strings.ToLower(keyword)
	return strings.Contains(strings.ToLower(e.Name), kw) ||
		strings.Contains(strings.ToLower(e.Description), kw)
}

// invalidateCaches drops every in-memory cache held by the server.
func (s *Server) invalidateCaches() {
	s.index.invalidate()
}
