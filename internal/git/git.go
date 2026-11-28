// Package git runs git commands for ASK in a hardened, non-interactive way.
//
// Every git invocation goes through run, which:
//   - never prompts (GIT_TERMINAL_PROMPT=0, GCM_INTERACTIVE=never, no askpass,
//     ssh in batch mode), so a missing credential fails fast instead of hanging;
//   - neutralizes repository-controlled execution (core.hooksPath, core.fsmonitor);
//   - disables line-ending conversion so content hashes are platform independent;
//   - passes credentials only through the environment, scoped to one host,
//     never on the command line or inside a URL;
//   - captures stderr into the returned error so failures are actionable.
package git

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// CloneTimeout is the maximum time allowed for fetching a repository.
const CloneTimeout = 5 * time.Minute

// RemoteTimeout bounds lightweight remote queries such as ls-remote.
const RemoteTimeout = 30 * time.Second

// localTimeout bounds purely local git commands (rev-parse, sparse-checkout).
const localTimeout = 60 * time.Second

// allowLocalURLs permits file:// remotes. It exists only so tests can serve
// repositories from t.TempDir(); production code never enables it.
var allowLocalURLs atomic.Bool

// AllowLocalURLsForTesting permits file:// remote URLs. Tests call it to clone
// from repositories created in a temporary directory. It returns a function
// that restores the previous setting.
func AllowLocalURLsForTesting() (restore func()) {
	prev := allowLocalURLs.Swap(true)
	return func() { allowLocalURLs.Store(prev) }
}

// LocalURLsAllowed reports whether file:// remotes are currently permitted.
func LocalURLsAllowed() bool { return allowLocalURLs.Load() }

// Credentials authenticates HTTPS requests to a single host.
type Credentials struct {
	Host  string // e.g. "github.com"
	Token string
}

// ValidateRemoteURL checks that a remote URL is safe to hand to git:
// HTTPS only (file:// in tests), no embedded credentials, no option injection.
func ValidateRemoteURL(raw string) error {
	if strings.HasPrefix(raw, "-") {
		return fmt.Errorf("invalid repository URL %q", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid repository URL %q: %w", raw, err)
	}
	switch u.Scheme {
	case "https":
		if u.Host == "" {
			return fmt.Errorf("invalid repository URL %q: missing host", raw)
		}
		if u.User != nil {
			return fmt.Errorf("repository URL must not contain credentials; use GITHUB_TOKEN or `gh auth login` instead")
		}
		return nil
	case "file":
		if allowLocalURLs.Load() {
			return nil
		}
	}
	return fmt.Errorf("unsupported repository URL %q: only https:// URLs are allowed", raw)
}

var (
	fullSHARe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hexRe     = regexp.MustCompile(`^[0-9a-f]{7,39}$`)
)

// IsFullSHA reports whether s is a full 40-character hexadecimal commit id.
func IsFullSHA(s string) bool { return fullSHARe.MatchString(s) }

// ValidateRef checks that a git reference (branch, tag or commit) is safe to
// pass to git and cannot be interpreted as an option or a revision range.
func ValidateRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("ref cannot be empty")
	}
	if len(ref) > 255 {
		return fmt.Errorf("ref is too long")
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.Contains(ref, "//") {
		return fmt.Errorf("ref %q contains an invalid sequence", ref)
	}
	if strings.ContainsAny(ref, " \t\n\r~^:?*[\\") {
		return fmt.Errorf("ref %q contains invalid characters", ref)
	}
	if strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") ||
		strings.HasSuffix(ref, ".lock") || strings.HasSuffix(ref, ".") {
		return fmt.Errorf("ref %q is not a valid git reference", ref)
	}
	for _, r := range ref {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("ref %q contains control characters", ref)
		}
	}
	return nil
}

// Error is returned when a git command fails. Its message includes the
// relevant part of git's stderr.
type Error struct {
	Op     string // git subcommand, e.g. "fetch"
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := summarizeStderr(e.Stderr)
	if msg == "" {
		if e.Err != nil {
			msg = e.Err.Error()
		} else {
			msg = "unknown error"
		}
	}
	return fmt.Sprintf("git %s failed: %s", e.Op, msg)
}

func (e *Error) Unwrap() error { return e.Err }

// summarizeStderr keeps the meaningful lines of git's stderr (fatal/error
// lines first) and drops progress noise.
func summarizeStderr(stderr string) string {
	var important, other []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "From ") || strings.HasPrefix(line, "* ") ||
			strings.HasPrefix(line, "hint:") || strings.HasPrefix(line, "warning: filtering not recognized") {
			continue
		}
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "fatal:") || strings.HasPrefix(low, "error:") || strings.Contains(low, "remote error") {
			important = append(important, line)
		} else {
			other = append(other, line)
		}
	}
	lines := important
	if len(lines) == 0 {
		lines = other
	}
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, "; ")
}

// IsRefNotFound reports whether err indicates that the requested ref does not
// exist on the remote.
func IsRefNotFound(err error) bool {
	var ge *Error
	if !errors.As(err, &ge) {
		return false
	}
	s := strings.ToLower(ge.Stderr)
	return strings.Contains(s, "couldn't find remote ref") ||
		strings.Contains(s, "not our ref") ||
		strings.Contains(s, "unadvertised object") ||
		strings.Contains(s, "no such remote ref") ||
		strings.Contains(s, "remote branch") && strings.Contains(s, "not found")
}

// IsAuthError reports whether err looks like the remote required credentials
// (GitHub answers "Repository not found" for private repositories).
func IsAuthError(err error) bool {
	var ge *Error
	if !errors.As(err, &ge) {
		return false
	}
	s := strings.ToLower(ge.Stderr)
	return strings.Contains(s, "authentication failed") ||
		strings.Contains(s, "could not read username") ||
		strings.Contains(s, "terminal prompts disabled") ||
		strings.Contains(s, "repository not found") ||
		strings.Contains(s, "returned error: 401") || strings.Contains(s, "returned error: 403")
}

// envDenylist lists inherited variables that could redirect git, leak
// credentials into logs, or trigger interactive prompts.
var envDenylist = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_CEILING_DIRECTORIES",
	"GIT_ASKPASS", "SSH_ASKPASS", "GIT_CURL_VERBOSE", "GIT_TRACE_CURL",
	"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG", "GIT_EXEC_PATH",
	// Overridden below.
	"GIT_TERMINAL_PROMPT", "GCM_INTERACTIVE", "GIT_LFS_SKIP_SMUDGE", "LC_ALL",
}

func filteredEnv() []string {
	src := os.Environ()
	out := make([]string, 0, len(src)+8)
	sshSet := false
	for _, kv := range src {
		key, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(key)
		drop := false
		for _, d := range envDenylist {
			if upper == d {
				drop = true
				break
			}
		}
		if strings.HasPrefix(upper, "GIT_TRACE") || strings.HasPrefix(upper, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(upper, "GIT_CONFIG_VALUE_") {
			drop = true
		}
		if upper == "GIT_SSH_COMMAND" || upper == "GIT_SSH" {
			sshSet = true
		}
		if !drop {
			out = append(out, kv)
		}
	}
	out = append(out,
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"GIT_LFS_SKIP_SMUDGE=1",
		"LC_ALL=C",
	)
	if !sshSet {
		// Users with url.<ssh>.insteadOf rewrites must not be prompted either.
		out = append(out, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	return out
}

// authEnv returns environment entries that attach an Authorization header to
// requests for creds.Host only. Using GIT_CONFIG_* keeps the token out of the
// process arguments (visible in ps) and out of any URL.
func authEnv(creds *Credentials) []string {
	if creds == nil || creds.Token == "" || creds.Host == "" {
		return nil
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + creds.Token))
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.https://" + creds.Host + "/.extraheader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic " + basic,
	}
}

// hardeningArgs are prepended to every git command.
func hardeningArgs() []string {
	return []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "core.autocrlf=false",
		"-c", "core.symlinks=true",
		"-c", "core.askPass=",
		"-c", "advice.detachedHead=false",
		"-c", "init.defaultBranch=main",
	}
}

// run executes git with the hardened environment. dir may be empty.
func run(ctx context.Context, dir string, creds *Credentials, args ...string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("git: no arguments")
	}
	full := append(hardeningArgs(), args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(filteredEnv(), authEnv(creds)...)
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("git is not installed or not in PATH: install git (https://git-scm.com/downloads) and retry")
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				return "", &Error{Op: args[0], Stderr: "operation timed out", Err: ctxErr}
			}
			return "", ctxErr
		}
		return "", &Error{Op: args[0], Stderr: redact(stderr.String(), creds), Err: err}
	}
	return stdout.String(), nil
}

// redact removes any accidental occurrence of the token from text.
func redact(s string, creds *Credentials) string {
	if creds != nil && creds.Token != "" {
		s = strings.ReplaceAll(s, creds.Token, "***")
	}
	return s
}

// FetchOptions describes what to check out.
type FetchOptions struct {
	URL   string       // remote URL (https://, or file:// in tests)
	Ref   string       // branch, tag or full commit SHA; empty = remote default branch
	Paths []string     // sparse paths to materialize; empty = whole tree
	Dest  string       // destination directory; must not exist or be empty
	Auth  *Credentials // optional credentials for URL's host
}

// Fetch materializes exactly one commit of a remote repository into
// opts.Dest using a shallow, blob-less fetch with optional sparse checkout,
// and returns the commit SHA that was checked out.
//
// Unlike `git clone --depth 1` followed by `git checkout <ref>`, this fetches
// the requested ref directly, so tags, branches and any reachable commit SHA
// all work, and a missing ref is an error rather than a silent fallback.
func Fetch(ctx context.Context, opts FetchOptions) (string, error) {
	if err := ValidateRemoteURL(opts.URL); err != nil {
		return "", err
	}
	ref := opts.Ref
	if ref != "" {
		if err := ValidateRef(ref); err != nil {
			return "", fmt.Errorf("invalid version %q: %w", ref, err)
		}
	}
	for _, p := range opts.Paths {
		if err := ValidateSubdir(p); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(opts.Dest, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", opts.Dest, err)
	}

	if _, err := run(ctx, opts.Dest, nil, "init", "-q"); err != nil {
		return "", err
	}
	if _, err := run(ctx, opts.Dest, nil, "remote", "add", "origin", opts.URL); err != nil {
		return "", err
	}

	want := ref
	if want == "" {
		want = "HEAD"
	}
	fetchArgs := []string{"fetch", "--quiet", "--no-tags", "--depth", "1", "--filter=blob:none", "origin", want}
	if _, err := run(ctx, opts.Dest, opts.Auth, fetchArgs...); err != nil {
		if IsRefNotFound(err) {
			if hexRe.MatchString(ref) && !IsFullSHA(ref) {
				return "", fmt.Errorf("version %q not found in %s: abbreviated commit SHAs cannot be fetched; use the full 40-character SHA", ref, opts.URL)
			}
			return "", fmt.Errorf("version %q not found in %s (check the tag/branch name with `git ls-remote --tags --heads %s`): %w", ref, opts.URL, opts.URL, err)
		}
		return "", err
	}

	if len(opts.Paths) > 0 {
		args := append([]string{"sparse-checkout", "set", "--cone", "--"}, opts.Paths...)
		if _, err := run(ctx, opts.Dest, nil, args...); err != nil {
			return "", err
		}
	}
	// Checkout may lazily fetch blobs from the promisor remote, so it needs auth too.
	if _, err := run(ctx, opts.Dest, opts.Auth, "checkout", "-q", "--detach", "FETCH_HEAD"); err != nil {
		return "", err
	}

	commit, err := HeadCommit(ctx, opts.Dest)
	if err != nil {
		return "", err
	}
	if IsFullSHA(ref) && !strings.EqualFold(commit, ref) {
		return "", fmt.Errorf("checked out commit %s but %s was requested", commit, ref)
	}
	return commit, nil
}

// Clone shallow-clones the default branch of url into dest (kept for callers
// that only need a working tree, e.g. scoring a remote skill).
func Clone(ctx context.Context, url, dest string) error {
	_, err := Fetch(ctx, FetchOptions{URL: url, Dest: dest})
	return err
}

// HeadCommit returns the full SHA of HEAD in repoPath.
func HeadCommit(ctx context.Context, repoPath string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, localTimeout)
	defer cancel()
	out, err := run(ctx, repoPath, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Run executes an arbitrary git command in dir with the hardened environment.
// It is intended for maintenance operations on directories ASK owns (e.g. the
// repository cache).
func Run(ctx context.Context, dir string, creds *Credentials, args ...string) (string, error) {
	return run(ctx, dir, creds, args...)
}

// RemoteRefs lists refs on a remote (git ls-remote), mapping ref name to SHA.
// Peeled tags ("refs/tags/v1^{}") are included as returned by git.
func RemoteRefs(ctx context.Context, remoteURL string, creds *Credentials, patterns ...string) (map[string]string, error) {
	if err := ValidateRemoteURL(remoteURL); err != nil {
		return nil, err
	}
	args := []string{"ls-remote", "--", remoteURL}
	args = append(args, patterns...)
	out, err := run(ctx, "", creds, args...)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		sha, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok {
			refs[name] = sha
		}
	}
	return refs, nil
}

// ResolveRef resolves ref on the remote to a commit SHA without fetching.
// An empty ref resolves the remote HEAD (default branch). Full SHAs are
// returned unchanged. Annotated tags are peeled to the commit they point to.
func ResolveRef(ctx context.Context, remoteURL, ref string, creds *Credentials) (string, error) {
	if IsFullSHA(ref) {
		return ref, nil
	}
	if ref != "" {
		if err := ValidateRef(ref); err != nil {
			return "", err
		}
	}
	refs, err := RemoteRefs(ctx, remoteURL, creds)
	if err != nil {
		return "", err
	}
	if ref == "" {
		if sha, ok := refs["HEAD"]; ok {
			return sha, nil
		}
		return "", fmt.Errorf("remote %s has no HEAD", remoteURL)
	}
	for _, name := range []string{"refs/tags/" + ref + "^{}", "refs/tags/" + ref, "refs/heads/" + ref, ref} {
		if sha, ok := refs[name]; ok {
			return sha, nil
		}
	}
	return "", fmt.Errorf("version %q not found in %s", ref, remoteURL)
}

// RefKind classifies a ref against a remote ref listing.
type RefKind int

// Ref kinds.
const (
	RefDefault RefKind = iota // empty ref: remote default branch
	RefBranch
	RefTag
	RefCommit
	RefUnknown
)

// ClassifyRef determines whether ref names a branch, tag or commit given refs
// returned by RemoteRefs.
func ClassifyRef(ref string, refs map[string]string) RefKind {
	switch {
	case ref == "":
		return RefDefault
	case IsFullSHA(ref):
		return RefCommit
	}
	if _, ok := refs["refs/tags/"+ref]; ok {
		return RefTag
	}
	if _, ok := refs["refs/heads/"+ref]; ok {
		return RefBranch
	}
	return RefUnknown
}

// Tags returns the tag names (without refs/tags/ and peel suffix) from refs,
// each mapped to the commit it points to.
func Tags(refs map[string]string) map[string]string {
	tags := make(map[string]string)
	for name, sha := range refs {
		if !strings.HasPrefix(name, "refs/tags/") {
			continue
		}
		tag := strings.TrimPrefix(name, "refs/tags/")
		if strings.HasSuffix(tag, "^{}") {
			tags[strings.TrimSuffix(tag, "^{}")] = sha // peeled commit wins
			continue
		}
		if _, ok := tags[tag]; !ok {
			tags[tag] = sha
		}
	}
	return tags
}

// ValidateSubdir checks that a repository-relative path cannot escape the
// repository: no absolute paths, no "..", no empty or "." segments.
func ValidateSubdir(p string) error {
	if p == "" {
		return nil
	}
	if strings.Contains(p, "\\") || strings.HasPrefix(p, "/") || filepath.IsAbs(p) || strings.HasPrefix(p, "-") {
		return fmt.Errorf("invalid subdirectory %q: path traversal not allowed", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || seg == ".git" {
			return fmt.Errorf("invalid subdirectory %q: path traversal not allowed", p)
		}
	}
	return nil
}

// ContainedPath joins root and the slash-separated rel path, resolves
// symlinks, and verifies that the result is still inside root. It prevents a
// repository from using a symlinked directory to make ASK read files outside
// the checkout.
func ContainedPath(root, rel string) (string, error) {
	if err := ValidateSubdir(rel); err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", root, err)
	}
	joined := filepath.Join(root, filepath.FromSlash(rel))
	realPath, err := filepath.EvalSymlinks(joined)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("path %q not found in repository", rel)
		}
		return "", fmt.Errorf("resolve %s: %w", rel, err)
	}
	relToRoot, err := filepath.Rel(realRoot, realPath)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) || filepath.IsAbs(relToRoot) {
		return "", fmt.Errorf("path %q resolves outside the repository (symlink escape); refusing to use it", rel)
	}
	return realPath, nil
}
