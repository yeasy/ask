package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
)

func TestInstallAliases(t *testing.T) {
	// Test skill install aliases
	foundAdd := false
	foundI := false
	for _, alias := range installCmd.Aliases {
		if alias == "add" {
			foundAdd = true
		}
		if alias == "i" {
			foundI = true
		}
	}
	if !foundAdd {
		t.Error("installCmd should have 'add' alias")
	}
	if !foundI {
		t.Error("installCmd should have 'i' alias")
	}

	// Test root install aliases
	foundAddRoot := false
	foundIRoot := false
	for _, alias := range installRootCmd.Aliases {
		if alias == "add" {
			foundAddRoot = true
		}
		if alias == "i" {
			foundIRoot = true
		}
	}
	if !foundAddRoot {
		t.Error("installRootCmd should have 'add' alias")
	}
	if !foundIRoot {
		t.Error("installRootCmd should have 'i' alias")
	}
}

func TestInstallFlags(t *testing.T) {
	// Need to import pflag? No, cmd.Flags() returns *pflag.FlagSet.
	// But I don't want to import pflag explicitly if not needed.
	// Just inline checks.

	if val := installCmd.Flags().Lookup("agent"); val == nil {
		t.Error("installCmd missing 'agent' flag")
	} else if val.Shorthand != "a" {
		t.Error("installCmd 'agent' flag shorthand should be 'a'")
	}

	// Global flag is persistent on root, so it applies to installRootCmd
	if val := rootCmd.PersistentFlags().Lookup("global"); val == nil {
		t.Error("rootCmd missing 'global' persistent flag")
	}
}

func TestInstallValidation(t *testing.T) {
	// Verify Args validation (Minimum 0 args)
	err := installCmd.Args(installCmd, []string{})
	if err != nil {
		t.Errorf("installCmd should accept 0 args, got error: %v", err)
	}

	err = installCmd.Args(installCmd, []string{"some-skill"})
	if err != nil {
		t.Errorf("installCmd should accept 1 arg, got error: %v", err)
	}
}

// Root-level aliases must expose the same flags as their `skill` commands,
// independent of file initialization order.
func TestRootAliasFlags(t *testing.T) {
	tests := []struct {
		name  string
		cmd   *cobra.Command
		flags []string
	}{
		{"install", installRootCmd, []string{"agent", "repo", "force", "yes", "min-score", "allow-untrusted", "skip-score"}},
		{"skill install", installCmd, []string{"agent", "repo", "force", "yes", "min-score", "allow-untrusted"}},
		{"uninstall", uninstallRootCmd, []string{"agent", "all"}},
		{"skill uninstall", uninstallCmd, []string{"agent", "all"}},
		{"update", updateRootCmd, []string{"latest", "dry-run", "min-score", "allow-untrusted"}},
		{"skill update", updateCmd, []string{"latest", "dry-run", "min-score", "allow-untrusted"}},
		{"lock-install", lockInstallCmd, []string{"agent", "check", "allow-untrusted"}},
		{"sync", syncRootCmd, []string{"background"}},
	}
	for _, tt := range tests {
		for _, f := range tt.flags {
			if tt.cmd.Flags().Lookup(f) == nil {
				t.Errorf("%s is missing --%s", tt.name, f)
			}
		}
	}
}

func TestUninstallAllFlagParses(t *testing.T) {
	if err := uninstallRootCmd.ParseFlags([]string{"--all", "-a", "claude"}); err != nil {
		t.Fatalf("ask uninstall --all should parse: %v", err)
	}
	all, _ := uninstallRootCmd.Flags().GetBool("all")
	agents, _ := uninstallRootCmd.Flags().GetStringSlice("agent")
	if !all || len(agents) != 1 || agents[0] != "claude" {
		t.Fatalf("parsed --all=%v --agent=%v", all, agents)
	}
	_ = uninstallRootCmd.Flags().Set("all", "false")
	_ = uninstallRootCmd.Flags().Set("agent", "")
}

func TestUninstallRemovesBrokenSymlink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	if err := config.CreateDefaultConfig(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(".claude", "skills", "pdf")
	if err := os.Symlink("../../.agents/skills/pdf", link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	// The link's target does not exist: it is dangling.
	uninstallCmd.Run(uninstallCmd, []string{"pdf"})
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("dangling symlink was not removed (err=%v)", err)
	}
}

func TestMatchRepoExactly(t *testing.T) {
	def := config.DefaultConfig()
	cfg := &def
	if r := matchRepoExactly(cfg, "anthropics"); r == nil || r.Name != "anthropics" {
		t.Fatal("exact repo name should match")
	}
	if r := matchRepoExactly(cfg, "https://github.com/anthropics/skills/tree/HEAD/skills"); r != nil {
		t.Fatal("URLs with a version must not expand a repository")
	}
	if r := matchRepoExactly(cfg, "anthropics/skills/skills"); r == nil || r.Name != "anthropics" {
		t.Fatal("exact normalized URL should match")
	}
	for _, in := range []string{"a", "anth", "skills", "anthropics/skills/skills/pdf", "featured"} {
		if r := matchRepoExactly(cfg, in); r != nil {
			t.Errorf("%q must not match repo %q (prefix/substring or non-dir match)", in, r.Name)
		}
	}
}

func TestSkillRelPath_EnterpriseRepo(t *testing.T) {
	spec := github.Spec{Host: "ghe.example.com", Owner: "corp", Repo: "skills", Subdir: "skills"}
	tests := []struct {
		s      github.Repository
		want   string
		wantOK bool
	}{
		{github.Repository{Name: "pdf", HTMLURL: "corp/skills/skills/pdf", Path: "skills/pdf"}, "skills/pdf", true},
		// Older cached listings carry only the host-less install argument.
		{github.Repository{Name: "pdf", HTMLURL: "corp/skills/skills/pdf"}, "skills/pdf", true},
		{github.Repository{Name: "skills", HTMLURL: "corp/skills"}, "", true},
		{github.Repository{Name: "x", HTMLURL: "other/repo/x"}, "", false},
	}
	for _, tt := range tests {
		got, ok := skillRelPath(spec, tt.s)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("skillRelPath(%+v) = %q, %v; want %q, %v", tt.s, got, ok, tt.want, tt.wantOK)
		}
	}
	src, err := repository.SourceInRepo(spec, "skills/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if src.URL != "https://ghe.example.com/corp/skills.git" || src.Path != "skills/pdf" || src.Name != "pdf" || src.Host != "ghe.example.com" {
		t.Fatalf("enterprise skill source = %+v", src)
	}
	if _, err := repository.SourceInRepo(spec, "../x"); err == nil {
		t.Fatal("traversal must be rejected")
	}
}

func TestRootCompatFlagsAndAliases(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("config")
	if f == nil || !f.Hidden || f.Deprecated == "" {
		t.Fatalf("--config must exist as a hidden, deprecated no-op flag: %+v", f)
	}
	if err := rootCmd.ParseFlags([]string{"--config", "x.yaml"}); err != nil {
		t.Fatalf("scripts passing --config must keep working: %v", err)
	}
	cmd, _, err := rootCmd.Find([]string{"outdated"})
	if err != nil || cmd != outdatedRootCmd {
		t.Fatalf("`ask outdated` must be a root command: %v", err)
	}
	if outdatedRootCmd.Flags().Lookup("json") == nil || outdatedCmd.Flags().Lookup("json") == nil {
		t.Fatal("outdated aliases must share their flags")
	}
	if updateCmd.Flags().Lookup("force") == nil || updateRootCmd.Flags().Lookup("force") == nil {
		t.Fatal("`ask update` and `ask skill update` need --force")
	}
	if f := repoAddCmd.Flags().Lookup("token"); f == nil || strings.Contains(f.Usage, "`") {
		t.Fatal("--token usage must not contain backticks (pflag would show them as the value name)")
	}
	if lockInstallCmd.Flags().Lookup("force") == nil {
		t.Fatal("lock-install needs --force to discard local modifications")
	}
}
