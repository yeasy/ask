package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/ui"
	"golang.org/x/sync/errgroup"
)

// repoSyncTimeout is the per-repo timeout for a git clone or pull operation.
const repoSyncTimeout = 2 * time.Minute

// syncCmd represents the sync command
var syncCmd = &cobra.Command{
	Use:   "sync [repo-name]",
	Short: "Sync skill repositories to local cache",
	Long: `Clone or update skill repositories to local cache (~/.ask/repos/).
This enables fast offline skill discovery without GitHub API rate limits.

If no repo name is specified, syncs all configured repositories.`,
	Example: `  ask repo sync              # Sync all configured repos
  ask repo sync anthropics   # Sync only anthropics repo
  ask repo sync openai       # Sync only openai repo`,
	Run: runSync,
}

// runSync clones or refreshes configured "dir" repositories in the local
// cache. Each repository is updated under its own file lock, so concurrent
// syncs (including a background refresh started by `ask search`) are safe.
func runSync(cmd *cobra.Command, args []string) {
	background, _ := cmd.Flags().GetBool("background")
	if background {
		// A background refresh is best-effort: skip if another sync runs.
		dir, err := config.LocksDir()
		if err != nil {
			return
		}
		unlock, ok, err := filesystem.TryLock(filepath.Join(dir, "background-sync.lock"))
		if err != nil || !ok {
			return
		}
		defer unlock()
	}
	if config.IsOffline() {
		fmt.Fprintln(os.Stderr, "Error: cannot sync repositories in offline mode.")
		os.Exit(1)
	}

	reposCache, err := cache.NewReposCache()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing repos cache: %v\n", err)
		os.Exit(1)
	}

	// Load config to get repo list
	cfg, err := config.LoadConfig()
	if err != nil {
		// Use default config if not initialized
		def := config.DefaultConfig()
		cfg = &def
	}

	// Filter repos if specific name provided
	var targetRepos []config.Repo
	if len(args) > 0 {
		repoName := strings.ToLower(args[0])
		for _, repo := range cfg.Repos {
			if strings.ToLower(repo.Name) == repoName {
				targetRepos = append(targetRepos, repo)
				break
			}
		}
		if len(targetRepos) == 0 {
			fmt.Printf("Repository '%s' not found in configuration.\n", args[0])
			fmt.Println("Available repos:")
			for _, r := range cfg.Repos {
				fmt.Printf("  - %s\n", r.Name)
			}
			os.Exit(1)
		}
		if targetRepos[0].Type != "dir" {
			fmt.Fprintf(os.Stderr, "Repository '%s' has type %q; only 'dir' repositories are cached locally.\n", targetRepos[0].Name, targetRepos[0].Type)
			os.Exit(1)
		}
	} else {
		for _, repo := range cfg.Repos {
			if repo.Type == "dir" {
				targetRepos = append(targetRepos, repo)
			}
		}
	}

	if len(targetRepos) == 0 {
		if !background {
			fmt.Println("No repositories to sync.")
		}
		return
	}

	if !background {
		fmt.Printf("Syncing %d repositories to ~/.ask/repos/...\n", len(targetRepos))
	}

	var bar *progressbar.ProgressBar
	if !background {
		bar = ui.NewProgressBar(len(targetRepos), "Syncing repositories")
	}

	sigCtx, stop := signalContext()
	defer stop()
	g, ctx := errgroup.WithContext(sigCtx)
	g.SetLimit(5)

	var (
		mu           sync.Mutex
		successCount int
		starCounts   = make(map[string]int)
		repoURLs     = make(map[string]string)
		syncedRepos  = make(map[string]bool)
		syncErrors   []string
	)

	for _, repo := range targetRepos {
		g.Go(func() error {
			defer func() {
				if bar != nil {
					_ = bar.Add(1)
				}
			}()
			spec, specErr := repository.RepoSpec(repo)
			if specErr != nil {
				mu.Lock()
				syncErrors = append(syncErrors, fmt.Sprintf("✗ Skipping %s: %v", repo.Name, specErr))
				mu.Unlock()
				return nil
			}
			repoURL := spec.CloneURL()
			repoName := repository.CacheName(repo)

			repoCtx, cancel := context.WithTimeout(ctx, repoSyncTimeout)
			defer cancel()

			var creds *git.Credentials
			if repo.Private {
				creds = github.CredentialsFor(spec.Host)
			}
			err := reposCache.CloneOrPullAuth(repoCtx, repoURL, repoName, creds)
			if err != nil && creds == nil && git.IsAuthError(err) {
				if creds = github.CredentialsFor(spec.Host); creds != nil {
					err = reposCache.CloneOrPullAuth(repoCtx, repoURL, repoName, creds)
				}
			}

			// Star counts are best-effort and only available for github.com.
			var stars int
			if err == nil && spec.IsGitHub() {
				if details, detailErr := github.FetchRepoDetails(spec.Owner, spec.Repo); detailErr == nil {
					stars = details.StargazersCount
				}
			}

			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if repoCtx.Err() == context.DeadlineExceeded {
					syncErrors = append(syncErrors, fmt.Sprintf("✗ Failed to sync %s: timed out after %s", repo.Name, repoSyncTimeout))
				} else {
					syncErrors = append(syncErrors, fmt.Sprintf("✗ Failed to sync %s: %v", repo.Name, err))
				}
				return nil // keep syncing the other repositories
			}
			repoURLs[repoName] = repoURL
			successCount++
			syncedRepos[repoName] = true
			if stars > 0 {
				starCounts[repoName] = stars
			}
			return nil
		})
	}

	_ = g.Wait()

	if background {
		_ = reposCache.SaveIndexWithStars(starCounts, repoURLs, syncedRepos)
		return
	}
	fmt.Println()
	for _, errMsg := range syncErrors {
		ui.Warn(errMsg)
	}
	fmt.Printf("Synced %d/%d repositories.\n", successCount, len(targetRepos))

	if err := reposCache.SaveIndexWithStars(starCounts, repoURLs, syncedRepos); err != nil {
		ui.Warn(fmt.Sprintf("Failed to save index: %v", err))
	}
	ui.Debug(fmt.Sprintf("Local cache: %s", cache.GetReposCacheDir()))
	exitIfInterrupted(sigCtx)
	if successCount < len(targetRepos) {
		os.Exit(1)
	}
}

// buildRepoURL constructs a git clone URL from a repo config URL.
//
// Deprecated: legacy helper kept for its existing tests. Production code uses
// repository.RepoSpec(repo).CloneURL(), which also canonicalizes full URLs.
func buildRepoURL(repoURL string) string {
	// Handle owner/repo format
	if !strings.HasPrefix(repoURL, "http://") && !strings.HasPrefix(repoURL, "https://") && !strings.HasPrefix(repoURL, "git@") {
		// Extract owner/repo from path like "anthropics/skills/skills"
		parts := strings.Split(repoURL, "/")
		if len(parts) >= 2 {
			owner, repo := parts[0], parts[1]
			// Reject path traversal or empty segments
			if owner == ".." || repo == ".." || owner == "." || repo == "." || owner == "" || repo == "" {
				return ""
			}
			return fmt.Sprintf("https://github.com/%s/%s.git", owner, repo)
		}
		if repoURL == ".." || repoURL == "." || repoURL == "" {
			return ""
		}
		return "https://github.com/" + repoURL + ".git"
	}
	return repoURL
}

// buildRepoName constructs a filesystem-safe name from repo URL.
//
// Deprecated: legacy helper kept for its existing tests. Production code uses
// repository.CacheName(repo).
func buildRepoName(repoURL string) string {
	// Handle owner/repo/path format
	parts := strings.Split(repoURL, "/")
	if len(parts) >= 2 {
		owner := parts[0]
		repo := parts[1]
		if strings.Contains(owner, "..") || strings.Contains(repo, "..") {
			return "unknown-repo"
		}
		if owner == "" || repo == "" || owner == "." || repo == "." {
			return "unknown-repo"
		}
		return owner + "-" + repo
	}
	if strings.Contains(repoURL, "..") {
		return "unknown-repo"
	}
	name := strings.ReplaceAll(repoURL, "/", "-")
	if name == "" || name == "." {
		return "unknown-repo"
	}
	return name
}

func registerSyncFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("background", false, "internal: quiet, best-effort refresh (skipped if another sync is running)")
	_ = cmd.Flags().MarkHidden("background")
}

func init() {
	repoCmd.AddCommand(syncCmd)
	registerSyncFlags(syncCmd)
	// Root-level alias `ask sync` (declared in root.go) shares the flags.
	registerSyncFlags(syncRootCmd)

	// Register repo name completion
	syncCmd.ValidArgsFunction = completeRepoNames
}
