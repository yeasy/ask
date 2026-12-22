package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/ui"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Move project skills to .agents/skills, which most agents read directly",
	Long: `Move the skills ASK installed from .agent/skills to .agents/skills.

Codex, Cursor, GitHub Copilot, Gemini CLI and most other agents read
.agents/skills themselves, so their separate links are removed. Links for the
remaining agents, such as Claude Code, are updated.

Only skills recorded in ask.yaml or ask.lock move. Nothing changes if a file
is in the way, and a failure restores the previous state. Everyone who works
on the project needs ASK 1.15 or later afterwards.`,
	Example: `  ask migrate --dry-run   # Show what would change
  ask migrate`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		if err := runMigrate(dryRun, cmd.OutOrStdout()); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	rootCmd.AddCommand(migrateCmd)
	migrateCmd.Flags().Bool("dry-run", false, "show what would change without changing anything")
}

// migration lists the changes, relative to the project root.
type migration struct {
	move   []string // skill names
	unlink []string // entries that become redundant: links to, or copies of, the old store
	relink []string // links of agents that do not read the new store
	left   []string // entries of the old store that ASK does not manage
}

func runMigrate(dryRun bool, out io.Writer) error {
	unlock, err := config.LockScope(context.Background(), false)
	if err != nil {
		return err
	}
	defer unlock()

	cfg, err := config.LoadConfig()
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no ask.yaml here; run this in the root of an ASK project")
	}
	if err != nil {
		return err
	}
	if config.StoreDir(".") == config.DefaultSkillsDir {
		_, _ = fmt.Fprintf(out, "This project already uses %s.\n", config.DefaultSkillsDir)
		return nil
	}
	m, err := planMigration(cfg)
	if err != nil {
		return err
	}
	if !dryRun {
		if err := m.apply(cfg); err != nil {
			return fmt.Errorf("%w; the previous state was restored", err)
		}
	}
	m.print(out, dryRun)
	return nil
}

func planMigration(cfg *config.Config) (*migration, error) {
	// Never move files through a link to somewhere else.
	for _, dir := range []string{".agent", config.LegacySkillsDir, ".agents", config.DefaultSkillsDir} {
		if fi, err := os.Lstat(dir); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir()) {
			return nil, fmt.Errorf("%s is not a regular directory; replace it and run this again", dir)
		}
	}
	lock, err := config.LoadLockFile()
	if err != nil {
		return nil, fmt.Errorf("cannot read ask.lock: %w", err)
	}
	managed := map[string]bool{}
	for _, name := range cfg.GetAllSkillNames() {
		managed[name] = true
	}
	for _, e := range lock.Skills {
		managed[e.Name] = true
	}

	entries, err := os.ReadDir(config.LegacySkillsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	m := &migration{}
	var conflicts []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !managed[name] || !e.IsDir() || config.ValidateSkillName(name) != nil {
			m.left = append(m.left, name)
			continue
		}
		m.move = append(m.move, name)
		from := filepath.Join(config.LegacySkillsDir, name)
		to := filepath.Join(config.DefaultSkillsDir, name)
		if _, err := os.Lstat(to); err == nil {
			if !isStoreCopy(to, from) {
				conflicts = append(conflicts, to)
				continue
			}
			m.unlink = append(m.unlink, to)
		}
		for dir, readsStore := range agentLinkDirs(cfg) {
			path := filepath.Join(dir, name)
			fi, err := os.Lstat(path)
			switch {
			case err != nil || !isStoreCopy(path, from):
			case readsStore:
				m.unlink = append(m.unlink, path)
			case fi.Mode()&os.ModeSymlink != 0:
				m.relink = append(m.relink, path)
			}
		}
	}
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("nothing was changed, because these exist and were not created by ask:\n  - %s\nMove or delete them, then run this again", ui.Sanitize(strings.Join(conflicts, ", ")))
	}
	slices.Sort(m.unlink)
	slices.Sort(m.relink)
	return m, nil
}

// agentLinkDirs returns the project directories that may hold links to the
// store, and whether their agent reads the new store itself.
func agentLinkDirs(cfg *config.Config) map[string]bool {
	dirs := map[string]bool{}
	for _, t := range cfg.GetToolTargets() {
		if dir := filepath.Clean(t.SkillsDir); filepath.IsLocal(dir) {
			dirs[dir] = false
		}
	}
	for name, agent := range config.SupportedAgents {
		dirs[filepath.Clean(agent.ProjectDir)] = config.UsesStore(name, config.DefaultSkillsDir)
	}
	delete(dirs, filepath.Clean(config.LegacySkillsDir))
	delete(dirs, filepath.Clean(config.DefaultSkillsDir))
	return dirs
}

// isStoreCopy reports whether path is ask's link to, or identical copy of,
// the skill at stored.
func isStoreCopy(path, stored string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		return err == nil && linkPointsTo(path, target, stored)
	}
	if !fi.IsDir() {
		return false
	}
	a, errA := filesystem.HashDir(path)
	b, errB := filesystem.HashDir(stored)
	return errA == nil && errB == nil && a == b
}

// apply performs the migration. Until ask.yaml names the new store, every
// step can be undone; on failure the steps taken are undone in reverse.
func (m *migration) apply(cfg *config.Config) (err error) {
	var undo []func() error
	defer func() {
		if err == nil {
			return
		}
		for _, u := range slices.Backward(undo) {
			if undoErr := u(); undoErr != nil {
				err = fmt.Errorf("%w (while restoring: %w)", err, undoErr)
			}
		}
	}()
	rename := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		undo = append(undo, func() error { return os.Rename(to, from) })
		return nil
	}

	var aside []string
	for _, path := range append(slices.Clone(m.unlink), m.relink...) {
		// Hidden names are never taken for skills.
		old := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".old-migrate")
		if err := rename(path, old); err != nil {
			return err
		}
		aside = append(aside, old)
	}
	if err := os.MkdirAll(config.DefaultSkillsDir, 0o755); err != nil {
		return err
	}
	for _, name := range m.move {
		if err := rename(filepath.Join(config.LegacySkillsDir, name), filepath.Join(config.DefaultSkillsDir, name)); err != nil {
			return err
		}
	}
	for _, path := range m.relink {
		if err := filesystem.CreateSymlinkOrCopy(filepath.Join(config.DefaultSkillsDir, filepath.Base(path)), path); err != nil {
			return err
		}
		undo = append(undo, func() error { return os.RemoveAll(path) })
	}

	hasStore := false
	for i, t := range cfg.ToolTargets {
		if t.Name == config.StoreTargetName {
			cfg.ToolTargets[i].SkillsDir, hasStore = config.DefaultSkillsDir, true
		}
	}
	if !hasStore {
		cfg.ToolTargets = append(config.DefaultToolTargets(), cfg.ToolTargets...)
	}
	if filepath.ToSlash(filepath.Clean(cfg.SkillsDir)) == config.LegacySkillsDir {
		cfg.SkillsDir = ""
	}
	if err := cfg.Save(); err != nil {
		return err
	}

	// Done: the rest is redundant and only cleaned up.
	for _, old := range aside {
		_ = os.RemoveAll(old)
		_ = os.Remove(filepath.Dir(old)) // only succeeds when empty
	}
	_ = os.Remove(config.LegacySkillsDir)
	_ = os.Remove(filepath.Dir(config.LegacySkillsDir))
	return nil
}

func (m *migration) print(out io.Writer, dryRun bool) {
	verb := func(done, planned string) string {
		if dryRun {
			return planned
		}
		return done
	}
	list := func(title string, items []string) {
		if len(items) > 0 {
			_, _ = fmt.Fprintf(out, "%s:\n", title)
			for _, item := range items {
				_, _ = fmt.Fprintf(out, "  %s\n", ui.Sanitize(filepath.ToSlash(item)))
			}
		}
	}
	list(fmt.Sprintf("%s from %s to %s", verb("Moved", "Would move"), config.LegacySkillsDir, config.DefaultSkillsDir), m.move)
	list(verb("Updated links", "Would update links"), m.relink)
	list(verb("Removed redundant links", "Would remove redundant links"), m.unlink)
	list(fmt.Sprintf("%s in %s, not installed by ask", verb("Left", "Would leave"), config.LegacySkillsDir), m.left)
	if dryRun {
		_, _ = fmt.Fprintln(out, "Nothing was changed. Run `ask migrate` to apply.")
		return
	}
	_, _ = fmt.Fprintf(out, "✓ This project now uses %s. Commit ask.yaml with the moved files.\n", config.DefaultSkillsDir)
}
