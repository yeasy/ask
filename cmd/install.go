package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
)

// installCmd represents the install command
var installCmd = &cobra.Command{
	Use:               "install [source...]",
	Aliases:           []string{"add", "i"},
	ValidArgsFunction: completeSkillNames,
	Short:             "Install one or more skills from git repositories",
	Long: `Download and install skills into agent-specific directories.

A source can be:
  owner/repo                         a repository whose root is a skill
  owner/repo/path/to/skill           a skill directory inside a repository
  owner/repo/path@v1.2.0             a specific tag, branch or full commit SHA
  https://github.com/owner/repo/tree/<ref>/path   a GitHub browser URL
  <repo>/<skill>                     a skill in a configured repository (ask repo list)
  <skill>                            a skill name from the local index (ask repo sync);
                                     names found only on SkillHub require confirmation
  ./path/to/skill                    a local directory

Installed skills are recorded in ask.yaml and pinned in ask.lock (exact commit
and content hash). With no arguments, skills are restored from ask.lock
(or ask.yaml when there is no lock file).

Installing a skill that is already installed from the same source is a no-op.
Installing a different source or version under an existing name fails unless
--force is given.

Use --agent (-a) to specify target agents (e.g., claude, cursor, codex).
Project skills go to .agents/skills, which Codex, Cursor, GitHub Copilot,
Gemini CLI and most other agents read directly. Without --agent, they are also
linked for enabled and newly detected agents that need it, such as Claude
Code. Disabled agents are skipped.`,
	Example: `  # Install a skill from a configured repository
  ask skill install anthropics/pdf

  # Install by explicit path, pinned to a tag
  ask skill install anthropics/skills/skills/pdf@v1.0.0

  # Restore skills from ask.lock or ask.yaml
  ask skill install

  # Install to specific agents
  ask skill install anthropics/pdf --agent claude --agent cursor

  # Install from a GitHub browser URL
  ask skill install https://github.com/anthropics/skills/tree/main/skills/pdf

  # Replace an installed skill with another source or version
  ask skill install anthropics/skills/skills/pdf@v2.0.0 --force`,
	Args: cobra.MinimumNArgs(0), // Allow 0 args to support restoring from lock/yaml
	Run:  runInstall,
}

const maxInputLength = 255

func runInstall(cmd *cobra.Command, args []string) {
	jsonOut, _ := cmd.Flags().GetBool("json")
	rep := newInstallReport(jsonOut)
	code := installCommand(cmd, args, rep)
	rep.flush(code)
	if code != 0 {
		os.Exit(code)
	}
}

// installCommand runs `ask skill install` and returns the exit code. With
// --json, rep collects every outcome (a nil rep records nothing).
func installCommand(cmd *cobra.Command, args []string, rep *installReport) int {
	// Check for offline mode
	if offline, _ := cmd.Flags().GetBool("offline"); offline || config.IsOffline() {
		fmt.Fprintln(os.Stderr, "Error: Cannot install skills in offline mode.")
		rep.problem(installer.CodeOffline, "cannot install skills in offline mode")
		return 1
	}

	global, _ := cmd.Flags().GetBool("global")
	agents, _ := cmd.Flags().GetStringSlice("agent")
	for _, agent := range agents {
		if !config.IsValidAgent(agent) {
			fmt.Fprintf(os.Stderr, "Error: Unknown agent '%s'. Supported agents: %s\n",
				agent, strings.Join(config.GetSupportedAgentNames(), ", "))
			rep.problem(installer.CodeInvalidInput, fmt.Sprintf("unknown agent %q", agent))
			return 1
		}
	}

	// Project installs always record the skill in ask.yaml and ask.lock, with
	// or without --agent, so initialize the project first.
	if !global {
		if !ensureInitialized() {
			rep.problem(installer.CodeFailed, "could not initialize the project")
			return 1
		}
	}

	// Separate positional agent names (when --agent was given) from sources.
	var skillArgs []string
	agentFlagChanged := cmd.Flags().Changed("agent")
	dash := cmd.ArgsLenAtDash()
	for i, arg := range args {
		if agentFlagChanged && (dash < 0 || i < dash) && config.IsValidAgent(arg) {
			agents = append(agents, arg)
		} else {
			skillArgs = append(skillArgs, arg)
		}
	}

	cfg, err := config.LoadConfigByScope(global)
	if err != nil {
		def := config.DefaultConfig()
		cfg = &def
	}

	ctx, stop := signalContext()
	defer stop()

	force, _ := cmd.Flags().GetBool("force")
	yes, _ := cmd.Flags().GetBool("yes")
	opts := installer.InstallOptions{
		Global:  global,
		Agents:  agents,
		Config:  cfg,
		Force:   force,
		Yes:     yes,
		Confirm: confirmFunc(),
		Context: ctx,
	}
	trustOptions(cmd, &opts)

	repoFlag, _ := cmd.Flags().GetString("repo")
	if len(skillArgs) == 0 && repoFlag == "" {
		failed := restoreSkills(ctx, opts, false, rep)
		if code := interruptedCode(ctx); code != 0 {
			return code
		}
		if failed > 0 {
			return 1
		}
		return 0
	}

	resolver := repository.NewResolver(cfg)
	var reqs []installer.Request
	var earlier []string

	if repoFlag != "" {
		repo := cfg.FindRepo(repoFlag)
		if repo == nil {
			fmt.Fprintf(os.Stderr, "Error: Repository '%s' not found in configuration. Use 'ask repo list' to see available repositories.\n", repoFlag)
			rep.problem(installer.CodeNotFound, fmt.Sprintf("repository %q not found in configuration", repoFlag))
			return 1
		}
		repoReqs, err := repoRequests(ctx, *repo, skillArgs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			rep.problem(installer.ErrorCode(err), err.Error())
			return 1
		}
		reqs = repoReqs
	} else {
		for _, input := range skillArgs {
			if len(input) > maxInputLength {
				fmt.Fprintf(os.Stderr, "✗ %s...: input is too long (max %d characters)\n", input[:20], maxInputLength)
				earlier = append(earlier, input[:20]+"...")
				rep.failCode(input[:20]+"...", "", installer.CodeInvalidInput, fmt.Sprintf("input is too long (max %d characters)", maxInputLength))
				continue
			}
			// A whole configured repository: exact name or exact URL only.
			if repo := matchRepoExactly(cfg, input); repo != nil {
				repoReqs, err := repoRequests(ctx, *repo, nil)
				if err != nil {
					fmt.Fprintf(os.Stderr, "✗ %s: %v\n", input, err)
					earlier = append(earlier, input)
					rep.fail(input, "", err)
					continue
				}
				reqs = append(reqs, repoReqs...)
				continue
			}
			src, err := resolver.Resolve(ctx, input)
			if err != nil {
				fmt.Fprintf(os.Stderr, "✗ %s: %v\n", input, err)
				earlier = append(earlier, input)
				rep.fail(input, "", resolveError(err))
				continue
			}
			if src.Origin != "" && src.Origin != "URL" && src.Origin != "GitHub" {
				fmt.Printf("Resolved %s → %s (via %s)\n", input, src.Display(), src.Origin)
			}
			reqs = append(reqs, installer.Request{Source: src, Input: input})
		}
	}

	outcomes := installer.InstallMany(reqs, opts)
	rep.outcomes(outcomes)
	failed := len(earlier) + printOutcomes(outcomes, earlier, false)
	if code := interruptedCode(ctx); code != 0 {
		return code
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// resolveError gives a resolver failure its code: known kinds (not found,
// not a skill, invalid name) keep theirs; anything else is a malformed or
// unresolvable source.
func resolveError(err error) error {
	switch installer.ErrorCode(err) {
	case installer.CodeFailed:
		return &installer.Error{Code: installer.CodeInvalidInput, Err: err}
	default:
		return err
	}
}

// matchRepoExactly returns the configured "dir" repository whose name equals
// input, or whose URL is exactly the same repository and path as input.
func matchRepoExactly(cfg *config.Config, input string) *config.Repo {
	if repo := cfg.FindRepo(input); repo != nil {
		if repo.Type == "dir" {
			return repo
		}
		return nil
	}
	in, err := github.ParseSpec(input)
	if err != nil || in.Ref != "" {
		return nil
	}
	for i := range cfg.Repos {
		r := &cfg.Repos[i]
		if r.Type != "dir" {
			continue
		}
		spec, err := repository.RepoSpec(*r)
		if err != nil {
			continue
		}
		if spec.RepoKey() == in.RepoKey() && spec.Subdir == in.Subdir {
			return r
		}
	}
	return nil
}

// repoRequests lists the skills of a configured repository (one clone in the
// shared cache) and builds install requests; all of them are then installed
// from a single fetch. If names is non-empty only those skills are included.
func repoRequests(_ context.Context, repo config.Repo, names []string) ([]installer.Request, error) {
	if repo.Type != "dir" {
		return nil, fmt.Errorf("repository %q has type %q; only 'dir' repositories can be installed as a whole", repo.Name, repo.Type)
	}
	fmt.Printf("Fetching skill list from repo '%s'...\n", repo.Name)
	skills, err := repository.FetchSkills(repo)
	if err != nil {
		return nil, fmt.Errorf("list skills in repo %q: %w", repo.Name, err)
	}
	spec, err := repository.RepoSpec(repo)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var reqs []installer.Request
	for _, s := range skills {
		if len(want) > 0 && !want[s.Name] {
			continue
		}
		delete(want, s.Name)
		rel, ok := skillRelPath(spec, s)
		if !ok {
			continue
		}
		src, err := repository.SourceInRepo(spec, rel)
		if err != nil {
			continue
		}
		src.Private = repo.Private
		src.Origin = fmt.Sprintf("repo %q", repo.Name)
		reqs = append(reqs, installer.Request{Source: src, Input: s.Name})
	}
	for n := range want {
		return nil, fmt.Errorf("skill %q not found in repo %q; list its skills with `ask repo list %s`", n, repo.Name, repo.Name)
	}
	if len(reqs) == 0 {
		return nil, fmt.Errorf("no skills found in repo %q", repo.Name)
	}
	fmt.Printf("Found %d skills in repo '%s'.\n", len(reqs), repo.Name)
	return reqs, nil
}

// skillRelPath returns the directory of a listed skill relative to the root
// of the repository spec. Listings record it in Path; entries from older
// caches only carry the "owner/repo[/path]" install argument, which is
// interpreted relative to spec (never re-parsed as a github.com URL, so
// GitHub Enterprise and other hosts work).
func skillRelPath(spec github.Spec, s github.Repository) (string, bool) {
	if s.Path != "" {
		return s.Path, true
	}
	prefix := spec.Owner + "/" + spec.Repo
	switch {
	case s.HTMLURL == prefix:
		return "", true
	case strings.HasPrefix(s.HTMLURL, prefix+"/"):
		return strings.TrimPrefix(s.HTMLURL, prefix+"/"), true
	}
	return "", false
}

func registerInstallFlags(cmd *cobra.Command) {
	cmd.Flags().StringSliceP("agent", "a", []string{}, "Target agent(s) to install for (e.g. claude, cursor)")
	cmd.Flags().StringP("repo", "r", "", "Install skill(s) from a specific configured repository")
	cmd.Flags().Bool("force", false, "Replace an existing skill: a different source or version, local modifications, or unmanaged files in agent directories")
	cmd.Flags().BoolP("yes", "y", false, "Do not prompt; confirm installing skills resolved via a remote registry (SkillHub)")
	cmd.Flags().Bool("json", false, "Print a JSON report of every skill's outcome on stdout (human output goes to stderr)")
	registerTrustFlags(cmd)
}

func init() {
	skillCmd.AddCommand(installCmd)
	registerInstallFlags(installCmd)
}
