package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
)

// outdatedCmd represents the outdated command
var outdatedCmd = &cobra.Command{
	Use:   "outdated",
	Short: "Check for outdated skills",
	Long: `Check which installed skills have updates available.

For every skill in ask.lock, the remote is queried (in parallel, without
cloning) and compared with the locked commit:

  CURRENT  the installed version (ref and commit)
  WANTED   what the recorded ref points to now (branch head or tag)
  LATEST   the newest semver tag, or the default branch head

Installed files are also verified against the locked content hash.
Use --global to check global skills.`,
	Run: runOutdated,
}

func runOutdated(cmd *cobra.Command, _ []string) {
	global, _ := cmd.Flags().GetBool("global")
	jsonOut, _ := cmd.Flags().GetBool("json")
	if config.IsOffline() {
		fmt.Fprintln(os.Stderr, "Error: cannot check for updates in offline mode.")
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
	entries, notes := selectLockEntries(cfg, lockFile, nil)
	if len(entries) == 0 {
		scopeLabel := "project"
		if global {
			scopeLabel = "global"
		}
		fmt.Printf("No %s skills recorded in ask.lock.\n", scopeLabel)
		for _, n := range notes {
			fmt.Println(n)
		}
		return
	}

	skillsDir, err := config.GetSkillsDirByScope(global)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signalContext()
	defer stop()
	resolver := repository.NewResolver(cfg)
	resolver.AllowRemote = false
	infos := installer.CheckUpdates(ctx, entries, resolver)
	exitIfInterrupted(ctx)

	type row struct {
		Name    string `json:"name"`
		Source  string `json:"source"`
		Current string `json:"current"`
		Wanted  string `json:"wanted"`
		Latest  string `json:"latest"`
		Status  string `json:"status"`
	}
	var rows []row
	outdated, modified := 0, 0
	for _, info := range infos {
		e := info.Entry
		r := row{Name: e.Name, Current: versionWithCommit(e.Ref, e.Commit), Wanted: "-", Latest: "-"}
		if info.Source.URL != "" {
			r.Source = info.Source.Display()
		} else {
			r.Source = e.URL
		}
		if info.Wanted != "" {
			r.Wanted = versionWithCommit(e.Ref, info.Wanted)
		}
		if info.Latest != "" {
			r.Latest = versionWithCommit(info.Latest, info.LatestCommit)
		} else if info.Wanted != "" && (info.Kind == git.RefDefault || info.Kind == git.RefBranch) {
			r.Latest = r.Wanted
		}

		_, _, updatable := info.Target(false)
		_, _, newerTag := info.Target(true)
		switch {
		case e.IsLocal():
			r.Status = "local"
		case info.Err != nil:
			r.Status = "error: " + info.Err.Error()
		case info.TagMoved():
			r.Status = "tag moved!"
		case updatable:
			r.Status = "update available"
			outdated++
		case newerTag:
			r.Status = "newer release (--latest)"
			outdated++
		default:
			r.Status = "up to date"
		}
		if e.Integrity != "" {
			if h, err := filesystem.HashDir(filepath.Join(skillsDir, e.Name)); err != nil {
				r.Status = "missing (run `ask install`)"
			} else if h != e.Integrity {
				r.Status += ", modified locally"
				modified++
			}
		}
		rows = append(rows, r)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rows)
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "SKILL\tCURRENT\tWANTED\tLATEST\tSTATUS")
	for _, r := range rows {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Current, r.Wanted, r.Latest, r.Status)
	}
	_ = w.Flush()
	fmt.Println()
	for _, n := range notes {
		fmt.Println(n)
	}
	if modified > 0 {
		fmt.Printf("%d skill(s) differ from ask.lock; run 'ask lock-install --force' to discard the changes and restore the locked files.\n", modified)
	}
	if outdated > 0 {
		updateHint := "ask update"
		if global {
			updateHint = "ask update --global"
		}
		fmt.Printf("%d skill(s) can be updated. Run '%s' (add --latest for newer release tags).\n", outdated, updateHint)
	} else {
		fmt.Println("All skills are up to date.")
	}
}

func registerOutdatedFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("json", false, "output results in JSON format")
}

func init() {
	skillCmd.AddCommand(outdatedCmd)
	registerOutdatedFlags(outdatedCmd)
	// The root-level alias (`ask outdated`) is declared in root.go; register
	// its flags here so they exist regardless of file initialization order.
	registerOutdatedFlags(outdatedRootCmd)
}
