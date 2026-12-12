package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/ui"
)

// repoValidateTimeout bounds the remote validation done by `repo add`.
const repoValidateTimeout = 30 * time.Second

// repoCmd represents the repo command
var repoCmd = &cobra.Command{
	Use:   "repo",
	Short: "Manage skill repositories",
	Long:  `Add, remove, or list skill repository sources.`,
	Example: `  # Add a custom repository
  ask repo add my-org/agent-skills
  
  # List all configured sources
  ask repo list
  
  # Remove a source
  ask repo remove my-org`,
}

// repoAddCmd represents the repo add command
var repoAddCmd = &cobra.Command{
	Use:   "add <owner/repo[/path]|URL>",
	Short: "Add a skill repository",
	Long: `Add a GitHub repository as a skill source.
Format: owner/repo, owner/repo/path/to/skills, or a full https:// URL.

The repository is named "owner/repo" (use --name to choose another name).
Access tokens are never stored: for private repositories, provide
credentials via GITHUB_TOKEN / GH_TOKEN or ` + "`gh auth login`" + `.

Examples:
  ask repo add anthropics/skills
  ask repo add https://github.com/openai/skills
  ask repo add my-org/agent-skills --private`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		input := args[0]
		baseURL, _ := cmd.Flags().GetString("base-url")
		private, _ := cmd.Flags().GetBool("private")
		name, _ := cmd.Flags().GetString("name")
		spec, err := github.ParseSpec(input)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\nUse: ask repo add owner/repo[/path] or a full https:// URL\n", err)
			os.Exit(1)
		}
		if spec.Ref != "" {
			fmt.Fprintln(os.Stderr, "Error: repositories are tracked at their default branch; remove the @version suffix")
			os.Exit(1)
		}
		if baseURL != "" {
			if !strings.HasPrefix(baseURL, "https://") {
				fmt.Fprintln(os.Stderr, "Error: --base-url must be an https:// URL (e.g. https://ghe.example.com/api/v3)")
				os.Exit(1)
			}
			if spec.IsGitHub() && !github.LooksLikeURL(input) {
				spec.Host = github.EnterpriseHost(baseURL)
			}
		}
		// The host was typed on the command line, so it may receive the
		// user's credentials for the rest of this command (and the --sync
		// child process). Later commands trust it only if it is configured
		// in ~/.ask/config.yaml or listed in ASK_GIT_HOSTS.
		github.TrustHostForProcess(spec.Host)
		childEnv := os.Environ()
		if !spec.IsGitHub() {
			childEnv = append(childEnv, github.TrustedHostsEnv+"="+strings.TrimSpace(os.Getenv(github.TrustedHostsEnv)+" "+spec.Host))
		}
		if token, _ := cmd.Flags().GetString("token"); token != "" {
			// Never persisted: used for this repository's host, for this command only.
			ui.Warn("--token is used for this command only and is not saved; export GITHUB_TOKEN (or run `gh auth login`) for later commands")
			github.SetProcessToken(spec.Host, token)
			if spec.IsGitHub() {
				childEnv = append(childEnv, "ASK_GITHUB_TOKEN="+token)
			} else {
				childEnv = append(childEnv, "GH_ENTERPRISE_TOKEN="+token)
			}
		}

		ui.Debug(fmt.Sprintf("Validating repository %s...", spec.Slug()))
		detectedPath, err := validateSkillsRepo(spec, private)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		unlock, err := config.LockScope(context.Background(), false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		defer unlock()
		cfg, err := config.LoadConfig()
		if err != nil {
			if os.IsNotExist(err) {
				def := config.DefaultConfig()
				cfg = &def
			} else {
				fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
				os.Exit(1)
			}
		}

		repoURL := spec.Slug()
		if !spec.IsGitHub() && baseURL == "" {
			repoURL = strings.TrimSuffix(spec.CloneURL(), ".git")
		}
		if detectedPath != "" {
			repoURL += "/" + detectedPath
		}
		if name == "" {
			name = spec.Slug()
		}

		// Duplicate detection by canonical repository + path, then by name.
		newSpec := spec
		newSpec.Subdir = detectedPath
		for _, r := range cfg.Repos {
			if r.Type != "dir" {
				continue
			}
			if existing, err := repository.RepoSpec(r); err == nil && existing.RepoKey() == newSpec.RepoKey() && existing.Subdir == newSpec.Subdir {
				ui.Warn(fmt.Sprintf("Repository %s is already configured as '%s'.", repoURL, r.Name))
				return
			}
		}
		if cfg.FindRepo(name) != nil {
			fmt.Fprintf(os.Stderr, "Error: a repository named '%s' already exists; choose another with --name\n", name)
			os.Exit(1)
		}

		cfg.Repos = append(cfg.Repos, config.Repo{
			Name:    name,
			Type:    "dir",
			URL:     repoURL,
			BaseURL: baseURL,
			Private: private,
		})
		cfg.EnableDefaultRepo(name)
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(os.Stderr, "Error saving config: %v\n", err)
			os.Exit(1)
		}
		unlock()

		fmt.Printf("✓ Added repo '%s' (type: dir)\n", name)
		fmt.Printf("  URL: %s\n", repoURL)
		fmt.Printf("  Install its skills with: ask install %s/<skill>\n", name)

		if doSync, _ := cmd.Flags().GetBool("sync"); doSync {
			fmt.Printf("Syncing repo '%s'...\n", name)
			exe, err := os.Executable()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Warning: Failed to locate executable for sync: %v\n", err)
				return
			}
			// #nosec G204 -- re-invokes this binary with a validated repo name.
			syncCmd := exec.Command(exe, "repo", "sync", "--", name)
			syncCmd.Env = childEnv
			syncCmd.Stdout = os.Stdout
			syncCmd.Stderr = os.Stderr
			if err := syncCmd.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "Error syncing repo: %v (run `ask repo sync %s` to retry)\n", err, name)
			}
		} else {
			fmt.Println("Run 'ask repo sync' to download content.")
		}
	},
}

// repoListCmd represents the repo list command
var repoListCmd = &cobra.Command{
	Use:   "list [repo-name]",
	Short: "List configured repositories or skills in a repository",
	Long: `List all configured skill repositories.
If a repository name is provided, list all skills available in that repository.

Examples:
  ask repo list                # List all configured repositories
  ask repo list anthropics     # List skills in 'anthropics' repository`,
	Run: func(_ *cobra.Command, args []string) {
		cfg, err := config.LoadConfig()
		if err != nil {
			if os.IsNotExist(err) {
				def := config.DefaultConfig()
				cfg = &def
			} else {
				fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
				os.Exit(1)
			}
		}

		// Case 1: List all repos (no args)
		if len(args) == 0 {
			if len(cfg.Repos) == 0 {
				fmt.Println("No repos configured.")
				return
			}

			// Load cached star counts
			starCache := make(map[string]int)
			reposCache, err := cache.NewReposCache()
			if err == nil {
				repoInfos, err := reposCache.LoadIndex()
				if err == nil {
					for _, info := range repoInfos {
						starCache[info.Name] = info.Stars
					}
				}
			}

			fmt.Println("Configured Repositories:")
			fmt.Println()
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(w, "NAME\tTYPE\tSTARS\tURL")
			_, _ = fmt.Fprintln(w, "----\t----\t-----\t---")
			for _, r := range cfg.Repos {
				fullURL, stars := r.URL, "-"
				switch r.Type {
				case "topic":
					fullURL = "https://github.com/topics/" + r.URL
				case "dir":
					if spec, err := repository.RepoSpec(r); err == nil {
						fullURL = "https://" + spec.Host + "/" + spec.Slug()
						if spec.Subdir != "" {
							fullURL += "/tree/HEAD/" + spec.Subdir
						}
					}
					if cachedStars, ok := starCache[cache.DirName(repository.CacheName(r))]; ok && cachedStars > 0 {
						stars = fmt.Sprintf("%d", cachedStars)
					}
				case "registry":
					fullURL = "https://github.com/" + r.URL
				}
				_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, r.Type, stars, fullURL)
			}
			_ = w.Flush()
			fmt.Printf("\nTotal: %d repositories\n", len(cfg.Repos))
			fmt.Println("\nUse 'ask repo list <name>' to view skills in a repository.")
			fmt.Println("Run 'ask repo sync' to update star counts.")
			return
		}

		// Case 2: List skills from specific repo
		repoName := args[0]
		var targetRepo *config.Repo
		var matchedRepos []config.Repo

		for i := range cfg.Repos {
			r := cfg.Repos[i]
			// 1. Exact Name Match (Highest priority)
			if r.Name == repoName {
				targetRepo = &cfg.Repos[i]
				matchedRepos = []config.Repo{r}
				break
			}

			// 2. URL/Path Logic Match
			// Check if the input looks like part of the URL
			// e.g. input "anthropics/skills" match url "anthropics/skills/skills"
			// or input "owner/repo" matches url "https://github.com/owner/repo"

			normalizedURL := strings.TrimSuffix(r.URL, ".git")
			normalizedURL = strings.TrimPrefix(normalizedURL, "https://github.com/")

			// Match if:
			// - Input is exactly the normalized URL (e.g. "owner/repo")
			// - Input matches the last segment(s) of the URL path (e.g. "skills" in "anthropics/skills")
			if normalizedURL == repoName || strings.HasSuffix(normalizedURL, "/"+repoName) {
				matchedRepos = append(matchedRepos, r)
			}
		}

		if targetRepo == nil {
			if len(matchedRepos) == 1 {
				targetRepo = &matchedRepos[0]
				// Use the found repo's name for display
				repoName = targetRepo.Name
			} else if len(matchedRepos) > 1 {
				fmt.Fprintf(os.Stderr, "Error: Multiple repositories match '%s':\n", repoName)
				for _, r := range matchedRepos {
					fmt.Fprintf(os.Stderr, "  - %s (URL: %s)\n", r.Name, r.URL)
				}
				fmt.Fprintln(os.Stderr, "Please specify the exact repository name.")
				os.Exit(1)
			}
		}

		if targetRepo == nil {
			fmt.Printf("Repo '%s' not found.\n", repoName)
			fmt.Println("Use 'ask repo list' to see configured repos.")
			if strings.Contains(repoName, "/") {
				fmt.Printf("Did you mean to add it? Run: ask repo add %s\n", repoName)
			}
			os.Exit(1)
		}

		ui.Debug(fmt.Sprintf("Fetching skills from '%s'...", repoName))

		// Create progress bar
		bar := ui.NewProgressBar(1, "Fetching")

		// Fetch skills
		repos, fetchErr := repository.FetchSkills(*targetRepo)

		_ = bar.Add(1)
		fmt.Println()

		if fetchErr != nil {
			fmt.Fprintf(os.Stderr, "Error fetching skills: %v\n", fetchErr)
			return
		}

		if len(repos) == 0 {
			fmt.Printf("No skills found in '%s'.\n", repoName)
			return
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, "NAME\tSTARS\tDESCRIPTION")
		for _, repo := range repos {
			desc := truncateStr(repo.Description, 50)

			// Format stars
			stars := fmt.Sprintf("%d", repo.StargazersCount)
			if repo.StargazersCount == 0 {
				stars = "-"
			}

			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", repo.Name, stars, desc)
		}
		_ = w.Flush()

		fmt.Printf("\nFound %d skills in '%s'.\n", len(repos), repoName)
	},
}

// validateSkillsRepo checks that the repository exists and contains skills,
// returning the directory skills live under ("" = root or mixed). It costs
// one git-trees API call on github.com; other hosts are checked with
// git ls-remote.
func validateSkillsRepo(spec github.Spec, private bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), repoValidateTimeout)
	defer cancel()

	if !spec.IsGitHub() {
		var creds *git.Credentials
		if private {
			creds = github.CredentialsFor(spec.Host)
		}
		if _, err := git.RemoteRefs(ctx, spec.CloneURL(), creds); err != nil {
			return "", fmt.Errorf("cannot access %s: %w (%s)", spec.CloneURL(), err, github.CredentialHint(spec.Host))
		}
		ui.Warn("Skill layout is not verified for non-GitHub hosts; run `ask repo sync` to index it.")
		return spec.Subdir, nil
	}

	dirs, err := github.ListSkillDirsUnder(ctx, spec.Owner, spec.Repo, spec.Ref, spec.Subdir)
	if err != nil {
		var rl *github.RateLimitError
		if errors.As(err, &rl) {
			return "", err
		}
		if github.IsNotFound(err) {
			if spec.Subdir != "" {
				return "", fmt.Errorf("repository or directory %s/%s was not found on GitHub (check the path and repository access)", spec.Slug(), spec.Subdir)
			}
			return "", fmt.Errorf("repository %s was not found on GitHub (check the name; for private repositories set GITHUB_TOKEN or run `gh auth login`)", spec.Slug())
		}
		return "", fmt.Errorf("could not inspect %s: %w", spec.Slug(), err)
	}
	return detectSkillsPath(dirs, spec.Subdir, spec.Slug())
}

// detectSkillsPath picks the base directory for a repository given the
// directories that contain SKILL.md.
func detectSkillsPath(dirs []string, requested, slug string) (string, error) {
	under := func(base string) int {
		n := 0
		for _, d := range dirs {
			if base == "" || d == base || strings.HasPrefix(d, base+"/") {
				n++
			}
		}
		return n
	}
	if requested != "" {
		if under(requested) == 0 {
			return "", fmt.Errorf("%s/%s contains no skills (no SKILL.md files found under it)", slug, requested)
		}
		return requested, nil
	}
	if len(dirs) == 0 {
		return "", fmt.Errorf("%s does not look like a skills repository: no SKILL.md files found. A skills repository has skill folders (each with a SKILL.md), at the root or under skills/", slug)
	}
	for _, candidate := range []string{"skills", "src"} {
		if n := under(candidate); n > 0 && n == len(dirs) {
			return candidate, nil
		}
	}
	// Mixed layout: keep the root. Report the common parent if there is one.
	parent := path.Dir(dirs[0])
	if parent != "." && under(parent) == len(dirs) && len(dirs) > 1 {
		return parent, nil
	}
	return "", nil
}

// repoRemoveCmd represents the repo remove command
var repoRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a skill repository",
	Long:  `Remove a configured skill repository source.`,
	Args:  cobra.ExactArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		name := args[0]
		unlock, err := config.LockScope(context.Background(), false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		defer unlock()
		cfg, err := config.LoadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}

		found := false
		var newRepos []config.Repo
		for _, r := range cfg.Repos {
			if r.Name == name {
				found = true
				continue
			}
			newRepos = append(newRepos, r)
		}

		if !found {
			fmt.Printf("Repo '%s' not found.\n", name)
			os.Exit(1)
		}

		cfg.Repos = newRepos
		// Remember removed built-in defaults so they are not re-added on load.
		cfg.DisableDefaultRepo(name)
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(os.Stderr, "Error saving config: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Removed repo '%s'.\n", name)
	},
}

func init() {
	rootCmd.AddCommand(repoCmd)
	repoCmd.AddCommand(repoAddCmd)
	repoAddCmd.Flags().Bool("sync", false, "sync repository immediately after adding")
	repoAddCmd.Flags().String("name", "", "name for the repository (default: owner/repo)")
	repoAddCmd.Flags().String("token", "", "access token for this command only (never stored; prefer GITHUB_TOKEN or 'gh auth login')")
	repoAddCmd.Flags().String("base-url", "", "GitHub Enterprise API base URL (e.g. https://ghe.example.com/api/v3)")
	repoAddCmd.Flags().Bool("private", false, "private repository: authenticate from the first request (token from GITHUB_TOKEN/GH_TOKEN or gh auth)")
	repoCmd.AddCommand(repoListCmd)
	repoCmd.AddCommand(repoRemoveCmd)
}
