package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
)

// updateCmd represents the update command
var updateCmd = &cobra.Command{
	Use:   "update [skill-name...]",
	Short: "Update installed skills to their latest versions",
	Long: `Update one or all installed skills, using the sources recorded in ask.lock.

Skills that track a branch (or the default branch) move to the branch's
latest commit. Skills pinned to a tag or commit stay pinned; use --latest to
move them to the newest semver tag when it is newer (for a commit pin: when
the tag's commit descends from the pinned commit; an older tag, one on
another line of history, or one that cannot be verified is never used). Every update goes through the normal
install pipeline: exact fetch, trust-score check, atomic replacement, and an
updated ask.lock entry.

Skills whose installed files were modified locally are not updated (the
command reports them and exits non-zero); use --force to discard the local
changes. --force also replaces conflicting files in agent skill directories.

Use --global to update global skills.`,
	Example: `  # Update all installed skills
  ask skill update

  # Update a specific skill
  ask skill update pdf

  # Move tag-pinned skills to the newest release tag
  ask skill update --latest

  # Update global skills
  ask skill update --global

  # Update pdf even though its files were modified locally
  ask skill update --force pdf`,
	Run: runUpdate,
}

func runUpdate(cmd *cobra.Command, args []string) {
	global, _ := cmd.Flags().GetBool("global")
	latest, _ := cmd.Flags().GetBool("latest")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	force, _ := cmd.Flags().GetBool("force")
	if config.IsOffline() {
		fmt.Fprintln(os.Stderr, "Error: cannot update skills in offline mode.")
		os.Exit(1)
	}
	if !global && !ensureInitialized() {
		os.Exit(1)
	}

	cfg, err := config.LoadConfigByScope(global)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}
	lockFile, err := config.LoadLockFileByScope(global)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	entries, missing := selectLockEntries(cfg, lockFile, args)
	for _, m := range missing {
		fmt.Fprintln(os.Stderr, m)
	}
	if len(entries) == 0 {
		if len(missing) > 0 {
			os.Exit(1)
		}
		fmt.Println("No skills recorded in ask.lock; nothing to update.")
		return
	}

	ctx, stop := signalContext()
	defer stop()
	resolver := repository.NewResolver(cfg)
	resolver.AllowRemote = false

	fmt.Printf("Checking %d skill(s) for updates...\n", len(entries))
	infos := installer.CheckUpdates(ctx, entries, resolver)
	exitIfInterrupted(ctx)

	var reqs []installer.Request
	failed := len(missing)
	for _, info := range infos {
		e := info.Entry
		switch {
		case e.IsLocal():
			fmt.Printf("• %s: installed from a local directory; reinstall it with `ask install %s --force`\n", e.Name, e.URL)
			continue
		case info.Err != nil:
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", e.Name, info.Err)
			failed++
			continue
		}
		ref, commit, ok := info.Target(latest)
		if !ok {
			switch {
			case info.TagMoved():
				fmt.Fprintf(os.Stderr, "! %s: tag %s now points to %s (installed %s); not updating automatically. Inspect the change, then run `ask install %s --force`\n",
					e.Name, e.Ref, shortCommit(info.Wanted), shortCommit(e.Commit), info.Source.Display())
			case info.Latest != "" && e.Ref != "" && installer.SemverLess(e.Ref, info.Latest):
				fmt.Printf("• %s is pinned to %s (newest: %s); use --latest to upgrade\n", e.Name, e.Ref, info.Latest)
			case info.Kind == git.RefCommit && info.LatestRelation == installer.TagRelationNewer:
				fmt.Printf("• %s is pinned to commit %s (newer tag: %s); use --latest to upgrade\n", e.Name, shortCommit(e.Commit), info.Latest)
			case info.Kind == git.RefCommit && info.LatestRelation == installer.TagRelationUnknown:
				fmt.Printf("• %s is pinned to commit %s; not moving to %s: could not verify it is newer (%v)\n", e.Name, shortCommit(e.Commit), info.Latest, info.RelationErr)
			case info.Kind == git.RefCommit && info.LatestRelation != installer.TagRelationSame:
				fmt.Printf("• %s is pinned to commit %s; no newer tag\n", e.Name, shortCommit(e.Commit))
			default:
				fmt.Printf("• %s is up to date (%s)\n", e.Name, versionWithCommit(e.Ref, e.Commit))
			}
			continue
		}
		fmt.Printf("↑ %s: %s → %s\n", e.Name, versionWithCommit(e.Ref, e.Commit), versionWithCommit(ref, commit))
		if dryRun {
			continue
		}
		src := info.Source
		src.Ref = ref
		reqs = append(reqs, installer.Request{Source: src, Name: e.Name, Commit: commit, Input: e.Name, Force: true})
	}

	if len(reqs) > 0 {
		forceCmd := "ask update --force"
		if global {
			forceCmd += " --global"
		}
		opts := installer.InstallOptions{Global: global, Config: cfg, Context: ctx, DisallowRemote: true, Force: force, ForceCommand: forceCmd}
		trustOptions(cmd, &opts)
		outcomes := installer.InstallMany(reqs, opts)
		failed += printOutcomes(outcomes, nil, false)
	}
	exitIfInterrupted(ctx)
	if failed > 0 {
		os.Exit(1)
	}
}

// selectLockEntries returns the lock entries for names (all when empty), plus
// messages for names that cannot be updated.
func selectLockEntries(cfg *config.Config, lf *config.LockFile, names []string) ([]config.LockEntry, []string) {
	if len(names) == 0 {
		var out []config.LockEntry
		for _, e := range lf.Skills {
			if config.ValidateSkillName(e.Name) == nil {
				out = append(out, e)
			}
		}
		for _, n := range cfg.GetAllSkillNames() {
			if lf.GetEntry(n) == nil {
				return out, []string{fmt.Sprintf("Note: %s is listed in ask.yaml but not in ask.lock; run `ask install` to record it", n)}
			}
		}
		return out, nil
	}
	var out []config.LockEntry
	var missing []string
	for _, n := range names {
		if err := config.ValidateSkillName(n); err != nil {
			missing = append(missing, fmt.Sprintf("✗ %v", err))
			continue
		}
		if e := lf.GetEntry(n); e != nil {
			out = append(out, *e)
			continue
		}
		if cfg.GetSkillInfo(n) != nil || stringInSlice(cfg.Skills, n) {
			missing = append(missing, fmt.Sprintf("✗ %s is not recorded in ask.lock; run `ask install` first so its source is pinned", n))
		} else {
			missing = append(missing, fmt.Sprintf("✗ skill %q is not installed", n))
		}
	}
	return out, missing
}

func stringInSlice(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func versionWithCommit(ref, commit string) string {
	switch {
	case ref != "" && commit != "" && !strings.EqualFold(ref, commit):
		return ref + " (" + shortCommit(commit) + ")"
	case commit != "":
		return shortCommit(commit)
	case ref != "":
		return ref
	}
	return "-"
}

func registerUpdateFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("latest", false, "Move tag/commit-pinned skills to the newest semver tag, if it is newer")
	cmd.Flags().Bool("dry-run", false, "Show what would be updated without changing anything")
	cmd.Flags().Bool("force", false, "Discard local modifications and replace conflicting files in agent directories")
	registerTrustFlags(cmd)
}

func init() {
	skillCmd.AddCommand(updateCmd)
	registerUpdateFlags(updateCmd)
	// The root-level alias (`ask update`) is declared in root.go; register its
	// flags here so they exist regardless of file initialization order.
	registerUpdateFlags(updateRootCmd)
}
