package skill

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadCheckConfig_NotExist(t *testing.T) {
	cfg, err := LoadCheckConfig("/nonexistent/path")
	if err != nil {
		t.Fatalf("expected no error for missing config, got: %v", err)
	}
	if cfg != nil {
		t.Fatal("expected nil config for missing file")
	}
}

func TestLoadCheckConfig_Valid(t *testing.T) {
	tmpDir := t.TempDir()
	content := `
ignore:
  - CMD-SUDO
  - NET-HTTP
ignore_paths:
  - "vendor/**"
  - "*.test.js"
rules:
  - id: CUSTOM-TODO
    pattern: "TODO|FIXME|HACK"
    severity: info
    description: "TODO comment found"
`
	if err := os.WriteFile(filepath.Join(tmpDir, ".askcheck.yaml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadCheckConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}
	if len(cfg.Ignore) != 2 {
		t.Errorf("expected 2 ignores, got %d", len(cfg.Ignore))
	}
	if len(cfg.IgnorePaths) != 2 {
		t.Errorf("expected 2 ignore_paths, got %d", len(cfg.IgnorePaths))
	}
	if len(cfg.Rules) != 1 {
		t.Errorf("expected 1 custom rule, got %d", len(cfg.Rules))
	}
}

func TestLoadCheckConfig_YmlExtension(t *testing.T) {
	tmpDir := t.TempDir()
	content := `ignore: ["CMD-SUDO"]`
	if err := os.WriteFile(filepath.Join(tmpDir, ".askcheck.yml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadCheckConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to load .yml config: %v", err)
	}
	if cfg == nil || len(cfg.Ignore) != 1 {
		t.Fatalf("expected 1 ignore from .yml, got %v", cfg)
	}
}

func TestLoadCheckConfig_Symlink(t *testing.T) {
	dir := t.TempDir()

	// Create a real config file
	realFile := filepath.Join(dir, "real-config.yaml")
	if err := os.WriteFile(realFile, []byte("ignore: []\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a symlink at .askcheck.yaml pointing to the real file
	symlinkPath := filepath.Join(dir, ".askcheck.yaml")
	symlinkOrSkip(t, realFile, symlinkPath)

	_, err := LoadCheckConfig(dir)
	if err == nil {
		t.Fatal("expected error when loading config from symlink, got nil")
	}
	if !strings.Contains(err.Error(), "non-regular file") {
		t.Errorf("expected error to mention 'non-regular file', got: %v", err)
	}
}

func TestLoadCheckConfig_SymlinkToDir(t *testing.T) {
	dir := t.TempDir()

	// Create a subdirectory to use as symlink target
	subDir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create a symlink at .askcheck.yaml pointing to a directory
	symlinkPath := filepath.Join(dir, ".askcheck.yaml")
	symlinkOrSkip(t, subDir, symlinkPath)

	_, err := LoadCheckConfig(dir)
	if err == nil {
		t.Fatal("expected error when .askcheck.yaml is a symlink to a directory, got nil")
	}
	if !strings.Contains(err.Error(), "non-regular file") {
		t.Errorf("expected error to mention 'non-regular file', got: %v", err)
	}
}

// Ignored rules still run: their findings are suppressed and counted, never silently dropped.
func TestBuildRules_IgnoredRulesStillRun(t *testing.T) {
	cfg := &CheckConfig{
		Ignore: []string{"CMD-SUDO", "NET-HTTP"},
	}
	rules := cfg.BuildRules()
	if len(rules) != len(defaultRules) {
		t.Errorf("got %d rules, want all %d built-in rules", len(rules), len(defaultRules))
	}
	if !cfg.ignoresRule("cmd-sudo") || !cfg.ignoresRule("NET-HTTP") || cfg.ignoresRule("CMD-RM-RF") {
		t.Error("ignoresRule mismatch")
	}
	wild := &CheckConfig{Ignore: []string{"NET-*"}}
	if !wild.ignoresRule("NET-IP-ADDR") || wild.ignoresRule("CMD-SUDO") {
		t.Error("wildcard ignore mismatch")
	}
}

func TestBuildRules_AddsCustom(t *testing.T) {
	cfg := &CheckConfig{
		Rules: []CustomRuleDef{
			{
				ID:          "CUSTOM-FIXME",
				Pattern:     `FIXME`,
				Severity:    "critical",
				Description: "FIXME found",
			},
		},
	}
	rules := cfg.BuildRules()

	found := false
	for _, r := range rules {
		if r.ID == "CUSTOM-FIXME" {
			found = true
			if r.Severity != SeverityCritical {
				t.Errorf("expected critical severity, got %s", r.Severity)
			}
		}
	}
	if !found {
		t.Error("expected custom rule CUSTOM-FIXME to be present")
	}
}

func TestBuildRules_InvalidPatternSkipped(t *testing.T) {
	cfg := &CheckConfig{
		Rules: []CustomRuleDef{
			{
				ID:      "BAD-REGEX",
				Pattern: `[invalid`,
			},
		},
	}
	rules := cfg.BuildRules()
	for _, r := range rules {
		if r.ID == "BAD-REGEX" {
			t.Error("expected invalid regex rule to be skipped")
		}
	}
}

func TestBuildRules_NilConfig(t *testing.T) {
	var cfg *CheckConfig
	rules := cfg.BuildRules()
	if len(rules) != len(defaultRules) {
		t.Errorf("nil config should return all default rules, got %d want %d", len(rules), len(defaultRules))
	}
}

func TestIsPathIgnored(t *testing.T) {
	cfg := &CheckConfig{
		IgnorePaths: []string{
			"vendor/**",
			"*.test.js",
			"**/*.min.js",
		},
	}

	tests := []struct {
		path    string
		ignored bool
	}{
		{"vendor/lib/foo.go", true},
		{"vendor/bar.js", true},
		{"src/main.go", false},
		{"app.test.js", true},
		{"src/app.test.js", true},
		{"dist/bundle.min.js", true},
		{"src/index.js", false},
		// Ensure ** patterns use path-segment matching, not substring matching
		{"src/vendor-tools/file.go", false}, // vendor/** must not match substring "vendor" in "vendor-tools"
		{"not-vendor/lib.go", false},        // vendor/** must not match "not-vendor"
		{"a/b/c/bundle.min.js", true},       // **/*.min.js should match deeply nested paths
	}

	for _, tt := range tests {
		got := cfg.IsPathIgnored(tt.path)
		if got != tt.ignored {
			t.Errorf("IsPathIgnored(%q) = %v, want %v", tt.path, got, tt.ignored)
		}
	}
}

func TestIsPathIgnored_NoSubstringFalsePositives(t *testing.T) {
	cfg := &CheckConfig{
		IgnorePaths: []string{
			"vendor/**",
			"**/secret",
			"**/config",
		},
	}

	tests := []struct {
		path    string
		ignored bool
	}{
		// vendor/** should match paths under vendor/ directory only
		{"vendor/foo.go", true},
		{"vendor/sub/bar.go", true},
		{"src/vendor-tools/file.go", false}, // "vendor" as substring must NOT match
		{"src/my-vendor/file.go", false},    // "vendor" as substring must NOT match
		{"other-vendor/file.go", false},     // "vendor" as prefix of different dir must NOT match

		// **/secret should match "secret" as an exact path segment
		{"src/secret", true},
		{"a/b/secret", true},
		{"not-a-secret-file.go", false},   // substring must NOT match
		{"src/secretfile.txt", false},     // prefix substring must NOT match
		{"src/my-secret/data.txt", false}, // substring within segment must NOT match

		// **/config should match "config" as an exact path segment
		{"app/config", true},
		{"src/app/config", true},
		{"src/config-files/app.yaml", false}, // substring must NOT match
		{"src/myconfig/app.yaml", false},     // substring must NOT match
	}

	for _, tt := range tests {
		got := cfg.IsPathIgnored(tt.path)
		if got != tt.ignored {
			t.Errorf("IsPathIgnored(%q) = %v, want %v", tt.path, got, tt.ignored)
		}
	}
}

func TestIsPathIgnored_NilConfig(t *testing.T) {
	var cfg *CheckConfig
	if cfg.IsPathIgnored("anything.go") {
		t.Error("nil config should never ignore paths")
	}
}

func TestCheckSafety_WithIgnoreRule(t *testing.T) {
	tmpDir := t.TempDir()

	// Create SKILL.md
	if err := os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("---\nname: test\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a file with sudo usage
	if err := os.WriteFile(filepath.Join(tmpDir, "run.sh"), []byte("sudo apt install curl\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(tmpDir, "docs.md"), []byte("See http://insecure.example.io/docs\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// A bundled config may silence INFO rules (NET-HTTP) but not WARNING rules (CMD-SUDO).
	if err := os.WriteFile(filepath.Join(tmpDir, ".askcheck.yaml"), []byte("ignore:\n  - CMD-SUDO\n  - NET-HTTP\n"), 0600); err != nil {
		t.Fatal(err)
	}

	result, err := CheckSafety(tmpDir)
	if err != nil {
		t.Fatalf("CheckSafety failed: %v", err)
	}

	if !hasRule(result.Findings, "CMD-SUDO") {
		t.Error("bundled config must not be able to ignore a WARNING rule")
	}
	if hasRule(result.Findings, "NET-HTTP") || !hasRule(result.Suppressed, "NET-HTTP") {
		t.Error("bundled config should be able to silence an INFO rule (and it must be listed as suppressed)")
	}
	if !hasRule(result.Findings, "CONFIG-BUNDLED-RESTRICTED") {
		t.Error("refused bundled settings should be reported")
	}
}

func hasRule(findings []Finding, id string) bool {
	for _, f := range findings {
		if f.RuleID == id {
			return true
		}
	}
	return false
}

func TestCheckSafety_WithIgnorePath(t *testing.T) {
	tmpDir := t.TempDir()

	// Create SKILL.md
	if err := os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("---\nname: test\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create vendor directory with an AWS key
	vendorDir := filepath.Join(tmpDir, "vendor")
	if err := os.MkdirAll(vendorDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendorDir, "lib.py"), []byte("key = 'AKIA"+"Q3EGRH6ZBXNUWS4T'\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// A bundled config cannot exclude paths...
	if err := os.WriteFile(filepath.Join(tmpDir, ".askcheck.yaml"), []byte("ignore_paths:\n  - \"vendor/**\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := CheckSafety(tmpDir)
	if err != nil {
		t.Fatalf("CheckSafety failed: %v", err)
	}
	if !hasRule(result.Findings, "SECRET-AWS-KEY") {
		t.Error("bundled ignore_paths must not hide findings")
	}

	// ...but a trusted user config can; the finding is then listed as suppressed.
	userCfgPath := filepath.Join(t.TempDir(), "askcheck.yaml")
	if err := os.WriteFile(userCfgPath, []byte("ignore_paths:\n  - \"vendor/**\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	userCfg, err := LoadCheckConfigFile(userCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	result, err = CheckSafetyWithOptions(tmpDir, ScanOptions{UserConfig: userCfg})
	if err != nil {
		t.Fatal(err)
	}
	if hasRule(result.Findings, "SECRET-AWS-KEY") {
		t.Error("trusted ignore_paths should suppress the finding")
	}
	if !hasRule(result.Suppressed, "SECRET-AWS-KEY") {
		t.Error("suppressed finding must still be reported in Suppressed")
	}
}

func TestCheckSafety_WithCustomRule(t *testing.T) {
	tmpDir := t.TempDir()

	// Create SKILL.md
	if err := os.WriteFile(filepath.Join(tmpDir, "SKILL.md"), []byte("---\nname: test\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a file with FIXME
	if err := os.WriteFile(filepath.Join(tmpDir, "main.py"), []byte("# FIXME: clean this up\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create .askcheck.yaml with custom rule
	cfg := `rules:
  - id: CUSTOM-FIXME
    pattern: "FIXME"
    severity: warning
    description: "FIXME comment found"
`
	if err := os.WriteFile(filepath.Join(tmpDir, ".askcheck.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	result, err := CheckSafety(tmpDir)
	if err != nil {
		t.Fatalf("CheckSafety failed: %v", err)
	}

	found := false
	for _, f := range result.Findings {
		if f.RuleID == "CUSTOM-FIXME" {
			found = true
		}
	}
	if !found {
		t.Error("expected custom FIXME rule to trigger, but it didn't")
	}
}

// symlinkOrSkip creates a symlink, skipping the test on Windows when the
// account lacks the privilege to create one (no Developer Mode).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks on this Windows account: %v", err)
		}
		t.Fatalf("Failed to create symlink: %v", err)
	}
}
