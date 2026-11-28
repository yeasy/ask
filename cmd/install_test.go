package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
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
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	if err := config.CreateDefaultConfig(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(".claude", "skills", "pdf")
	if err := os.Symlink("../../.agent/skills/pdf", link); err != nil {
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
