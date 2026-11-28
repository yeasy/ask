package skill

import (
	"bufio"
	"bytes"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// GitSource identifies the git checkout a scanned directory belongs to.
type GitSource struct {
	// Repository is the origin remote for display: "owner/repo" on
	// github.com, else "host/path" (credentials and ".git" stripped). Empty
	// when there is no network remote.
	Repository string `json:"repository,omitempty"`
	// Commit is the full SHA checked out (HEAD).
	Commit string `json:"commit,omitempty"`
}

// ShortCommit returns the first 7 characters of the commit SHA.
func (g GitSource) ShortCommit() string {
	if len(g.Commit) > 7 {
		return g.Commit[:7]
	}
	return g.Commit
}

// String formats the source as "owner/repo @ abc1234" (either part may be absent).
func (g GitSource) String() string {
	switch {
	case g.Repository != "" && g.Commit != "":
		return g.Repository + " @ " + g.ShortCommit()
	case g.Repository != "":
		return g.Repository
	default:
		return g.ShortCommit()
	}
}

const maxGitMetaFile = 64 << 10

var (
	gitSHARe     = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	gitRefNameRe = regexp.MustCompile(`^refs/[A-Za-z0-9._/+\-]+$`)
)

// DetectGitSource finds the git checkout containing dir and returns its
// origin remote and HEAD commit. It only reads repository metadata files
// (.git/HEAD, refs, packed-refs, config) and never runs git, so scanning an
// untrusted checkout cannot execute anything it configures. Symlinked
// metadata files are ignored. The zero value is returned when dir is not
// inside a git checkout.
func DetectGitSource(dir string) GitSource {
	gitDir, commonDir := findGitDir(dir)
	if gitDir == "" {
		return GitSource{}
	}
	return GitSource{
		Repository: displayRemote(originURL(commonDir)),
		Commit:     headCommit(gitDir, commonDir),
	}
}

// findGitDir walks up from dir to the closest ".git" directory or gitfile
// and returns the git directory and the common directory (they differ for
// linked worktrees).
func findGitDir(dir string) (gitDir, commonDir string) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	for {
		p := filepath.Join(dir, ".git")
		if fi, err := os.Lstat(p); err == nil {
			switch {
			case fi.IsDir():
				gitDir = p
			case fi.Mode().IsRegular():
				data := readGitMeta(p)
				rest, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
				if !ok {
					return "", ""
				}
				gitDir = strings.TrimSpace(rest)
				if !filepath.IsAbs(gitDir) {
					gitDir = filepath.Join(dir, gitDir)
				}
			default:
				return "", ""
			}
			commonDir = gitDir
			if c := strings.TrimSpace(string(readGitMeta(filepath.Join(gitDir, "commondir")))); c != "" {
				if !filepath.IsAbs(c) {
					c = filepath.Join(gitDir, c)
				}
				commonDir = filepath.Clean(c)
			}
			return gitDir, commonDir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

// readGitMeta reads a small regular (non-symlink) metadata file.
func readGitMeta(p string) []byte {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxGitMetaFile))
	if err != nil {
		return nil
	}
	return data
}

// headCommit resolves HEAD to a commit SHA through loose refs and packed-refs.
func headCommit(gitDir, commonDir string) string {
	head := strings.TrimSpace(string(readGitMeta(filepath.Join(gitDir, "HEAD"))))
	ref, symbolic := strings.CutPrefix(head, "ref:")
	if !symbolic {
		if gitSHARe.MatchString(head) {
			return head
		}
		return ""
	}
	ref = strings.TrimSpace(ref)
	if !gitRefNameRe.MatchString(ref) || strings.Contains(ref, "..") {
		return ""
	}
	for _, d := range []string{gitDir, commonDir} {
		if sha := strings.TrimSpace(string(readGitMeta(filepath.Join(d, filepath.FromSlash(ref))))); gitSHARe.MatchString(sha) {
			return sha
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(readGitMeta(filepath.Join(commonDir, "packed-refs"))))
	for sc.Scan() {
		sha, name, ok := strings.Cut(sc.Text(), " ")
		if ok && name == ref && gitSHARe.MatchString(sha) {
			return sha
		}
	}
	return ""
}

// originURL returns the URL of the "origin" remote, else of the first
// remote, from the repository config.
func originURL(commonDir string) string {
	var first, section string
	sc := bufio.NewScanner(bytes.NewReader(readGitMeta(filepath.Join(commonDir, "config"))))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "url") || !strings.HasPrefix(section, `[remote "`) {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"`)
		if section == `[remote "origin"]` {
			return val
		}
		if first == "" {
			first = val
		}
	}
	return first
}

// displayRemote turns a remote URL into "owner/repo" (github.com) or
// "host/path", dropping credentials, ports and ".git". Local paths and
// unparseable URLs yield "".
func displayRemote(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var host, p string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" || u.Hostname() == "" {
			return ""
		}
		host, p = u.Hostname(), u.Path
	} else if i := strings.Index(raw, ":"); i > 1 && !strings.ContainsAny(raw[:i], `/\`) {
		// scp-like syntax: [user@]host:path (i > 1 skips "C:\" drive paths)
		host, p = raw[:i], raw[i+1:]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
	} else {
		return "" // local path
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	if host == "" || p == "" || len(host)+len(p) > 200 {
		return ""
	}
	for _, r := range host + p {
		if r < 0x21 || r == 0x7f {
			return ""
		}
	}
	if strings.EqualFold(host, "github.com") {
		return p
	}
	return strings.ToLower(host) + "/" + p
}
