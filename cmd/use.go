package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/ui"
	"golang.org/x/term"
)

var useCmd = &cobra.Command{
	Use:   "use <skill> [task]",
	Short: "Try a skill once without installing it",
	Long: `Fetch a skill, scan it, and hand it to an agent for one session. Your project
is not changed.

With --agent, ASK starts that agent with the skill and your task. Without it,
ASK prints a prompt to paste or pipe into any agent.

The skill must pass the same trust gate as an install. Its files are kept in
~/.ask/use and deleted after a week without use.`,
	Example: `  ask use anthropics/pdf "Summarize report.pdf" --agent claude
  ask use anthropics/pdf | pbcopy
  ask use ./my-skill --agent codex   # Try a skill you are writing`,
	Args: cobra.RangeArgs(1, 2),
	Run: func(cmd *cobra.Command, args []string) {
		if code := runUse(cmd, args); code != 0 {
			os.Exit(code)
		}
	},
}

func init() {
	rootCmd.AddCommand(useCmd)
	useCmd.ValidArgsFunction = completeSkillNames
	useCmd.Flags().StringP("agent", "a", "", "start this agent: "+strings.Join(launchableAgents(), ", "))
	useCmd.Flags().BoolP("yes", "y", false, "do not ask before using a skill found through SkillHub")
	registerTrustFlags(useCmd)
}

// agentLaunchers build the command that starts an interactive session with a
// first prompt and read access to the skill's directory.
var agentLaunchers = map[config.AgentType]func(prompt, dir string) []string{
	// --add-dir takes several values, so the prompt comes first.
	config.AgentClaude: func(prompt, dir string) []string { return []string{"claude", prompt, "--add-dir", dir} },
	config.AgentCodex:  func(prompt, _ string) []string { return []string{"codex", prompt} },
	config.AgentGemini: func(prompt, dir string) []string {
		return []string{"gemini", "--include-directories", dir, "-i", prompt}
	},
	config.AgentOpenCode: func(prompt, _ string) []string { return []string{"opencode", "--prompt", prompt} },
}

func launchableAgents() []string {
	var names []string
	for a := range agentLaunchers {
		names = append(names, string(a))
	}
	slices.Sort(names)
	return names
}

func runUse(cmd *cobra.Command, args []string) int {
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	task := ""
	if len(args) > 1 {
		task = strings.TrimSpace(args[1])
	}

	// Check the agent before fetching anything.
	var launch func(prompt, dir string) []string
	if name, _ := cmd.Flags().GetString("agent"); name != "" {
		agent, _ := config.ResolveAgentType(name)
		if launch = agentLaunchers[agent]; launch == nil {
			return fail(fmt.Errorf("cannot start %q; use one of %s, or omit --agent to print a prompt for any agent", name, strings.Join(launchableAgents(), ", ")))
		}
		bin := launch("", "")[0]
		if _, err := exec.LookPath(bin); err != nil {
			return fail(fmt.Errorf("%s is not installed (no %q command in PATH); omit --agent to print a prompt instead", config.DisplayName(string(agent)), bin))
		}
	}

	res, dir, err := fetchForUse(cmd, args[0])
	if err != nil {
		return fail(err)
	}
	version := ""
	if res.Commit != "" {
		version = shortCommit(res.Commit) + ", "
	}
	fmt.Fprintf(os.Stderr, "✓ %s (%sgrade %s), not installed\n", ui.Sanitize(res.Name), version, res.Grade)

	if launch != nil {
		argv := launch(launchPrompt(dir, task), dir)
		// #nosec G204 -- argv[0] is one of agentLaunchers; no shell is involved.
		c := exec.Command(argv[0], argv[1:]...)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		var exit *exec.ExitError
		if err := c.Run(); errors.As(err, &exit) {
			return max(exit.ExitCode(), 1)
		} else if err != nil {
			return fail(err)
		}
		return 0
	}

	content, err := os.ReadFile(filepath.Join(dir, "SKILL.md")) // #nosec G304 -- the directory just scanned
	if err != nil {
		return fail(err)
	}
	text := string(content)
	if term.IsTerminal(int(os.Stdout.Fd())) { // #nosec G115 -- file descriptors are small
		text = sanitizeLines(text)
	}
	printUsePrompt(os.Stdout, res.Name, dir, task, text)
	return 0
}

// fetchForUse resolves, fetches and scans input. Progress goes to stderr:
// stdout carries only the prompt.
func fetchForUse(cmd *cobra.Command, input string) (*installer.Result, string, error) {
	stdout := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = stdout }()

	cfg, err := config.LoadConfig()
	if err != nil {
		def := config.DefaultConfig()
		cfg = &def
	}
	ctx, stop := signalContext()
	defer stop()
	src, err := repository.NewResolver(cfg).Resolve(ctx, input)
	if err != nil {
		return nil, "", err
	}
	if config.IsOffline() && !src.IsLocal() {
		return nil, "", errors.New("cannot fetch a skill in offline mode")
	}
	home, err := config.GetGlobalConfigDir()
	if err != nil {
		return nil, "", err
	}
	yes, _ := cmd.Flags().GetBool("yes")
	opts := installer.InstallOptions{Config: cfg, Context: ctx, Yes: yes, Confirm: confirmFunc()}
	trustOptions(cmd, &opts)
	return installer.Fetch(installer.Request{Source: src, Input: input}, filepath.Join(home, "use"), opts)
}

// launchPrompt points an agent at the skill's files.
func launchPrompt(dir, task string) string {
	if task == "" {
		task = "Tell me briefly what this skill can do here, then ask what I need."
	}
	return fmt.Sprintf("Read %s and follow it as a skill for this session. Resolve relative paths in it against that file's directory.\n\nTask: %s",
		filepath.Join(dir, "SKILL.md"), task)
}

// printUsePrompt writes a self-contained prompt for any agent.
func printUsePrompt(w io.Writer, name, dir, task, content string) {
	_, _ = fmt.Fprintf(w, "Use the skill %q below. Its files are in %s; resolve relative paths in it against that directory.\n", name, dir)
	if task != "" {
		_, _ = fmt.Fprintf(w, "\nTask: %s\n", task)
	}
	_, _ = fmt.Fprintf(w, "\n<skill name=%q>\n%s\n</skill>\n", name, strings.TrimSpace(content))
}

// sanitizeLines makes untrusted multi-line text safe to print on a terminal.
func sanitizeLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = ui.Sanitize(strings.ReplaceAll(l, "\t", "    "))
	}
	return strings.Join(lines, "\n")
}
