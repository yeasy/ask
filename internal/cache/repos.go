package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/skill"
)

// ReposCache manages local git repository cache for skill discovery
type ReposCache struct {
	baseDir string
}

// RepoInfo represents cached repository metadata
type RepoInfo struct {
	Name         string    `json:"name"`
	URL          string    `json:"url"`
	LocalPath    string    `json:"local_path"`
	UpdatedAt    time.Time `json:"updated_at"`
	LastSyncedAt time.Time `json:"last_synced_at"`
	Stars        int       `json:"stars"`
}

// SkillEntry represents a skill found in local cache
type SkillEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	RepoName    string `json:"repo_name"`
}

// NewReposCache creates a new repos cache instance
func NewReposCache() (*ReposCache, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home dir: %w", err)
	}
	baseDir := filepath.Join(homeDir, ".ask", "repos")

	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create repos cache dir: %w", err)
	}

	return &ReposCache{baseDir: baseDir}, nil
}

// NewReposCacheAt returns a cache rooted at dir (used by tests and tools).
func NewReposCacheAt(dir string) (*ReposCache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create repos cache dir: %w", err)
	}
	return &ReposCache{baseDir: dir}, nil
}

// GetReposCacheDir returns the repos cache directory path
func GetReposCacheDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".ask", "repos")
	}
	return filepath.Join(homeDir, ".ask", "repos")
}

// HasRepo checks if a repository is cached locally.
// Uses Lstat to avoid following symlinks.
func (c *ReposCache) HasRepo(repoName string) bool {
	repoPath := filepath.Join(c.baseDir, sanitizeRepoName(repoName))
	fi, err := os.Lstat(repoPath)
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink == 0
}

// MarkSynced records a successful sync of one repository in the index
// (URL and last-sync time), preserving all other entries.
func (c *ReposCache) MarkSynced(repoName, repoURL string) error {
	return c.SaveIndexWithStars(nil, map[string]string{repoName: repoURL}, map[string]bool{repoName: true})
}

// IsStale checks if a repository's cache is older than the ttl
func (c *ReposCache) IsStale(repoName string, ttl time.Duration) bool {
	infos, err := c.LoadIndex()
	if err != nil {
		return true
	}
	name := sanitizeRepoName(repoName)
	for _, info := range infos {
		if info.Name == repoName || info.Name == name {
			return time.Since(info.LastSyncedAt) > ttl
		}
	}
	return true
}

// cacheLockTimeout bounds how long a sync waits for another process that is
// updating the same cached repository.
const cacheLockTimeout = 5 * time.Minute

// RepoDirName returns the directory name used for a cached repository,
// so callers that only know the cache root can locate a repo's checkout.
func RepoDirName(repoName string) string {
	return sanitizeRepoName(repoName)
}

// RepoPath returns the on-disk path of a cached repository.
func (c *ReposCache) RepoPath(repoName string) string {
	return filepath.Join(c.baseDir, sanitizeRepoName(repoName))
}

func (c *ReposCache) lockPath(name string) string {
	return filepath.Join(c.baseDir, ".locks", name+".lock")
}

// indexPatterns limits cached checkouts to the files discovery reads. Some
// sources are applications whose full tree exceeds 1 GB; installs always
// fetch the skill they need, never read it from this cache.
var indexPatterns = []string{"[Ss][Kk][Ii][Ll][Ll].[Mm][Dd]"}

// CloneOrPull clones a repo if not cached, or updates it to the remote's
// default branch head. It is safe against concurrent ask processes (per-repo
// file lock) and against interruption: new clones are made in a temporary
// directory and renamed into place, and a cached copy that cannot be updated
// (corrupt, partial, or pointing at a different URL) is re-cloned.
func (c *ReposCache) CloneOrPull(ctx context.Context, repoURL, repoName string) error {
	return c.CloneOrPullAuth(ctx, repoURL, repoName, nil)
}

// CloneOrPullAuth is CloneOrPull with optional credentials for private repositories.
func (c *ReposCache) CloneOrPullAuth(ctx context.Context, repoURL, repoName string, creds *git.Credentials) error {
	if err := git.ValidateRemoteURL(repoURL); err != nil {
		return fmt.Errorf("repository URL must use HTTPS: %w", err)
	}
	name := sanitizeRepoName(repoName)
	lockCtx, cancel := context.WithTimeout(ctx, cacheLockTimeout)
	defer cancel()
	unlock, err := filesystem.Lock(lockCtx, c.lockPath(name))
	if err != nil {
		return err
	}
	defer unlock()

	repoPath := filepath.Join(c.baseDir, name)
	if fi, err := os.Lstat(repoPath); err == nil {
		if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			err := updateCachedRepo(ctx, repoPath, repoURL, creds)
			if err == nil {
				return nil
			}
			if ctx.Err() != nil {
				return err
			}
		}
		// Unusable cache entry: fall through and replace it with a fresh clone.
	}
	return c.freshClone(ctx, repoURL, name, creds)
}

// updateCachedRepo moves a shallow cached clone to the remote HEAD.
// `pull --ff-only` cannot be used: an older shallow commit is not an
// ancestor of a newly fetched shallow commit, so the merge would be refused.
func updateCachedRepo(ctx context.Context, repoPath, repoURL string, creds *git.Credentials) error {
	origin, err := git.Run(ctx, repoPath, nil, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	if strings.TrimSpace(origin) != repoURL {
		return fmt.Errorf("cached repository points at %s, not %s", strings.TrimSpace(origin), repoURL)
	}
	if !git.HasPatterns(ctx, repoPath, indexPatterns) {
		return errors.New("cached repository is a full checkout from an older release")
	}
	if _, err := git.Run(ctx, repoPath, creds, "fetch", "--quiet", "--no-tags", "--depth", "1", "origin", "HEAD"); err != nil {
		return err
	}
	if _, err := git.Run(ctx, repoPath, creds, "reset", "--quiet", "--hard", "FETCH_HEAD"); err != nil {
		return err
	}
	_, err = git.Run(ctx, repoPath, nil, "clean", "-qffdx")
	return err
}

// freshClone clones into a temporary sibling directory and atomically swaps
// it into place, so an interrupted clone never leaves a partial cache entry.
func (c *ReposCache) freshClone(ctx context.Context, repoURL, name string, creds *git.Credentials) error {
	tmp, err := os.MkdirTemp(c.baseDir, ".tmp-"+name+"-")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := git.Fetch(ctx, git.FetchOptions{URL: repoURL, Dest: tmp, Auth: creds, Patterns: indexPatterns}); err != nil {
		return fmt.Errorf("clone %s: %w", repoURL, err)
	}
	return filesystem.ReplaceDir(tmp, filepath.Join(c.baseDir, name))
}

// ListSkills lists all skills in a cached repo
func (c *ReposCache) ListSkills(repoName string) ([]SkillEntry, error) {
	repoPath := filepath.Join(c.baseDir, sanitizeRepoName(repoName))
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("repo %s not cached", repoName)
	}

	var skills []SkillEntry

	// Walk the repo looking for SKILL.md files
	err := filepath.WalkDir(repoPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// Skip permission errors but continue walking
			if os.IsPermission(err) {
				return nil
			}
			return err
		}
		// Skip symlinks to prevent following links outside intended directory
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		// Skip .git directory
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		// Look for SKILL.md
		if !d.IsDir() && strings.ToUpper(d.Name()) == "SKILL.MD" {
			skillDir := filepath.Dir(path)
			skillName := filepath.Base(skillDir)

			// Try to extract description from SKILL.md
			description := extractDescription(path)

			skills = append(skills, SkillEntry{
				Name:        skillName,
				Description: description,
				Path:        skillDir,
				RepoName:    repoName,
			})
		}
		return nil
	})

	return skills, err
}

// SearchSkills searches for skills matching keyword in all cached repos
func (c *ReposCache) SearchSkills(keyword string) ([]SkillEntry, error) {
	keyword = strings.ToLower(keyword)
	var results []SkillEntry

	// List all cached repos
	entries, err := os.ReadDir(c.baseDir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}

		skills, err := c.ListSkills(entry.Name())
		if err != nil {
			continue
		}

		for _, skill := range skills {
			if strings.Contains(strings.ToLower(skill.Name), keyword) ||
				strings.Contains(strings.ToLower(skill.Description), keyword) {
				results = append(results, skill)
			}
		}
	}

	return results, nil
}

// DirName returns the on-disk directory name used for a configured repository
// name (e.g. "owner/repo" -> "owner-repo").
func DirName(repoName string) string { return sanitizeRepoName(repoName) }

// GetCachedRepos returns list of cached repo names
func (c *ReposCache) GetCachedRepos() []string {
	var repos []string
	entries, err := os.ReadDir(c.baseDir)
	if err != nil {
		return repos
	}
	for _, entry := range entries {
		// Skip internal entries (.locks, in-progress .tmp-* clones).
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			repos = append(repos, entry.Name())
		}
	}
	return repos
}

// sanitizeRepoName converts owner/repo to owner-repo for filesystem
func sanitizeRepoName(name string) string {
	name = strings.ReplaceAll(name, "/", "-")
	name = strings.ReplaceAll(name, "\\", "-")
	name = strings.ReplaceAll(name, "..", "_")
	name = strings.TrimLeft(name, ".-")
	if name == "" {
		name = "_"
	}
	return name
}

// sanitizeMapKeys re-keys a map from configured repo names to the sanitized,
// on-disk directory names used by GetCachedRepos, so index lookups line up.
// Without this, a repo whose configured name contains "/", "\\" or ".." would
// never match its directory entry and lose its URL/stars/sync time.
func sanitizeMapKeys[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[sanitizeRepoName(k)] = v
	}
	return out
}

// maxFrontmatterRead bounds how much of a SKILL.md is read to extract its
// description: the frontmatter is at the top, so large files (long skill
// bodies) are handled without reading them whole.
const maxFrontmatterRead = 64 << 10

// extractDescription reads the frontmatter of a SKILL.md and returns its
// description, using the same YAML parser as installed skills (so folded
// ">" and literal "|" block scalars, quoting, CRLF and a BOM all work).
// Opens the file then stats via the fd to avoid TOCTOU between check and
// read. It returns "" when there is no frontmatter or it cannot be parsed.
func extractDescription(skillMDPath string) string {
	f, err := os.Open(skillMDPath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFrontmatterRead))
	if err != nil {
		return ""
	}
	meta, err := skill.ParseFrontmatter(data)
	if err != nil || meta == nil {
		return ""
	}
	return strings.Join(strings.Fields(meta.Description), " ")
}

// SaveIndexWithStars saves the current repo index to disk with star counts and URLs.
//
// synced holds the set of repos that were synced this run (keyed the same as the
// on-disk repo directory names). Their LastSyncedAt is advanced to now regardless
// of star count, so a genuinely 0-star repo — or one whose star fetch failed — is
// not left permanently stale. A repo present in starCounts is also treated as
// synced, since a fresh star count can only come from a successful sync.
func (c *ReposCache) SaveIndexWithStars(starCounts map[string]int, urls map[string]string, synced map[string]bool) error {
	lockCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	unlock, err := filesystem.Lock(lockCtx, c.lockPath("index"))
	if err != nil {
		return err
	}
	defer unlock()

	indexPath := filepath.Join(c.baseDir, "index.json")
	repos := c.GetCachedRepos()

	// Callers key these maps by the configured repo name; the on-disk repo dirs
	// (and thus GetCachedRepos) use sanitized names. Normalize so lookups align.
	starCounts = sanitizeMapKeys(starCounts)
	urls = sanitizeMapKeys(urls)
	synced = sanitizeMapKeys(synced)

	// Load existing index to preserve stars, URLs, and sync times for repos not synced in this run
	existingStars := make(map[string]int)
	existingURLs := make(map[string]string)
	existingSyncTimes := make(map[string]time.Time)
	existingInfos, _ := c.LoadIndex()
	for _, info := range existingInfos {
		existingStars[info.Name] = info.Stars
		existingURLs[info.Name] = info.URL
		existingSyncTimes[info.Name] = info.LastSyncedAt
	}

	var repoInfos []RepoInfo
	for _, repo := range repos {
		repoPath := filepath.Join(c.baseDir, repo)
		info, err := os.Stat(repoPath)
		if err != nil {
			continue
		}

		// Advance LastSyncedAt for any repo synced this run, independent of its
		// star count. A repo carrying a fresh star count was necessarily synced.
		stars := 0
		lastSyncedAt := existingSyncTimes[repo]
		_, freshStars := starCounts[repo]
		if (synced != nil && synced[repo]) || freshStars {
			lastSyncedAt = time.Now()
		}

		// Use the fresh star count when we have one, otherwise keep the existing
		// value so a transient star-fetch failure does not wipe a known count.
		if freshStars {
			stars = starCounts[repo]
		} else if existingCount, ok := existingStars[repo]; ok {
			stars = existingCount
		}

		// Use new URL if provided, otherwise use existing
		url := ""
		if urls != nil {
			if u, ok := urls[repo]; ok {
				url = u
			} else if existingURL, ok := existingURLs[repo]; ok {
				url = existingURL
			}
		} else if existingURL, ok := existingURLs[repo]; ok {
			url = existingURL
		}

		repoInfos = append(repoInfos, RepoInfo{
			Name:         repo,
			URL:          url,
			LocalPath:    repoPath,
			UpdatedAt:    info.ModTime(),
			LastSyncedAt: lastSyncedAt,
			Stars:        stars,
		})
	}

	data, err := json.MarshalIndent(repoInfos, "", "  ")
	if err != nil {
		return err
	}
	return filesystem.AtomicWriteFile(indexPath, data, 0600)
}

// maxIndexFileSize limits the index file size to prevent OOM on malformed files
const maxIndexFileSize = 5 * 1024 * 1024 // 5MB

// LoadIndex loads the repo index from disk.
// Uses Lstat pre-check for symlinks, then open-then-fstat for size validation.
func (c *ReposCache) LoadIndex() ([]RepoInfo, error) {
	indexPath := filepath.Join(c.baseDir, "index.json")
	// Pre-check for symlinks (Lstat does not follow symlinks)
	linfo, err := os.Lstat(indexPath)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", indexPath)
	}

	f, err := os.Open(indexPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", indexPath)
	}
	if info.Size() > maxIndexFileSize {
		return nil, fmt.Errorf("index file too large: %d bytes (max %d)", info.Size(), maxIndexFileSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxIndexFileSize))
	if err != nil {
		return nil, err
	}
	var repoInfos []RepoInfo
	if err := json.Unmarshal(data, &repoInfos); err != nil {
		return nil, err
	}
	return repoInfos, nil
}
