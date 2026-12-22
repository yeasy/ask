package cmd

// End-to-end test harness.
//
// The e2e tests run the real cobra command tree in a child process, exactly
// as a user would run `ask ...`: the test binary re-executes itself with
// ASK_E2E_CHILD set, and TestMain then calls Execute() (all that main.main
// does) instead of running tests. A subprocess is required because most
// commands terminate with os.Exit.
//
// Why the test binary and not `go build github.com/yeasy/ask`: installs are
// exercised against local repositories created by internal/git/gittest,
// served through file:// URLs, which ASK only accepts after the in-process
// test hook git.AllowLocalURLsForTesting. A separately built release binary
// cannot enable that hook (and must not have an env switch for it), so the
// child is the test binary with the hook enabled. TestE2E_RealBinarySmoke
// additionally builds the real binary and runs commands that need no remote.
//
// Coverage: the child inherits the coverage instrumentation of the test
// binary. Under `go test -cover` each child writes its counters into the
// directory passed as -test.gocoverdir, and the parent merges them into the
// reported percentage and -coverprofile automatically:
//
//	go test -count=1 -cover -coverprofile=cover.out ./cmd/
//	go tool cover -func=cover.out | tail -1
//
// To keep the raw per-process data instead, set ASK_E2E_GOCOVERDIR=<dir>
// (children write there, the parent's own data is not included) and merge or
// inspect it with covdata:
//
//	mkdir -p /tmp/askcov && ASK_E2E_GOCOVERDIR=/tmp/askcov \
//	  go test -count=1 -cover -coverpkg=github.com/yeasy/ask/... -run TestE2E ./cmd/
//	go tool covdata percent -i=/tmp/askcov
//	go tool covdata textfmt -i=/tmp/askcov -o e2e.out
//
// Hermeticity: every run gets a fresh HOME/USERPROFILE, a project directory
// as working directory, ASK_NO_GH_AUTH=1, no GitHub tokens or GIT_* / ASK_*
// variables from the parent, no system git config, and HTTP(S) proxies
// pointing at a closed local port so any accidental network access fails
// fast instead of reaching the internet. Fixture skills are only scanned and
// copied, never executed.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/git/gittest"
	"gopkg.in/yaml.v3"
)

const (
	// e2eChildEnv marks a process started by the e2e harness to act as the
	// ask CLI. The value guards against accidental activation.
	e2eChildEnv   = "ASK_E2E_CHILD"
	e2eChildValue = "run-ask-cli"
	// e2eCoverDirEnv optionally collects child coverage in a separate dir.
	e2eCoverDirEnv = "ASK_E2E_GOCOVERDIR"
	// e2eCmdTimeout bounds a single CLI invocation (a hang is a failure).
	e2eCmdTimeout = 60 * time.Second
)

// e2eTestDir is the package directory the tests started in.
var e2eTestDir string

func TestMain(m *testing.M) {
	if os.Getenv(e2eChildEnv) == e2eChildValue {
		// Act as the ask binary: os.Args[1:] are the CLI arguments. The
		// restore func is irrelevant since the process exits.
		_ = git.AllowLocalURLsForTesting()
		Execute()
		os.Exit(0)
	}
	e2eTestDir, _ = os.Getwd()
	os.Exit(m.Run())
}

// e2eRepo is a local git repository acting as a remote.
type e2eRepo = gittest.Repo

// e2e is one isolated user environment: a home directory and a project.
type e2e struct {
	t       *testing.T
	Home    string
	Project string
	Tmp     string // TMPDIR of the child processes
	exe     string
}

// e2eResult is the outcome of one CLI invocation.
type e2eResult struct {
	Args   []string
	Code   int
	Stdout string
	Stderr string
}

func (r e2eResult) String() string {
	return "ask " + strings.Join(r.Args, " ") + "\n--- exit: " + strconv.Itoa(r.Code) +
		"\n--- stdout:\n" + r.Stdout + "\n--- stderr:\n" + r.Stderr
}

// newE2E creates an isolated home and project directory, points HOME and
// USERPROFILE at the home (for in-process helpers as well) and changes the
// working directory to the project. It skips under -short.
func newE2E(t *testing.T) *e2e {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e tests are skipped with -short")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skipf("cannot locate test executable: %v", err)
	}
	root := t.TempDir()
	// Resolve symlinks (macOS /var -> /private/var) so paths printed by
	// the CLI compare equal to ours.
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	e := &e2e{t: t, Home: filepath.Join(root, "home"), Project: filepath.Join(root, "project"), Tmp: filepath.Join(root, "tmp"), exe: exe}
	for _, d := range []string{e.Home, e.Project, e.Tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", e.Home)
	t.Setenv("USERPROFILE", e.Home)
	t.Chdir(e.Project)
	// Most tests cover projects of earlier releases, whose agents all use
	// links. newSharedE2E covers the current layout.
	if err := os.MkdirAll(filepath.Join(e.Project, ".agent", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

// newSharedE2E is newE2E for a new project, whose store is .agents/skills.
func newSharedE2E(t *testing.T) *e2e {
	t.Helper()
	e := newE2E(t)
	if err := os.RemoveAll(filepath.Join(e.Project, ".agent")); err != nil {
		t.Fatal(err)
	}
	return e
}

// env returns the child environment: the parent's minus anything that could
// leak credentials, configuration or network access, plus isolation vars.
func (e *e2e) env() []string {
	dropPrefixes := []string{"GIT_", "ASK_", "GITHUB_", "GH_"}
	dropKeys := map[string]bool{"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true,
		"HOME": true, "USERPROFILE": true, "XDG_CONFIG_HOME": true, "GOCOVERDIR": true, "NO_COLOR": true,
		"TMPDIR": true, "TMP": true, "TEMP": true, "GORACE": true}
	var out []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		key = strings.ToUpper(key) // Windows variable names are case-insensitive
		keep := !dropKeys[key]
		for _, p := range dropPrefixes {
			if strings.HasPrefix(key, p) {
				keep = false
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	// A closed local port: any HTTP(S) request (Go or git) fails at once.
	const deadProxy = "http://127.0.0.1:9"
	out = append(out,
		e2eChildEnv+"="+e2eChildValue,
		"HOME="+e.Home,
		"USERPROFILE="+e.Home,
		"XDG_CONFIG_HOME="+filepath.Join(e.Home, ".config"),
		"TMPDIR="+e.Tmp, "TMP="+e.Tmp, "TEMP="+e.Tmp,
		"ASK_NO_GH_AUTH=1",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"HTTP_PROXY="+deadProxy, "HTTPS_PROXY="+deadProxy, "ALL_PROXY="+deadProxy,
		"NO_COLOR=1",
		// Under -race the runtime sleeps 1s at exit by default; children
		// still exit 66 on a detected race (also checked in RunIn).
		"GORACE="+strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"),
	)
	if dir := e2eCoverDir(e.t); dir != "" {
		out = append(out, "GOCOVERDIR="+dir)
	}
	return out
}

// e2eCoverDir is where children write coverage counters: ASK_E2E_GOCOVERDIR,
// else the -test.gocoverdir of a `go test -cover` run, else (instrumented
// but without a directory) a throwaway dir that silences the runtime's
// "GOCOVERDIR not set" warning. "" when the binary is not instrumented.
func e2eCoverDir(t *testing.T) string {
	if dir := os.Getenv(e2eCoverDirEnv); dir != "" {
		return dir
	}
	if testing.CoverMode() == "" {
		return ""
	}
	if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
		return f.Value.String()
	}
	return t.TempDir()
}

// Run runs `ask args...` in the project directory.
func (e *e2e) Run(args ...string) e2eResult {
	e.t.Helper()
	return e.RunIn(e.Project, args...)
}

// RunIn runs `ask args...` in dir.
func (e *e2e) RunIn(dir string, args ...string) e2eResult {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), e2eCmdTimeout)
	defer cancel()
	// #nosec G204 -- re-executes this test binary with test-controlled args.
	cmd := exec.CommandContext(ctx, e.exe, args...)
	cmd.Dir = dir
	cmd.Env = e.env()
	cmd.Stdin = nil // not a terminal: commands must never prompt
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := e2eResult{Args: args, Stdout: stdout.String(), Stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.Code = exitErr.ExitCode()
	default:
		e.t.Fatalf("running ask %v: %v", args, err)
	}
	if ctx.Err() != nil {
		e.t.Fatalf("ask %v timed out after %s\n%s", args, e2eCmdTimeout, res)
	}
	if strings.Contains(res.Stderr, "WARNING: DATA RACE") {
		e.t.Fatalf("data race in ask %v\n%s", args, res)
	}
	return res
}

// MustRun runs a command and fails the test unless it exits with code.
func (e *e2e) MustRun(code int, args ...string) e2eResult {
	e.t.Helper()
	res := e.Run(args...)
	if res.Code != code {
		e.t.Fatalf("want exit %d\n%s", code, res)
	}
	return res
}

// assertNoTempLeft fails if a command left files in the child TMPDIR
// (staging directories, fetched remotes).
func (e *e2e) assertNoTempLeft() {
	e.t.Helper()
	entries, err := os.ReadDir(e.Tmp)
	if err != nil {
		e.t.Fatal(err)
	}
	var names []string
	for _, en := range entries {
		names = append(names, en.Name())
	}
	if len(names) > 0 {
		e.t.Errorf("temporary files left behind in TMPDIR: %v", names)
	}
}

// Path joins a slash-separated path to the project directory.
func (e *e2e) Path(rel string) string {
	return filepath.Join(e.Project, filepath.FromSlash(rel))
}

// Write creates a file (and parents) under the project directory.
func (e *e2e) Write(rel, content string) {
	e.t.Helper()
	e2eWriteFile(e.t, e.Path(rel), content)
}

func e2eWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func e2eReadFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func e2eExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Lock parses the project's ask.lock.
func (e *e2e) Lock() config.LockFile {
	e.t.Helper()
	var lf config.LockFile
	if err := yaml.Unmarshal([]byte(e2eReadFile(e.t, e.Path("ask.lock"))), &lf); err != nil {
		e.t.Fatalf("parse ask.lock: %v", err)
	}
	return lf
}

// LockEntry returns the ask.lock entry for name, or nil.
func (e *e2e) LockEntry(name string) *config.LockEntry {
	e.t.Helper()
	if !e2eExists(e.Path("ask.lock")) {
		return nil
	}
	lf := e.Lock()
	for i := range lf.Skills {
		if lf.Skills[i].Name == name {
			return &lf.Skills[i]
		}
	}
	return nil
}

// Config parses the project's ask.yaml (without default merging).
func (e *e2e) Config() config.Config {
	e.t.Helper()
	var c config.Config
	if err := yaml.Unmarshal([]byte(e2eReadFile(e.t, e.Path("ask.yaml"))), &c); err != nil {
		e.t.Fatalf("parse ask.yaml: %v", err)
	}
	return c
}

// SkillInfo returns the ask.yaml skills_info entry for name, or nil.
func (e *e2e) SkillInfo(name string) *config.SkillInfo {
	e.t.Helper()
	c := e.Config()
	for i := range c.SkillsInfo {
		if c.SkillsInfo[i].Name == name {
			return &c.SkillsInfo[i]
		}
	}
	return nil
}

// symlinksSupported reports whether this process can create symlinks
// (Windows needs developer mode or elevation; ASK then copies instead).
func e2eSymlinksSupported(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	return os.Symlink(dir, filepath.Join(dir, "probe")) == nil
}

// assertLinked checks that rel (e.g. .claude/skills/pdf) exposes the skill:
// a symlink when symlinks are available, otherwise a copy.
func (e *e2e) assertLinked(rel string) {
	e.t.Helper()
	p := e.Path(rel)
	if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
		e.t.Fatalf("%s does not expose SKILL.md: %v", rel, err)
	}
	if e2eSymlinksSupported(e.t) {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			e.t.Fatalf("%s should be a symlink (mode %v, err %v)", rel, fi.Mode(), err)
		}
	}
}

// skillRepo creates a local remote with skills/pdf and skills/docx, commits
// and tags v1.0.0; it returns the repo and the v1.0.0 commit.
func e2eSkillRepo(t *testing.T) (*gittest.Repo, string) {
	t.Helper()
	r := gittest.New(t)
	r.Skill("skills/pdf", "pdf", "work with PDF files")
	r.Write("skills/pdf/notes.txt", "v1 notes\n")
	r.Skill("skills/docx", "docx", "work with Word documents")
	r.Write("README.md", "test skills\n")
	c := r.Commit("v1")
	r.Tag("v1.0.0")
	return r, c
}

// src builds the install argument for a skill in a local repository:
// file:///path/to/repo//skills/pdf[@ref].
func e2eSrc(r *gittest.Repo, path, ref string) string {
	s := r.URL() + "//" + path
	if ref != "" {
		s += "@" + ref
	}
	return s
}

// e2eSkill writes a skill directory (SKILL.md plus extra files) under dir.
func e2eSkill(t *testing.T, dir, name, description string, files map[string]string) string {
	t.Helper()
	e2eWriteFile(t, filepath.Join(dir, "SKILL.md"),
		"---\nname: "+name+"\ndescription: "+description+"\n---\n\n# "+name+"\n\nUse this skill to "+description+".\n")
	for rel, content := range files {
		e2eWriteFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
	}
	return dir
}

func e2eContains(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s does not contain %q:\n%s", what, w, got)
		}
	}
}

// e2eBuildRealBinary builds github.com/yeasy/ask (offline: GOPROXY=off) and
// returns its path; the test is skipped if the build is not possible.
func e2eBuildRealBinary(t *testing.T) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not found")
	}
	out := filepath.Join(t.TempDir(), "ask")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	// #nosec G204 -- fixed arguments.
	cmd := exec.Command(goBin, "build", "-o", out, "github.com/yeasy/ask")
	cmd.Dir = e2eTestDir
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=readonly")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot build the ask binary: %v\n%s", err, b)
	}
	return out
}
