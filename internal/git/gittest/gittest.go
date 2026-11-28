// Package gittest creates throwaway git repositories for tests. Repositories
// are served to ASK through file:// URLs, which ASK only accepts while
// git.AllowLocalURLsForTesting is in effect.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/git"
)

// Repo is a local repository acting as a remote.
type Repo struct {
	t   *testing.T
	Dir string
}

// New creates an empty repository (default branch "main") in a temp dir and
// enables file:// URLs for the duration of the test.
func New(t *testing.T) *Repo {
	t.Helper()
	t.Cleanup(git.AllowLocalURLsForTesting())
	r := &Repo{t: t, Dir: t.TempDir()}
	r.Git("init", "-q", "-b", "main")
	return r
}

// URL returns the file:// URL of the repository (file:///C:/... on Windows).
func (r *Repo) URL() string {
	p := filepath.ToSlash(r.Dir)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + p
}

// Git runs a git command in the repository and returns trimmed stdout.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	full := append([]string{
		"-c", "user.email=test@example.com", "-c", "user.name=Test",
		"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false",
	}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = r.Dir
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "GIT_CONFIG_NOSYSTEM=1", "HOME="+r.Dir, "USERPROFILE="+r.Dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Write creates or replaces a file (parents created) without committing.
func (r *Repo) Write(rel, content string) {
	r.t.Helper()
	p := filepath.Join(r.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// Skill writes a minimal SKILL.md for a skill at dir.
func (r *Repo) Skill(dir, name, description string) {
	r.t.Helper()
	p := "SKILL.md"
	if dir != "" {
		p = dir + "/SKILL.md"
	}
	r.Write(p, "---\nname: "+name+"\ndescription: "+description+"\n---\n\n# "+name+"\n\nUse this skill to "+description+".\n")
}

// Commit stages everything and commits, returning the new commit SHA.
func (r *Repo) Commit(msg string) string {
	r.t.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// Tag creates an annotated tag at HEAD.
func (r *Repo) Tag(name string) {
	r.t.Helper()
	r.Git("tag", "-a", name, "-m", name)
}
