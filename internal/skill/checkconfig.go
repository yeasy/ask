package skill

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// CheckConfig represents a .askcheck.yaml configuration file.
//
// Trust model:
//   - A config found INSIDE the scanned skill ("bundled") is written by the
//     skill author and therefore untrusted. It may add custom rules and
//     silence INFO-level rules only; ignore_paths, suppressions and
//     allow_inline_critical are not honored (reported as CONFIG-BUNDLED-RESTRICTED).
//   - A config OUTSIDE the skill (--config, project-root .askcheck.yaml, or
//     ~/.ask/askcheck.yaml) is trusted and may suppress any finding. Suppressed
//     findings are never dropped: they are listed in CheckResult.Suppressed.
type CheckConfig struct {
	// Ignore lists rule IDs to suppress (e.g., ["SECRET-GENERIC-TOKEN", "NET-*"]).
	Ignore []string `yaml:"ignore"`
	// IgnorePaths lists file/directory glob patterns whose findings are suppressed
	// (e.g., ["vendor/**", "*.test.js"]). Trusted configs only.
	IgnorePaths []string `yaml:"ignore_paths"`
	// Suppressions are fine-grained, documented suppressions. Trusted configs only.
	Suppressions []SuppressionRule `yaml:"suppressions"`
	// AllowInlineCritical lets `ask:ignore` comments suppress CRITICAL findings.
	// Trusted configs only.
	AllowInlineCritical bool `yaml:"allow_inline_critical"`
	// Rules defines additional custom rules
	Rules []CustomRuleDef `yaml:"rules"`

	// SkillBundled indicates the config was loaded from within a skill directory.
	// This prevents a malicious skill from bundling a config that disables its own security audit.
	SkillBundled bool `yaml:"-"`

	// path and dir record where a trusted config was loaded from.
	path string
	dir  string
}

// SuppressionRule suppresses findings of a rule (optionally limited to a path glob).
type SuppressionRule struct {
	Rule   string `yaml:"rule"`
	Path   string `yaml:"path"`
	Reason string `yaml:"reason"`
}

// CustomRuleDef represents a user-defined rule in .askcheck.yaml
type CustomRuleDef struct {
	ID          string `yaml:"id"`
	Pattern     string `yaml:"pattern"`
	Severity    string `yaml:"severity"`
	Description string `yaml:"description"`
	Remediation string `yaml:"remediation"`
}

// maxCheckConfigSize limits the .askcheck.yaml file size
const maxCheckConfigSize = 256 * 1024 // 256KB

// Limits on custom rules (RE2 is linear-time, but keep configs sane).
const (
	maxCustomRules       = 200
	maxCustomPatternSize = 4096
)

// Path returns the file the config was loaded from (empty for bundled configs).
func (cc *CheckConfig) Path() string {
	if cc == nil {
		return ""
	}
	return cc.path
}

// readFileIfSafe reads a file after verifying it is not a symlink and within size limit.
// Uses Lstat pre-check for symlinks, then open-then-fstat for size validation.
func readFileIfSafe(path string, maxSize int64) ([]byte, error) {
	// Pre-check for symlinks before opening (Lstat does not follow symlinks)
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// Verify via fd (fstat) for size to avoid TOCTOU on size check
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}
	if info.Size() > maxSize {
		return nil, fmt.Errorf("file too large: %d bytes (max %d)", info.Size(), maxSize)
	}
	return io.ReadAll(io.LimitReader(f, maxSize))
}

// LoadCheckConfig loads .askcheck.yaml (or .askcheck.yml) from the given directory.
// Returns nil (no error) if the file does not exist.
func LoadCheckConfig(dir string) (*CheckConfig, error) {
	for _, name := range []string{".askcheck.yaml", ".askcheck.yml"} {
		path := filepath.Join(dir, name)
		data, err := readFileIfSafe(path, maxCheckConfigSize)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		var cfg CheckConfig
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, err
		}
		cfg.path = path
		return &cfg, nil
	}
	return nil, nil
}

// FindCheckConfig returns the path of .askcheck.yaml/.yml in dir, or "".
func FindCheckConfig(dir string) string {
	for _, name := range []string{".askcheck.yaml", ".askcheck.yml"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// LoadCheckConfigFile loads a trusted check configuration from an explicit
// path. Unknown keys are rejected so typos do not silently disable intent.
func LoadCheckConfigFile(path string) (*CheckConfig, error) {
	data, err := readFileIfSafe(path, maxCheckConfigSize)
	if err != nil {
		return nil, err
	}
	var cfg CheckConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, cr := range cfg.Rules {
		if _, err := regexp.Compile(cr.Pattern); err != nil {
			return nil, fmt.Errorf("%s: custom rule %q: invalid pattern: %w", path, cr.ID, err)
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cfg.path = abs
	cfg.dir = filepath.Dir(abs)
	if resolved, err := filepath.EvalSymlinks(cfg.dir); err == nil {
		cfg.dir = resolved
	}
	return &cfg, nil
}

// BuildRules returns the effective rule set: the built-in rules plus custom
// rules. Ignored rules still run; their findings are suppressed (and counted)
// by the scanner rather than silently dropped.
func (cc *CheckConfig) BuildRules() []Rule {
	rules := make([]Rule, 0, len(defaultRules))
	rules = append(rules, defaultRules...)
	if cc == nil {
		return rules
	}
	for i, cr := range cc.Rules {
		if i >= maxCustomRules {
			fmt.Fprintf(os.Stderr, "Warning: only the first %d custom rules are used\n", maxCustomRules)
			break
		}
		if cr.ID == "" || len(cr.Pattern) > maxCustomPatternSize {
			fmt.Fprintf(os.Stderr, "Warning: skipping custom rule %q: missing id or pattern too long\n", cr.ID)
			continue
		}
		compiled, err := regexp.Compile(cr.Pattern)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: skipping custom rule %q: invalid pattern: %v\n", cr.ID, err)
			continue
		}
		sev := SeverityWarning
		if parsed, perr := ParseSeverity(cr.Severity); perr == nil {
			sev = parsed
		}
		desc := cr.Description
		if desc == "" {
			desc = "Custom rule " + cr.ID
		}
		rules = append(rules, Rule{
			ID:          strings.ToUpper(cr.ID),
			Description: desc,
			Severity:    sev,
			Category:    CategoryCustom,
			Remediation: cr.Remediation,
			Regex:       compiled,
		})
	}
	return rules
}

// ignoresRule reports whether the Ignore list matches id (supports a trailing "*").
func (cc *CheckConfig) ignoresRule(id string) bool {
	if cc == nil {
		return false
	}
	return matchRuleList(cc.Ignore, id)
}

func matchRuleList(list []string, id string) bool {
	id = strings.ToUpper(id)
	for _, pat := range list {
		if ruleMatches(pat, id) {
			return true
		}
	}
	return false
}

func ruleMatches(pattern, id string) bool {
	p := strings.ToUpper(strings.TrimSpace(pattern))
	if p == "" {
		return false
	}
	if strings.HasSuffix(p, "*") {
		return strings.HasPrefix(id, strings.TrimSuffix(p, "*"))
	}
	return p == id
}

// suppression returns a Suppression if this trusted config suppresses f.
// relPaths are the candidate paths of the file (relative to the skill root
// and relative to the config's directory).
func (cc *CheckConfig) suppression(f Finding, relPaths []string) *Suppression {
	if cc == nil {
		return nil
	}
	src := filepath.Base(cc.path) // never leak absolute local paths into shared reports
	if cc.ignoresRule(f.RuleID) {
		return &Suppression{Kind: SuppressedByConfig, Source: src, Reason: "rule ignored by configuration"}
	}
	for _, rel := range relPaths {
		if rel != "" && cc.IsPathIgnored(rel) {
			return &Suppression{Kind: SuppressedByConfig, Source: src, Reason: "path ignored by configuration"}
		}
	}
	for _, s := range cc.Suppressions {
		if s.Rule != "" && !ruleMatches(s.Rule, strings.ToUpper(f.RuleID)) {
			continue
		}
		if s.Path != "" {
			matched := false
			for _, rel := range relPaths {
				if rel != "" && pathMatches(s.Path, rel) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if s.Rule == "" && s.Path == "" {
			continue // a blanket suppression is never intended
		}
		reason := s.Reason
		if reason == "" {
			reason = "suppressed by configuration"
		}
		return &Suppression{Kind: SuppressedByConfig, Source: src, Reason: reason}
	}
	return nil
}

// IsPathIgnored returns true if the relative path matches any ignore_paths pattern.
func (cc *CheckConfig) IsPathIgnored(relPath string) bool {
	if cc == nil {
		return false
	}
	for _, pattern := range cc.IgnorePaths {
		if pathMatches(pattern, relPath) {
			return true
		}
	}
	return false
}

// pathMatches matches a glob against a relative path. Supported forms:
// plain globs (matched against the full path and the base name), "**/x"
// (x matched against every sub-path) and "dir/**" (everything under dir).
func pathMatches(pattern, relPath string) bool {
	relPath = filepath.ToSlash(relPath)
	pattern = filepath.ToSlash(pattern)
	if matched, _ := filepath.Match(pattern, relPath); matched {
		return true
	}
	if matched, _ := filepath.Match(pattern, filepath.Base(relPath)); matched {
		return true
	}
	// "**/vendor" matches "src/vendor" but not "src/vendor-tools/file.go";
	// "**/*.min.js" matches "dist/bundle.min.js".
	if strings.HasPrefix(pattern, "**") {
		suffix := strings.TrimPrefix(strings.TrimPrefix(pattern, "**"), "/")
		candidate := relPath
		for {
			if matched, _ := filepath.Match(suffix, candidate); matched {
				return true
			}
			i := strings.IndexByte(candidate, '/')
			if i < 0 {
				break
			}
			candidate = candidate[i+1:]
		}
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		if strings.HasPrefix(relPath, prefix+"/") || relPath == prefix {
			return true
		}
	}
	return false
}
