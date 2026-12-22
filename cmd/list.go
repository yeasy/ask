package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

// listJSONHelp documents the agent fields of --json for both list commands.
const listJSONHelp = `With --json, "agents" holds agent keys (such as "claude") for every agent
that reads the skill. Agents that read the project store (.agents/skills)
directly have via_store true in "agents_detail"; the AGENTS column shows them
together as "Shared". The others are listed by display_name.`

// listCmd represents the list command
var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed skills",
	Long: `List all skills currently installed.
Use --global to show global skills, --all to show both project and global skills.
Use --agent (-a) to list skills for specific agents (checks agent directories).

` + listJSONHelp,
	Run: runList,
}

func runList(cmd *cobra.Command, _ []string) {
	global, _ := cmd.Flags().GetBool("global")
	all, _ := cmd.Flags().GetBool("all")
	agents, _ := cmd.Flags().GetStringSlice("agent")
	jsonOutput, _ := cmd.Flags().GetBool("json")

	// Validate agent names
	for _, agent := range agents {
		if !config.IsValidAgent(agent) {
			fmt.Fprintf(os.Stderr, "Error: Unknown agent '%s'. Supported agents: %s\n",
				agent, strings.Join(config.GetSupportedAgentNames(), ", "))
			os.Exit(1)
		}
	}

	collectedItems := []SkillListItem{}

	if len(agents) > 0 {
		// Show skills for specific agents by checking directories
		for _, agentName := range agents {
			agentType, _ := config.ResolveAgentType(agentName)

			if all || (!global) {
				// Project level
				dir, _ := config.GetAgentSkillsDir(agentType, false)
				items := showAgentSkills(agentName, dir, "Project", jsonOutput)
				if jsonOutput {
					collectedItems = append(collectedItems, items...)
				}
			}

			if all || global {
				// Global level
				dir, _ := config.GetAgentSkillsDir(agentType, true)
				items := showAgentSkills(agentName, dir, "Global", jsonOutput)
				if jsonOutput {
					collectedItems = append(collectedItems, items...)
				}
			}
		}
	} else {
		if all {
			// Show both project and global skills from config
			items := showSkills("Project", false, jsonOutput)
			if jsonOutput {
				collectedItems = append(collectedItems, items...)
			}
			if !jsonOutput {
				fmt.Println()
			}
			itemsGlobal := showSkills("Global", true, jsonOutput)
			if jsonOutput {
				collectedItems = append(collectedItems, itemsGlobal...)
			}
		} else {
			scope := "Project"
			if global {
				scope = "Global"
			}
			items := showSkills(scope, global, jsonOutput)
			if jsonOutput {
				collectedItems = append(collectedItems, items...)
			}
		}
	}

	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(collectedItems); err != nil {
			fmt.Fprintf(os.Stderr, "Error encoding JSON: %v\n", err)
		}
	}
}

// SkillListItem represents a skill in the `ask list --json` output. New
// fields may be added; consumers should ignore unknown fields.
type SkillListItem struct {
	Name string `json:"name"`
	// Version is what the VERSION column shows: the pinned ref, else the
	// short commit, else the version recorded by a legacy ask.lock.
	Version     string `json:"version,omitempty"`
	Ref         string `json:"ref,omitempty"`    // requested tag/branch from ask.lock
	Commit      string `json:"commit,omitempty"` // full commit SHA from ask.lock
	Source      string `json:"source,omitempty"` // owner/repo[/path], or the local directory
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Scope       string `json:"scope"`
	// Agent is the agent named with --agent (as typed, key or alias); it is
	// set only in that mode, together with Path.
	Agent string `json:"agent,omitempty"`
	// Agents lists the keys (e.g. "claude", "cursor") of every agent that
	// can read the skill, in key order. In a project this includes agents
	// that read the shared project store directly, which AgentsDetail marks
	// (via_store). They read every installed skill, so the table groups them.
	Agents       []string      `json:"agents,omitempty"`
	AgentsDetail []AgentDetail `json:"agents_detail,omitempty"`
	Path         string        `json:"path,omitempty"`
}

// AgentDetail describes one agent of SkillListItem.Agents.
type AgentDetail struct {
	Key         string `json:"key"`          // agent key, as in Agents
	DisplayName string `json:"display_name"` // name shown in the AGENTS column
	// ViaStore is true when the agent reads the shared skills store itself
	// rather than a link of its own; the AGENTS column groups such agents.
	ViaStore bool `json:"via_store"`
}

// agentDetails describes agents (keys) for the JSON output.
func agentDetails(agents []string, global bool) []AgentDetail {
	if len(agents) == 0 {
		return nil
	}
	store := config.StoreDir(".")
	out := make([]AgentDetail, len(agents))
	for i, a := range agents {
		out[i] = AgentDetail{
			Key:         a,
			DisplayName: config.DisplayName(a),
			ViaStore:    !global && config.UsesStore(config.AgentType(a), store),
		}
	}
	return out
}

// tableAgents is the AGENTS column for a list item: the display names of
// the agents that are not reading the store itself.
func tableAgents(details []AgentDetail) []string {
	var out []string
	for _, d := range details {
		if !d.ViaStore {
			out = append(out, d.DisplayName)
		}
	}
	return out
}

func showAgentSkills(agentName, dir, scope string, jsonOutput bool) []SkillListItem {
	var items []SkillListItem

	if !jsonOutput {
		fmt.Printf("%s skills for %s (%s):\n\n", scope, config.DisplayName(agentName), dir)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if !jsonOutput {
			if os.IsNotExist(err) {
				fmt.Println("  (directory not created)")
			} else {
				fmt.Fprintf(os.Stderr, "  Error reading directory: %v\n", err)
			}
			fmt.Println()
		}
		return nil
	}

	if len(entries) == 0 {
		if !jsonOutput {
			fmt.Println("  (none)")
			fmt.Println()
		}
		return nil
	}

	type agentRow struct {
		name    string
		version string
		desc    string
	}
	var rows []agentRow

	for _, entry := range entries {
		// Hidden entries are ASK's staging/backup folders (e.g. ".pdf.old-*"
		// during a replace) or tool metadata, never installed skills.
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		skillPath := filepath.Join(dir, entry.Name())
		// Installed skills are usually symlinks into the ASK skills store, so
		// follow links when deciding whether an entry is a directory.
		if entry.Type()&os.ModeSymlink != 0 && !skill.IsDirFollow(skillPath) {
			if _, statErr := os.Stat(skillPath); statErr != nil && !jsonOutput {
				target, _ := os.Readlink(skillPath)
				fmt.Fprintf(os.Stderr, "  Warning: broken skill link %s -> %s\n", ui.Sanitize(entry.Name()), ui.Sanitize(target))
			}
			continue
		}
		if !skill.IsDirFollow(skillPath) {
			continue
		}
		item := SkillListItem{
			Name:  entry.Name(),
			Scope: scope,
			Agent: agentName,
			Path:  skillPath,
		}

		version := ""
		desc := ""
		if skill.FindSkillMD(skillPath) {
			if meta, parseErr := skill.ParseSkillMD(skillPath); parseErr == nil && meta != nil {
				desc = meta.Description
				version = meta.Version
				item.Description = desc
				item.Version = version
			}
		}

		if jsonOutput {
			items = append(items, item)
		} else {
			rows = append(rows, agentRow{name: entry.Name(), version: version, desc: desc})
		}
	}

	if !jsonOutput {
		if len(rows) == 0 {
			fmt.Println("  (none)")
		} else {
			w := newListTable()
			_, _ = fmt.Fprintln(w, "  NAME\tVERSION\tDESCRIPTION")
			for _, r := range rows {
				_, _ = fmt.Fprintf(w, "  %s\t%s\t%s\n", ui.Sanitize(r.name), orDash(ui.Sanitize(r.version)), orDash(ellipsize(ui.Sanitize(r.desc), 60)))
			}
			_ = w.Flush()
		}
		fmt.Println()
	}
	return items
}

func showSkills(scope string, global bool, jsonOutput bool) []SkillListItem {
	var items []SkillListItem
	cfg, err := config.LoadConfigByScope(global)
	if os.IsNotExist(err) {
		cfg = &config.Config{}
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		return nil
	}

	// An existing store may predate the manifest. List its direct children
	// without creating a project or registering unmanaged skills.
	if len(cfg.Skills) == 0 && len(cfg.SkillsInfo) == 0 {
		dir, err := config.GetSkillsDirByScope(global)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, err)
			return nil
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".") && skill.FindSkillMD(filepath.Join(dir, entry.Name())) {
				cfg.Skills = append(cfg.Skills, entry.Name())
			}
		}
	}

	// Version and source come from the lock file of the same scope.
	lockFile, _ := config.LoadLockFileByScope(global)
	locked := map[string]config.LockEntry{}
	if lockFile != nil {
		for _, e := range lockFile.Skills {
			locked[e.Name] = e
		}
	}
	itemFor := func(name, desc, url, path string) SkillListItem {
		agents := detectSkillAgents(name, global)
		item := SkillListItem{Name: name, Description: desc, Scope: scope, Agents: agents, AgentsDetail: agentDetails(agents, global)}
		if e, ok := locked[name]; ok {
			item.Ref, item.Commit = e.Ref, e.Commit
			item.Version = versionLabelFor(e)
			if url == "" {
				url, path = e.URL, e.Path
			} else if path == "" {
				path = e.Path
			}
		}
		item.URL = repository.PublicSource(url)
		item.Source = sourceLabel(item.URL, path)
		return item
	}

	shown := make(map[string]bool)
	for _, s := range cfg.SkillsInfo {
		shown[s.Name] = true
		items = append(items, itemFor(s.Name, s.Description, s.URL, s.Path))
	}
	for _, s := range cfg.Skills {
		if !shown[s] {
			shown[s] = true
			items = append(items, itemFor(s, "", "", ""))
		}
	}

	if !jsonOutput {
		suffix := ""
		if global {
			suffix = " --global"
		}
		if len(items) == 0 {
			fmt.Printf("%s skills: (none)\n", scope)
			if len(locked) > 0 {
				fmt.Printf("  Restore from ask.lock: ask install%s\n", suffix)
			} else {
				fmt.Printf("  Try %s%s\n", installExample(cfg, global), suffix)
			}
			return nil
		}
		fmt.Printf("%s skills:\n\n", scope)
		w := newListTable()
		_, _ = fmt.Fprintln(w, "  NAME\tVERSION\tSOURCE\tAGENTS")
		canLink := false
		shared := sharedStoreAgents(global)
		for _, it := range items {
			names := tableAgents(it.AgentsDetail)
			if len(shared) > 0 && slices.ContainsFunc(it.AgentsDetail, func(d AgentDetail) bool { return d.ViaStore }) {
				names = append([]string{"Shared"}, names...)
			}
			if _, ok := locked[it.Name]; ok && len(names) == 0 {
				canLink = true
			}
			_, _ = fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", ui.Sanitize(it.Name), orDash(ui.Sanitize(it.Version)),
				orDash(ellipsizeLeft(ui.Sanitize(it.Source), 56)), orDash(strings.Join(names, ", ")))
		}
		_ = w.Flush()
		if len(shared) > 0 {
			fmt.Printf("\n  Shared: %s read %s directly.\n", joinAnd(shared), config.DefaultSkillsDir)
		} else if canLink {
			fmt.Printf("\n  To link all locked skills to Codex: ask install --agent codex%s\n", suffix)
		}
		fmt.Println()
	}

	return items
}

// versionLabelFor is the VERSION column for a lock entry: the requested
// ref, else the short commit, else a legacy v1 version.
func versionLabelFor(e config.LockEntry) string {
	switch {
	case e.Ref != "":
		return e.Ref
	case e.Commit != "":
		return shortCommit(e.Commit)
	default:
		return e.Version
	}
}

// sourceLabel formats a skill's source for display: "owner/repo/path" for
// GitHub, "host/owner/repo/path" for other hosts, or the local directory.
func sourceLabel(url, path string) string {
	if url == "" {
		return ""
	}
	u := strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	for _, p := range []string{"https://", "http://", "ssh://", "git@"} {
		u = strings.TrimPrefix(u, p)
	}
	switch {
	case filepath.IsAbs(url):
		u = formatPathForDisplay(url)
	case strings.HasPrefix(u, "github.com/") || strings.HasPrefix(u, "github.com:"):
		u = u[len("github.com/"):]
	default:
		u = strings.Replace(u, ":", "/", 1)
	}
	if path != "" && !filepath.IsAbs(url) {
		u += "/" + strings.Trim(filepath.ToSlash(path), "/")
	}
	return u
}

// storeLess drops agents that read the skills store itself (Antigravity in
// a project): every installed skill is available to them, so listing them
// on every row adds nothing.
func storeLess(agents []string, global bool) []string {
	if global {
		return agents
	}
	store := config.StoreDir(".")
	out := make([]string, 0, len(agents))
	for _, a := range agents {
		if !config.UsesStore(config.AgentType(a), store) {
			out = append(out, a)
		}
	}
	return out
}

// sharedStoreAgents returns the display names of the agents that read this
// project's store themselves, or nil unless it is .agents/skills.
func sharedStoreAgents(global bool) []string {
	if global || config.StoreDir(".") != config.DefaultSkillsDir {
		return nil
	}
	var names []string
	for _, a := range config.GetSupportedAgentNames() {
		if config.UsesStore(config.AgentType(a), config.DefaultSkillsDir) {
			names = append(names, config.DisplayName(a))
		}
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return names
}

func joinAnd(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func newListTable() *tabwriter.Writer {
	return tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// ellipsize shortens s to at most n characters, ending with "…".
func ellipsize(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// ellipsizeLeft shortens s to at most n characters, keeping the end.
func ellipsizeLeft(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n+1:])
}

func registerListFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("all", false, "show both project and global skills")
	cmd.Flags().StringSliceP("agent", "a", []string{}, "list skills for specific agent(s)")
	cmd.Flags().Bool("json", false, "output results in JSON format")
}

// detectSkillAgents checks which agent directories (project or global) contain a given skill
func detectSkillAgents(skillName string, global bool) []string {
	var agents []string
	for _, agentName := range config.GetSupportedAgentNames() {
		agentType, ok := config.ResolveAgentType(agentName)
		if !ok {
			continue
		}
		dir, err := config.GetAgentSkillsDir(agentType, global)
		if err != nil {
			continue
		}
		if !global {
			cwd, cwdErr := os.Getwd()
			if cwdErr != nil {
				return nil
			}
			dir = filepath.Join(cwd, dir)
		}
		if skill.IsDirFollow(filepath.Join(dir, skillName)) {
			agents = append(agents, agentName)
		}
	}
	return agents
}

func init() {
	skillCmd.AddCommand(listCmd)
	registerListFlags(listCmd)

	// Register agent flag completion
	_ = listCmd.RegisterFlagCompletionFunc("agent", completeAgentNames)
}
