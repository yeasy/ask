// Package github interacts with the GitHub API to search and fetch repositories.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"golang.org/x/sync/errgroup"
)

const (
	// SkillTopic is the default topic to search for agent skills
	SkillTopic = "agent-skill"
	// APIURL is the GitHub API endpoint for searching repositories
	APIURL = "https://api.github.com/search/repositories"

	// httpTimeoutDefault is the default timeout for GitHub API requests
	httpTimeoutDefault = 10 * time.Second
	// httpTimeoutShort is a shorter timeout for non-critical requests like fetching descriptions
	httpTimeoutShort = 5 * time.Second
	// maxDescriptionReadBytes limits how much of SKILL.md we read for description extraction
	maxDescriptionReadBytes = 4096
	// maxResponseBodySize limits how much of an HTTP response body we read
	maxResponseBodySize = 5 * 1024 * 1024 // 5MB
	// maxSkillDepth bounds how deep below a search path skills are discovered.
	maxSkillDepth = 3
	// descriptionConcurrency bounds parallel SKILL.md downloads.
	descriptionConcurrency = 8

	// Cache lifetimes.
	ttlListing     = time.Hour
	ttlDescription = 24 * time.Hour
	ttlRepoDetails = 6 * time.Hour
	ttlNegative    = 10 * time.Minute
)

// Endpoints; variables so tests can point them at httptest servers.
var (
	apiBaseURL = "https://api.github.com"
	rawBaseURL = "https://raw.githubusercontent.com"
)

// safeRedirect strips the Authorization header on cross-host redirects to
// prevent token leakage if the server redirects to a different domain.
func safeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if len(via) > 0 && req.URL.Host != via[0].URL.Host {
		req.Header.Del("Authorization")
	}
	return nil
}

// Shared HTTP clients to enable connection reuse across requests
var (
	httpClientDefault = &http.Client{
		Timeout:       httpTimeoutDefault,
		CheckRedirect: safeRedirect,
	}
	httpClientShort = &http.Client{
		Timeout:       httpTimeoutShort,
		CheckRedirect: safeRedirect,
	}
)

// Global cache instance, protected by cacheMu for concurrent access
var (
	searchCache *cache.Cache
	cacheMu     sync.RWMutex
)

// isOffline returns whether the application is in offline mode.
// Delegates to config.IsOffline as the single source of truth.
func isOffline() bool {
	return config.IsOffline()
}

func init() {
	var err error
	searchCache, err = cache.New("", cache.DefaultTTL)
	if err != nil {
		// Cache is optional, continue without it
		searchCache = nil
	}
}

// cacheGet safely reads from the global cache under a read lock.
func cacheGet(key string, dest any) bool {
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	if searchCache == nil {
		return false
	}
	return searchCache.Get(key, dest)
}

// cacheSet safely writes to the global cache with an explicit lifetime.
func cacheSet(key string, value any, ttl time.Duration) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if searchCache != nil {
		if err := searchCache.SetWithTTL(key, value, ttl); err != nil {
			log.Printf("cache write failed for key %s: %v", key, err)
		}
	}
}

// SearchResult represents the response from GitHub search API
type SearchResult struct {
	TotalCount int          `json:"total_count"`
	Items      []Repository `json:"items"`
}

// Repository represents a GitHub repository structure
type Repository struct {
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	HTMLURL     string `json:"html_url"`
	// Path is the skill's directory relative to the repository root for
	// skills listed from a "dir" repository ("" = the repository root).
	Path            string    `json:"path,omitempty"`
	StargazersCount int       `json:"stargazers_count"`
	CloneURL        string    `json:"clone_url"`
	DefaultBranch   string    `json:"default_branch,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
	Source          string    `json:"-"` // Source name (e.g., "community", "anthropics")
	Owner           struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// RateLimitError is returned when GitHub refuses a request because the API
// rate limit is exhausted.
type RateLimitError struct {
	Reset         time.Time
	Authenticated bool
}

func (e *RateLimitError) Error() string {
	when := ""
	if !e.Reset.IsZero() {
		when = fmt.Sprintf(" (resets at %s)", e.Reset.Local().Format("15:04"))
	}
	if e.Authenticated {
		return "GitHub API rate limit exceeded for your token" + when + "; wait for the reset or run `ask repo sync` to use the local cache"
	}
	return "GitHub API rate limit exceeded; set GITHUB_TOKEN or run `gh auth login`" + when
}

// APIError is a non-success response from the GitHub API.
type APIError struct {
	Status int
	URL    string
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusNotFound:
		return "not found on GitHub (if the repository is private, set GITHUB_TOKEN or run `gh auth login`)"
	case http.StatusUnauthorized:
		return "GitHub rejected the credentials (check GITHUB_TOKEN or run `gh auth login` again)"
	default:
		return fmt.Sprintf("GitHub API returned status %d", e.Status)
	}
}

// IsNotFound reports whether err is a GitHub 404.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// get performs an authenticated GET and returns the (size-limited) body.
func get(ctx context.Context, client *http.Client, rawURL, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	token := Token(DefaultHost)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "ask-cli")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	limited := io.LimitReader(resp.Body, limit)
	defer func() {
		_, _ = io.Copy(io.Discard, limited)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if rl := rateLimitFrom(resp, token != ""); rl != nil {
			return nil, rl
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &APIError{Status: resp.StatusCode, URL: rawURL}
	}
	return io.ReadAll(limited)
}

// rateLimitFrom inspects a 403/429 response for rate limiting.
func rateLimitFrom(resp *http.Response, authenticated bool) *RateLimitError {
	remaining := resp.Header.Get("X-RateLimit-Remaining")
	retryAfter := resp.Header.Get("Retry-After")
	if remaining != "0" && retryAfter == "" && resp.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	e := &RateLimitError{Authenticated: authenticated}
	if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && reset > 0 {
		e.Reset = time.Unix(reset, 0)
	} else if secs, err := strconv.Atoi(retryAfter); err == nil {
		e.Reset = time.Now().Add(time.Duration(secs) * time.Second)
	}
	return e
}

func getJSON(ctx context.Context, client *http.Client, rawURL string, v any) error {
	body, err := get(ctx, client, rawURL, "", maxResponseBodySize)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// SearchTopic searches GitHub for repositories with a specific topic and keyword
func SearchTopic(topic, keyword string) ([]Repository, error) {
	cacheKey := fmt.Sprintf("topic:%s:%s", topic, keyword)

	var cached []Repository
	if cacheGet(cacheKey, &cached) {
		return cached, nil
	}
	if isOffline() {
		return nil, fmt.Errorf("offline mode: data not found in cache")
	}

	params := url.Values{}
	params.Add("q", strings.TrimSpace(fmt.Sprintf("topic:%s %s", topic, keyword)))
	params.Add("sort", "stars")
	params.Add("order", "desc")

	ctx, cancel := context.WithTimeout(context.Background(), httpTimeoutDefault)
	defer cancel()
	var result SearchResult
	if err := getJSON(ctx, httpClientDefault, apiBaseURL+"/search/repositories?"+params.Encode(), &result); err != nil {
		return nil, err
	}
	cacheSet(cacheKey, result.Items, ttlListing)
	return result.Items, nil
}

// treeResponse is the git trees API payload.
type treeResponse struct {
	Tree []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"tree"`
	Truncated bool `json:"truncated"`
}

// ListSkillDirs returns the repository-relative directories that contain a
// SKILL.md file, using a single git-trees API call. ref may be empty (default
// branch). The result is sorted.
func ListSkillDirs(ctx context.Context, owner, repo, ref string) ([]string, error) {
	return ListSkillDirsUnder(ctx, owner, repo, ref, "")
}

// ListSkillDirsUnder asks for the Git tree at ref:subdir, so unrelated files
// in a large repository cannot truncate the listing. Returned paths are still
// relative to the repository root, including subdir itself if it is a skill.
func ListSkillDirsUnder(ctx context.Context, owner, repo, ref, subdir string) ([]string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if subdir != "" {
		ref += ":" + subdir
	}
	cacheKey := fmt.Sprintf("tree:%s/%s@%s", owner, repo, ref)
	var cached []string
	if cacheGet(cacheKey, &cached) {
		return cached, nil
	}
	if isOffline() {
		return nil, fmt.Errorf("offline mode: repository listing for %s/%s not cached", owner, repo)
	}
	apiURL := fmt.Sprintf("%s/repos/%s/%s/git/trees/%s?recursive=1", apiBaseURL,
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(ref))
	var tr treeResponse
	if err := getJSON(ctx, httpClientDefault, apiURL, &tr); err != nil {
		return nil, fmt.Errorf("list %s/%s: %w", owner, repo, err)
	}
	if tr.Truncated {
		return nil, fmt.Errorf("list %s/%s: repository tree too large for the GitHub API; run `ask repo sync` to index it locally", owner, repo)
	}
	dirs := []string{}
	for _, e := range tr.Tree {
		if e.Type != "blob" || !strings.EqualFold(path.Base(e.Path), "SKILL.md") {
			continue
		}
		d := path.Dir(path.Join(subdir, e.Path))
		if d == "." {
			d = ""
		}
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	cacheSet(cacheKey, dirs, ttlListing)
	return dirs, nil
}

// SearchDir lists the skills (directories containing SKILL.md) below path in
// a GitHub repository. It costs one trees API call plus one repository call;
// descriptions are fetched from raw.githubusercontent.com (not rate limited)
// in parallel and cached.
func SearchDir(owner, repo, dirPath string) ([]Repository, error) {
	dirPath = strings.Trim(dirPath, "/")
	cacheKey := fmt.Sprintf("dir2:%s/%s/%s", owner, repo, dirPath)
	var cached []Repository
	if cacheGet(cacheKey, &cached) {
		return cached, nil
	}
	if isOffline() {
		return nil, fmt.Errorf("offline mode: data not found in cache")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	all, err := ListSkillDirsUnder(ctx, owner, repo, "", dirPath)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, d := range all {
		rel := strings.TrimPrefix(strings.TrimPrefix(d, dirPath), "/")
		if rel != "" && strings.Count(rel, "/") >= maxSkillDepth {
			continue
		}
		dirs = append(dirs, d)
	}

	stars := 0
	if details, err := FetchRepoDetails(owner, repo); err == nil && details != nil {
		stars = details.StargazersCount
	}

	skills := make([]Repository, len(dirs))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(descriptionConcurrency)
	for i, d := range dirs {
		g.Go(func() error {
			desc := fetchSkillDescription(gctx, owner, repo, d)
			if desc == "" {
				desc = "Skill from " + owner + "/" + repo
			}
			name := path.Base(d)
			if d == "" {
				name = repo
			}
			spec := owner + "/" + repo
			if d != "" {
				spec += "/" + d
			}
			skills[i] = Repository{
				Name:            name,
				FullName:        spec,
				Description:     desc,
				HTMLURL:         spec, // install argument
				Path:            d,
				StargazersCount: stars,
				CloneURL:        fmt.Sprintf("https://github.com/%s/%s.git", owner, repo),
			}
			return nil
		})
	}
	_ = g.Wait()

	cacheSet(cacheKey, skills, ttlListing)
	return skills, nil
}

// fetchSkillDescription fetches the description from a skill's SKILL.md file.
// Results (including "no description") are cached.
func fetchSkillDescription(ctx context.Context, owner, repo, skillPath string) string {
	cacheKey := fmt.Sprintf("skill-desc2:%s/%s/%s", owner, repo, skillPath)
	var cached string
	if cacheGet(cacheKey, &cached) {
		return cached
	}
	p := "SKILL.md"
	if skillPath != "" {
		p = skillPath + "/SKILL.md"
	}
	rawURL := fmt.Sprintf("%s/%s/%s/HEAD/%s", rawBaseURL, url.PathEscape(owner), url.PathEscape(repo), escapePathSegments(p))
	body, err := get(ctx, httpClientShort, rawURL, "text/plain", maxDescriptionReadBytes)
	if err != nil {
		var rl *RateLimitError
		if !errors.As(err, &rl) && IsNotFound(err) {
			cacheSet(cacheKey, "", ttlNegative)
		}
		return ""
	}
	desc := parseDescriptionFromSkillMD(string(body))
	ttl := ttlDescription
	if desc == "" {
		ttl = ttlNegative
	}
	cacheSet(cacheKey, desc, ttl)
	return desc
}

// parseDescriptionFromSkillMD extracts description from SKILL.md content
func parseDescriptionFromSkillMD(content string) string {
	lines := splitLines(content)

	// Check for YAML frontmatter
	if len(lines) > 0 && lines[0] == "---" {
		inFrontmatter := true
		for i := 1; i < len(lines) && inFrontmatter; i++ {
			line := lines[i]
			if line == "---" {
				inFrontmatter = false
				continue
			}
			if strings.HasPrefix(line, "description:") {
				desc := trimQuotes(strings.TrimPrefix(line, "description:"))
				if desc != "" {
					return truncate(desc, 60)
				}
			}
		}
	}

	// If no frontmatter description, look for first non-empty non-heading line
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line == "---" {
			continue
		}
		if line[0] == '#' {
			continue // Skip headings
		}
		return truncate(line, 60)
	}

	return ""
}

// splitLines splits a string into lines by newline character.
func splitLines(s string) []string {
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func trimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

// escapePathSegments escapes each segment of a URL path individually,
// preserving '/' as path delimiters.
func escapePathSegments(p string) string {
	segments := strings.Split(p, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/")
}

func truncate(s string, maxLen int) string {
	if maxLen < 4 {
		maxLen = 4
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-3]) + "..."
}

// RepoInfo holds enriched repository metadata for scoring
type RepoInfo struct {
	Stars      int
	Forks      int
	IsOrg      bool
	HasLicense bool
	OwnerAge   int // years since account creation
}

// Client provides GitHub API access
type Client struct {
	httpClient *http.Client
}

// NewClient creates a new GitHub API client
func NewClient() *Client {
	return &Client{httpClient: httpClientDefault}
}

// GetRepoInfo fetches enriched repository metadata for trust scoring
func (c *Client) GetRepoInfo(owner, repo string) (*RepoInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeoutDefault)
	defer cancel()
	var raw struct {
		Stars   int `json:"stargazers_count"`
		Forks   int `json:"forks_count"`
		License *struct {
			Key string `json:"key"`
		} `json:"license"`
		Owner struct {
			Type string `json:"type"`
		} `json:"owner"`
	}
	apiURL := fmt.Sprintf("%s/repos/%s/%s", apiBaseURL, url.PathEscape(owner), url.PathEscape(repo))
	if err := getJSON(ctx, c.httpClient, apiURL, &raw); err != nil {
		return nil, err
	}

	info := &RepoInfo{
		Stars:      raw.Stars,
		Forks:      raw.Forks,
		IsOrg:      raw.Owner.Type == "Organization",
		HasLicense: raw.License != nil && raw.License.Key != "",
	}
	// Owner created_at is not included in repo response; fetch owner separately
	ownerAge, _ := c.fetchOwnerAge(ctx, owner)
	info.OwnerAge = ownerAge
	return info, nil
}

// fetchOwnerAge returns the age of a GitHub account in years
func (c *Client) fetchOwnerAge(ctx context.Context, owner string) (int, error) {
	var user struct {
		CreatedAt time.Time `json:"created_at"`
	}
	if err := getJSON(ctx, c.httpClient, fmt.Sprintf("%s/users/%s", apiBaseURL, url.PathEscape(owner)), &user); err != nil {
		return 0, err
	}
	return int(time.Since(user.CreatedAt).Hours() / 8760), nil
}

// FetchRepoDetails fetches details of a GitHub repository including star count.
// Results are cached for several hours.
func FetchRepoDetails(owner, repo string) (*Repository, error) {
	cacheKey := fmt.Sprintf("repo:%s/%s", strings.ToLower(owner), strings.ToLower(repo))
	var cached Repository
	if cacheGet(cacheKey, &cached) {
		return &cached, nil
	}
	if isOffline() {
		return nil, fmt.Errorf("offline mode: repository details not cached")
	}
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeoutDefault)
	defer cancel()
	var repoInfo Repository
	apiURL := fmt.Sprintf("%s/repos/%s/%s", apiBaseURL, url.PathEscape(owner), url.PathEscape(repo))
	if err := getJSON(ctx, httpClientDefault, apiURL, &repoInfo); err != nil {
		return nil, err
	}
	cacheSet(cacheKey, repoInfo, ttlRepoDetails)
	return &repoInfo, nil
}
