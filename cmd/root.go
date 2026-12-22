package cmd

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/ui"
)

var logLevel string

// Custom help template with subcommand details at the end
var rootHelpTemplate = `ASK v` + Version + `
{{with (or .Long .Short)}}{{. | trimTrailingWhitespaces}}

{{end}}{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}{{if not .HasParent}}
Skill Commands (ask skill <command>):
  search      Search for skills across all sources
  install     Install one or more skills
  uninstall   Remove an installed skill
  list        List installed skills
  info        Show detailed skill information
  update      Update skills to latest versions
  outdated    Check for available updates
  check       Check a skill for security issues
  score       Compute trust score for a skill
  test        Run validation checks on a skill
  create      Create a new skill template
  publish     Validate and prepare skill for publishing
  prompt      Generate XML skill listing for agent prompts

  use         Try a skill once without installing it (ask use)

Repository Commands (ask repo <command>):
  list        List configured repositories or skills in a repo
  add         Add a custom skill repository
  remove      Remove a repository
  sync        Clone/update repos to local cache (~/.ask/repos/)

System Commands:
  doctor       Check ASK health or review the project with --project
  serve        Start web UI for visual skill management
  gui          Launch the desktop UI (desktop builds only; else use serve)
  service      Manage background service (start|stop|status)
  audit        Generate security audit report
  lock-install Install exact versions from ask.lock
  init         Initialize ASK project configuration
  benchmark    Run performance benchmarks
  quickstart   Install recommended skill packs
  completion   Generate shell completion script
  version      Show current version

Supported Agents: %s
{{end}}`

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "ask",
	Short: "The package manager for AI Agent skills",
	Long: `The package manager for AI Agent skills.

Discover, install, and manage capabilities for your AI Agents (Claude, Cursor, 
Codex, etc.) with a familiar CLI experience, just like Homebrew or npm.`,
	Run: runWelcome,
	PersistentPreRun: func(_ *cobra.Command, _ []string) {
		ui.Setup(logLevel)
	},
}

func runWelcome(cmd *cobra.Command, _ []string) {
	global, _ := cmd.Flags().GetBool("global")
	suffix := ""
	if global {
		suffix = " --global"
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "ASK v%s · Agent Skills Kit\n\nUsage: ask [command]\n\n", Version)
	hint := func(command, description string) {
		_, _ = fmt.Fprintf(out, "  %-24s %s\n", command, description)
	}
	if lock, err := config.LoadLockFileByScope(global); err == nil && len(lock.Skills) > 0 {
		hint("ask list"+suffix, "Show skills and connected agents")
		hint("ask install"+suffix, "Restore skills from ask.lock")
		hint("ask outdated"+suffix, "Check for updates")
	} else {
		var cfg *config.Config
		if !global {
			var err error
			cfg, err = config.LoadConfig()
			if os.IsNotExist(err) {
				hint("ask init", "Choose agents for this project")
				cfg = &config.Config{}
			}
		}
		example := installExample(cfg, global)
		_, _ = fmt.Fprintln(out, "  "+example+suffix)
		if !global && !agentsConfigured(cfg) && example == firstInstall {
			_, _ = fmt.Fprintln(out, "    "+sharedStoreNote)
		}
		hint("ask list"+suffix, "Show skills and connected agents")
	}
	hint("ask search pdf", "Find skills")
	if !global {
		hint("ask doctor --project", "Review agent instructions and project structure")
	}
	hint("ask serve", "Open the web UI")
	hint("ask --help", "Show all commands")
}

// Keep the example from overriding the user's project agent choices.
func installExample(cfg *config.Config, global bool) string {
	if !global && agentsConfigured(cfg) {
		return firstInstall
	}
	if !global && config.StoreDir(".") == config.DefaultSkillsDir {
		return firstInstall // most agents read the store; see sharedStoreNote
	}
	return firstInstall + " --agent codex"
}

// agentsConfigured reports whether the project enables or contains an agent.
func agentsConfigured(cfg *config.Config) bool {
	return cfg != nil && slices.ContainsFunc(cfg.ProjectTargets("."), func(t config.ToolTarget) bool {
		return t.Enabled && config.IsValidAgent(t.Name)
	})
}

const sharedStoreNote = "Codex, Cursor, Copilot, Gemini CLI and others find it in .agents/skills. For Claude Code, add --agent claude."

// Version is the current version of the application
const Version = "1.16.0"

// Top-level aliases (Docker-style)
var installRootCmd = &cobra.Command{
	Use:     "install [url...]",
	Aliases: []string{"add", "i"},
	Short:   "Install one or more skills (alias for 'skill install')",
	Long:    "Download and install skills into agent-specific directories.\nThis is a shortcut for 'ask skill install'.",
	Example: installCmd.Example, // Reuse example from original command
	Args:    installCmd.Args,    // Reuse args validation
	Run:     runInstall,
}

var searchRootCmd = &cobra.Command{
	Use:     "search [keyword]",
	Short:   "Search for skills on GitHub (alias for 'skill search')",
	Long:    "Search for skills matching the keyword.\nThis is a shortcut for 'ask skill search'.",
	Example: searchCmd.Example,
	Run:     runSearch,
}

var listRootCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed skills (alias for 'skill list')",
	Long:  "List all skills currently installed.\nThis is a shortcut for 'ask skill list'.\n\n" + listJSONHelp,
	Run:   runList,
}

var infoRootCmd = &cobra.Command{
	Use:   infoCmd.Use,
	Short: "Show detailed skill information (alias for 'skill info')",
	Long:  infoCmd.Long + "\n\nThis is a shortcut for 'ask skill info'.",
	Args:  infoCmd.Args,
	Run:   infoCmd.Run,
}

var uninstallRootCmd = &cobra.Command{
	Use:     "uninstall [skill-name]",
	Short:   "Uninstall a skill (alias for 'skill uninstall')",
	Long:    uninstallCmd.Long + "\n\nThis is a shortcut for 'ask skill uninstall'.",
	Example: uninstallCmd.Example,
	Args:    uninstallCmd.Args,
	Run:     uninstallCmd.Run,
}

var checkRootCmd = &cobra.Command{
	Use:     checkCmd.Use,
	Short:   "Check a skill for security issues (alias for 'skill check')",
	Long:    checkCmd.Long + "\n\nThis is a shortcut for 'ask skill check'.",
	Example: checkCmd.Example,
	Args:    checkCmd.Args,
	Run:     runCheck,
}

var syncRootCmd = &cobra.Command{
	Use:     "sync [repo-name]",
	Short:   "Sync skill repositories (alias for 'repo sync')",
	Long:    "Clone or update skill repositories to local cache.\nThis is a shortcut for 'ask repo sync'.",
	Example: syncCmd.Example,
	Run:     syncCmd.Run,
}

var outdatedRootCmd = &cobra.Command{
	Use:   "outdated",
	Short: "Check for available skill updates (alias for 'skill outdated')",
	Long:  outdatedCmd.Long + "\n\nThis is a shortcut for 'ask skill outdated'.",
	Run:   runOutdated,
}

var updateRootCmd = &cobra.Command{
	Use:     "update [skill-name]",
	Short:   "Update installed skills (alias for 'skill update')",
	Long:    "Update one or all installed skills to their latest versions.\nThis is a shortcut for 'ask skill update'.",
	Example: updateCmd.Example,
	Run:     updateCmd.Run,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)

	// Set custom help template to show subcommand details at the end
	// Dynamically generate supported agents list
	agents := config.GetSupportedAgentNames()
	// Join agents with comma
	agentList := strings.Join(agents, ", ")
	rootCmd.SetHelpTemplate(fmt.Sprintf(rootHelpTemplate, agentList))

	// Here you will define your flags and configuration settings.
	// Cobra supports persistent flags, which, if defined here,
	// will be global for your application.

	rootCmd.PersistentFlags().Bool("offline", false, "run in offline mode (no network requests)")
	rootCmd.PersistentFlags().StringVar(&logLevel, "log-level", "info", "log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().BoolP("global", "g", false, "use global installation (~/.ask/skills)")
	// --config was removed: keep accepting it so existing scripts do not fail
	// with "unknown flag" (cobra prints the deprecation notice; it is hidden).
	rootCmd.PersistentFlags().String("config", "", "deprecated; has no effect")
	_ = rootCmd.PersistentFlags().MarkDeprecated("config", "ASK reads ./ask.yaml and ~/.ask/config.yaml; this flag has no effect")

	// Register top-level aliases
	rootCmd.AddCommand(installRootCmd)
	registerInstallFlags(installRootCmd)
	installRootCmd.ValidArgsFunction = completeSkillNames

	rootCmd.AddCommand(searchRootCmd)
	registerSearchFlags(searchRootCmd)

	rootCmd.AddCommand(listRootCmd)
	registerListFlags(listRootCmd)

	rootCmd.AddCommand(infoRootCmd)
	registerInfoFlags(infoRootCmd)
	infoRootCmd.ValidArgsFunction = completeInstalledSkills

	rootCmd.AddCommand(uninstallRootCmd)
	rootCmd.AddCommand(checkRootCmd)
	rootCmd.AddCommand(syncRootCmd)
	rootCmd.AddCommand(updateRootCmd)
	rootCmd.AddCommand(outdatedRootCmd)

	registerUninstallFlags(uninstallRootCmd)
	registerCheckFlags(checkRootCmd)
	syncRootCmd.ValidArgsFunction = completeRepoNames
}

// initConfig applies global flags. ASK's configuration lives in ./ask.yaml
// (project) and ~/.ask/config.yaml (global) and is loaded by internal/config;
// there is intentionally no --config override for it (the flag is accepted
// as a deprecated no-op for compatibility).
func initConfig() {
	if vid := rootCmd.PersistentFlags().Lookup("offline"); vid != nil && vid.Changed {
		if val, _ := rootCmd.PersistentFlags().GetBool("offline"); val {
			config.SetOffline(true)
		}
	}
}
