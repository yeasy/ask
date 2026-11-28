// Package skillhub provides an interface to search and interact with skill registries.
package skillhub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/config"
)

// defaultBaseURL is the SkillHub site; its JSON API lives under /api.
const defaultBaseURL = "https://www.skillhub.club"

const (
	// maxResponseBodySize is the maximum number of bytes read from HTTP responses.
	maxResponseBodySize = 2 * 1024 * 1024
	// defaultSearchLimit is the maximum number of results for quick search.
	defaultSearchLimit = "50"
	// httpClientTimeout is the timeout for HTTP client requests.
	httpClientTimeout = 30 * time.Second
)

// slugRe restricts slugs to the characters SkillHub uses.
var slugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,200}$`)

// ErrNotFound is returned when SkillHub has no skill with the given slug or name.
var ErrNotFound = errors.New("skill not found on SkillHub")

// Skill represents a skill from SkillHub search
type Skill struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Author      string   `json:"author"`
	Stars       int      `json:"github_stars"`
	Tags        []string `json:"tags"`
}

type searchResponse struct {
	Skills []Skill `json:"skills"`
}

// Detail is the structured record returned by GET /api/v1/skills/<slug>.
type Detail struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Author      string `json:"author"`
	Description string `json:"description"`
	Stars       int    `json:"github_stars"`
	RawRepoURL  string `json:"repo_url"`

	// RepoURL is the validated https://github.com/owner/repo URL (no fragment).
	RepoURL string `json:"-"`
	// PathHint is the URL fragment SkillHub appends to repo_url to identify the
	// skill inside the repository: the skill's directory with "/" replaced by
	// "-" (e.g. "skills-pdf" for skills/pdf). Empty means the repository root.
	PathHint string `json:"-"`
}

type detailResponse struct {
	Skill *Detail `json:"skill"`
}

// Client handles interaction with SkillHub
type Client struct {
	HTTPClient *http.Client
	BaseURL    string // override for testing; empty means the public SkillHub site
}

// NewClient creates a new SkillHub client
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{
			Timeout: httpClientTimeout,
		},
	}
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultBaseURL
}

func (c *Client) getJSON(rawURL string, v any) error {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ask-cli")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("contact SkillHub: %w", err)
	}
	limitedBody := io.LimitReader(resp.Body, maxResponseBodySize)
	defer func() {
		_, _ = io.Copy(io.Discard, limitedBody)
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SkillHub API returned status: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "json") {
		return fmt.Errorf("SkillHub API returned unexpected content type %q", ct)
	}
	if err := json.NewDecoder(limitedBody).Decode(v); err != nil {
		return fmt.Errorf("decode SkillHub response: %w", err)
	}
	return nil
}

// Search searches for skills on SkillHub
func (c *Client) Search(query string) ([]Skill, error) {
	if query == "" {
		query = "agent" // the quick-search API requires a non-empty query
	}
	if config.IsOffline() {
		return nil, fmt.Errorf("search is not available in offline mode")
	}

	u, err := url.Parse(c.base() + "/api/search/quick")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("limit", defaultSearchLimit)
	u.RawQuery = q.Encode()

	var result searchResponse
	if err := c.getJSON(u.String(), &result); err != nil {
		return nil, err
	}
	return result.Skills, nil
}

// Lookup fetches a skill's structured record by slug from the SkillHub API
// and validates the repository it points to.
func (c *Client) Lookup(slug string) (*Detail, error) {
	if config.IsOffline() {
		return nil, fmt.Errorf("skill resolution is not available in offline mode")
	}
	if !slugRe.MatchString(slug) {
		return nil, fmt.Errorf("invalid SkillHub slug %q", slug)
	}
	var resp detailResponse
	if err := c.getJSON(c.base()+"/api/v1/skills/"+url.PathEscape(slug), &resp); err != nil {
		return nil, err
	}
	if resp.Skill == nil {
		return nil, ErrNotFound
	}
	d := resp.Skill
	repoURL, hint, err := splitRepoURL(d.RawRepoURL)
	if err != nil {
		return nil, fmt.Errorf("SkillHub entry %q has an unusable repository URL: %w", slug, err)
	}
	d.RepoURL, d.PathHint = repoURL, hint
	return d, nil
}

// FindByName resolves a bare skill name: an exact slug match wins; otherwise
// the quick-search results must contain exactly one skill with that exact
// name. Multiple matches return an error listing the candidate slugs.
func (c *Client) FindByName(name string) (*Detail, error) {
	if slugRe.MatchString(name) {
		d, err := c.Lookup(name)
		if err == nil {
			return d, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	results, err := c.Search(name)
	if err != nil {
		return nil, err
	}
	var matches []Skill
	for _, s := range results {
		if strings.EqualFold(s.Name, name) || strings.EqualFold(s.Slug, name) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return c.Lookup(matches[0].Slug)
	default:
		var opts []string
		for i, m := range matches {
			if i == 8 {
				opts = append(opts, fmt.Sprintf("... and %d more", len(matches)-i))
				break
			}
			opts = append(opts, fmt.Sprintf("%s (by %s)", m.Slug, m.Author))
		}
		return nil, fmt.Errorf("%d SkillHub skills are named %q: %s; install one by its slug or by owner/repo/path", len(matches), name, strings.Join(opts, ", "))
	}
}

// Resolve returns the validated GitHub repository URL of a SkillHub slug.
func (c *Client) Resolve(slug string) (string, error) {
	d, err := c.Lookup(slug)
	if err != nil {
		return "", err
	}
	return d.RepoURL, nil
}

// splitRepoURL validates a SkillHub repo_url and separates its fragment.
func splitRepoURL(raw string) (repoURL, hint string, err error) {
	base, frag, _ := strings.Cut(raw, "#")
	if err := validateResolvedURL(base); err != nil {
		return "", "", err
	}
	if frag != "" && !slugRe.MatchString(frag) {
		return "", "", fmt.Errorf("invalid path fragment %q", frag)
	}
	return strings.TrimSuffix(strings.TrimSuffix(base, "/"), ".git"), frag, nil
}

// validateResolvedURL checks that a URL resolved from SkillHub is a valid GitHub repository URL.
// This prevents potential SSRF or supply-chain attacks if SkillHub returns unexpected URLs.
func validateResolvedURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "https" {
		return fmt.Errorf("URL must use HTTPS scheme, got %q", parsed.Scheme)
	}
	if parsed.Host != "github.com" {
		return fmt.Errorf("URL must be from github.com, got %q", parsed.Host)
	}
	if parsed.User != nil || parsed.RawQuery != "" {
		return fmt.Errorf("URL must not contain credentials or a query")
	}
	if strings.Contains(parsed.Path, "..") {
		return fmt.Errorf("URL path contains path traversal")
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("URL must be exactly https://github.com/owner/repo")
	}
	return nil
}
