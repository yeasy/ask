// Package skill provides core skill manipulation and security checking logic.
package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Severity represents the severity of a security finding
type Severity string

const (
	// SeverityInfo indicates informational findings
	SeverityInfo Severity = "INFO"
	// SeverityWarning indicates potential issues
	SeverityWarning Severity = "WARNING"
	// SeverityCritical indicates critical vulnerabilities
	SeverityCritical Severity = "CRITICAL"
)

// SeverityRank orders severities: 0 unknown, 1 info, 2 warning, 3 critical.
func SeverityRank(s Severity) int {
	switch s {
	case SeverityCritical:
		return 3
	case SeverityWarning:
		return 2
	case SeverityInfo:
		return 1
	default:
		return 0
	}
}

// AtLeast reports whether s is as severe as, or more severe than, min.
func (s Severity) AtLeast(minSeverity Severity) bool {
	return SeverityRank(s) >= SeverityRank(minSeverity)
}

// ParseSeverity parses a case-insensitive severity name (info, warning, critical).
func ParseSeverity(s string) (Severity, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "info":
		return SeverityInfo, nil
	case "warning", "warn":
		return SeverityWarning, nil
	case "critical", "crit":
		return SeverityCritical, nil
	default:
		return "", fmt.Errorf("invalid severity %q (want info, warning or critical)", s)
	}
}

// Finding categories. Security findings are everything except CategoryFormat;
// the trust score maps categories onto its Security/Transparency/Quality dimensions.
const (
	CategorySecret          = "secret"
	CategoryExecution       = "execution"
	CategoryObfuscation     = "obfuscation"
	CategoryExfiltration    = "exfiltration"
	CategoryPromptInjection = "prompt-injection"
	CategoryNetwork         = "network"
	CategoryFile            = "file"
	CategoryScan            = "scan"
	CategoryFormat          = "format"
	CategoryCustom          = "custom"
)

// Suppression kinds recorded on suppressed findings.
const (
	SuppressedByConfig  = "config"         // trusted user/project configuration
	SuppressedByInline  = "inline"         // ask:ignore comment in the scanned file
	SuppressedByBundled = "bundled-config" // .askcheck.yaml shipped inside the skill (INFO only)
)

// Rule represents a security check rule.
type Rule struct {
	ID          string
	Description string
	Severity    Severity
	Category    string
	Remediation string
	Regex       *regexp.Regexp
	// Keywords are lowercase literals used as a cheap prefilter: the regex is
	// evaluated only if the lowercased line contains at least one of them.
	Keywords []string
	// Redact marks the match as a secret; SecretGroup is the submatch index
	// holding the secret value (0 = whole match).
	Redact      bool
	SecretGroup int
	// Validate optionally rejects candidate matches (false-positive filtering).
	// m holds submatch byte offsets as returned by FindAllStringSubmatchIndex.
	Validate func(line string, m []int) bool
	// Followup, when set, is consulted for candidates rejected by Validate:
	// the candidate is reported only if Followup accepts the next line.
	Followup func(nextLine string) bool
	// ScanBinary also applies the rule to binary (non-text) file content.
	ScanBinary bool
	// SkipExts lists lowercase file extensions the rule does not apply to.
	SkipExts []string
	Tags     []string
	// nonASCII limits the rule to lines containing non-ASCII bytes.
	nonASCII bool
}

// Suppression describes why a finding was suppressed.
type Suppression struct {
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Finding represents a single issue found in a skill.
type Finding struct {
	RuleID      string       `json:"rule_id"`
	Severity    Severity     `json:"severity"`
	Category    string       `json:"category,omitempty"`
	Description string       `json:"description"`
	Remediation string       `json:"remediation,omitempty"`
	Module      string       `json:"module,omitempty"` // The skill or module name where this finding occurred
	File        string       `json:"file,omitempty"`
	Line        int          `json:"line,omitempty"`
	Match       string       `json:"match,omitempty"` // Redacted for secrets; sanitized for display by callers
	Suppression *Suppression `json:"suppression,omitempty"`
}

// IsSecurity reports whether the finding is a security finding (as opposed to
// a SKILL.md format/quality finding).
func (f Finding) IsSecurity() bool { return f.Category != CategoryFormat }

// Fingerprint returns a stable identifier for the finding that does not depend
// on its line number, so results can be deduplicated across runs (SARIF
// partialFingerprints, baselines).
func (f Finding) Fingerprint() string {
	h := sha256.Sum256([]byte(f.RuleID + "\x00" + filepath.ToSlash(f.File) + "\x00" + strings.TrimSpace(f.Match)))
	return hex.EncodeToString(h[:16])
}

// ScanStats summarizes scan coverage.
type ScanStats struct {
	FilesScanned    int   `json:"files_scanned"`
	BytesScanned    int64 `json:"bytes_scanned"`
	FilesNotScanned int   `json:"files_not_scanned"`
}

// CheckResult contains all findings for a skill (or an aggregated project).
type CheckResult struct {
	SkillName      string    `json:"skill_name"`
	Findings       []Finding `json:"findings"`
	Suppressed     []Finding `json:"suppressed,omitempty"`
	ScannedModules []string  `json:"scanned_modules,omitempty"` // List of all modules scanned, including clean ones
	Stats          ScanStats `json:"stats"`
	// Errors lists modules that could not be scanned at all (project mode).
	Errors []string `json:"errors,omitempty"`
}

// Merge appends another result's findings, prefixing file paths with prefix.
func (r *CheckResult) Merge(other *CheckResult, prefix string) {
	if other == nil {
		return
	}
	fix := func(f Finding) Finding {
		if f.Module == "" {
			f.Module = other.SkillName
		}
		if prefix != "" && f.File != "" {
			f.File = filepath.ToSlash(filepath.Join(prefix, f.File))
		} else if prefix != "" {
			f.File = filepath.ToSlash(filepath.Join(prefix, "SKILL.md"))
		}
		return f
	}
	for _, f := range other.Findings {
		r.Findings = append(r.Findings, fix(f))
	}
	for _, f := range other.Suppressed {
		r.Suppressed = append(r.Suppressed, fix(f))
	}
	if len(other.ScannedModules) > 0 {
		r.ScannedModules = append(r.ScannedModules, other.ScannedModules...)
	} else {
		r.ScannedModules = append(r.ScannedModules, other.SkillName)
	}
	r.Stats.FilesScanned += other.Stats.FilesScanned
	r.Stats.BytesScanned += other.Stats.BytesScanned
	r.Stats.FilesNotScanned += other.Stats.FilesNotScanned
	r.Errors = append(r.Errors, other.Errors...)
}

// CountBySeverity returns the number of (unsuppressed) findings per severity.
func (r *CheckResult) CountBySeverity() (critical, warning, info int) {
	return countSeverities(r.Findings)
}

// HasFindingsAtOrAbove reports whether any unsuppressed finding is at least min.
func (r *CheckResult) HasFindingsAtOrAbove(minSeverity Severity) bool {
	if r == nil {
		return false
	}
	for _, f := range r.Findings {
		if f.Severity.AtLeast(minSeverity) {
			return true
		}
	}
	return false
}

// ScanOptions controls how a skill is scanned.
type ScanOptions struct {
	// UserConfig is a trusted configuration (from --config, the project root
	// or ~/.ask/askcheck.yaml). It may suppress any finding; suppressed
	// findings are still reported in CheckResult.Suppressed.
	UserConfig *CheckConfig
	// HonorInline enables `ask:ignore RULE-ID reason` comments in scanned
	// files. Inline comments are written by the skill author, so they can only
	// suppress INFO/WARNING findings unless UserConfig.AllowInlineCritical is set.
	// Leave disabled when assessing third-party skills.
	HonorInline bool
	// MaxTotalBytes caps the content scanned per skill (default 64 MiB).
	// Exceeding it is reported as a CRITICAL SCAN-BUDGET-EXCEEDED finding.
	MaxTotalBytes int64
	// MaxFiles caps the number of files examined (default 50,000).
	MaxFiles int
	// PathPrefix is the skill's path as displayed in project reports (e.g.
	// "skills/pdf"); trusted path patterns are also matched against it.
	PathPrefix string
}

const (
	defaultMaxTotalBytes = 64 << 20
	defaultMaxFiles      = 50000
)

// CheckSafety performs security checks on a skill directory with conservative
// defaults: inline suppressions are ignored and no user configuration is
// applied. A .askcheck.yaml bundled in the skill can only add rules and
// silence INFO findings. Per-file problems never abort the scan; they become
// findings. An error is returned only if skillPath itself cannot be scanned.
func CheckSafety(skillPath string) (*CheckResult, error) {
	return CheckSafetyWithOptions(skillPath, ScanOptions{})
}

// CheckSafetyWithOptions is CheckSafety with explicit options.
func CheckSafetyWithOptions(skillPath string, opts ScanOptions) (*CheckResult, error) {
	info, err := os.Stat(skillPath)
	if err != nil {
		return nil, fmt.Errorf("cannot access %s: %w", skillPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", skillPath)
	}
	// Installed skills are often symlinks into a shared store; scan the target.
	root, err := filepath.EvalSymlinks(skillPath)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve %s: %w", skillPath, err)
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if opts.MaxTotalBytes <= 0 {
		opts.MaxTotalBytes = defaultMaxTotalBytes
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = defaultMaxFiles
	}

	s := newScanner(root, opts)
	s.checkFormat(filepath.Base(skillPath))
	s.loadBundledConfig()
	s.walk()
	return s.finish(), nil
}
