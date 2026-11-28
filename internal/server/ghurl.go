package server

import (
	"strings"
)

// githubRepoSlug extracts the canonical "owner/repo" slug from the many ways a
// GitHub repository can be referenced in ASK configuration, lock files and git
// remotes:
//
//	owner/repo, owner/repo/sub/path        (ASK shorthand)
//	github.com/owner/repo
//	https://github.com/owner/repo(.git)    (also http://, www.github.com)
//	https://github.com/owner/repo/tree/main/skills/x
//	git@github.com:owner/repo.git
//	ssh://git@github.com/owner/repo.git
//
// It returns false for anything that is not a GitHub reference (for example a
// GitLab URL or a free-form topic query).
func githubRepoSlug(ref string) (string, bool) {
	s := strings.TrimSpace(ref)
	if s == "" {
		return "", false
	}

	var rest string
	switch {
	case strings.HasPrefix(s, "git@"):
		host, path, ok := strings.Cut(strings.TrimPrefix(s, "git@"), ":")
		if !ok || !isGitHubHost(host) {
			return "", false
		}
		rest = path
	case strings.Contains(s, "://"):
		scheme, after, _ := strings.Cut(s, "://")
		switch strings.ToLower(scheme) {
		case "https", "http", "ssh", "git":
		default:
			return "", false
		}
		// Drop optional userinfo (e.g. ssh://git@github.com/...).
		hostPart, path, _ := strings.Cut(after, "/")
		if i := strings.LastIndex(hostPart, "@"); i >= 0 {
			hostPart = hostPart[i+1:]
		}
		if !isGitHubHost(hostPart) {
			return "", false
		}
		rest = path
	default:
		lower := strings.ToLower(s)
		switch {
		case strings.HasPrefix(lower, "github.com/"):
			rest = s[len("github.com/"):]
		case strings.HasPrefix(lower, "www.github.com/"):
			rest = s[len("www.github.com/"):]
		default:
			rest = s // owner/repo[/path] shorthand
		}
	}

	// Strip query strings and fragments.
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 {
		return "", false
	}
	owner := parts[0]
	repo := strings.TrimSuffix(parts[1], ".git")
	if !isSlugSegment(owner) || !isSlugSegment(repo) {
		return "", false
	}
	return owner + "/" + repo, true
}

// githubRepoWebURL returns the https://github.com/owner/repo URL for a GitHub
// reference, or "" if ref does not refer to GitHub.
func githubRepoWebURL(ref string) string {
	slug, ok := githubRepoSlug(ref)
	if !ok {
		return ""
	}
	return "https://github.com/" + slug
}

func isGitHubHost(host string) bool {
	host = strings.ToLower(host)
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h // ignore an explicit port
	}
	return host == "github.com" || host == "www.github.com"
}

// isSlugSegment reports whether s is a plausible GitHub owner or repository
// name: non-empty, no traversal, and limited to the characters GitHub allows.
func isSlugSegment(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 100 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// githubBrowseURL returns the github.com page for an ASK shorthand repository
// reference, keeping its path: "owner/repo/skills" becomes
// https://github.com/owner/repo/tree/HEAD/skills (HEAD is the default
// branch; "@ref" selects another). isFile links to a file (/blob/) instead
// of a directory. It returns "" for anything that is not owner/repo[/path].
func githubBrowseURL(ref string, isFile bool) string {
	s := strings.Trim(strings.TrimSpace(ref), "/")
	if s == "" || strings.Contains(s, "://") || strings.HasPrefix(s, "git@") || strings.ContainsAny(s, " ?#\\") {
		return ""
	}
	version := "HEAD"
	if i := strings.LastIndex(s, "@"); i > 0 {
		if v := s[i+1:]; v != "" && !strings.ContainsAny(v, "/") {
			version = v
		}
		s = s[:i]
	}
	parts := strings.Split(s, "/")
	if len(parts) < 2 || !isSlugSegment(parts[0]) || !isSlugSegment(strings.TrimSuffix(parts[1], ".git")) {
		return ""
	}
	base := "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
	sub := parts[2:]
	for _, p := range sub {
		if p == "" || p == "." || p == ".." {
			return ""
		}
	}
	if len(sub) == 0 {
		return base
	}
	kind := "tree"
	if isFile {
		kind = "blob"
	}
	return base + "/" + kind + "/" + version + "/" + strings.Join(sub, "/")
}
