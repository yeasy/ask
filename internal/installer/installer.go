// Package installer installs skills reproducibly.
//
// Installing a skill runs these steps:
//
//	resolve  input -> repository.Source (canonical URL, path, ref)
//	check    compare with ask.lock: no-op, conflict, or pin to the locked commit
//	fetch    one shallow sparse fetch per (repository, ref); exact commit or error
//	verify   path containment, SKILL.md, content hash vs lock, trust score gate
//	stage    copy into a staging directory inside the skills directory
//	commit   check agent links for conflicts, atomic rename into place, link
//	         into every agent directory, record ask.yaml and ask.lock (under an
//	         inter-process lock); any failure rolls back to the previous version
package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

// stagingDirName is a hidden directory inside the central skills directory
// where installs are staged before they are renamed into place. Being inside
// the (resolved) skills directory keeps it on the same filesystem even when
// the skills directory is a symlink to another volume. Skill names cannot
// start with "." (config.ValidateSkillName), and skill listings skip hidden
// entries, so it never collides with or shows up as a skill.
const stagingDirName = ".ask-staging"

// staleStagingAge is the age after which leftover staging directories from
// killed processes are removed.
const staleStagingAge = time.Hour

// InstallOptions contains options for installing a skill
type InstallOptions struct {
	Global bool
	Agents []string
	Config *config.Config

	// SkipScore is the legacy --skip-score flag. It now behaves like
	// AllowUntrusted: the score is still computed and shown, but a failing
	// grade only warns.
	SkipScore bool
	// MinScore is the minimum acceptable grade (A/B/C/D/F), default "D".
	// Grade F is always blocked unless AllowUntrusted is set.
	MinScore string
	// AllowUntrusted installs skills whose trust grade is below MinScore
	// (including F) after printing a prominent warning.
	AllowUntrusted bool

	// Force replaces an existing installation that came from a different
	// source or version, or a directory ask did not install, and discards
	// local modifications of installed skills.
	Force bool
	// ForceCommand is the command suggested in errors that --force would
	// resolve, without the skill name (e.g. "ask update --force"); empty
	// means "use --force".
	ForceCommand string
	// Yes confirms installing skills resolved through a remote registry.
	Yes bool
	// Confirm asks the user a yes/no question; nil means non-interactive.
	Confirm func(prompt string) bool
	// DisallowRemote forbids resolving bare names through remote registries
	// (SkillHub). Restores from ask.lock / ask.yaml never resolve names.
	DisallowRemote bool

	// Context cancels the installation (e.g. on Ctrl-C); nil = Background.
	Context context.Context
	// Resolver overrides source resolution (tests).
	Resolver *repository.Resolver
}

func (o InstallOptions) ctx() context.Context {
	if o.Context != nil {
		return o.Context
	}
	return context.Background()
}

// Status describes what an install did.
type Status int

// Install outcomes.
const (
	StatusInstalled Status = iota
	StatusUpdated
	StatusUnchanged
)

// Request is one skill to install from an already resolved source.
type Request struct {
	Source repository.Source
	// Name forces the installed directory name (restores from ask.lock).
	Name string
	// Commit pins the exact commit to install (from ask.lock).
	Commit string
	// Integrity is the expected content hash (from ask.lock).
	Integrity string
	// Input is the user's original spelling, for messages.
	Input string
	// Force replaces an existing installation of this skill (updates,
	// upgrades of legacy lock entries).
	Force bool
}

// Result reports a completed install.
type Result struct {
	Name      string
	Source    repository.Source
	Commit    string
	Integrity string
	Grade     string
	// Score is the trust score (0-100) when the skill was scored this run.
	Score *float64
	// Warnings lists the security warnings found when the skill was scored.
	Warnings []string
	Status   Status
}

// Outcome pairs a request with its result or error.
type Outcome struct {
	Request Request
	Result  *Result
	Err     error
}

// ConflictError reports that a different skill or version is already
// installed under the same name.
type ConflictError struct {
	Msg string
	// LocalModifications marks the conflict as the installed files having
	// been modified since they were recorded in ask.lock.
	LocalModifications bool
}

func (e *ConflictError) Error() string { return e.Msg }

// Install resolves input (any form accepted by repository.Resolver) and
// installs it.
func Install(input string, opts InstallOptions) error {
	_, err := InstallInput(input, opts)
	return err
}

// InstallInput resolves and installs input, returning the result.
func InstallInput(input string, opts InstallOptions) (*Result, error) {
	if strings.TrimSpace(input) == "" {
		return nil, fmt.Errorf("could not determine skill name: input is empty")
	}
	ctx := opts.ctx()
	r := opts.Resolver
	if r == nil {
		r = repository.NewResolver(opts.Config)
	}
	if opts.DisallowRemote {
		rr := *r
		rr.AllowRemote = false
		r = &rr
	}
	src, err := r.Resolve(ctx, input)
	if err != nil {
		return nil, err
	}
	out := InstallMany([]Request{{Source: src, Input: input}}, opts)
	return out[0].Result, out[0].Err
}

// InstallMany installs several resolved requests. Requests that share a
// repository and version are fetched with a single clone. Each request
// succeeds or fails independently.
func InstallMany(reqs []Request, opts InstallOptions) []Outcome {
	ctx := opts.ctx()
	outcomes := make([]Outcome, len(reqs))
	for i := range reqs {
		outcomes[i].Request = reqs[i]
	}
	reqs = append([]Request(nil), reqs...) // preflight may refine requests

	plan, err := newPlan(opts)
	if err != nil {
		for i := range outcomes {
			outcomes[i].Err = err
		}
		return outcomes
	}
	plan.cleanStaleStaging()

	// Preflight (no network): policy, confirmation, lock comparison.
	type pending struct {
		idx int
		pin string // commit to fetch
	}
	groups := map[string][]pending{}
	var order []string
	for i := range reqs {
		if err := ctx.Err(); err != nil {
			outcomes[i].Err = err
			continue
		}
		res, pin, err := plan.preflight(&reqs[i])
		if err != nil || res != nil {
			outcomes[i].Result, outcomes[i].Err = res, err
			continue
		}
		key := groupKey(reqs[i].Source, pin)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], pending{idx: i, pin: pin})
	}

	// Fetch each repository/version once, then install its skills.
	for _, key := range order {
		items := groups[key]
		first := reqs[items[0].idx]
		var paths []string
		for _, it := range items {
			paths = append(paths, reqs[it.idx].Source.Path)
		}
		co, err := plan.checkout(ctx, first.Source, items[0].pin, paths)
		if err != nil {
			for _, it := range items {
				outcomes[it.idx].Err = err
			}
			continue
		}
		for _, it := range items {
			res, err := plan.installOne(ctx, reqs[it.idx], co)
			outcomes[it.idx].Result, outcomes[it.idx].Err = res, err
		}
		co.cleanup()
	}
	return outcomes
}

func groupKey(src repository.Source, pin string) string {
	ref := src.Ref
	if pin != "" {
		ref = pin
	}
	return src.Kind + "\x00" + src.URL + "\x00" + ref
}

// plan holds the per-invocation install context.
type plan struct {
	opts       InstallOptions
	targetDirs []string
	scopeLabel string
	centralDir string
}

func newPlan(opts InstallOptions) (*plan, error) {
	p := &plan{opts: opts}
	if len(opts.Agents) > 0 {
		for _, agentName := range opts.Agents {
			agentType, ok := config.ResolveAgentType(agentName)
			if !ok {
				return nil, codedf(CodeInvalidInput, "unknown agent %q (supported: %s)", agentName, strings.Join(config.GetSupportedAgentNames(), ", "))
			}
			dir, err := config.GetAgentSkillsDir(agentType, opts.Global)
			if err != nil {
				return nil, fmt.Errorf("failed to get skills dir for agent %s: %w", agentName, err)
			}
			if dir == "" {
				return nil, fmt.Errorf("no skills directory configured for agent %s", agentName)
			}
			p.targetDirs = append(p.targetDirs, dir)
		}
		p.scopeLabel = strings.Join(opts.Agents, ", ")
		if opts.Global {
			p.scopeLabel += " (global)"
		}
	} else if opts.Global {
		dir, err := config.GetSkillsDirByScope(true)
		if err != nil {
			return nil, fmt.Errorf("failed to get global skills dir: %w", err)
		}
		p.targetDirs = []string{dir}
		p.scopeLabel = "global"
	} else if opts.Config != nil {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("failed to get working directory: %w", err)
		}
		p.targetDirs = opts.Config.GetActiveSkillsDirs(wd)
		p.scopeLabel = "project"
	} else {
		p.targetDirs = []string{config.StoreDir(".")}
		p.scopeLabel = "project"
	}

	p.centralDir = config.StoreDir(".")
	if opts.Global {
		dir, err := config.GetSkillsDirByScope(true)
		if err != nil {
			return nil, fmt.Errorf("failed to get global skills dir: %w", err)
		}
		p.centralDir = dir
	}
	return p, nil
}

func (p *plan) stagingRoot() string {
	return filepath.Join(p.centralDir, stagingDirName)
}

// cleanStaleStaging removes staging leftovers from killed processes, including
// the location used by earlier versions (next to the skills directory).
func (p *plan) cleanStaleStaging() {
	for _, root := range []string{p.stagingRoot(), filepath.Join(filepath.Dir(p.centralDir), stagingDirName)} {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > staleStagingAge {
				_ = os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
		_ = os.Remove(root) // only succeeds when empty
	}
}

func (p *plan) nameFor(req Request) string {
	if req.Name != "" {
		return req.Name
	}
	return req.Source.Name
}

// enterprise returns the enterprise policy, if any.
func (p *plan) enterprise() *config.EnterpriseConfig {
	if p.opts.Config == nil {
		return nil
	}
	return p.opts.Config.Enterprise
}

// authorize applies the source policy and, for sources found through a remote
// registry, asks for confirmation. verb is what is about to happen.
func (p *plan) authorize(req *Request, verb string) error {
	src := req.Source
	label := src.Display()

	if ent := p.enterprise(); ent != nil && len(ent.AllowedSources) > 0 {
		if src.IsLocal() {
			return codedf(CodePolicyBlocked, "enterprise policy: installing from local directories is not allowed (allowed sources: %s)", strings.Join(ent.AllowedSources, ", "))
		}
		if !config.IsSourceAllowed(src.PolicyPath(), ent.AllowedSources) {
			return codedf(CodePolicyBlocked, "enterprise policy: source %s is not allowed (allowed sources: %s)", src.PolicyPath(), strings.Join(ent.AllowedSources, ", "))
		}
	}

	if src.Remote && !p.opts.Yes {
		prompt := fmt.Sprintf("%q was resolved via %s to %s. %s it?", req.Input, src.Origin, label, verb)
		if p.opts.Confirm == nil {
			return codedf(CodeConfirmationRequired, "%q was resolved via a remote registry (%s) to %s; re-run with --yes to confirm, or install it by explicit source: ask install %s", req.Input, src.Origin, label, label)
		}
		if !p.opts.Confirm(prompt) {
			return codedf(CodeCanceled, "installation of %s canceled", label)
		}
	}
	return nil
}

// preflight applies policy and compares the request with ask.lock. It
// returns a non-nil result when nothing needs to be fetched, or the commit
// to pin the fetch to.
func (p *plan) preflight(req *Request) (*Result, string, error) {
	if err := p.authorize(req, "Install"); err != nil {
		return nil, "", err
	}

	name := p.nameFor(*req)
	if err := config.ValidateSkillName(name); err != nil {
		return nil, "", withCode(CodeInvalidName, err)
	}
	return p.compareWithLock(name, req)
}

// compareWithLock decides, for skill name, whether the request is a no-op,
// a conflict, or should be pinned to the locked commit. When the request does
// not name a version and the lock does, req.Source.Ref is set to the locked
// ref so the reinstall keeps tracking the same tag or branch.
func (p *plan) compareWithLock(name string, req *Request) (*Result, string, error) {
	src := req.Source
	force := p.opts.Force || req.Force
	centralPath := filepath.Join(p.centralDir, name)
	_, statErr := os.Lstat(centralPath)
	exists := statErr == nil

	lf, err := config.LoadLockFileByScope(p.opts.Global)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read ask.lock: %w", err)
	}
	entry := lf.GetEntry(name)

	if entry == nil {
		if exists && !force {
			return nil, "", &ConflictError{Msg: fmt.Sprintf("%s already exists but is not recorded in ask.lock (it was not installed by ask, or ask.lock was lost); use --force to replace it with %s", centralPath, src.Display())}
		}
		return nil, req.Commit, nil
	}

	locked, lerr := repository.SourceFromRecord(kindOf(entry), entry.URL, entry.Path, entry.Ref)
	sameLocation := lerr == nil && !entry.Legacy() && locked.SameLocation(src)
	if entry.Legacy() && lerr == nil {
		// v1 entries could record imprecise URLs; compare repositories only.
		sameLocation = locked.RepoKey() == src.RepoKey()
	}
	sameVersion := src.Ref == "" || src.Ref == entry.Ref || strings.EqualFold(src.Ref, entry.Commit)
	if req.Commit != "" {
		sameVersion = strings.EqualFold(req.Commit, entry.Commit)
	}

	// Updates (req.Force) and restores (req.Integrity) replace the installed
	// files; never discard local modifications without an explicit --force.
	if exists && !p.opts.Force && (req.Force || req.Integrity != "") && entry.Integrity != "" && !dirMatches(centralPath, entry.Integrity) {
		return nil, "", p.localModificationsError(name, centralPath)
	}
	if force {
		return nil, req.Commit, nil
	}
	if !sameLocation {
		switch {
		case entry.Legacy():
			return nil, "", &ConflictError{Msg: fmt.Sprintf("ask.lock has a legacy (v1) entry for %q from %s; run `ask lock-install` to upgrade ask.lock, or use --force to replace it with %s", name, displayLocked(entry), src.Display())}
		case !exists:
			return nil, "", &ConflictError{Msg: fmt.Sprintf("ask.lock records a different skill named %q (from %s); refusing to replace it with %s. Run `ask lock-install` to restore the locked one, or use --force to replace it", name, displayLocked(entry), src.Display())}
		default:
			return nil, "", &ConflictError{Msg: fmt.Sprintf("a different skill named %q is already installed from %s; refusing to replace it with %s. Uninstall it first (ask uninstall %s) or use --force to replace it", name, displayLocked(entry), src.Display(), name)}
		}
	}
	if !sameVersion {
		return nil, "", &ConflictError{Msg: fmt.Sprintf("%s is already installed at %s; to switch to %s run `ask install %s --force` (or `ask update %s` to move to the latest version)", name, versionLabel(entry.Ref, entry.Commit), versionLabel(src.Ref, req.Commit), installHint(src), name)}
	}
	if exists {
		// Same skill and version, and (checked above) no local modifications
		// when restoring: nothing to fetch; just make sure the links exist.
		links, err := p.planLinks(name, centralPath, []string{entry.Integrity}, false, false)
		if err != nil {
			return nil, "", err
		}
		if _, err := p.applyLinks(links, centralPath); err != nil {
			return nil, "", err
		}
		return &Result{Name: name, Source: src, Commit: entry.Commit, Integrity: entry.Integrity, Status: StatusUnchanged}, "", nil
	}
	pin := req.Commit
	if pin == "" && (src.Ref == "" || src.Ref == entry.Ref || strings.EqualFold(src.Ref, entry.Commit)) {
		// Reproduce the locked version, and keep tracking the locked ref.
		pin = entry.Commit
		req.Source.Ref = entry.Ref
	}
	return nil, pin, nil
}

// forceHint tells the user how to override a conflict for skill name in the
// context of the current command.
func (p *plan) forceHint(name string) string {
	if p.opts.ForceCommand != "" {
		return "run `" + p.opts.ForceCommand + " " + name + "`"
	}
	return "use --force"
}

func (p *plan) localModificationsError(name, centralPath string) error {
	return &ConflictError{LocalModifications: true, Msg: fmt.Sprintf("%s has local modifications: %s differs from ask.lock (run `ask skill outdated` to list modified skills); %s to discard the changes", name, centralPath, p.forceHint(name))}
}

func kindOf(e *config.LockEntry) string {
	if e.IsLocal() {
		return config.SourceLocal
	}
	return config.SourceGit
}

func dirMatches(dir, integrity string) bool {
	h, err := filesystem.HashDir(dir)
	return err == nil && h == integrity
}

func displayLocked(e *config.LockEntry) string {
	s := strings.TrimSuffix(strings.TrimPrefix(e.URL, "https://"), ".git")
	if e.Path != "" {
		s += "/" + e.Path
	}
	return s
}

// installHint renders src as an argument for `ask install`.
func installHint(src repository.Source) string {
	if src.IsLocal() {
		return src.URL
	}
	if strings.EqualFold(src.Host, "github.com") {
		hint := src.PolicyPath()
		if src.Ref != "" {
			hint += "@" + src.Ref
		}
		return hint
	}
	return src.Display()
}

func versionLabel(ref, commit string) string {
	switch {
	case ref != "" && commit != "" && strings.EqualFold(ref, commit):
		return shortSHA(commit)
	case ref != "" && commit != "":
		return ref + " (" + shortSHA(commit) + ")"
	case ref != "":
		return ref
	case commit != "":
		return shortSHA(commit)
	default:
		return "the default branch"
	}
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// checkoutDir is a materialized source tree.
type checkoutDir struct {
	root    string
	commit  string
	cleanup func()
}

// symlinkAncestor returns rel or the first of its parent directories that is
// a symbolic link in the fetched commit ("" if none, or for local sources).
func (c *checkoutDir) symlinkAncestor(ctx context.Context, rel string) string {
	if c.commit == "" {
		return ""
	}
	links, err := git.SymlinkEntries(ctx, c.root)
	if err != nil {
		return ""
	}
	set := map[string]bool{}
	for _, l := range links {
		set[l] = true
	}
	segs := strings.Split(rel, "/")
	for i := 1; i <= len(segs); i++ {
		if p := strings.Join(segs[:i], "/"); set[p] {
			return p
		}
	}
	return ""
}

// checkout fetches src at pin (or src.Ref) with the given sparse paths.
func (p *plan) checkout(ctx context.Context, src repository.Source, pin string, paths []string) (*checkoutDir, error) {
	if src.IsLocal() {
		return &checkoutDir{root: src.URL, cleanup: func() {}}, nil
	}
	ref := src.Ref
	if pin != "" {
		ref = pin
	}
	sparse := uniqueNonEmpty(paths)
	if len(sparse) != len(paths) {
		sparse = nil // a root-level skill needs the whole tree
	}

	tmp, err := os.MkdirTemp("", "ask-fetch-*")
	if err != nil {
		return nil, fmt.Errorf("create temp directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }

	fmt.Printf("Fetching %s%s...\n", strings.TrimSuffix(strings.TrimPrefix(src.URL, "https://"), ".git"), refSuffix(ref))
	fctx, cancel := context.WithTimeout(ctx, git.CloneTimeout)
	defer cancel()

	var creds *git.Credentials
	if src.Private {
		creds = src.Credentials()
	}
	dest := filepath.Join(tmp, "repo")
	commit, err := git.Fetch(fctx, git.FetchOptions{URL: src.URL, Ref: ref, Paths: sparse, Dest: dest, Auth: creds})
	if err != nil && creds == nil && git.IsAuthError(err) {
		if c := src.Credentials(); c != nil {
			_ = os.RemoveAll(dest)
			commit, err = git.Fetch(fctx, git.FetchOptions{URL: src.URL, Ref: ref, Paths: sparse, Dest: dest, Auth: c})
		} else {
			err = codedf(CodeNotFound, "could not access %s: the repository does not exist or is private (%s): %w", src.URL, github.CredentialHint(src.Host), err)
		}
	}
	if err != nil {
		cleanup()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if pin != "" && !strings.EqualFold(commit, pin) {
		cleanup()
		return nil, codedf(CodeIntegrity, "fetched commit %s but ask.lock requires %s", commit, pin)
	}
	return &checkoutDir{root: dest, commit: commit, cleanup: cleanup}, nil
}

func refSuffix(ref string) string {
	if ref == "" {
		return ""
	}
	if git.IsFullSHA(ref) {
		return "@" + shortSHA(ref)
	}
	return "@" + ref
}

func uniqueNonEmpty(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// locate returns the directory of src's skill in the checkout, after checking
// path containment and that it has a SKILL.md.
func (c *checkoutDir) locate(ctx context.Context, src repository.Source) (string, error) {
	dir := c.root
	if src.Path != "" {
		d, err := git.ContainedPath(c.root, src.Path)
		if err != nil {
			if link := c.symlinkAncestor(ctx, src.Path); link != "" {
				return "", codedf(CodeUnsafeSymlink, "%s: %q is a symbolic link in the repository; ASK does not follow symlinks (they could point outside the repository), so it cannot be installed", src.Display(), link)
			}
			code := CodeUnsafeSymlink // resolves outside the repository
			switch {
			case errors.Is(err, git.ErrPathNotFound):
				code = CodeNotFound
			case git.ValidateSubdir(src.Path) != nil:
				code = CodeInvalidInput
			}
			return "", codedf(code, "%s: %w", src.Display(), err)
		}
		dir = d
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", codedf(CodeNotFound, "%s: path %q not found in the repository", src.Display(), src.Path)
	}
	if !skill.FindSkillMD(dir) {
		return "", notASkillError(src, dir)
	}
	return dir, nil
}

// installOne verifies, stages, commits and records one skill from a checkout.
func (p *plan) installOne(ctx context.Context, req Request, co *checkoutDir) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src := req.Source

	srcDir, err := co.locate(ctx, src)
	if err != nil {
		return nil, err
	}

	name, desc := p.nameFor(req), ""
	if meta, err := skill.ParseSkillMD(srcDir); err == nil && meta != nil {
		desc = meta.Description
		if req.Name == "" {
			if safe := sanitizeSkillName(meta.Name); safe != "" {
				name = safe
			}
		}
	}
	if desc == "" {
		desc = "Skill installed from " + src.Display()
	}
	if err := config.ValidateSkillName(name); err != nil {
		return nil, withCode(CodeInvalidName, err)
	}
	if name != p.nameFor(req) {
		// SKILL.md renamed the skill: re-run the lock comparison for the real name.
		res, _, err := p.compareWithLock(name, &req)
		if err != nil || res != nil {
			return res, err
		}
	}

	// stage
	if err := os.MkdirAll(p.stagingRoot(), 0o755); err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	stageParent, err := os.MkdirTemp(p.stagingRoot(), name+"-")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stageParent)
		_ = os.Remove(p.stagingRoot()) // only succeeds when empty
	}()
	stage := filepath.Join(stageParent, name)
	if err := filesystem.CopyDir(srcDir, stage); err != nil {
		return nil, fmt.Errorf("copy %s: %w", src.Display(), err)
	}

	integrity, err := filesystem.HashDir(stage)
	if err != nil {
		return nil, err
	}
	if req.Integrity != "" && integrity != req.Integrity {
		return nil, integrityError(name, req, src, co.commit, integrity)
	}

	gate, err := p.trustGate(name, stage)
	if err != nil {
		return nil, err
	}

	createEnvFile(stage)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// commit + record under the scope lock
	unlock, err := config.LockScope(ctx, p.opts.Global)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Re-check under the lock: another request in this batch or another ask
	// process may have installed this name since the preflight check.
	if res, _, err := p.compareWithLock(name, &req); err != nil || res != nil {
		return res, err
	}

	// Check every agent link location before touching anything, so that a
	// conflict leaves the installed version (and ask.lock) unchanged. The
	// copy currently installed is still in place, so plain copies made where
	// symlinks are unavailable can be recognized as ask's own. Only an
	// explicit --force may replace other files there (req.Force merely allows
	// a version change, e.g. for `ask update`).
	centralPath := filepath.Join(p.centralDir, name)
	var known []string
	if prev, lerr := config.LoadLockFileByScope(p.opts.Global); lerr == nil {
		if e := prev.GetEntry(name); e != nil {
			known = append(known, e.Integrity)
		}
	}
	known = append(known, integrity)
	links, err := p.planLinks(name, centralPath, known, true, p.opts.Force)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(p.centralDir, 0o755); err != nil {
		return nil, fmt.Errorf("create skills directory %s: %w", p.centralDir, err)
	}
	swap, err := filesystem.SwapDir(stage, centralPath)
	if err != nil {
		return nil, err
	}
	res := &Result{Name: name, Source: req.Source, Commit: co.commit, Integrity: integrity, Grade: gate.grade, Score: gate.score, Warnings: gate.warnings, Status: StatusInstalled}
	if swap.Replaced() {
		res.Status = StatusUpdated
	}
	undoLinks, err := p.applyLinks(links, centralPath)
	if err == nil {
		err = p.record(res, desc)
	}
	if err != nil {
		// Keep disk and ask.lock consistent: restore the previous version.
		if rbErr := swap.Rollback(); rbErr != nil {
			err = fmt.Errorf("%w; restoring the previous version of %s also failed: %v", err, name, rbErr)
		}
		undoLinks()
		return nil, err
	}
	if w := swap.Commit(); w != nil {
		ui.Warn(w.Error())
	}
	p.printResult(res)
	return res, nil
}

// integrityError explains a content-hash mismatch against ask.lock.
func integrityError(name string, req Request, src repository.Source, commit, got string) error {
	if req.Commit != "" && strings.EqualFold(req.Commit, commit) {
		// The commit is content-addressed, so upstream cannot have changed it.
		return codedf(CodeIntegrity, "integrity check failed for %s: ask.lock records %s, but commit %s of %s produced %s on this machine. "+
			"The commit is the one in ask.lock, so the files differ because of how they were checked out or recorded: "+
			"e.g. Git LFS or a git filter configured on this machine, or an ask.lock entry that was edited or merged by hand. "+
			"Refusing to install; if you trust this source, run `ask install %s --force` to re-pin it with the files checked out here",
			name, req.Integrity, shortSHA(commit), src.Display(), got, installHint(src))
	}
	return codedf(CodeIntegrity, "integrity check failed for %s: ask.lock records %s, but %s now contains %s (commit %s); the content behind this version changed upstream. "+
		"Refusing to install; inspect the source, then run `ask install %s --force` to accept the new content",
		name, req.Integrity, src.Display(), got, shortSHA(commit), installHint(src))
}

// notASkillError explains a missing SKILL.md and suggests nested skills.
func notASkillError(src repository.Source, dir string) error {
	var nested []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(nested) >= 5 {
			return filepath.SkipDir
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "SKILL.md") {
			if rel, err := filepath.Rel(dir, filepath.Dir(p)); err == nil && rel != "." {
				nested = append(nested, path.Join(src.Display(), filepath.ToSlash(rel)))
			}
		}
		return nil
	})
	msg := fmt.Sprintf("%s is not a skill: no SKILL.md found", src.Display())
	if len(nested) > 0 {
		msg += "; it contains skills such as: " + strings.Join(nested, ", ")
	}
	return &Error{Code: CodeNotASkill, Err: errors.New(msg)}
}

// gateResult is the outcome of a passed trust gate. score is nil when the
// score could not be computed.
type gateResult struct {
	grade    string
	score    *float64
	warnings []string
}

// trustGate scores the exact files about to be installed and refuses them
// below the minimum grade. Warnings of an accepted skill are printed, so the
// user learns why it is not graded A.
func (p *plan) trustGate(name, dir string) (gateResult, error) {
	allow := p.opts.AllowUntrusted || p.opts.SkipScore
	minGrade := skill.GradeD
	if p.opts.MinScore != "" {
		g := skill.ScoreGrade(strings.ToUpper(strings.TrimSpace(p.opts.MinScore)))
		switch g {
		case skill.GradeA, skill.GradeB, skill.GradeC, skill.GradeD, skill.GradeF:
			minGrade = g
		default:
			return gateResult{}, codedf(CodeInvalidInput, "invalid --min-score %q: use one of A, B, C, D, F", p.opts.MinScore)
		}
	}

	res, err := skill.ScoreSkill(dir, nil)
	if err != nil {
		if allow {
			warnUntrusted(name, fmt.Sprintf("its trust score could not be computed (%v)", err))
			return gateResult{grade: "?"}, nil
		}
		return gateResult{}, codedf(CodeTrustBlocked, "could not compute the trust score for %s: %w (use --allow-untrusted to install anyway)", name, err)
	}
	grade := string(res.Grade)
	passed := gateResult{grade: grade, score: &res.TotalScore, warnings: res.Warnings}
	if res.Grade != skill.GradeF && !skill.GradeBelowThreshold(res.Grade, minGrade) {
		printWarnings(name, res.Warnings)
		return passed, nil
	}

	fmt.Fprintf(os.Stderr, "\nTrust score for %s: %.0f/100 (Grade %s)\n  %s\n", name, res.TotalScore, grade, ui.Sanitize(res.Summary))
	for _, cat := range res.Categories {
		fmt.Fprint(os.Stderr, categoryReport(cat))
	}
	printWarnings(name, res.Warnings)
	if allow {
		warnUntrusted(name, fmt.Sprintf("it scored grade %s", grade))
		return passed, nil
	}
	threshold := string(minGrade)
	report := &TrustReport{Grade: grade, Score: res.TotalScore, Blockers: res.Blockers, Warnings: res.Warnings}
	if res.Grade == skill.GradeF {
		return gateResult{}, &Error{Code: CodeTrustBlocked, Trust: report, Err: fmt.Errorf("refusing to install %s: trust grade F (%.0f/100) is always blocked; review the findings above (ask check) and pass --allow-untrusted only if you trust this code", name, res.TotalScore)}
	}
	return gateResult{}, &Error{Code: CodeTrustBlocked, Trust: report, Err: fmt.Errorf("refusing to install %s: trust grade %s is below the minimum grade %s; review the findings above, lower --min-score, or pass --allow-untrusted", name, grade, threshold)}
}

// printWarnings lists the security warnings of a skill on stderr.
func printWarnings(name string, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "! Security warnings in %s:\n", name)
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "    %s\n", ui.Sanitize(w))
	}
}

// categoryReport renders a weak or skipped score category for the trust-gate
// report ("" for categories that need no attention). Skipped categories
// (e.g. an unknown publisher) do not count towards the total, so no score is
// shown for them.
func categoryReport(cat skill.ScoreCategory) string {
	if cat.Skipped {
		return fmt.Sprintf("  - %s: n/a (not counted)\n", cat.Name)
	}
	if cat.Score >= 70 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  - %s: %.0f/100\n", cat.Name, cat.Score)
	for _, d := range cat.Deducts {
		fmt.Fprintf(&b, "    -%.0f %s\n", d.Points, d.Reason)
	}
	return b.String()
}

func warnUntrusted(name, why string) {
	fmt.Fprintf(os.Stderr, "\n!!! WARNING: installing %s although %s.\n!!! --allow-untrusted bypassed the trust check. Review the skill before letting an agent use it.\n\n", name, why)
}

// createEnvFile creates .env from .env.example when absent.
func createEnvFile(dir string) {
	example := filepath.Join(dir, ".env.example")
	env := filepath.Join(dir, ".env")
	if _, err := os.Stat(example); err != nil {
		return
	}
	if _, err := os.Lstat(env); os.IsNotExist(err) {
		if err := filesystem.CopyFile(example, env); err == nil {
			ui.Debug("Created .env from .env.example")
		}
	}
}

// linkKind is what applyLinks does at one agent link location.
type linkKind int

const (
	linkCreate         linkKind = iota // nothing there yet
	linkReplaceSymlink                 // a dangling link, or another link with --force
	linkReplaceCopy                    // a plain copy (ask's own, or anything with --force)
)

type linkAction struct {
	dest      string
	kind      linkKind
	oldTarget string // linkReplaceSymlink: the previous link text
}

// planLinks decides, without changing anything, what must happen at every
// agent link location for skill name. A symlink to ask's copy is left alone;
// a missing or dangling entry is (re)created. A plain directory is only
// replaced when it is a copy ask made (symlink fallback, recognized by its
// content hash matching ask's copy or one of known) and refresh is set, or
// with force. Anything else is a ConflictError: user data is never deleted
// without --force.
func (p *plan) planLinks(name, centralPath string, known []string, refresh, force bool) ([]linkAction, error) {
	absCentral, err := filepath.Abs(centralPath)
	if err != nil {
		return nil, err
	}
	centralHash, centralHashed := "", false
	isOurs := func(dest string) bool {
		h, err := filesystem.HashDir(dest)
		if err != nil {
			return false
		}
		if !centralHashed {
			centralHashed = true
			if fi, err := os.Lstat(centralPath); err == nil && fi.IsDir() {
				centralHash, _ = filesystem.HashDir(centralPath)
			}
		}
		if centralHash != "" && h == centralHash {
			return true
		}
		for _, k := range known {
			if k != "" && h == k {
				return true
			}
		}
		return false
	}

	var actions []linkAction
	for _, dir := range p.targetDirs {
		dest := filepath.Join(dir, name)
		absDest, err := filepath.Abs(dest)
		if err != nil {
			return nil, err
		}
		if absDest == absCentral || sameDir(dir, filepath.Dir(centralPath)) {
			continue // the agent directory is the skills directory (or a link to it)
		}
		fi, err := os.Lstat(dest)
		if os.IsNotExist(err) {
			actions = append(actions, linkAction{dest: dest, kind: linkCreate})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", dest, err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			oldTarget, _ := os.Readlink(dest)
			if linksTo(dest, oldTarget, absCentral) {
				continue
			}
			resolved, terr := filepath.EvalSymlinks(dest)
			if terr == nil && !force {
				return nil, &ConflictError{Msg: fmt.Sprintf("%s is a link to %s, not to ask's copy of %s; move it away or %s to replace it", dest, resolved, name, p.forceHint(name))}
			}
			actions = append(actions, linkAction{dest: dest, kind: linkReplaceSymlink, oldTarget: oldTarget})
			continue
		}
		if fi.IsDir() && isOurs(dest) {
			if refresh || force {
				actions = append(actions, linkAction{dest: dest, kind: linkReplaceCopy})
			}
			continue
		}
		if !force {
			what := "a file"
			if fi.IsDir() {
				what = "a directory whose contents differ from ask's copy"
			}
			return nil, &ConflictError{Msg: fmt.Sprintf("%s already exists and is %s, not a link created by ask; refusing to overwrite it. Move it away, or %s to replace it with ask's %s", dest, what, p.forceHint(name), name)}
		}
		actions = append(actions, linkAction{dest: dest, kind: linkReplaceCopy})
	}
	return actions, nil
}

// sameDir reports whether a and b are the same existing directory, e.g. an
// agent skills directory that is a symlink to the central skills directory.
func sameDir(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// linksTo reports whether the symlink at dest with link text target points
// at absCentral (compared by path, so it also holds before absCentral exists).
func linksTo(dest, target, absCentral string) bool {
	if target == "" {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(dest), target)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	if abs == absCentral {
		return true
	}
	a, aerr := filepath.EvalSymlinks(abs)
	c, cerr := filepath.EvalSymlinks(absCentral)
	return aerr == nil && cerr == nil && a == c
}

// applyLinks carries out planned link actions. It returns a function that
// undoes the applied actions (best effort), for rolling back a failed
// install after the previous version of the skill has been restored.
func (p *plan) applyLinks(actions []linkAction, centralPath string) (undo func(), err error) {
	var done []linkAction
	undo = func() {
		for i := len(done) - 1; i >= 0; i-- {
			a := done[i]
			_ = os.RemoveAll(a.dest)
			switch a.kind {
			case linkReplaceSymlink:
				if a.oldTarget != "" {
					_ = os.Symlink(a.oldTarget, a.dest)
				}
			case linkReplaceCopy:
				if _, err := os.Stat(centralPath); err == nil {
					_ = filesystem.CreateSymlinkOrCopy(centralPath, a.dest)
				}
			}
		}
	}
	for _, a := range actions {
		if a.kind != linkCreate {
			if err := os.RemoveAll(a.dest); err != nil {
				return undo, fmt.Errorf("replace %s: %w", a.dest, err)
			}
		}
		done = append(done, a)
		if err := os.MkdirAll(filepath.Dir(a.dest), 0o755); err != nil {
			return undo, fmt.Errorf("create skills directory %s: %w", filepath.Dir(a.dest), err)
		}
		if err := filesystem.CreateSymlinkOrCopy(centralPath, a.dest); err != nil {
			return undo, fmt.Errorf("link %s into %s: %w", filepath.Base(centralPath), filepath.Dir(a.dest), err)
		}
	}
	return undo, nil
}

// record writes ask.yaml and ask.lock. The caller holds the scope lock.
// ask.lock is always written (it is what makes the skill "installed by ask");
// a missing project ask.yaml is not created here. If ask.lock cannot be
// written, ask.yaml is restored so both stay consistent.
func (p *plan) record(res *Result, desc string) error {
	src := res.Source
	cfg, err := config.LoadConfigByScope(p.opts.Global)
	if err != nil {
		if p.opts.Global || !os.IsNotExist(err) {
			return fmt.Errorf("%s could not be recorded: cannot read %s: %w", res.Name, configFileLabel(p.opts.Global), err)
		}
		ui.Debug("ask.yaml not found; recording " + res.Name + " in ask.lock only (run 'ask init' to track dependencies in ask.yaml)")
		cfg = nil
	}

	lf, err := config.LoadLockFileByScope(p.opts.Global)
	if err != nil {
		return fmt.Errorf("%s could not be recorded: cannot read ask.lock: %w", res.Name, err)
	}
	kind := config.SourceGit
	if src.IsLocal() {
		kind = config.SourceLocal
	}
	entry := config.LockEntry{
		Name:        res.Name,
		Source:      kind,
		URL:         src.URL,
		Path:        src.Path,
		Ref:         src.Ref,
		Commit:      res.Commit,
		Integrity:   res.Integrity,
		InstalledAt: time.Now().UTC().Truncate(time.Second),
	}
	prevEntry := lf.GetEntry(res.Name)
	lockChanged := prevEntry == nil || prevEntry.Legacy() || !sameLockEntry(*prevEntry, entry)

	// ask.yaml first; undone below if ask.lock cannot be written.
	var restoreConfig func()
	if cfg != nil {
		info := config.SkillInfo{Name: res.Name, Description: desc, URL: src.URL, Path: src.Path, Ref: src.Ref}
		prev := cfg.GetSkillInfo(res.Name)
		if prev == nil || *prev != info {
			var prevCopy *config.SkillInfo
			if prev != nil {
				c := *prev
				prevCopy = &c
			}
			cfg.AddSkillInfo(info)
			if err := cfg.SaveByScope(p.opts.Global); err != nil {
				return fmt.Errorf("%s could not be recorded: %s could not be updated: %w", res.Name, configFileLabel(p.opts.Global), err)
			}
			restoreConfig = func() {
				if prevCopy != nil {
					cfg.AddSkillInfo(*prevCopy)
				} else {
					cfg.RemoveSkillInfo(res.Name)
					cfg.RemoveSkill(res.Name)
				}
				_ = cfg.SaveByScope(p.opts.Global)
			}
		}
	}

	if !lockChanged {
		return nil // reproduced exactly what the lock says: leave ask.lock untouched
	}
	lf.AddEntry(entry)
	if err := lf.SaveByScope(p.opts.Global); err != nil {
		if restoreConfig != nil {
			restoreConfig()
		}
		return fmt.Errorf("%s could not be recorded: ask.lock could not be updated: %w", res.Name, err)
	}
	return nil
}

// sameLockEntry reports whether two entries pin the same thing.
func sameLockEntry(a, b config.LockEntry) bool {
	return a.Source == b.Source && a.URL == b.URL && a.Path == b.Path && a.Ref == b.Ref &&
		a.Commit == b.Commit && a.Integrity == b.Integrity
}

func configFileLabel(global bool) string {
	if global {
		return "~/.ask/config.yaml"
	}
	return "ask.yaml"
}

func (p *plan) printResult(res *Result) {
	verb := "Installed"
	if res.Status == StatusUpdated {
		verb = "Updated"
	}
	version := versionLabel(res.Source.Ref, res.Commit)
	if res.Source.IsLocal() {
		version = "local"
	}
	grade := ""
	if res.Grade != "" {
		grade = ", grade " + res.Grade
	}
	fmt.Printf("✓ %s %s (%s%s) from %s\n", verb, res.Name, version, grade, res.Source.Display())
	for _, dir := range p.targetDirs {
		if agent := resolveAgentFromDir(dir); agent != "" {
			ui.Debug(fmt.Sprintf("  linked: %s (%s)", agent, dir))
		} else {
			ui.Debug(fmt.Sprintf("  linked: %s", dir))
		}
	}
}

// sanitizeSkillName turns a SKILL.md name into a safe directory name.
func sanitizeSkillName(raw string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, raw)
	for strings.Contains(safe, "--") {
		safe = strings.ReplaceAll(safe, "--", "-")
	}
	safe = strings.Trim(safe, ".-")
	if len(safe) > 100 {
		safe = safe[:100]
	}
	if safe == "" || safe == "." || safe == ".." {
		return ""
	}
	return safe
}

// resolveAgentFromDir tries to identify the agent name from a skills directory path
func resolveAgentFromDir(dir string) string {
	if dir == config.StoreDir(".") {
		return "agent (default)"
	}
	for _, agentName := range config.GetSupportedAgentNames() {
		agentType, ok := config.ResolveAgentType(agentName)
		if !ok {
			continue
		}
		agentCfg := config.SupportedAgents[agentType]
		if strings.HasSuffix(dir, agentCfg.ProjectDir) || strings.HasSuffix(dir, agentCfg.GlobalDir) {
			return agentName
		}
	}
	return ""
}
