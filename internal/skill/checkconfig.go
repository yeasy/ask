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
// Trust model (three levels):
//   - Fully trusted: a config passed explicitly with --config, or the
//     user-global ~/.ask/askcheck.yaml (ScanOptions.UserConfig). It may
//     suppress any finding and enable allow_inline_ignore/allow_inline_critical.
//   - Project: an implicit .askcheck.yaml found in the project root or the
//     working directory (ScanOptions.ProjectConfig). Whoever controls the
//     repository controls it, so it may suppress INFO and WARNING findings but
//     never CRITICAL ones, and trusted-only settings are ignored (reported as
//     CONFIG-PROJECT-RESTRICTED). `ask check --strict` and remote targets
//     ignore implicit configs entirely.
//   - Bundled: a config INSIDE the scanned skill is written by the skill
//     author. It may add custom rules (with stricter complexity limits) and
//     silence INFO-level rules only (reported as CONFIG-BUNDLED-RESTRICTED).
//
// Custom rule IDs always start with "CUSTOM-" (added when missing) and may
// never reuse a built-in rule ID, so configuration can neither shadow nor
// lower the severity of a built-in rule. Suppressed findings are never
// dropped: they are listed in CheckResult.Suppressed.
type CheckConfig struct {
	// Ignore lists rule IDs to suppress (e.g., ["SECRET-GENERIC-TOKEN", "NET-*"]).
	Ignore []string `yaml:"ignore"`
	// IgnorePaths lists file/directory glob patterns whose findings are suppressed
	// (e.g., ["vendor/**", "*.test.js"]). Trusted configs only.
	IgnorePaths []string `yaml:"ignore_paths"`
	// Suppressions are fine-grained, documented suppressions. Trusted configs only.
	Suppressions []SuppressionRule `yaml:"suppressions"`
	// AllowInlineCritical lets `ask:ignore` comments suppress CRITICAL findings.
	// Fully trusted configs only.
	AllowInlineCritical bool `yaml:"allow_inline_critical"`
	// AllowInlineIgnore honors `ask:ignore` comments in CI mode (--ci) too.
	// Fully trusted configs only; remote targets and --strict never honor them.
	AllowInlineIgnore bool `yaml:"allow_inline_ignore"`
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

// Limits on the number of custom rules (see also patternLimits).
const (
	maxCustomRules        = 200
	maxBundledCustomRules = 20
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
	if len(cfg.Rules) > maxCustomRules {
		return nil, fmt.Errorf("%s: %d custom rules (max %d)", path, len(cfg.Rules), maxCustomRules)
	}
	for _, cr := range cfg.Rules {
		if _, err := customRule(cr, trustedPatternLimits); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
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

// BuildRules returns the effective rule set: the built-in rules plus the
// valid custom rules. Ignored rules still run; their findings are suppressed
// (and counted) by the scanner rather than silently dropped.
func (cc *CheckConfig) BuildRules() []Rule {
	rules := make([]Rule, 0, len(defaultRules))
	rules = append(rules, defaultRules...)
	custom, _ := cc.customRules()
	return append(rules, custom...)
}

// customRules compiles the config's custom rules and returns the reasons for
// rules that were rejected. Bundled configs get stricter limits.
func (cc *CheckConfig) customRules() ([]Rule, []string) {
	if cc == nil {
		return nil, nil
	}
	lim, limit := trustedPatternLimits, maxCustomRules
	if cc.SkillBundled {
		lim, limit = bundledPatternLimits, maxBundledCustomRules
	}
	var rules []Rule
	var rejected []string
	seen := map[string]bool{}
	for i, cr := range cc.Rules {
		if i >= limit {
			rejected = append(rejected, fmt.Sprintf("%d rule(s) beyond the limit of %d", len(cc.Rules)-limit, limit))
			break
		}
		r, err := customRule(cr, lim)
		if err == nil && seen[r.ID] {
			err = fmt.Errorf("custom rule %q: duplicate id", r.ID)
		}
		if err != nil {
			rejected = append(rejected, err.Error())
			continue
		}
		seen[r.ID] = true
		rules = append(rules, r)
	}
	return rules, rejected
}

var customIDRe = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.\-]{0,63}$`)

// CustomRuleID returns the effective ID of a custom rule: upper-cased and
// prefixed with "CUSTOM-" unless it already is.
func CustomRuleID(id string) string {
	id = strings.ToUpper(strings.TrimSpace(id))
	if !strings.HasPrefix(id, "CUSTOM-") {
		id = "CUSTOM-" + id
	}
	return id
}

// customRule validates and compiles one custom rule.
func customRule(cr CustomRuleDef, lim patternLimits) (Rule, error) {
	raw := strings.ToUpper(strings.TrimSpace(cr.ID))
	if raw == "" || !customIDRe.MatchString(raw) {
		return Rule{}, fmt.Errorf("custom rule %q: id must be letters, digits, '-', '_' or '.'", cr.ID)
	}
	id := CustomRuleID(raw)
	if _, builtin := LookupRule(raw); builtin {
		return Rule{}, fmt.Errorf("custom rule %q: id collides with a built-in rule", cr.ID)
	}
	if _, builtin := LookupRule(id); builtin {
		return Rule{}, fmt.Errorf("custom rule %q: id collides with a built-in rule", cr.ID)
	}
	if err := validatePattern(cr.Pattern, lim); err != nil {
		return Rule{}, fmt.Errorf("custom rule %q: %w", cr.ID, err)
	}
	compiled, err := regexp.Compile(cr.Pattern)
	if err != nil {
		return Rule{}, fmt.Errorf("custom rule %q: invalid pattern: %w", cr.ID, err)
	}
	sev := SeverityWarning
	if strings.TrimSpace(cr.Severity) != "" {
		parsed, perr := ParseSeverity(cr.Severity)
		if perr != nil {
			return Rule{}, fmt.Errorf("custom rule %q: %w", cr.ID, perr)
		}
		sev = parsed
	}
	desc := cr.Description
	if desc == "" {
		desc = "Custom rule " + id
	}
	r := Rule{
		ID:          id,
		Description: desc,
		Severity:    sev,
		Category:    CategoryCustom,
		Remediation: cr.Remediation,
		Regex:       compiled,
	}
	if err := r.prepare(); err != nil {
		return Rule{}, fmt.Errorf("custom rule %q: %w", cr.ID, err)
	}
	return r, nil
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
	// Custom rules are referenced with or without their CUSTOM- prefix.
	return p == id || (strings.HasPrefix(id, "CUSTOM-") && "CUSTOM-"+p == id)
}

// suppression returns a Suppression if this trusted config suppresses f.
// relPaths are the candidate paths of the file (relative to the skill root
// and relative to the config's directory).
func (cc *CheckConfig) suppression(f Finding, relPaths []string, kind string) *Suppression {
	if cc == nil {
		return nil
	}
	src := filepath.Base(cc.path) // never leak absolute local paths into shared reports
	if cc.ignoresRule(f.RuleID) {
		return &Suppression{Kind: kind, Source: src, Reason: "rule ignored by configuration"}
	}
	for _, rel := range relPaths {
		if rel != "" && cc.IsPathIgnored(rel) {
			return &Suppression{Kind: kind, Source: src, Reason: "path ignored by configuration"}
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
		return &Suppression{Kind: kind, Source: src, Reason: reason}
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
