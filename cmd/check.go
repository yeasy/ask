package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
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
	Use:   "check [skill-path | project-path | owner/repo[/path]]",
	Short: "Check a skill for security issues",
	Long: `Scan agent skills for security risks: hardcoded secrets, dangerous or
obfuscated commands, data exfiltration, prompt injection (including hidden
Unicode), disguised binaries, symlinks escaping the skill, and SKILL.md
format problems.

TARGET
  A skill directory (contains SKILL.md) is scanned directly. Any other
  directory is scanned as a project: every skill in .agent/skills, skills/,
  agent directories (.claude/skills, ...) and the tree below it is checked.
  Without an argument the current directory is used. A GitHub reference
  (owner/repo[/path] or https://github.com/owner/repo) is cloned to a
  temporary directory and scanned.

EXIT CODES
  0  no findings at or above the fail threshold
  1  findings at or above the fail threshold
  2  usage error, target not found, or a skill could not be scanned
  The fail threshold is CRITICAL by default; with --ci it is --severity.

SUPPRESSIONS
  A trusted .askcheck.yaml (--config, else ./.askcheck.yaml or the project
  root's, else ~/.ask/askcheck.yaml) may suppress any finding by rule ID,
  path or both. A .askcheck.yaml inside a skill may only add rules and
  silence INFO rules. Inline "ask:ignore RULE-ID reason" comments suppress
  non-CRITICAL findings on that line and the next (disable with --strict).
  Suppressed findings are always listed separately and never hidden.`,
	Example: `  ask check ./my-skill
  ask check . --ci                      # fail on warnings and criticals
  ask check . --format sarif -o ask.sarif
  ask check anthropics/skills/skills/pdf --format json`,
	Args: cobra.MaximumNArgs(1),
	Run:  runCheck,
}

var outputFile string

func init() {
	registerCheckFlags(checkCmd)
}

// registerCheckFlags defines the check flags on cmd; it is shared by
// `ask skill check` and the root-level `ask check` alias.
func registerCheckFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Write report to file (format from --format or extension: .md, .html, .json, .sarif)")
	cmd.Flags().Bool("ci", false, "CI mode: exit 1 on any finding at or above --severity (default: only CRITICAL fails)")
	cmd.Flags().String("severity", "warning", "Minimum severity to report: info, warning, critical")
	cmd.Flags().String("format", "", "Output format: console (default), json, html, markdown, sarif")
	cmd.Flags().String("config", "", "Trusted .askcheck.yaml with suppressions and custom rules")
	cmd.Flags().Bool("strict", false, "Ignore inline ask:ignore comments (recommended for third-party skills)")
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
	watch      bool
}

func runCheck(cmd *cobra.Command, args []string) {
	o := checkOptions{output: outputFile}
	if len(args) > 0 {
		o.target, o.hasArg = args[0], true
	}
	o.ci, _ = cmd.Flags().GetBool("ci")
	o.severity, _ = cmd.Flags().GetString("severity")
	o.format, _ = cmd.Flags().GetString("format")
	o.configPath, _ = cmd.Flags().GetString("config")
	o.strict, _ = cmd.Flags().GetBool("strict")
	o.watch, _ = cmd.Flags().GetBool("watch")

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

var remoteTargetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.\-]*/[A-Za-z0-9_.\-]+(?:/[^\s]*)?$`)

// looksRemote reports whether target is a GitHub reference rather than a local path.
func looksRemote(target string) bool {
	if strings.HasPrefix(target, "https://github.com/") {
		return true
	}
	if strings.HasPrefix(target, ".") || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "~") ||
		filepath.IsAbs(target) || strings.Contains(target, `\`) {
		return false
	}
	return remoteTargetRe.MatchString(target)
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

	// Resolve the target.
	var targetPath, label string
	remote := false
	switch {
	case !o.hasArg:
		if targetPath, err = os.Getwd(); err != nil {
			fprintf(stderr, "Error getting current directory: %v\n", err)
			return exitCheckError
		}
		label = formatPathForDisplay(targetPath)
	default:
		if _, statErr := os.Stat(o.target); statErr == nil {
			if targetPath, err = filepath.Abs(o.target); err != nil {
				fprintf(stderr, "Error resolving path: %v\n", err)
				return exitCheckError
			}
			label = formatPathForDisplay(targetPath)
			break
		} else if !looksRemote(o.target) {
			fprintf(stderr, "Error: %s: no such file or directory\n", o.target)
			return exitCheckError
		}
		if config.IsOffline() {
			fprintf(stderr, "Error: %s is not a local path and offline mode prevents cloning it\n", o.target)
			return exitCheckError
		}
		fprintf(stderr, "Fetching %s...\n", o.target)
		cloneRoot, clonedPath, cloneErr := cloneForScore(o.target)
		if cloneErr != nil {
			fprintf(stderr, "Error: %s is neither a local path nor a cloneable GitHub repository: %v\n", o.target, cloneErr)
			return exitCheckError
		}
		defer func() { _ = os.RemoveAll(cloneRoot) }()
		targetPath, label, remote = clonedPath, o.target, true
	}
	if fi, statErr := os.Stat(targetPath); statErr != nil || !fi.IsDir() {
		fprintf(stderr, "Error: %s is not a directory\n", label)
		return exitCheckError
	}

	isSkill := skill.FindSkillMD(targetPath)
	userCfg, err := loadCheckUserConfig(o.configPath, targetPath, isSkill, remote, stderr)
	if err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return exitCheckError
	}
	scanOpts := skill.ScanOptions{UserConfig: userCfg, HonorInline: !o.strict}

	if o.watch {
		runWatchMode(targetPath, o.severity, scanOpts)
		return exitCheckClean
	}

	var result *skill.CheckResult
	if isSkill {
		result, err = skill.CheckSafetyWithOptions(targetPath, scanOpts)
		if err != nil {
			fprintf(stderr, "Error checking skill: %v\n", err)
			return exitCheckError
		}
	} else {
		var found int
		result, found = scanProject(targetPath, label, scanOpts, stderr)
		if found == 0 {
			fprintf(stderr, "No skills found in %s.\n", label)
		}
	}

	filtered := filterBySeverity(result, o.severity)
	opts := skill.ReportOptions{ToolVersion: Version, FailOn: failOn, MinSeverity: minSev}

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
			c, w, i := filtered.CountBySeverity()
			fprintf(stderr, "%s report saved to %s (%d critical, %d warning, %d info, %d suppressed)\n",
				strings.ToUpper(format), o.output, c, w, i, len(filtered.Suppressed))
		} else {
			fprintln(stdout, content)
		}
	}

	if len(result.Errors) > 0 {
		fprintf(stderr, "Error: %d skill(s) could not be scanned.\n", len(result.Errors))
		return exitCheckError
	}
	if !skill.Passed(filtered, failOn) {
		return exitCheckFindings
	}
	return exitCheckClean
}

// loadCheckUserConfig returns the trusted check configuration: --config, else
// .askcheck.yaml in the project root (project scans of local paths) or the
// current directory (when it is not inside the scanned skill), else
// ~/.ask/askcheck.yaml. Configs inside cloned remote repositories are never trusted.
func loadCheckUserConfig(explicit, targetPath string, isSkill, remote bool, stderr io.Writer) (*skill.CheckConfig, error) {
	if explicit != "" {
		cfg, err := skill.LoadCheckConfigFile(explicit)
		if err != nil {
			return nil, fmt.Errorf("--config: %w", err)
		}
		return cfg, nil
	}
	var candidates []string
	if !remote && !isSkill {
		candidates = append(candidates, skill.FindCheckConfig(targetPath))
	}
	if cwd, err := os.Getwd(); err == nil {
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
	if dir, err := config.GetGlobalConfigDir(); err == nil {
		p := filepath.Join(dir, "askcheck.yaml")
		if fi, statErr := os.Stat(p); statErr == nil && fi.Mode().IsRegular() {
			candidates = append(candidates, p)
		}
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		cfg, err := skill.LoadCheckConfigFile(p)
		if err != nil {
			return nil, err
		}
		fprintf(stderr, "Using check configuration %s\n", formatPathForDisplay(cfg.Path()))
		return cfg, nil
	}
	return nil, nil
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

	home, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}

	return path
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
	add(config.DefaultSkillsDir)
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
	found, broken := skill.DiscoverSkills(dedupeStrings(roots))

	aggregated := &skill.CheckResult{SkillName: label, Findings: []skill.Finding{}}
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
	title := ui.Sanitize(result.SkillName)
	if project {
		fprintf(w, "\nSecurity report for %s (%d skill(s))\n", color.CyanString(title), len(result.ScannedModules))
	} else {
		fprintf(w, "\nSecurity report for %s\n", color.CyanString(title))
	}
	rule := strings.Repeat("─", 60)
	fprintln(w, rule)

	findings := sortFindingsForConsole(result.Findings)
	if len(findings) == 0 {
		fprintf(w, "%s No findings at or above %s.\n", color.GreenString("✓"), strings.ToLower(string(opts.MinSeverity)))
	}
	currentModule := ""
	for _, f := range findings {
		if project && f.Module != currentModule {
			currentModule = f.Module
			fprintf(w, "\n%s\n", color.New(color.Bold).Sprint(ui.Sanitize(currentModule)))
		}
		fprintf(w, "%s %s %s\n", severityLabel(f.Severity), color.New(color.Faint).Sprint(ui.Sanitize(f.RuleID)), ui.Sanitize(f.Description))
		fprintf(w, "         at %s\n", ui.Sanitize(consoleLocation(f)))
		if f.Match != "" {
			fprintf(w, "         match: %s\n", ui.Sanitize(f.Match))
		}
		if f.Remediation != "" && f.Severity != skill.SeverityInfo {
			fprintf(w, "         fix: %s\n", ui.Sanitize(f.Remediation))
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
		fprintf(w, "\nSuppressed (%d):\n", len(result.Suppressed))
		for i, f := range sortFindingsForConsole(result.Suppressed) {
			if i == 10 {
				fprintf(w, "  … %d more (use --format json to list all)\n", len(result.Suppressed)-10)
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
	c, wn, i := result.CountBySeverity()
	fprintf(w, "Summary: %d critical, %d warning, %d info · %d suppressed · %d file(s) scanned\n",
		c, wn, i, len(result.Suppressed), result.Stats.FilesScanned)
	if skill.Passed(result, opts.FailOn) {
		fprintf(w, "Result: %s\n", color.GreenString("PASS"))
	} else {
		fprintf(w, "Result: %s (findings at or above %s)\n", color.RedString("FAIL"), strings.ToLower(string(opts.FailOn)))
	}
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
