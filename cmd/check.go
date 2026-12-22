package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

// Exit codes of `ask check` (also used by `ask audit`).
const (
	exitCheckClean    = 0 // no finding at or above the fail threshold
	exitCheckFindings = 1 // findings at or above the fail threshold
	exitCheckError    = 2 // usage error, target not found, or a skill could not be scanned
)

// checkCmd represents the check command
var checkCmd = &cobra.Command{
	Use:   "check [skill-path | project-path | https://github.com/owner/repo[/tree/ref/path]]",
	Short: "Check a skill for security issues",
	Long: `Scan agent skills for security risks: hardcoded secrets, dangerous or
obfuscated commands, data exfiltration, prompt injection (including hidden
Unicode), disguised binaries, symlinks escaping the skill, and SKILL.md
format problems.

TARGET
  A skill directory (contains SKILL.md) is scanned directly. Any other
  directory is scanned as a project: every skill in .agents/skills, skills/,
  agent directories (.claude/skills, ...) and the tree below it is checked.
  Without an argument the current directory is used.
  Remote repositories are scanned only when asked for explicitly: pass an
  https:// URL (e.g. https://github.com/owner/repo/tree/main/skills/pdf) or
  use --remote with any source ask install accepts (owner/repo[/path][@ref],
  <configured-repo>/<skill>). Only the requested directory is fetched. A
  local path that does not exist is an error (exit 2), never a clone.

EXIT CODES
  0  no findings at or above the fail threshold
  1  findings at or above the fail threshold
  2  usage error, target not found, no skills found (--ci), or the scan is
     incomplete (unreadable content, scan budget, file limit or --timeout)
  The fail threshold is CRITICAL by default; with --ci it is --severity.

CONFIGURATION AND SUPPRESSIONS
  Fully trusted: --config FILE, else ~/.ask/askcheck.yaml. May suppress any
  finding by rule ID, path or both.
  Project: an implicit .askcheck.yaml in the project root or the current
  directory. May suppress INFO and WARNING findings but never CRITICAL ones;
  ignored with --strict and for remote targets.
  Bundled: a .askcheck.yaml inside a skill may only add rules and silence
  INFO rules.
  Inline "ask:ignore RULE-ID reason" comments suppress non-CRITICAL
  findings on that line and the next, only for local targets without --ci
  (or with --ci when a fully trusted config sets allow_inline_ignore: true).
  --strict and remote targets never honor them. Suppressed findings are
  always listed separately and never hidden.`,
	Example: `  ask check ./my-skill
  ask check . --ci                      # fail on warnings and criticals
  ask check . --format sarif -o ask.sarif
  ask check https://github.com/anthropics/skills/tree/main/skills/pdf
  ask check --remote anthropics/skills/skills/pdf --format json`,
	Args: checkArgs,
	Run:  runCheck,
}

var outputFile string

// checkExit terminates the process for usage errors (a variable for tests).
var checkExit = os.Exit

// checkUsageError reports a usage error and exits 2. Cobra's own error path
// exits 1, which CI would confuse with "findings".
func checkUsageError(cmd *cobra.Command, err error) error {
	fprintf(cmd.ErrOrStderr(), "Error: %v\nRun '%s --help' for usage.\n", err, cmd.CommandPath())
	checkExit(exitCheckError)
	return err
}

func checkArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 1 {
		return checkUsageError(cmd, fmt.Errorf("accepts at most 1 argument, received %d", len(args)))
	}
	return nil
}

func init() {
	registerCheckFlags(checkCmd)
	for _, c := range []*cobra.Command{checkCmd, checkRootCmd} {
		c.Args = checkArgs
		c.SetFlagErrorFunc(checkUsageError)
	}
}

// registerCheckFlags defines the check flags on cmd; it is shared by
// `ask skill check` and the root-level `ask check` alias.
func registerCheckFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Write report to file (format from --format or extension: .md, .html, .json, .sarif)")
	cmd.Flags().Bool("ci", false, "CI mode: exit 1 on any finding at or above --severity (default: only CRITICAL fails)")
	cmd.Flags().String("severity", "warning", "Minimum severity to report: info, warning, critical")
	cmd.Flags().String("format", "", "Output format: console (default), json, html, markdown, sarif")
	cmd.Flags().String("config", "", "Fully trusted .askcheck.yaml with suppressions and custom rules")
	cmd.Flags().Bool("strict", false, "Ignore inline ask:ignore comments and implicit project .askcheck.yaml files")
	cmd.Flags().Bool("remote", false, "Treat the target as a remote source (owner/repo[/path][@ref], URL or configured repo) and fetch it")
	cmd.Flags().Duration("timeout", skill.DefaultScanTimeout, "Scan time limit per skill; when exceeded the scan fails closed (exit 2). 0 disables")
	cmd.Flags().Bool("watch", false, "Watch mode: re-check on file changes")
}

type checkOptions struct {
	target     string
	hasArg     bool
	output     string
	format     string
	severity   string
	configPath string
	ci         bool
	strict     bool
	remote     bool
	watch      bool
	timeout    time.Duration
}

func runCheck(cmd *cobra.Command, args []string) {
	o := checkOptions{output: outputFile, timeout: skill.DefaultScanTimeout}
	if len(args) > 0 {
		o.target, o.hasArg = args[0], true
	}
	o.ci, _ = cmd.Flags().GetBool("ci")
	o.severity, _ = cmd.Flags().GetString("severity")
	o.format, _ = cmd.Flags().GetString("format")
	o.configPath, _ = cmd.Flags().GetString("config")
	o.strict, _ = cmd.Flags().GetBool("strict")
	o.remote, _ = cmd.Flags().GetBool("remote")
	o.watch, _ = cmd.Flags().GetBool("watch")
	if t, err := cmd.Flags().GetDuration("timeout"); err == nil {
		o.timeout = t
	}

	if code := executeCheck(o, os.Stdout, os.Stderr); code != exitCheckClean {
		os.Exit(code)
	}
}

// filterBySeverity returns a copy of result keeping findings at or above
// minSeverity (unknown values keep everything).
func filterBySeverity(result *skill.CheckResult, minSeverity string) *skill.CheckResult {
	filtered := *result
	minSev, err := skill.ParseSeverity(minSeverity)
	if err != nil {
		minSev = skill.SeverityInfo
	}
	keep := func(in []skill.Finding) []skill.Finding {
		var out []skill.Finding
		for _, f := range in {
			if f.Severity.AtLeast(minSev) {
				out = append(out, f)
			}
		}
		return out
	}
	filtered.Findings = keep(result.Findings)
	filtered.Suppressed = keep(result.Suppressed)
	return &filtered
}

func hasCriticalIssues(result *skill.CheckResult) bool {
	return result.HasFindingsAtOrAbove(skill.SeverityCritical)
}

// reportFormatForFile infers the report format from a file extension.
func reportFormatForFile(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return "html"
	case ".json":
		return "json"
	case ".sarif":
		return "sarif"
	default:
		return "markdown"
	}
}

// isExplicitRemote reports whether target is a URL, which is always remote.
// Anything else is a local path unless --remote is given.
func isExplicitRemote(target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	return strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "http://") ||
		strings.HasPrefix(t, "ssh://") || strings.HasPrefix(t, "git@")
}

// remoteHint explains how to scan a repository when a local path is missing.
func remoteHint(target string) string {
	t := strings.Trim(target, "/")
	if strings.Count(t, "/") < 1 || filepath.IsAbs(target) || strings.HasPrefix(target, ".") {
		return ""
	}
	parts := strings.SplitN(t, "/", 3)
	url := "https://github.com/" + parts[0] + "/" + parts[1]
	if len(parts) == 3 {
		// A path inside the repository needs the /tree/<ref>/ form.
		url += "/tree/HEAD/" + parts[2]
	}
	return fmt.Sprintf("\nTo scan a remote repository, use a URL (%s) or --remote %s.", url, t)
}

func executeCheck(o checkOptions, stdout, stderr io.Writer) int {
	minSev, err := skill.ParseSeverity(o.severity)
	if err != nil {
		fprintf(stderr, "Error: --severity: %v\n", err)
		return exitCheckError
	}
	format := strings.ToLower(strings.TrimSpace(o.format))
	if format == "console" {
		format = ""
	}
	if format != "" {
		if format = skill.NormalizeReportFormat(format); format == "" {
			fprintf(stderr, "Error: --format %q is not supported (use console, json, html, markdown or sarif)\n", o.format)
			return exitCheckError
		}
	}
	if format == "" && o.output != "" {
		format = reportFormatForFile(o.output)
	}
	failOn := skill.SeverityCritical
	if o.ci {
		failOn = minSev
	}
	if o.remote && !o.hasArg {
		fprintf(stderr, "Error: --remote requires a source (owner/repo[/path][@ref] or URL)\n")
		return exitCheckError
	}

	// Resolve the target.
	var targetPath, label string
	var source skill.GitSource
	remote := o.remote || (o.hasArg && isExplicitRemote(o.target))
	switch {
	case remote:
		if o.watch {
			fprintf(stderr, "Error: --watch cannot be used with a remote target\n")
			return exitCheckError
		}
		if config.IsOffline() {
			fprintf(stderr, "Error: %s is a remote source and offline mode prevents fetching it\n", o.target)
			return exitCheckError
		}
		fprintf(stderr, "Fetching %s...\n", ui.Sanitize(o.target))
		cloneRoot, dir, src, commit, fetchErr := fetchRemoteTarget(o.target)
		if fetchErr != nil {
			fprintf(stderr, "Error: cannot fetch %s: %v\n", ui.Sanitize(o.target), fetchErr)
			return exitCheckError
		}
		defer func() { _ = os.RemoveAll(cloneRoot) }()
		targetPath, label = dir, src.Display()
		source = skill.GitSource{Repository: sourceLabel(src.URL, ""), Commit: commit}
	case !o.hasArg:
		if targetPath, err = os.Getwd(); err != nil {
			fprintf(stderr, "Error getting current directory: %v\n", err)
			return exitCheckError
		}
		label = formatPathForDisplay(targetPath)
	default:
		if _, statErr := os.Stat(o.target); statErr != nil {
			fprintf(stderr, "Error: %s: %v%s\n", ui.Sanitize(o.target), statErrText(statErr), remoteHint(o.target))
			return exitCheckError
		}
		if targetPath, err = filepath.Abs(o.target); err != nil {
			fprintf(stderr, "Error resolving path: %v\n", err)
			return exitCheckError
		}
		label = formatPathForDisplay(targetPath)
	}
	if fi, statErr := os.Stat(targetPath); statErr != nil || !fi.IsDir() {
		fprintf(stderr, "Error: %s is not a directory\n", label)
		return exitCheckError
	}
	if _, readErr := os.ReadDir(targetPath); readErr != nil {
		fprintf(stderr, "Error: %s cannot be read: %v\n", label, statErrText(readErr))
		return exitCheckError
	}

	if !remote {
		source = skill.DetectGitSource(targetPath)
	}
	isSkill := skill.FindSkillMD(targetPath)
	userCfg, projectCfg, err := loadCheckConfigs(o.configPath, targetPath, isSkill, remote, o.strict, stderr)
	if err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return exitCheckError
	}
	// Inline ask:ignore comments are written by the skill author: honored
	// only for local targets outside CI, or in CI when a fully trusted config
	// opts in. --strict and remote targets never honor them.
	honorInline := !o.strict && !remote && (!o.ci || (userCfg != nil && userCfg.AllowInlineIgnore))
	timeout := o.timeout
	if timeout == 0 {
		timeout = -1 // --timeout 0: no limit
	}
	scanOpts := skill.ScanOptions{UserConfig: userCfg, ProjectConfig: projectCfg, HonorInline: honorInline, Timeout: timeout}

	if o.watch {
		runWatchMode(targetPath, o.severity, scanOpts)
		return exitCheckClean
	}

	var result *skill.CheckResult
	found := 1
	if isSkill {
		result, err = skill.CheckSafetyWithOptions(targetPath, scanOpts)
		if err != nil {
			fprintf(stderr, "Error checking skill: %v\n", err)
			return exitCheckError
		}
	} else {
		result, found = scanProject(targetPath, label, scanOpts, stderr)
		if found == 0 {
			fprintf(stderr, "Warning: no skills found in %s (looked for SKILL.md in skills/, agent skill directories and the tree below).\n", ui.Sanitize(label))
		}
	}

	filtered := filterBySeverity(result, o.severity)
	opts := skill.ReportOptions{ToolVersion: Version, FailOn: failOn, MinSeverity: minSev, PathPrefix: sarifPathPrefix(targetPath), Source: source}

	if format == "" {
		printConsoleReport(stdout, filtered, opts, !isSkill)
	} else {
		content, renderErr := skill.RenderReport(filtered, format, opts)
		if renderErr != nil {
			fprintf(stderr, "Error generating report: %v\n", renderErr)
			return exitCheckError
		}
		if o.output != "" {
			if writeErr := os.WriteFile(o.output, []byte(content), 0600); writeErr != nil {
				fprintf(stderr, "Error writing report to %s: %v\n", o.output, writeErr)
				return exitCheckError
			}
			fprintf(stderr, "%s report written to %s · %s\n", strings.ToUpper(format), o.output, countsLine(filtered))
		} else {
			fprintln(stdout, content)
		}
	}

	switch {
	case len(result.Errors) > 0:
		fprintf(stderr, "Error: %s could not be scanned; see the scan errors above.\n",
			skill.CountNoun(len(result.Errors), "skill or directory", "skills or directories"))
		return exitCheckError
	case result.Incomplete:
		fprintf(stderr, "Error: the scan is incomplete (unreadable content, scan budget, file limit or timeout); see the SCAN-* findings.\n")
		return exitCheckError
	case found == 0 && o.ci:
		fprintf(stderr, "Error: nothing was scanned (no skills found); failing in --ci mode.\n")
		return exitCheckError
	case !skill.Passed(filtered, failOn):
		return exitCheckFindings
	}
	return exitCheckClean
}

func statErrText(err error) string {
	// Use one wording on every OS (Windows says "The system cannot find the
	// path specified").
	if errors.Is(err, fs.ErrNotExist) {
		return "no such file or directory"
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// fetchRemoteTarget resolves input with the repository resolver (the same
// syntax as ask install) and fetches only the requested directory at the
// requested ref into a temporary directory. It returns that directory's
// root (to remove afterwards) and the directory to scan.
func fetchRemoteTarget(input string) (cloneRoot, dir string, src repository.Source, commit string, err error) {
	cfg, cfgErr := config.LoadConfig()
	if cfgErr != nil || cfg == nil {
		def := config.DefaultConfig()
		cfg = &def
	}
	ctx, cancel := context.WithTimeout(context.Background(), git.CloneTimeout)
	defer cancel()
	resolver := repository.NewResolver(cfg)
	resolver.AllowRemote = false // bare names must be known locally; no registry lookups
	if src, err = resolver.Resolve(ctx, input); err != nil {
		return "", "", src, "", err
	}
	if src.IsLocal() {
		return "", "", src, "", fmt.Errorf("%s is a local directory; pass it without --remote", src.URL)
	}
	tmp, err := os.MkdirTemp("", "ask-check-*")
	if err != nil {
		return "", "", src, "", err
	}
	var paths []string
	if src.Path != "" {
		paths = []string{src.Path}
	}
	dest := filepath.Join(tmp, "repo")
	var creds *git.Credentials
	if src.Private {
		creds = src.Credentials()
	}
	commit, err = git.Fetch(ctx, git.FetchOptions{URL: src.URL, Ref: src.Ref, Paths: paths, Dest: dest, Auth: creds})
	if err != nil && creds == nil && git.IsAuthError(err) {
		if c := src.Credentials(); c != nil {
			_ = os.RemoveAll(dest)
			commit, err = git.Fetch(ctx, git.FetchOptions{URL: src.URL, Ref: src.Ref, Paths: paths, Dest: dest, Auth: c})
		}
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		return "", "", src, "", err
	}
	dir = dest
	if src.Path != "" {
		if dir, err = git.ContainedPath(dest, src.Path); err != nil {
			_ = os.RemoveAll(tmp)
			return "", "", src, "", err
		}
		if fi, statErr := os.Stat(dir); statErr != nil || !fi.IsDir() {
			_ = os.RemoveAll(tmp)
			return "", "", src, "", fmt.Errorf("path %s not found in %s", src.Path, src.Display())
		}
	}
	return tmp, dir, src, commit, nil
}

// sarifPathPrefix returns targetPath relative to the root GitHub code
// scanning resolves SARIF URIs against: the enclosing git repository's top
// level, else the working directory. "" if the target is that root or
// outside it.
func sarifPathPrefix(targetPath string) string {
	target := resolvePath(targetPath)
	base := gitToplevel(target)
	if base == "" {
		if cwd, err := os.Getwd(); err == nil {
			base = resolvePath(cwd)
		}
	}
	if base == "" {
		return ""
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func resolvePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

// gitToplevel returns the closest directory at or above dir containing .git.
func gitToplevel(dir string) string {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// loadCheckConfigs returns the fully trusted configuration (--config, else
// ~/.ask/askcheck.yaml) and the project-trust configuration (an implicit
// .askcheck.yaml in the project root, for project scans, or in the current
// directory when it is not inside the scanned skill). Implicit configs are
// not used with --config, --strict or remote targets.
func loadCheckConfigs(explicit, targetPath string, isSkill, remote, strict bool, stderr io.Writer) (user, project *skill.CheckConfig, err error) {
	if explicit != "" {
		cfg, err := skill.LoadCheckConfigFile(explicit)
		if err != nil {
			return nil, nil, fmt.Errorf("--config: %w", err)
		}
		fprintf(stderr, "Using check configuration %s (trusted)\n", formatPathForDisplay(cfg.Path()))
		return cfg, nil, nil
	}
	if dir, dirErr := config.GetGlobalConfigDir(); dirErr == nil {
		p := filepath.Join(dir, "askcheck.yaml")
		if fi, statErr := os.Stat(p); statErr == nil && fi.Mode().IsRegular() {
			if user, err = skill.LoadCheckConfigFile(p); err != nil {
				return nil, nil, err
			}
			fprintf(stderr, "Using check configuration %s (trusted)\n", formatPathForDisplay(user.Path()))
		}
	}
	if remote || strict {
		return user, nil, nil
	}
	var candidates []string
	if !isSkill {
		candidates = append(candidates, skill.FindCheckConfig(targetPath))
	}
	if cwd, cwdErr := os.Getwd(); cwdErr == nil {
		inside := false
		if isSkill {
			if rel, relErr := filepath.Rel(targetPath, cwd); relErr == nil && !strings.HasPrefix(rel, "..") {
				inside = true
			}
		}
		if !inside {
			candidates = append(candidates, skill.FindCheckConfig(cwd))
		}
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if project, err = skill.LoadCheckConfigFile(p); err != nil {
			return nil, nil, err
		}
		fprintf(stderr, "Using project check configuration %s (cannot suppress CRITICAL findings)\n", formatPathForDisplay(project.Path()))
		return user, project, nil
	}
	return user, nil, nil
}

func formatPathForDisplay(path string) string {
	cwd, err := os.Getwd()
	if err == nil {
		rel, err := filepath.Rel(cwd, path)
		if err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "."
			}
			return rel
		}
	}

	return ui.TildePath(path)
}

// installedSkillRoots returns the directories where skills are installed for
// a project (or globally): the ASK skills dir, the configured skills_dir and
// tool targets, and every supported agent's directory.
func installedSkillRoots(projectRoot string, global bool) []string {
	var roots []string
	add := func(p string) {
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(projectRoot, p)
		}
		roots = append(roots, filepath.Clean(p))
	}
	agents := config.GetSupportedAgentNames()
	if global {
		if dir, err := config.GetGlobalSkillsDir(); err == nil {
			add(dir)
		}
		for _, name := range agents {
			if dir, err := config.GetAgentSkillsDir(config.AgentType(name), true); err == nil {
				add(dir)
			}
		}
		return dedupeStrings(roots)
	}
	add(config.StoreDir(projectRoot))
	if cwd, err := os.Getwd(); err == nil && sameDir(cwd, projectRoot) {
		// ask.yaml is resolved relative to the working directory.
		if cfg, err := config.LoadConfig(); err == nil && cfg != nil {
			add(cfg.GetSkillsDir())
			for _, d := range cfg.GetEnabledSkillsDirs() {
				add(d)
			}
		}
	}
	for _, name := range agents {
		add(config.SupportedAgents[config.AgentType(name)].ProjectDir)
	}
	return dedupeStrings(roots)
}

func sameDir(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// scanProject scans every skill in a project and aggregates the results.
// Skills that cannot be scanned are recorded in result.Errors (never ignored).
func scanProject(rootDir, label string, opts skill.ScanOptions, progress io.Writer) (*skill.CheckResult, int) {
	roots := append(installedSkillRoots(rootDir, false), rootDir, filepath.Join(rootDir, "skills"))
	disc := skill.DiscoverSkillsDetailed(dedupeStrings(roots))
	found, broken := disc.Skills, disc.Broken

	aggregated := &skill.CheckResult{SkillName: label, Findings: []skill.Finding{}}
	for _, u := range disc.Unreadable {
		msg := fmt.Sprintf("%s: directory could not be read", formatPathForDisplay(u))
		fprintf(progress, "  %s %s\n", color.RedString("error:"), ui.Sanitize(msg))
		aggregated.Errors = append(aggregated.Errors, msg)
	}
	for _, b := range broken {
		fprintf(progress, "Warning: broken skill link %s -> %s\n", ui.Sanitize(formatPathForDisplay(b.Path)), ui.Sanitize(b.Target))
	}
	for _, d := range found {
		display := formatPathForDisplay(d.Path)
		fprintf(progress, "Checking %s...\n", ui.Sanitize(display))
		prefix, relErr := filepath.Rel(rootDir, d.Path)
		if relErr != nil || strings.HasPrefix(prefix, "..") {
			prefix = filepath.Base(d.Path)
		}
		skillOpts := opts
		skillOpts.PathPrefix = filepath.ToSlash(prefix)
		result, err := skill.CheckSafetyWithOptions(d.Path, skillOpts)
		if err != nil {
			msg := fmt.Sprintf("%s: %v", display, err)
			fprintf(progress, "  %s %s\n", color.RedString("error:"), ui.Sanitize(msg))
			aggregated.Errors = append(aggregated.Errors, msg)
			continue
		}
		// Label modules by their path: unique, and not controlled by the
		// (untrusted) name in SKILL.md.
		label := filepath.ToSlash(prefix)
		result.SkillName = label
		for i := range result.Findings {
			result.Findings[i].Module = label
		}
		for i := range result.Suppressed {
			result.Suppressed[i].Module = label
		}
		result.ScannedModules = []string{label}
		aggregated.Merge(result, prefix)
	}
	return aggregated, len(found)
}

// ------------------------------------------------------------ console

// fprintf and fprintln write console output; write errors (e.g. a closed
// pipe) are deliberately ignored, as for fmt.Printf.
func fprintf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }

func fprintln(w io.Writer, a ...any) { _, _ = fmt.Fprintln(w, a...) }

func severityLabel(s skill.Severity) string {
	switch s {
	case skill.SeverityCritical:
		return color.New(color.FgRed, color.Bold).Sprint("CRITICAL")
	case skill.SeverityWarning:
		return color.YellowString("WARNING ")
	default:
		return color.BlueString("INFO    ")
	}
}

// printConsoleReport prints a human-readable report. All untrusted text is
// sanitized so file content cannot inject terminal escape sequences.
func printConsoleReport(w io.Writer, result *skill.CheckResult, opts skill.ReportOptions, project bool) {
	faint := color.New(color.Faint).SprintFunc()
	header := "Security report for " + color.CyanString(ui.Sanitize(result.SkillName))
	if project {
		header += " (" + skill.CountNoun(len(result.ScannedModules), "skill", "skills") + ")"
	}
	if src := opts.Source.String(); src != "" {
		header += faint(" · " + ui.Sanitize(src))
	}
	fprintf(w, "\n%s\n", header)
	rule := strings.Repeat("─", 60)
	fprintln(w, rule)

	const indent = "         "
	findings := sortFindingsForConsole(result.Findings)
	if len(findings) == 0 {
		fprintf(w, "%s No issues found at or above %s.\n", color.GreenString("✓"), strings.ToLower(string(opts.MinSeverity)))
	}
	currentModule := ""
	highlight := color.New(color.Bold, color.Underline).SprintFunc()
	for _, f := range findings {
		if project && f.Module != currentModule {
			currentModule = f.Module
			fprintf(w, "\n%s\n", color.New(color.Bold).Sprint(ui.Sanitize(currentModule)))
		}
		fprintf(w, "%s %s %s\n", severityLabel(f.Severity), faint(ui.Sanitize(f.RuleID)), ui.Sanitize(f.Description))
		fprintf(w, "%sat %s\n", indent, ui.Sanitize(consoleLocation(f)))
		if before, match, after := skill.SplitEvidence(f); before+match+after != "" {
			fprintf(w, "%s%s %s%s%s\n", indent, faint("│"), ui.Sanitize(before), highlight(ui.Sanitize(match)), ui.Sanitize(after))
		}
		if f.Remediation != "" && f.Severity != skill.SeverityInfo {
			fprintf(w, "%sfix: %s\n", indent, ui.Sanitize(f.Remediation))
		}
	}

	if project {
		var clean []string
		with := map[string]bool{}
		for _, f := range result.Findings {
			with[f.Module] = true
		}
		for _, m := range result.ScannedModules {
			if !with[m] {
				clean = append(clean, ui.Sanitize(m))
			}
		}
		if len(clean) > 0 {
			sort.Strings(clean)
			fprintf(w, "\n%s Clean: %s\n", color.GreenString("✓"), strings.Join(clean, ", "))
		}
	}

	if len(result.Suppressed) > 0 {
		fprintf(w, "\nSuppressed (%s):\n", skill.FormatCount(len(result.Suppressed)))
		for i, f := range sortFindingsForConsole(result.Suppressed) {
			if i == 10 {
				fprintf(w, "  … %s more (use --format json to list all)\n", skill.FormatCount(len(result.Suppressed)-10))
				break
			}
			by := ""
			if f.Suppression != nil {
				by = f.Suppression.Kind
				if f.Suppression.Reason != "" {
					by += ": " + f.Suppression.Reason
				}
			}
			fprintf(w, "  %-8s %s at %s (%s)\n", f.Severity, ui.Sanitize(f.RuleID), ui.Sanitize(consoleLocation(f)), ui.Sanitize(by))
		}
	}
	for _, e := range result.Errors {
		fprintf(w, "%s %s\n", color.RedString("Scan error:"), ui.Sanitize(e))
	}

	fprintln(w, rule)
	fprintf(w, "Summary: %s · %s scanned\n", countsLine(result), skill.CountNoun(result.Stats.FilesScanned, "file", "files"))
	if skill.Passed(result, opts.FailOn) {
		fprintf(w, "Result:  %s · %s\n", color.GreenString("PASS"), skill.StatusDetail(result, opts.FailOn))
	} else {
		fprintf(w, "Result:  %s · %s\n", color.RedString("FAIL"), skill.StatusDetail(result, opts.FailOn))
	}
}

// countsLine summarizes findings: "1 critical, 2 warnings, 0 info · 0 suppressed",
// or "no findings" (plus any suppressed count) for a clean result.
func countsLine(result *skill.CheckResult) string {
	n := skill.FormatCount
	if len(result.Findings) == 0 {
		if s := len(result.Suppressed); s > 0 {
			return "no findings · " + n(s) + " suppressed"
		}
		return "no findings"
	}
	c, wn, i := result.CountBySeverity()
	return fmt.Sprintf("%s critical, %s, %s info · %s suppressed", n(c), skill.CountNoun(wn, "warning", "warnings"), n(i), n(len(result.Suppressed)))
}

func consoleLocation(f skill.Finding) string {
	switch {
	case f.File == "":
		return "(skill)"
	case f.Line > 0:
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	default:
		return f.File
	}
}

func sortFindingsForConsole(in []skill.Finding) []skill.Finding {
	out := append([]skill.Finding(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		ri, rj := skill.SeverityRank(out[i].Severity), skill.SeverityRank(out[j].Severity)
		if ri != rj {
			return ri > rj
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// ------------------------------------------------------------ watch

func runWatchMode(targetPath, severityFilter string, opts skill.ScanOptions) {
	displayPath := formatPathForDisplay(targetPath)
	fmt.Printf("Watching for changes in %s... (Ctrl+C to stop)\n\n", color.CyanString(ui.Sanitize(displayPath)))

	// Run initial check
	printWatchResult("initial scan", targetPath, severityFilter, opts)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	err := skill.WatchAndCheckWithOptions(ctx, targetPath, opts, func(event string, result *skill.CheckResult, checkErr error) {
		timestamp := time.Now().Format("15:04:05")
		event = ui.Sanitize(event)
		if checkErr != nil {
			fmt.Fprintf(os.Stderr, "[%s] %s error: %v\n", color.YellowString(timestamp), event, ui.Sanitize(checkErr.Error()))
			return
		}

		filtered := filterBySeverity(result, severityFilter)
		criticals, warnings, infos := filtered.CountBySeverity()
		if criticals+warnings+infos == 0 {
			fmt.Printf("[%s] %s modified → %s\n", color.YellowString(timestamp), event, color.GreenString("0 issues ✓"))
			return
		}
		summary := fmt.Sprintf("%d critical, %d warning, %d info", criticals, warnings, infos)
		paint := color.YellowString
		if criticals > 0 {
			paint = color.RedString
		}
		fmt.Printf("[%s] %s modified → %s\n", color.YellowString(timestamp), event, paint(summary))
		for _, f := range filtered.Findings {
			if f.Severity == skill.SeverityCritical {
				fmt.Printf("    %s %s: %s (%s)\n", color.RedString("!"), ui.Sanitize(f.RuleID),
					ui.Sanitize(f.Description), ui.Sanitize(consoleLocation(f)))
			}
		}
	})

	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "Watch error: %v\n", err)
		stop()
		os.Exit(exitCheckError)
	}
}

func printWatchResult(event, targetPath, severityFilter string, opts skill.ScanOptions) {
	timestamp := time.Now().Format("15:04:05")
	result, err := skill.CheckSafetyWithOptions(targetPath, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s] %s error: %v\n", color.YellowString(timestamp), event, err)
		return
	}

	filtered := filterBySeverity(result, severityFilter)
	if len(filtered.Findings) == 0 {
		fmt.Printf("[%s] %s → %s\n", color.YellowString(timestamp), event, color.GreenString("0 issues ✓"))
	} else {
		fmt.Printf("[%s] %s → %d issues found\n", color.YellowString(timestamp), event, len(filtered.Findings))
	}
}
