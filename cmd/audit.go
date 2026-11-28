package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

// AuditReport represents the full audit report (JSON format).
type AuditReport struct {
	SchemaVersion string            `json:"schema_version"`
	GeneratedAt   time.Time         `json:"generated_at"`
	Version       string            `json:"version"` // ASK version
	Scope         string            `json:"scope"`   // "project" or "global"
	TotalSkills   int               `json:"total_skills"`
	TotalFindings int               `json:"total_findings"`
	CriticalCount int               `json:"critical_count"`
	WarningCount  int               `json:"warning_count"`
	InfoCount     int               `json:"info_count"`
	Suppressed    int               `json:"suppressed_count"`
	Skills        []AuditSkillEntry `json:"skills"`
}

// AuditSkillEntry represents one skill in the audit
type AuditSkillEntry struct {
	Name        string          `json:"name"`
	Path        string          `json:"path"`
	URL         string          `json:"url,omitempty"`
	Version     string          `json:"version,omitempty"`
	Commit      string          `json:"commit,omitempty"`
	InstalledAt string          `json:"installed_at,omitempty"`
	Source      string          `json:"source,omitempty"`
	Findings    []skill.Finding `json:"findings,omitempty"`
	Suppressed  []skill.Finding `json:"suppressed,omitempty"`
	Status      string          `json:"status"` // "clean", "info", "warning", "critical", "error", "broken-link"
	Error       string          `json:"error,omitempty"`
}

const auditSchemaVersion = "2"

var auditCmd = &cobra.Command{
	Use:   "audit",
	Short: "Generate a security audit report of installed skills",
	Long: `Scan all installed skills and generate a comprehensive security audit report.

Skills are collected from the ASK skills directory, the skills_dir and tool
targets configured in ask.yaml, and every supported agent directory
(.claude/skills, .cursor/skills, ...; with --global the user-level ones).
Symlinked skills are followed and each skill is scanned once.

Installed skills are third-party code, so inline ask:ignore comments are not
honored. Suppressions from ~/.ask/askcheck.yaml (fully trusted) and from
./.askcheck.yaml (project config: INFO and WARNING only, never CRITICAL)
apply and are listed separately.

Exit codes: 0 no critical findings, 1 critical findings, 2 a skill could not be scanned.

Output formats: console (default), json, html, markdown, sarif`,
	Example: `  # Console audit
  ask audit

  # Generate JSON report
  ask audit --format json --output audit-report.json

  # Generate HTML report
  ask audit --format html --output audit-report.html

  # Audit global skills
  ask audit --global`,
	Run: runAudit,
}

func runAudit(cmd *cobra.Command, _ []string) {
	global, _ := cmd.Flags().GetBool("global")
	format, _ := cmd.Flags().GetString("format")
	output, _ := cmd.Flags().GetString("output")
	if code := executeAudit(global, format, output, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}

func executeAudit(global bool, format, output string, stdout, stderr io.Writer) int {
	if format == "" || format == "console" {
		format = "console"
	} else if format = skill.NormalizeReportFormat(format); format == "" {
		fprintf(stderr, "Error: unsupported format (use console, json, html, markdown or sarif)\n")
		return exitCheckError
	}

	cwd, err := os.Getwd()
	if err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return exitCheckError
	}
	lockFile, _ := config.LoadLockFileByScope(global)
	userCfg, projectCfg, err := loadCheckConfigs("", cwd, false, global, false, stderr)
	if err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return exitCheckError
	}
	opts := skill.ScanOptions{UserConfig: userCfg, ProjectConfig: projectCfg, HonorInline: false}

	scope := "project"
	if global {
		scope = "global"
	}
	report := AuditReport{SchemaVersion: auditSchemaVersion, GeneratedAt: time.Now(), Version: Version, Scope: scope}
	aggregated := &skill.CheckResult{SkillName: "installed skills (" + scope + ")", Findings: []skill.Finding{}}

	disc := skill.DiscoverSkillsDetailed(installedSkillRoots(cwd, global))
	found, broken := disc.Skills, disc.Broken
	for _, u := range disc.Unreadable {
		aggregated.Errors = append(aggregated.Errors, fmt.Sprintf("%s: directory could not be read", formatPathForDisplay(u)))
	}
	for _, d := range found {
		name := filepath.Base(d.Path)
		entry := AuditSkillEntry{Name: name, Path: formatPathForDisplay(d.Path), Status: "clean"}
		if lockFile != nil {
			if le := lockFile.GetEntry(name); le != nil {
				entry.URL, entry.Version, entry.Commit, entry.Source = le.URL, le.Version, le.Commit, le.Source
				if !le.InstalledAt.IsZero() {
					entry.InstalledAt = le.InstalledAt.Format(time.RFC3339)
				}
			}
		}

		result, scanErr := skill.CheckSafetyWithOptions(d.Path, opts)
		if scanErr != nil {
			entry.Status, entry.Error = "error", scanErr.Error()
			aggregated.Errors = append(aggregated.Errors, fmt.Sprintf("%s: %v", entry.Path, scanErr))
			report.Skills = append(report.Skills, entry)
			continue
		}
		label := name
		if entry.Version != "" {
			label += " (" + entry.Version + ")"
		}
		result.SkillName = label
		for i := range result.Findings {
			result.Findings[i].Module = label
		}
		for i := range result.Suppressed {
			result.Suppressed[i].Module = label
		}
		result.ScannedModules = []string{label}
		entry.Findings, entry.Suppressed = result.Findings, result.Suppressed
		entry.Status = auditStatus(result)
		aggregated.Merge(result, entry.Path)
		report.Skills = append(report.Skills, entry)
	}
	for _, b := range broken {
		report.Skills = append(report.Skills, AuditSkillEntry{
			Name: filepath.Base(b.Path), Path: formatPathForDisplay(b.Path), Status: "broken-link",
			Error: "symlink target missing: " + b.Target,
		})
	}

	report.TotalSkills = len(found)
	report.CriticalCount, report.WarningCount, report.InfoCount = aggregated.CountBySeverity()
	report.TotalFindings = len(aggregated.Findings)
	report.Suppressed = len(aggregated.Suppressed)

	failOn := skill.SeverityCritical
	var content string
	switch format {
	case "console":
		printAuditConsole(stdout, report, aggregated)
	case "json":
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fprintf(stderr, "Error marshaling report: %v\n", err)
			return exitCheckError
		}
		content = string(data)
	default:
		content, err = skill.RenderReport(aggregated, format, skill.ReportOptions{ToolVersion: Version, FailOn: failOn})
		if err != nil {
			fprintf(stderr, "Error generating report: %v\n", err)
			return exitCheckError
		}
	}
	if format != "console" {
		if output != "" {
			if err := os.WriteFile(output, []byte(content), 0600); err != nil {
				fprintf(stderr, "Error writing report: %v\n", err)
				return exitCheckError
			}
			fprintf(stderr, "Audit report saved to %s\n", output)
		} else {
			fprintln(stdout, content)
		}
	}

	if len(aggregated.Errors) > 0 || aggregated.Incomplete {
		return exitCheckError
	}
	if !skill.Passed(aggregated, failOn) {
		return exitCheckFindings
	}
	return exitCheckClean
}

func auditStatus(r *skill.CheckResult) string {
	c, w, i := r.CountBySeverity()
	switch {
	case c > 0:
		return "critical"
	case w > 0:
		return "warning"
	case i > 0:
		return "info"
	default:
		return "clean"
	}
}

func printAuditConsole(w io.Writer, report AuditReport, aggregated *skill.CheckResult) {
	fprintf(w, "Security Audit Report (%s)\n", report.Scope)
	fprintln(w, "==============================")
	fprintf(w, "Skills scanned: %d\n", report.TotalSkills)
	fprintf(w, "Findings: %d Critical, %d Warning, %d Info (%d suppressed)\n\n",
		report.CriticalCount, report.WarningCount, report.InfoCount, report.Suppressed)

	for _, s := range report.Skills {
		name := ui.Sanitize(s.Name)
		switch s.Status {
		case "critical", "error":
			fprintf(w, "  %s %s", color.RedString("✗"), name)
		case "warning", "broken-link":
			fprintf(w, "  %s %s", color.YellowString("!"), name)
		default:
			fprintf(w, "  %s %s", color.GreenString("✓"), name)
		}
		if s.Version != "" {
			fprintf(w, " (%s)", ui.Sanitize(s.Version))
		}
		fprintf(w, "  %s\n", color.New(color.Faint).Sprint(ui.Sanitize(s.Path)))
		if s.Error != "" {
			fprintf(w, "    %s %s\n", color.RedString("[ERROR]"), ui.Sanitize(s.Error))
		}
		for _, f := range s.Findings {
			switch f.Severity {
			case skill.SeverityCritical:
				fprintf(w, "    %s %s %s (%s)\n", color.RedString("[CRITICAL]"), ui.Sanitize(f.RuleID), ui.Sanitize(f.Description), ui.Sanitize(consoleLocation(f)))
			case skill.SeverityWarning:
				fprintf(w, "    %s %s %s (%s)\n", color.YellowString("[WARNING]"), ui.Sanitize(f.RuleID), ui.Sanitize(f.Description), ui.Sanitize(consoleLocation(f)))
			}
		}
	}

	switch {
	case len(aggregated.Errors) > 0:
		fprintf(w, "\n%s %d skill(s) could not be scanned.\n", color.RedString("!"), len(aggregated.Errors))
	case report.CriticalCount > 0:
		fprintf(w, "\n%s Critical issues found. Review and fix before deployment.\n", color.RedString("!"))
	case report.TotalSkills == 0:
		fprintf(w, "\nNo installed skills found.\n")
	default:
		fprintf(w, "\n%s No critical issues in %d skill(s).\n", color.GreenString("✓"), report.TotalSkills)
	}
}

func init() {
	rootCmd.AddCommand(auditCmd)
	auditCmd.Flags().String("format", "console", "Output format: console, json, html, markdown, sarif")
	auditCmd.Flags().StringP("output", "o", "", "Write report to file")
}
