package github

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// DefaultHost is the host used for owner/repo shorthands.
const DefaultHost = "github.com"

// Spec is a normalized reference to a skill inside a git repository.
// It is the single canonical representation of "where a skill comes from":
// every input form (shorthand, browser URL, clone URL, git@ URL, lock entry)
// is parsed into a Spec, and every clone URL is produced from one.
type Spec struct {
	Host   string // "github.com" or another HTTPS git host
	Owner  string // owner (GitHub) or the namespace path (other hosts)
	Repo   string // repository name without ".git"
	Subdir string // slash-separated path of the skill inside the repo ("" = repo root)
	Ref    string // tag, branch or commit SHA ("" = default branch)
}

var (
	ghOwnerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	ghRepoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	hostRe    = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)
	segRe     = regexp.MustCompile(`^[A-Za-z0-9._~+-]+$`)
)

// IsGitHub reports whether the spec points at github.com.
func (s Spec) IsGitHub() bool { return strings.EqualFold(s.Host, DefaultHost) }

// Slug returns "owner/repo".
func (s Spec) Slug() string { return s.Owner + "/" + s.Repo }

// CloneURL returns the canonical HTTPS clone URL, e.g.
// https://github.com/anthropics/skills.git.
func (s Spec) CloneURL() string {
	return "https://" + s.Host + "/" + s.Owner + "/" + s.Repo + ".git"
}

// RepoKey returns a case-normalized identity for the repository, suitable for
// comparing whether two specs refer to the same repository.
func (s Spec) RepoKey() string {
	return strings.ToLower(s.Host + "/" + s.Owner + "/" + s.Repo)
}

// PolicyPath returns "owner/repo[/subdir]" (host omitted for github.com),
// the form matched against enterprise allowed_sources patterns.
func (s Spec) PolicyPath() string {
	p := s.Slug()
	if !s.IsGitHub() {
		p = s.Host + "/" + p
	}
	if s.Subdir != "" {
		p += "/" + s.Subdir
	}
	return p
}

// String renders the spec in its canonical shorthand form:
// owner/repo[/subdir][@ref] for GitHub, host/owner/repo[/subdir][@ref] otherwise.
func (s Spec) String() string {
	out := s.PolicyPath()
	if s.Ref != "" {
		out += "@" + s.Ref
	}
	return out
}

// Name returns the default skill name: the last subdir segment, or the repo name.
func (s Spec) Name() string {
	if s.Subdir != "" {
		return s.Subdir[strings.LastIndex(s.Subdir, "/")+1:]
	}
	return s.Repo
}

// LooksLikeURL reports whether input is URL-shaped (has a scheme, is a git@
// address, or starts with a host name such as github.com/).
func LooksLikeURL(input string) bool {
	low := strings.ToLower(input)
	return strings.Contains(low, "://") || strings.HasPrefix(low, "git@") ||
		strings.HasPrefix(low, "github.com/") || strings.HasPrefix(low, "www.github.com/")
}

// ParseSpec parses any supported source form into a Spec:
//
//	owner/repo
//	owner/repo/path/to/skill
//	owner/repo@v1.2.0, owner/repo/path@main
//	github.com/owner/repo[/path]
//	https://github.com/owner/repo[.git][/]
//	https://github.com/owner/repo/tree/<ref>[/path]
//	https://github.com/owner/repo/blob/<ref>/path/SKILL.md
//	git@github.com:owner/repo.git
//	https://gitlab.example.com/group/repo.git (non-GitHub: whole repository only)
//
// http:// GitHub URLs are upgraded to https://. URLs carrying credentials are
// rejected. Bare names (no "/") are not specs; see repository.ResolveSource.
func ParseSpec(input string) (Spec, error) {
	in := strings.TrimSpace(input)
	if in == "" {
		return Spec{}, fmt.Errorf("empty source")
	}
	for _, r := range in {
		if r <= 0x20 || r == 0x7f {
			return Spec{}, fmt.Errorf("invalid source %q: contains whitespace or control characters", input)
		}
	}
	if strings.HasPrefix(in, "-") {
		return Spec{}, fmt.Errorf("invalid source %q", input)
	}

	host := DefaultHost
	var path string
	isURL := false

	low := strings.ToLower(in)
	switch {
	case strings.HasPrefix(low, "git@"):
		// git@host:owner/repo.git[@ref] -> https://host/owner/repo
		rest := in[len("git@"):]
		h, p, ok := strings.Cut(rest, ":")
		if !ok || h == "" || p == "" {
			return Spec{}, fmt.Errorf("invalid git URL %q", input)
		}
		host, path, isURL = h, p, true
	case strings.Contains(low, "://"):
		scheme, rest, _ := strings.Cut(in, "://")
		scheme = strings.ToLower(scheme)
		h, p, _ := strings.Cut(rest, "/")
		if strings.Contains(h, "@") {
			if scheme == "ssh" && strings.HasPrefix(h, "git@") {
				h = strings.TrimPrefix(h, "git@")
			} else {
				return Spec{}, fmt.Errorf("source URL must not contain credentials; use GITHUB_TOKEN or `gh auth login` instead")
			}
		}
		switch scheme {
		case "https", "ssh":
		case "http":
			if !isGitHubHost(h) {
				return Spec{}, fmt.Errorf("insecure URL %q: only https:// is supported", input)
			}
		default:
			return Spec{}, fmt.Errorf("unsupported URL scheme %q in %q: use an https:// URL or owner/repo", scheme, input)
		}
		if p == "" {
			return Spec{}, fmt.Errorf("invalid source %q: missing owner/repo", input)
		}
		if strings.ContainsAny(p, "?#") {
			p, _, _ = strings.Cut(p, "?")
			p, _, _ = strings.Cut(p, "#")
		}
		unescaped, err := url.PathUnescape(p)
		if err != nil {
			return Spec{}, fmt.Errorf("invalid source %q: %w", input, err)
		}
		host, path, isURL = h, unescaped, true
	case strings.HasPrefix(low, "github.com/") || strings.HasPrefix(low, "www.github.com/"):
		h, p, _ := strings.Cut(in, "/")
		host, path, isURL = h, p, true
	default:
		path = in
	}

	if isGitHubHost(host) {
		host = DefaultHost
	} else {
		host = strings.ToLower(host)
		if !hostRe.MatchString(host) {
			return Spec{}, fmt.Errorf("invalid host %q in %q", host, input)
		}
	}

	// Split a trailing @ref (owner/repo@v1, .../path@main).
	var ref string
	if i := strings.LastIndex(path, "@"); i >= 0 {
		ref = path[i+1:]
		path = path[:i]
		if ref == "" {
			return Spec{}, fmt.Errorf("invalid source %q: empty version after '@'", input)
		}
	}
	path = strings.Trim(path, "/")
	segs := strings.Split(path, "/")
	for _, s := range segs {
		if s == "" {
			return Spec{}, fmt.Errorf("invalid source %q: empty path segment", input)
		}
	}

	spec := Spec{Host: host, Ref: ref}
	if host == DefaultHost {
		if len(segs) < 2 {
			if isURL {
				return Spec{}, fmt.Errorf("invalid GitHub URL %q: expected https://github.com/owner/repo", input)
			}
			return Spec{}, fmt.Errorf("invalid source %q: expected owner/repo[/path]", input)
		}
		spec.Owner = segs[0]
		spec.Repo = strings.TrimSuffix(segs[1], ".git")
		rest := segs[2:]
		if len(rest) >= 2 && (rest[0] == "tree" || rest[0] == "blob") && isURL {
			if spec.Ref != "" {
				return Spec{}, fmt.Errorf("invalid source %q: version given twice (/%s/%s and @%s)", input, rest[0], rest[1], spec.Ref)
			}
			kind := rest[0]
			spec.Ref = rest[1]
			rest = rest[2:]
			if kind == "blob" && len(rest) > 0 && strings.EqualFold(rest[len(rest)-1], "SKILL.md") {
				rest = rest[:len(rest)-1]
			}
		}
		spec.Subdir = strings.Join(rest, "/")
		if !ghOwnerRe.MatchString(spec.Owner) {
			return Spec{}, fmt.Errorf("invalid GitHub owner %q in %q", spec.Owner, input)
		}
		if !ghRepoRe.MatchString(spec.Repo) || spec.Repo == "." || spec.Repo == ".." {
			return Spec{}, fmt.Errorf("invalid GitHub repository name %q in %q", spec.Repo, input)
		}
	} else {
		// Non-GitHub hosts: the whole path is the repository (no subdir syntax).
		if len(segs) < 2 {
			return Spec{}, fmt.Errorf("invalid repository URL %q: expected https://host/owner/repo", input)
		}
		spec.Owner = strings.Join(segs[:len(segs)-1], "/")
		spec.Repo = strings.TrimSuffix(segs[len(segs)-1], ".git")
		for _, s := range segs {
			if s == "." || s == ".." || !segRe.MatchString(s) {
				return Spec{}, fmt.Errorf("invalid repository URL %q", input)
			}
		}
	}

	if spec.Subdir != "" {
		for _, s := range strings.Split(spec.Subdir, "/") {
			if s == "." || s == ".." || s == ".git" || strings.HasPrefix(s, "-") || strings.Contains(s, "\\") {
				return Spec{}, fmt.Errorf("invalid path %q in %q: path traversal not allowed", spec.Subdir, input)
			}
		}
	}
	if spec.Ref != "" {
		if err := validateRef(spec.Ref); err != nil {
			return Spec{}, fmt.Errorf("invalid version in %q: %w", input, err)
		}
	}
	return spec, nil
}

// validateRef mirrors git.ValidateRef (kept local to avoid an import cycle).
func validateRef(ref string) error {
	if len(ref) > 255 || strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "/") ||
		strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".") || strings.HasSuffix(ref, ".lock") ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.Contains(ref, "//") ||
		strings.ContainsAny(ref, " \t\n\r~^:?*[\\") {
		return fmt.Errorf("%q is not a valid tag, branch or commit", ref)
	}
	return nil
}

func isGitHubHost(h string) bool {
	h = strings.ToLower(h)
	return h == "github.com" || h == "www.github.com"
}

// NormalizeRepoURL returns a case-normalized "host/owner/repo" identity for a
// clone URL or shorthand, or "" if it cannot be parsed. Used to compare
// sources recorded in different forms.
func NormalizeRepoURL(raw string) string {
	s, err := ParseSpec(raw)
	if err != nil {
		return ""
	}
	return s.RepoKey()
}

// ParseBrowserURL parses a GitHub browser URL of the form
// https://github.com/owner/repo/tree/<ref>/path and returns its clone URL,
// ref, subdirectory and skill name. Branch names containing "/" are not
// supported because the ref/path boundary is ambiguous.
func ParseBrowserURL(raw string) (repoURL, branch, subDir, skillName string, ok bool) {
	if !strings.Contains(raw, "/tree/") {
		return "", "", "", "", false
	}
	low := strings.ToLower(raw)
	if !strings.HasPrefix(low, "https://github.com/") && !strings.HasPrefix(low, "http://github.com/") &&
		!strings.HasPrefix(low, "https://www.github.com/") && !strings.HasPrefix(low, "http://www.github.com/") {
		return "", "", "", "", false
	}
	spec, err := ParseSpec(raw)
	if err != nil || spec.Ref == "" {
		return "", "", "", "", false
	}
	return spec.CloneURL(), spec.Ref, spec.Subdir, spec.Name(), true
}

// ParseRepoURL extracts owner and repository name from owner/repo,
// https://github.com/owner/repo[.git] or git@github.com:owner/repo.git.
// Only github.com is accepted.
func ParseRepoURL(raw string) (owner, repo string, err error) {
	spec, err := ParseSpec(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	if err != nil {
		return "", "", err
	}
	if !spec.IsGitHub() {
		return "", "", fmt.Errorf("invalid repo URL (must be github.com): %s", raw)
	}
	return spec.Owner, spec.Repo, nil
}
