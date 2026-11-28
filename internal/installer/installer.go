// Package installer installs skills reproducibly.
//
// Installing a skill runs these steps:
//
//	resolve  input -> repository.Source (canonical URL, path, ref)
//	check    compare with ask.lock: no-op, conflict, or pin to the locked commit
//	fetch    one shallow sparse fetch per (repository, ref); exact commit or error
//	verify   path containment, SKILL.md, content hash vs lock, trust score gate
//	stage    copy into a staging directory next to the skills directory
//	commit   atomic rename into place, then link into every agent directory
//	record   update ask.yaml and ask.lock under an inter-process lock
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
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

// stagingDirName is created next to the central skills directory (same
// filesystem) to stage installs before they are renamed into place.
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
	// source or version, or a directory ask did not install.
	Force bool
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
	Status    Status
}

// Outcome pairs a request with its result or error.
type Outcome struct {
	Request Request
	Result  *Result
	Err     error
}

// ConflictError reports that a different skill or version is already
// installed under the same name.
type ConflictError struct{ Msg string }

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
	for i, req := range reqs {
		if err := ctx.Err(); err != nil {
			outcomes[i].Err = err
			continue
		}
		res, pin, err := plan.preflight(req)
		if err != nil || res != nil {
			outcomes[i].Result, outcomes[i].Err = res, err
			continue
		}
		key := groupKey(req.Source, pin)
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
				return nil, fmt.Errorf("unknown agent %q (supported: %s)", agentName, strings.Join(config.GetSupportedAgentNames(), ", "))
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
		p.targetDirs = []string{config.DefaultSkillsDir}
		p.scopeLabel = "project"
	}

	p.centralDir = config.DefaultSkillsDir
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
	return filepath.Join(filepath.Dir(p.centralDir), stagingDirName)
}

// cleanStaleStaging removes staging leftovers from killed processes.
func (p *plan) cleanStaleStaging() {
	entries, err := os.ReadDir(p.stagingRoot())
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > staleStagingAge {
			_ = os.RemoveAll(filepath.Join(p.stagingRoot(), e.Name()))
		}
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

// preflight applies policy and compares the request with ask.lock. It
// returns a non-nil result when nothing needs to be fetched, or the commit
// to pin the fetch to.
func (p *plan) preflight(req Request) (*Result, string, error) {
	src := req.Source
	label := src.Display()

	if ent := p.enterprise(); ent != nil && len(ent.AllowedSources) > 0 {
		if src.IsLocal() {
			return nil, "", fmt.Errorf("enterprise policy: installing from local directories is not allowed (allowed sources: %s)", strings.Join(ent.AllowedSources, ", "))
		}
		if !config.IsSourceAllowed(src.PolicyPath(), ent.AllowedSources) {
			return nil, "", fmt.Errorf("enterprise policy: source %s is not allowed (allowed sources: %s)", src.PolicyPath(), strings.Join(ent.AllowedSources, ", "))
		}
	}

	if src.Remote && !p.opts.Yes {
		prompt := fmt.Sprintf("%q was resolved via %s to %s. Install it?", req.Input, src.Origin, label)
		if p.opts.Confirm == nil {
			return nil, "", fmt.Errorf("%q was resolved via a remote registry (%s) to %s; re-run with --yes to confirm, or install it by explicit source: ask install %s", req.Input, src.Origin, label, label)
		}
		if !p.opts.Confirm(prompt) {
			return nil, "", fmt.Errorf("installation of %s canceled", label)
		}
	}

	name := p.nameFor(req)
	if err := config.ValidateSkillName(name); err != nil {
		return nil, "", err
	}
	res, pin, err := p.compareWithLock(name, req, false)
	return res, pin, err
}

// compareWithLock decides, for skill name, whether the request is a no-op,
// a conflict, or should be pinned to the locked commit. quiet suppresses
// informational output (used when re-checking right before committing).
func (p *plan) compareWithLock(name string, req Request, quiet bool) (*Result, string, error) {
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
			return nil, "", &ConflictError{Msg: fmt.Sprintf("a different skill named %q is already installed from %s; refusing to replace it with %s. Uninstall it first (ask uninstall --all %s) or use --force to replace it", name, displayLocked(entry), src.Display(), name)}
		}
	}
	if !sameVersion {
		return nil, "", &ConflictError{Msg: fmt.Sprintf("%s is already installed at %s; to switch to %s run `ask install %s --force` (or `ask update %s` to move to the latest version)", name, versionLabel(entry.Ref, entry.Commit), versionLabel(src.Ref, req.Commit), installHint(src), name)}
	}
	if exists {
		if req.Integrity == "" || entry.Integrity == "" || dirMatches(centralPath, entry.Integrity) {
			if err := p.ensureLinks(name, centralPath, false, false); err != nil {
				return nil, "", err
			}
			return &Result{Name: name, Source: src, Commit: entry.Commit, Integrity: entry.Integrity, Status: StatusUnchanged}, "", nil
		}
		// Installed files differ from the lock: reinstall the locked commit.
		if !quiet {
			fmt.Printf("%s differs from ask.lock (modified locally?); reinstalling %s\n", name, shortSHA(entry.Commit))
		}
	}
	pin := req.Commit
	if pin == "" && (src.Ref == "" || src.Ref == entry.Ref) {
		pin = entry.Commit // reproduce the locked version
	}
	return nil, pin, nil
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
			err = fmt.Errorf("could not access %s: the repository does not exist or is private (for private repositories set GITHUB_TOKEN or run `gh auth login`): %w", src.URL, err)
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
		return nil, fmt.Errorf("fetched commit %s but ask.lock requires %s", commit, pin)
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

// installOne verifies, stages, commits and records one skill from a checkout.
func (p *plan) installOne(ctx context.Context, req Request, co *checkoutDir) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src := req.Source

	// verify: path containment and SKILL.md
	srcDir := co.root
	if src.Path != "" {
		d, err := git.ContainedPath(co.root, src.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src.Display(), err)
		}
		srcDir = d
	}
	if fi, err := os.Stat(srcDir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%s: path %q not found in the repository", src.Display(), src.Path)
	}
	if !skill.FindSkillMD(srcDir) {
		return nil, notASkillError(src, srcDir)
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
		return nil, err
	}
	if name != p.nameFor(req) {
		// SKILL.md renamed the skill: re-run the lock comparison for the real name.
		res, _, err := p.compareWithLock(name, req, true)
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
		return nil, fmt.Errorf("integrity check failed for %s: ask.lock has %s but %s@%s contains %s; the upstream content changed (history rewritten?) — refusing to install. Inspect the source, then run `ask install %s --force` to accept the new content", name, req.Integrity, src.Display(), shortSHA(co.commit), integrity, installHint(src))
	}

	grade, err := p.trustGate(name, stage)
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
	if res, _, err := p.compareWithLock(name, req, true); err != nil || res != nil {
		return res, err
	}

	centralPath := filepath.Join(p.centralDir, name)
	_, statErr := os.Lstat(centralPath)
	replaced := statErr == nil
	if err := os.MkdirAll(p.centralDir, 0o755); err != nil {
		return nil, fmt.Errorf("create skills directory %s: %w", p.centralDir, err)
	}
	if err := filesystem.ReplaceDir(stage, centralPath); err != nil {
		return nil, err
	}
	if err := p.ensureLinks(name, centralPath, replaced, p.opts.Force || req.Force); err != nil {
		return nil, err
	}

	res := &Result{Name: name, Source: src, Commit: co.commit, Integrity: integrity, Grade: grade, Status: StatusInstalled}
	if replaced {
		res.Status = StatusUpdated
	}
	if err := p.record(res, desc); err != nil {
		return res, err
	}
	p.printResult(res)
	return res, nil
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
	return errors.New(msg)
}

// trustGate scores the exact files about to be installed.
func (p *plan) trustGate(name, dir string) (string, error) {
	allow := p.opts.AllowUntrusted || p.opts.SkipScore
	minGrade := skill.GradeD
	if p.opts.MinScore != "" {
		g := skill.ScoreGrade(strings.ToUpper(strings.TrimSpace(p.opts.MinScore)))
		switch g {
		case skill.GradeA, skill.GradeB, skill.GradeC, skill.GradeD, skill.GradeF:
			minGrade = g
		default:
			return "", fmt.Errorf("invalid --min-score %q: use one of A, B, C, D, F", p.opts.MinScore)
		}
	}

	res, err := skill.ScoreSkill(dir, nil)
	if err != nil {
		if allow {
			warnUntrusted(name, fmt.Sprintf("its trust score could not be computed (%v)", err))
			return "?", nil
		}
		return "", fmt.Errorf("could not compute the trust score for %s: %w (use --allow-untrusted to install anyway)", name, err)
	}
	grade := string(res.Grade)
	if res.Grade != skill.GradeF && !skill.GradeBelowThreshold(res.Grade, minGrade) {
		return grade, nil
	}

	fmt.Fprintf(os.Stderr, "\nTrust score for %s: %.0f/100 (Grade %s)\n  %s\n", name, res.TotalScore, grade, res.Summary)
	for _, cat := range res.Categories {
		if cat.Score < 70 {
			fmt.Fprintf(os.Stderr, "  - %s: %.0f/100\n", cat.Name, cat.Score)
			for _, d := range cat.Deducts {
				fmt.Fprintf(os.Stderr, "    -%.0f %s\n", d.Points, d.Reason)
			}
		}
	}
	if allow {
		warnUntrusted(name, fmt.Sprintf("it scored grade %s", grade))
		return grade, nil
	}
	threshold := string(minGrade)
	if res.Grade == skill.GradeF {
		return "", fmt.Errorf("refusing to install %s: trust grade F (%.0f/100) is always blocked; review the findings above (ask check) and pass --allow-untrusted only if you trust this code", name, res.TotalScore)
	}
	return "", fmt.Errorf("refusing to install %s: trust grade %s is below the minimum grade %s; review the findings above, lower --min-score, or pass --allow-untrusted", name, grade, threshold)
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

// ensureLinks links centralPath into every target directory. When refresh is
// true (the skill was replaced), plain copies made where symlinks are not
// supported are replaced too.
func (p *plan) ensureLinks(name, centralPath string, refresh, force bool) error {
	absCentral, _ := filepath.Abs(centralPath)
	for _, dir := range p.targetDirs {
		dest := filepath.Join(dir, name)
		if absDest, _ := filepath.Abs(dest); absDest == absCentral {
			continue
		}
		if fi, err := os.Lstat(dest); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				target, terr := filepath.EvalSymlinks(dest)
				realCentral, cerr := filepath.EvalSymlinks(centralPath)
				if terr == nil && cerr == nil && target == realCentral {
					continue
				}
				if !force && terr == nil {
					return &ConflictError{Msg: fmt.Sprintf("%s is a link to %s, not to ask's copy; use --force to replace it", dest, target)}
				}
				if err := os.Remove(dest); err != nil {
					return fmt.Errorf("replace %s: %w", dest, err)
				}
			} else {
				if !refresh && !force {
					continue // an existing copy (symlink fallback) of the same install
				}
				if err := os.RemoveAll(dest); err != nil {
					return fmt.Errorf("replace %s: %w", dest, err)
				}
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create skills directory %s: %w", dir, err)
		}
		if err := filesystem.CreateSymlinkOrCopy(centralPath, dest); err != nil {
			return fmt.Errorf("link %s into %s: %w", name, dir, err)
		}
	}
	return nil
}

// record writes ask.yaml and ask.lock. The caller holds the scope lock.
func (p *plan) record(res *Result, desc string) error {
	cfg, err := config.LoadConfigByScope(p.opts.Global)
	if err != nil {
		if !p.opts.Global && os.IsNotExist(err) {
			ui.Debug("ask.yaml not found; run 'ask init' to track dependencies")
			return nil
		}
		return fmt.Errorf("%s was installed but its config could not be read: %w", res.Name, err)
	}
	src := res.Source
	info := config.SkillInfo{
		Name:        res.Name,
		Description: desc,
		URL:         src.URL,
		Path:        src.Path,
		Ref:         src.Ref,
	}
	if prev := cfg.GetSkillInfo(res.Name); prev == nil || *prev != info {
		cfg.AddSkillInfo(info)
		if err := cfg.SaveByScope(p.opts.Global); err != nil {
			return fmt.Errorf("%s was installed but %s could not be updated: %w", res.Name, configFileLabel(p.opts.Global), err)
		}
	}

	lf, err := config.LoadLockFileByScope(p.opts.Global)
	if err != nil {
		return fmt.Errorf("%s was installed but ask.lock could not be read: %w", res.Name, err)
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
	if prev := lf.GetEntry(res.Name); prev != nil && !prev.Legacy() && sameLockEntry(*prev, entry) {
		return nil // reproduced exactly what the lock says: leave ask.lock untouched
	}
	lf.AddEntry(entry)
	if err := lf.SaveByScope(p.opts.Global); err != nil {
		return fmt.Errorf("%s was installed but ask.lock could not be updated: %w", res.Name, err)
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
	if strings.HasSuffix(dir, config.DefaultSkillsDir) {
		return "agent (default)"
	}
	return ""
}
