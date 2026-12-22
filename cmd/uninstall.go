package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/ui"
)

// uninstallCmd represents the uninstall command
var uninstallCmd = &cobra.Command{
	Use:   "uninstall [skill-name]",
	Short: "Uninstall a skill",
	Long: `Remove a skill from the project (or, with --global, from ~/.ask/skills).

By default the skill is removed completely: ask's copy in the skills store
(.agents/skills), its links in every agent directory, and its entries in
ask.yaml and ask.lock.

Use --agent (-a) to remove only the named agents' links (e.g. claude, cursor).
The store copy stays, because agents such as Codex read it directly. With
--global, or in a project still using .agent/skills, it is removed together
with the manifest entries when no other agent links to it.

ask only deletes what it created: links to its own copy, and copies whose
contents match it. A different folder or link with the same name in an agent
directory is left alone and the uninstall stops; use --force to delete it.

--all is accepted for compatibility and is now the default behavior.`,
	Example: `  ask uninstall pdf                    # remove pdf completely
  ask uninstall pdf --agent claude     # unlink pdf from Claude Code only
  ask uninstall --global pdf
  ask uninstall pdf --force            # also delete unmanaged folders named pdf`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		global, _ := cmd.Flags().GetBool("global")
		agents, _ := cmd.Flags().GetStringSlice("agent")
		all, _ := cmd.Flags().GetBool("all")
		force, _ := cmd.Flags().GetBool("force")
		if all {
			agents = nil // --all: complete removal (the default)
		}
		if code := runUninstall(uninstallOptions{name: args[0], global: global, agents: agents, force: force}, os.Stdout, os.Stderr); code != 0 {
			os.Exit(code)
		}
	},
}

type uninstallOptions struct {
	name   string
	global bool
	agents []string // only these agents' links; empty: complete removal
	force  bool
}

// linkTarget is an agent skills directory that may hold a link to a skill.
type linkTarget struct {
	dir    string
	label  string // display name(s) of the agents using dir
	active bool   // configured or detected: unmanaged content there is a conflict
}

// removal is one path uninstall will delete.
type removal struct {
	path  string
	label string
}

func runUninstall(o uninstallOptions, stdout, stderr io.Writer) int {
	name := o.name
	if err := config.ValidateSkillName(name); err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	for _, a := range o.agents {
		if !config.IsValidAgent(a) {
			fprintf(stderr, "Error: unknown agent %q\n  Supported agents: %s\n", a, strings.Join(config.GetSupportedAgentNames(), ", "))
			return 1
		}
	}
	scope := "in this project"
	if o.global {
		scope = "globally"
	}

	centralDir := config.StoreDir(".")
	if o.global {
		dir, err := config.GetSkillsDirByScope(true)
		if err != nil {
			fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		centralDir = dir
	}
	centralPath := filepath.Join(centralDir, name)

	unlock, err := config.LockScope(context.Background(), o.global)
	if err != nil {
		fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	defer unlock()

	cfg, cfgErr := config.LoadConfigByScope(o.global)
	if cfgErr != nil && !errors.Is(cfgErr, os.ErrNotExist) {
		ui.Debug(fmt.Sprintf("Failed to load config: %v", cfgErr))
	}
	lockFile, _ := config.LoadLockFileByScope(o.global)
	var entry *config.LockEntry
	if lockFile != nil {
		entry = lockFile.GetEntry(name)
	}
	recorded := entry != nil || (cfg != nil && containsName(cfg.GetAllSkillNames(), name))

	_, centralErr := os.Lstat(centralPath)
	centralExists := centralErr == nil
	if centralErr != nil && !os.IsNotExist(centralErr) {
		fprintf(stderr, "Error: cannot access %s: %v\n", centralPath, centralErr)
		return 1
	}
	if centralExists && !recorded && !o.force {
		fprintf(stderr, "Error: %s was not installed by ask (it is not in ask.lock or ask.yaml); refusing to delete it.\n"+
			"  Remove it yourself, or run `ask uninstall %s --force` to delete it.\n", centralPath, name)
		return 1
	}

	// Recognize ask's own copies (the symlink fallback) by content.
	known := map[string]bool{}
	if entry != nil && entry.Integrity != "" {
		known[entry.Integrity] = true
	}
	if fi, statErr := os.Stat(centralPath); statErr == nil && fi.IsDir() {
		if h, hashErr := filesystem.HashDir(centralPath); hashErr == nil {
			known[h] = true
		}
	}

	targets := uninstallTargets(cfg, o.global, centralDir)
	selected := targets
	if len(o.agents) > 0 {
		selected = nil
		for _, a := range o.agents {
			t, _ := config.ResolveAgentType(a)
			dir, dirErr := config.GetAgentSkillsDir(t, o.global)
			if dirErr != nil {
				fprintf(stderr, "Error: %v\n", dirErr)
				return 1
			}
			if isStoreDir(dir, centralDir) {
				fprintf(stderr, "Error: %s reads the skills store (%s) directly, so it has no link of its own.\n"+
					"  Run `ask uninstall %s` to remove the skill completely.\n", config.DisplayName(a), centralDir, name)
				return 1
			}
			selected = append(selected, linkTarget{dir: dir, label: config.DisplayName(a), active: true})
		}
	}

	// Plan every deletion first, so a conflict changes nothing.
	var links []removal
	var conflicts []string
	for _, t := range selected {
		dest := filepath.Join(t.dir, name)
		fi, statErr := os.Lstat(dest)
		if os.IsNotExist(statErr) {
			continue
		}
		if statErr != nil {
			conflicts = append(conflicts, fmt.Sprintf("%s cannot be inspected: %v", dest, statErr))
			continue
		}
		ours := false
		what := "a file"
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(dest)
			ours = linkPointsTo(dest, target, centralPath)
			what = "a link to " + target
		case fi.IsDir():
			h, hashErr := filesystem.HashDir(dest)
			ours = hashErr == nil && known[h]
			what = "a folder whose contents differ from ask's copy"
		}
		switch {
		case ours || o.force:
			links = append(links, removal{path: dest, label: t.label})
		case t.active:
			conflicts = append(conflicts, fmt.Sprintf("%s is %s, not created by ask", dest, what))
		}
	}
	if len(conflicts) > 0 {
		fprintf(stderr, "Error: refusing to uninstall %s; nothing was changed:\n", name)
		for _, c := range conflicts {
			fprintf(stderr, "  - %s\n", ui.Sanitize(c))
		}
		fprintf(stderr, "  Move these away, or run `ask uninstall %s --force` to delete them too.\n", name)
		return 1
	}

	// --agent: keep the store copy while another agent still links to it.
	removeSource := len(o.agents) == 0
	if !removeSource && len(links) > 0 && (o.global || centralDir != config.DefaultSkillsDir) {
		// (Agents that read .agents/skills directly always still use it.)
		removeSource = !otherAgentsUse(targets, links, name, centralPath, known)
	}
	if len(o.agents) > 0 && len(links) == 0 {
		fprintf(stdout, "%s is not linked for %s; nothing to remove.\n", name, joinLabels(selected))
		return 0
	}
	if removeSource && !centralExists && !recorded && len(links) == 0 {
		fprintf(stdout, "%s is not installed %s; nothing to remove.\n", name, scope)
		return 0
	}

	failed := false
	removedLinks := 0
	var labels []string
	for _, l := range links {
		ui.Debug(fmt.Sprintf("Removing %s", l.path))
		if rmErr := os.RemoveAll(l.path); rmErr != nil {
			fprintf(stderr, "Error: cannot remove %s: %v\n", l.path, rmErr)
			failed = true
			continue
		}
		removedLinks++
		labels = appendUnique(labels, l.label)
	}
	removedSource := false
	if removeSource {
		if centralExists {
			ui.Debug(fmt.Sprintf("Removing %s", centralPath))
			if rmErr := os.RemoveAll(centralPath); rmErr != nil {
				fprintf(stderr, "Error: cannot remove %s: %v\n", centralPath, rmErr)
				return 1
			}
			removedSource = true
		}
		if cfg != nil && cfgErr == nil {
			cfg.RemoveSkill(name)
			cfg.RemoveSkillInfo(name)
			if saveErr := cfg.SaveByScope(o.global); saveErr != nil {
				fprintf(stderr, "Error: cannot update ask.yaml: %v\n", saveErr)
				failed = true
			}
		}
		if lockFile != nil && entry != nil {
			lockFile.RemoveEntry(name)
			if saveErr := lockFile.SaveByScope(o.global); saveErr != nil {
				fprintf(stderr, "Error: cannot update ask.lock: %v\n", saveErr)
				failed = true
			}
		}
	}

	var parts []string
	if removedSource {
		parts = append(parts, "source")
	}
	if removedLinks > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", removedLinks, plural(removedLinks, "link", "links")))
	}
	detail := strings.Join(parts, " + ")
	if len(labels) > 0 {
		detail += ": " + strings.Join(labels, ", ")
	}
	switch {
	case !removeSource:
		fprintf(stdout, "Unlinked %s from %s (kept the source; other agents still use it)\n", name, strings.Join(labels, ", "))
	case detail == "":
		fprintf(stdout, "Removed %s from ask.yaml and ask.lock\n", name)
	default:
		fprintf(stdout, "Removed %s (%s)\n", name, detail)
	}
	if failed {
		return 1
	}
	return 0
}

// uninstallTargets lists every agent skills directory of the scope (other
// than the store itself), plus configured tool targets. Directories that are
// configured or present are active.
func uninstallTargets(cfg *config.Config, global bool, centralDir string) []linkTarget {
	byDir := map[string]int{}
	var out []linkTarget
	add := func(dir, label string, active bool) {
		if dir == "" || isStoreDir(dir, centralDir) {
			return
		}
		key := filepath.Clean(dir)
		if i, ok := byDir[key]; ok {
			out[i].active = out[i].active || active
			if label != "" && !strings.Contains(out[i].label, label) {
				out[i].label += ", " + label
			}
			return
		}
		byDir[key] = len(out)
		out = append(out, linkTarget{dir: dir, label: label, active: active})
	}
	detected := map[string]bool{}
	if !global {
		if cwd, err := os.Getwd(); err == nil {
			for _, t := range config.DetectExistingToolDirs(cwd) {
				detected[filepath.Clean(t.SkillsDir)] = true
			}
		}
		if cfg != nil {
			for _, t := range cfg.GetEnabledToolTargets() {
				add(t.SkillsDir, config.DisplayName(t.Name), true)
			}
		}
	}
	for _, name := range config.GetSupportedAgentNames() {
		t := config.AgentType(name)
		dir, err := config.GetAgentSkillsDir(t, global)
		if err != nil {
			continue
		}
		active := detected[filepath.Clean(dir)]
		if global {
			_, statErr := os.Stat(filepath.Dir(dir))
			active = statErr == nil
		}
		add(dir, config.DisplayName(name), active)
		if !global {
			// Also remove links made before the project moved to a store
			// that this agent reads itself.
			own := config.SupportedAgents[t].ProjectDir
			add(own, config.DisplayName(name), detected[filepath.Clean(own)])
		}
	}
	return out
}

// otherAgentsUse reports whether any agent directory other than the ones
// being unlinked still holds ask's link or copy of the skill.
func otherAgentsUse(targets []linkTarget, removing []removal, name, centralPath string, known map[string]bool) bool {
	gone := map[string]bool{}
	for _, r := range removing {
		gone[filepath.Clean(r.path)] = true
	}
	for _, t := range targets {
		dest := filepath.Join(t.dir, name)
		if gone[filepath.Clean(dest)] {
			continue
		}
		fi, err := os.Lstat(dest)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(dest)
			if linkPointsTo(dest, target, centralPath) {
				return true
			}
			continue
		}
		if fi.IsDir() {
			if h, hashErr := filesystem.HashDir(dest); hashErr == nil && known[h] {
				return true
			}
		}
	}
	return false
}

// isStoreDir reports whether dir is the skills store (or a link to it).
func isStoreDir(dir, centralDir string) bool {
	a, errA := filepath.Abs(dir)
	b, errB := filepath.Abs(centralDir)
	if errA == nil && errB == nil && a == b {
		return true
	}
	fa, errA := os.Stat(dir)
	fb, errB := os.Stat(centralDir)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// linkPointsTo reports whether the symlink at dest with link text target
// points at central (compared by path, so dangling links to ask's copy are
// recognized after the copy is gone).
func linkPointsTo(dest, target, central string) bool {
	if target == "" {
		return false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(dest), target)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	absCentral, err := filepath.Abs(central)
	if err != nil {
		return false
	}
	if abs == absCentral {
		return true
	}
	a, errA := filepath.EvalSymlinks(abs)
	c, errC := filepath.EvalSymlinks(absCentral)
	return errA == nil && errC == nil && a == c
}

func containsName(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func appendUnique(list []string, s string) []string {
	if s == "" || containsName(list, s) {
		return list
	}
	return append(list, s)
}

func joinLabels(ts []linkTarget) string {
	var labels []string
	for _, t := range ts {
		labels = appendUnique(labels, t.label)
	}
	return strings.Join(labels, ", ")
}

// registerUninstallFlags defines the uninstall flags on cmd. It is used for
// both `ask skill uninstall` and the root-level `ask uninstall` alias, so the
// alias does not depend on file initialization order.
func registerUninstallFlags(cmd *cobra.Command) {
	cmd.Flags().StringSliceP("agent", "a", []string{}, "remove only these agents' links (e.g. claude, cursor)")
	cmd.Flags().Bool("force", false, "also delete folders or links with the skill's name that ask did not create")
	cmd.Flags().Bool("all", false, "remove the skill completely (the default; kept for compatibility)")
	_ = cmd.Flags().MarkHidden("all")
	cmd.ValidArgsFunction = completeInstalledSkills
	_ = cmd.RegisterFlagCompletionFunc("agent", completeAgentNames)
}

func init() {
	skillCmd.AddCommand(uninstallCmd)
	registerUninstallFlags(uninstallCmd)
}
