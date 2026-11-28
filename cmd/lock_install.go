package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
)

var lockInstallCmd = &cobra.Command{
	Use:   "lock-install",
	Short: "Install exact versions from ask.lock",
	Long: `Install skills at the exact versions recorded in ask.lock.
Similar to 'npm ci', this guarantees reproducible installations.

Every skill is fetched at its locked commit and its files are verified
against the recorded content hash; any mismatch is an error. Skills that are
already installed and match the lock are left untouched. Installed copies
that were modified locally are reported and kept (the command exits non-zero);
use --force to discard local changes and reinstall the locked version.

Lock files written by older versions of ask (format v1) are upgraded: each
entry is re-resolved locally and re-recorded with its commit and hash.`,
	Example: `  # Install from project lock file
  ask lock-install

  # Install from global lock file
  ask lock-install --global

  # Discard local modifications and restore the locked files
  ask lock-install --force`,
	Run: func(cmd *cobra.Command, _ []string) {
		global, _ := cmd.Flags().GetBool("global")
		agents, _ := cmd.Flags().GetStringSlice("agent")
		check, _ := cmd.Flags().GetBool("check")
		force, _ := cmd.Flags().GetBool("force")

		lockPath := config.LockFileName
		if global {
			p, err := config.GetGlobalLockPath()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			lockPath = p
		}
		if _, err := os.Lstat(lockPath); os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "Error: no ask.lock found (%s); run `ask install <skill>` first\n", lockPath)
			os.Exit(1)
		}
		lockFile, err := config.LoadLockFileByScope(global)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading lock file: %v\n", err)
			os.Exit(1)
		}
		if len(lockFile.Skills) == 0 {
			fmt.Printf("%s lists no skills; nothing to install.\n", lockPath)
			return
		}

		cfg, err := config.LoadConfigByScope(global)
		if err != nil {
			def := config.DefaultConfig()
			cfg = &def
		}

		ctx, stop := signalContext()
		defer stop()
		opts := installer.InstallOptions{Global: global, Agents: agents, Config: cfg, Context: ctx, DisallowRemote: true, Force: force}
		trustOptions(cmd, &opts)

		failed := restoreSkills(ctx, opts, true, nil)
		exitIfInterrupted(ctx)

		// Run security check if --check flag is set or enterprise requires it
		if check || (cfg.Enterprise != nil && cfg.Enterprise.RequireCheck) {
			skillsDir, sdErr := config.GetSkillsDirByScope(global)
			if sdErr != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", sdErr)
				os.Exit(1)
			}
			if lf, err := config.LoadLockFileByScope(global); err == nil {
				for _, entry := range lf.Skills {
					if config.ValidateSkillName(entry.Name) != nil {
						continue
					}
					skillPath := filepath.Join(skillsDir, entry.Name)
					if !skill.FindSkillMD(skillPath) {
						continue
					}
					if result, checkErr := skill.CheckSafety(skillPath); checkErr == nil && hasCriticalIssues(result) {
						fmt.Printf("  %s %s: security check found critical issues (run `ask check %s`)\n", color.RedString("!"), entry.Name, skillPath)
						failed++
					}
				}
			}
		}

		if failed > 0 {
			os.Exit(1)
		}
	},
}

// restoreSkills installs every skill recorded in ask.lock (or, when there is
// no lock file and strict is false, in ask.yaml) exactly as recorded. Names
// are never re-resolved through remote registries. It returns the number of
// failures.
func restoreSkills(ctx context.Context, opts installer.InstallOptions, strict bool, rep *installReport) int {
	opts.DisallowRemote = true
	resolver := repository.NewResolver(opts.Config)
	resolver.AllowRemote = false

	lockFile, err := config.LoadLockFileByScope(opts.Global)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		rep.problem(installer.CodeFailed, err.Error())
		return 1
	}
	requireLock := opts.Config != nil && opts.Config.Enterprise != nil && opts.Config.Enterprise.RequireLock

	var reqs []installer.Request
	failed := 0
	switch {
	case len(lockFile.Skills) > 0:
		fmt.Printf("Installing %d skill(s) from ask.lock...\n", len(lockFile.Skills))
		legacy := 0
		for _, entry := range lockFile.Skills {
			if entry.Legacy() {
				legacy++
			}
			if requireLock && !entry.IsLocal() && (entry.Legacy() || entry.Commit == "" || entry.Integrity == "") {
				msg := fmt.Sprintf("enterprise policy require_lock needs a pinned commit and integrity hash in ask.lock; reinstall it with `ask install %s --force` and commit the updated ask.lock", entry.Name)
				fmt.Fprintf(os.Stderr, "✗ %s: %s\n", entry.Name, msg)
				rep.failCode(entry.Name, entry.Name, installer.CodePolicyBlocked, msg)
				failed++
				continue
			}
			req, err := installer.LockRequest(ctx, entry, resolver)
			if err != nil {
				fmt.Fprintf(os.Stderr, "✗ %s: %v\n", entry.Name, err)
				rep.fail(entry.Name, entry.Name, err)
				failed++
				continue
			}
			if !entry.Legacy() && !entry.IsLocal() && entry.Commit == "" {
				fmt.Fprintf(os.Stderr, "Warning: %s has no locked commit; installing the current %s\n", entry.Name, versionOrDefault(entry.Ref))
			}
			reqs = append(reqs, req)
		}
		if legacy > 0 {
			fmt.Printf("Note: ask.lock uses the legacy v1 format; %d entr%s will be re-resolved and pinned to exact commits.\n", legacy, plural(legacy, "y", "ies"))
		}
	case strict:
		fmt.Fprintln(os.Stderr, "Error: no ask.lock found (or it is empty). Run `ask install <source>` to create it.")
		rep.problem(installer.CodeNotFound, "no ask.lock found (or it is empty)")
		return 1
	default:
		cfg, err := config.LoadConfigByScope(opts.Global)
		if err != nil || (len(cfg.SkillsInfo) == 0 && len(cfg.Skills) == 0) {
			fmt.Fprintln(os.Stderr, "No skills specified and no ask.lock or ask.yaml with skills found.")
			fmt.Fprintln(os.Stderr, "Usage: ask install <source>   (see `ask install --help`)")
			rep.problem(installer.CodeInvalidInput, "no skills specified and no ask.lock or ask.yaml with skills found")
			return 1
		}
		if requireLock {
			fmt.Fprintln(os.Stderr, "Error: enterprise policy require_lock: ask.lock is missing; install skills explicitly so they are recorded, then commit ask.lock")
			rep.problem(installer.CodePolicyBlocked, "enterprise policy require_lock: ask.lock is missing")
			return 1
		}
		infos := cfg.SkillsInfo
		seen := map[string]bool{}
		for _, si := range infos {
			seen[si.Name] = true
		}
		for _, name := range cfg.Skills {
			if !seen[name] {
				infos = append(infos, config.SkillInfo{Name: name})
				seen[name] = true
			}
		}
		fmt.Printf("Installing %d skill(s) from ask.yaml (no ask.lock found)...\n", len(infos))
		for _, si := range infos {
			req, err := installer.ConfigRequest(ctx, si, resolver)
			if err != nil {
				fmt.Fprintf(os.Stderr, "✗ %s: %v\n", si.Name, err)
				rep.fail(si.Name, si.Name, err)
				failed++
				continue
			}
			if si.URL == "" {
				fmt.Fprintf(os.Stderr, "Warning: %s has no recorded source; resolved it locally to %s\n", si.Name, req.Source.Display())
			}
			reqs = append(reqs, req)
		}
	}

	outcomes := installer.InstallMany(reqs, opts)
	rep.outcomes(outcomes)
	failed += printOutcomes(outcomes, nil, true)
	return failed
}

func versionOrDefault(ref string) string {
	if ref == "" {
		return "default branch"
	}
	return strings.TrimSpace(ref)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func init() {
	rootCmd.AddCommand(lockInstallCmd)
	lockInstallCmd.Flags().StringSliceP("agent", "a", []string{}, "Target agent(s)")
	lockInstallCmd.Flags().Bool("check", false, "Run security check after installing each skill")
	lockInstallCmd.Flags().Bool("force", false, "Discard local modifications and replace conflicting files with the locked versions")
	registerTrustFlags(lockInstallCmd)
}
