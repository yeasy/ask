package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/ui"
)

const (
	popularSkillsLimit      = 20
	cacheStalenessThreshold = 72 * time.Hour
	maxConcurrentSearches   = 5
	searchTimeout           = 60 * time.Second
	initialSyncTimeout      = 5 * time.Minute
)

// searchCmd represents the search command
var searchCmd = &cobra.Command{
	Use:   "search [keyword]",
	Short: "Search for skills on GitHub",
	Long: `Search for skills matching the keyword. 

By default, uses local cache if available (fastest), otherwise fetches from remote.
Use --local to force local-only search.
Use --remote to force remote API search.`,
	Example: `  # Search (local-first, then remote)
  ask skill search pdf
  
  # Force local cache only (offline, fastest)
  ask skill search pdf --local
  
  # Force remote API (latest data)
  ask skill search pdf --remote`,
	Run: runSearch,
}

func runSearch(cmd *cobra.Command, args []string) {
	keyword := strings.TrimSpace(strings.Join(args, " "))

	if len(keyword) > maxInputLength {
		fmt.Fprintf(os.Stderr, "Error: Search keyword is too long (max %d chars)\n", maxInputLength)
		os.Exit(1)
	}

	forceLocal, _ := cmd.Flags().GetBool("local")
	forceRemote, _ := cmd.Flags().GetBool("remote")
	minStars, _ := cmd.Flags().GetInt("min-stars")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	global, _ := cmd.Flags().GetBool("global")
	if forceRemote && config.IsOffline() {
		fmt.Fprintln(os.Stderr, "Error: --remote cannot be used with --offline.")
		os.Exit(1)
	}
	localOnly := forceLocal || config.IsOffline()
	cfg, err := config.LoadConfigByScope(global)
	if err != nil {
		def := config.DefaultConfig()
		cfg = &def
	}

	var repos []github.Repository
	if !forceRemote {
		repos, err = searchCache(keyword, localOnly)
		if err != nil {
			ui.Warn("Cannot search local cache: " + ui.Sanitize(err.Error()))
		}
	}
	if len(repos) == 0 && !localOnly {
		repos = searchRemote(cfg, keyword)
	}
	rows := searchRows(repos, cfg, keyword, minStars)
	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(rows); err != nil {
			fmt.Fprintf(os.Stderr, "Error encoding JSON: %v\n", err)
		}
		return
	}
	if len(rows) == 0 {
		fmt.Print("No skills found")
		if minStars > 0 && len(repos) > 0 {
			fmt.Printf(" with at least %d stars (%d %s below the threshold)", minStars, len(repos), plural(len(repos), "result is", "results are"))
		}
		fmt.Println(".")
		if localOnly && len(repos) == 0 {
			fmt.Println("Tip: Run 'ask repo sync' when online to refresh the local cache.")
		}
		return
	}
	displaySearchResults(rows, keyword == "" && !forceLocal && !forceRemote, global)
}

func searchCache(keyword string, localOnly bool) ([]github.Repository, error) {
	rc, err := cache.NewReposCache()
	if err != nil {
		return nil, err
	}
	infos, _ := rc.LoadIndex()
	if !localOnly && len(infos) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), initialSyncTimeout)
		defer cancel()
		syncCmd := exec.CommandContext(ctx, exe, "repo", "sync")
		// Keep stdout reserved for search results, including the first JSON query.
		syncCmd.Stdout, syncCmd.Stderr = os.Stderr, os.Stderr
		if err := syncCmd.Run(); err != nil {
			ui.Warn(fmt.Sprintf("Initial sync failed: %v", err))
		}
		// A partial sync still leaves searchable repositories.
		infos, _ = rc.LoadIndex()
	} else if !localOnly {
		for _, info := range infos {
			if time.Since(info.LastSyncedAt) > cacheStalenessThreshold {
				ui.Debug("Cache is stale, refreshing in the background...")
				startBackgroundSync()
				break
			}
		}
	}

	index := make(map[string]cache.RepoInfo, len(infos))
	for _, info := range infos {
		index[info.Name] = info
	}
	// A root skill is stored under the cache alias. Match it by its
	// installable repository name after resolving that alias below.
	skills, err := rc.SearchSkills("")
	if err != nil {
		return nil, err
	}
	var repos []github.Repository
	kw := strings.ToLower(keyword)
	for _, skill := range skills {
		info := index[skill.RepoName]
		rel, err := filepath.Rel(rc.RepoPath(skill.RepoName), skill.Path)
		if err != nil {
			return nil, err
		}
		if rel == "." {
			rel = ""
			if spec, err := github.ParseSpec(info.URL); err == nil {
				skill.Name = spec.Repo
			}
		}
		if !matchesSearchKeyword(skill.Name, skill.Description, kw) {
			continue
		}
		repos = append(repos, github.Repository{
			Name: skill.Name, Description: skill.Description, Source: skill.RepoName,
			CloneURL: info.URL, Path: filepath.ToSlash(rel), StargazersCount: info.Stars,
		})
	}
	return repos, nil
}

func matchesSearchKeyword(name, description, lowerKeyword string) bool {
	return lowerKeyword == "" || strings.Contains(strings.ToLower(name), lowerKeyword) ||
		strings.Contains(strings.ToLower(description), lowerKeyword)
}

func searchRemote(cfg *config.Config, keyword string) []github.Repository {
	var allRepos []github.Repository
	var searchErrors []string
	ui.Debug(fmt.Sprintf("Searching for skills matching '%s'...", keyword))

	// Create progress bar for scanning sources
	bar := ui.NewProgressBar(len(cfg.Repos), "Scanning sources")

	// Search sources in parallel
	type searchResult struct {
		source string
		repos  []github.Repository
		err    error
	}

	results := make(chan searchResult, len(cfg.Repos))

	// Overall timeout for all remote search goroutines
	searchCtx, searchCancel := context.WithTimeout(context.Background(), searchTimeout)
	defer searchCancel()

	// Limit concurrent goroutines to avoid excessive parallel requests
	sem := make(chan struct{}, maxConcurrentSearches)
	for _, repo := range cfg.Repos {
		go func(r config.Repo) {
			select {
			case sem <- struct{}{}:
			case <-searchCtx.Done():
				results <- searchResult{source: r.Name, err: searchCtx.Err()}
				return
			}
			defer func() { <-sem }()
			var repos []github.Repository
			var err error

			switch r.Type {
			case "topic":
				repos, err = github.SearchTopic(r.URL, keyword)
			case "dir":
				spec, specErr := repository.RepoSpec(r)
				switch {
				case specErr != nil:
					err = specErr
				case !spec.IsGitHub():
					err = fmt.Errorf("remote search is only available for github.com; run `ask repo sync` to search %s locally", spec.Host)
				default:
					repos, err = github.SearchDir(spec.Owner, spec.Repo, spec.Subdir)
				}
				// Filter client-side by keyword
				if err == nil && keyword != "" {
					var filtered []github.Repository
					kw := strings.ToLower(keyword)
					for _, rp := range repos {
						if matchesSearchKeyword(rp.Name, rp.Description, kw) {
							filtered = append(filtered, rp)
						}
					}
					repos = filtered
				}
			case "registry":
				repos, err = repository.FetchSkillsFromRegistry(r.URL, keyword)
			case "skillhub":
				repos, err = repository.FetchSkillsFromSkillHub(keyword, "")
			}

			// Set source name for each repo
			for i := range repos {
				repos[i].Source = r.Name
			}

			results <- searchResult{source: r.Name, repos: repos, err: err}
		}(repo)
	}

	// Collect results, honoring the overall search timeout. The results channel
	// is buffered to len(cfg.Repos), so any goroutines still running after a
	// timeout finish and exit without blocking (no leak).
collect:
	for i := 0; i < len(cfg.Repos); i++ {
		select {
		case result := <-results:
			_ = bar.Add(1)
			if result.err != nil {
				searchErrors = append(searchErrors, fmt.Sprintf("%s: %v", result.source, result.err))
			} else {
				allRepos = append(allRepos, result.repos...)
			}
		case <-searchCtx.Done():
			remaining := len(cfg.Repos) - i
			searchErrors = append(searchErrors,
				fmt.Sprintf("search timed out after %s; %d source(s) did not finish", searchTimeout, remaining))
			break collect
		}
	}

	if len(searchErrors) > 0 {
		msg := fmt.Sprintf("%d %s could not be searched:", len(searchErrors), plural(len(searchErrors), "source", "sources"))
		for _, errMsg := range searchErrors {
			msg += "\n  - " + ui.Sanitize(errMsg)
		}
		ui.Warn(msg)
	}
	return allRepos
}

type searchRow struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Installed   bool   `json:"installed"`
	Stars       int    `json:"stars"`
	Description string `json:"description"`
	InstallRef  string `json:"install_ref,omitempty"`
	rank        int
}

// The resolver accepts a broader alphabet than a copyable shell argument.
// Never interpolate an arbitrary path, URL or registry-provided command.
var safeSearchRef = regexp.MustCompile(`^github\.com/[a-zA-Z0-9._+/@-]+$`)

func searchInstallRef(cfg *config.Config, spec github.Spec) string {
	if !spec.IsGitHub() || config.ValidateSkillName(spec.Name()) != nil {
		return ""
	}
	// A host-qualified argument bypasses configured aliases. A whole
	// configured directory would install every skill, so qualify it by ref.
	ref := "github.com/" + spec.String()
	if matchRepoExactly(cfg, ref) != nil {
		if spec.Ref != "" {
			return ""
		}
		spec.Ref = "HEAD"
		ref += "@HEAD"
		if cfg.FindRepo(ref) != nil {
			return ""
		}
	}
	if len(ref) > maxInputLength || !safeSearchRef.MatchString(ref) {
		return ""
	}
	if parsed, err := github.ParseSpec(ref); err != nil || parsed != spec {
		return ""
	}
	return ref
}

func searchRows(repos []github.Repository, cfg *config.Config, keyword string, minStars int) []searchRow {
	installed := make(map[string]config.SkillInfo)
	for _, name := range cfg.Skills {
		installed[name] = config.SkillInfo{Name: name}
	}
	for _, info := range cfg.SkillsInfo {
		installed[info.Name] = info
	}
	rows := make([]searchRow, 0, len(repos))
	for _, repo := range repos {
		if repo.StargazersCount < minStars {
			continue
		}
		raw := repo.CloneURL
		if raw == "" && github.LooksLikeURL(repo.HTMLURL) {
			raw = repo.HTMLURL
		}
		spec, err := github.ParseSpec(raw)
		if repo.Path != "" {
			spec.Subdir = repo.Path
		}
		info, ok := installed[repo.Name]
		if ok && info.URL != "" {
			ok = err == nil && !filepath.IsAbs(info.URL) && github.NormalizeRepoURL(info.URL) == spec.RepoKey() && info.Path == spec.Subdir
		}
		rows = append(rows, searchRow{
			Name: repo.Name, Source: repo.Source, Installed: ok, Stars: repo.StargazersCount,
			Description: repo.Description, InstallRef: searchInstallRef(cfg, spec), rank: repository.SearchRank(repo.Name, keyword),
		})
	}
	slices.SortFunc(rows, func(a, b searchRow) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(b.Stars, a.Stars),
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Source, b.Source), cmp.Compare(a.InstallRef, b.InstallRef))
	})
	return rows
}

func displaySearchResults(rows []searchRow, overview, global bool) {
	total := len(rows)
	if overview {
		fmt.Println("Popular Skills:")
		rows = rows[:min(popularSkillsLimit, total)]
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "NAME\tSOURCE\tINSTALLED\tSTARS\tDESCRIPTION")
	for _, row := range rows {
		installed := ""
		if row.Installed {
			installed = "✓"
		}
		stars := "-"
		if row.Stars > 0 {
			stars = fmt.Sprint(row.Stars)
		}
		source := cmp.Or(row.InstallRef, ui.Sanitize(row.Source))
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", ui.Sanitize(row.Name), source, installed, stars, ellipsize(ui.Sanitize(row.Description), 40))
	}
	_ = w.Flush()

	if overview {
		fmt.Printf("\nShowing %d of %d available skills. Use 'ask search <keyword>' to narrow results.\n", len(rows), total)
	} else {
		fmt.Printf("\nFound %d %s.\n", total, plural(total, "skill", "skills"))
	}
	if ref := rows[0].InstallRef; ref != "" && !rows[0].Installed {
		scope := ""
		if global {
			scope = " --global"
		}
		fmt.Printf("Install the first result: ask install%s %s\n", scope, ref)
	}
}

// startBackgroundSync launches `ask repo sync --background` detached from
// this process. The child takes a non-blocking lock (so at most one
// background refresh runs) and every cached repository is updated under its
// own file lock, so it cannot race a foreground `ask repo sync`.
func startBackgroundSync() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// #nosec G204 -- re-invokes this binary with fixed arguments.
	bg := exec.Command(exe, "repo", "sync", "--background")
	bg.Stdin, bg.Stdout, bg.Stderr = nil, nil, nil
	if err := bg.Start(); err != nil {
		ui.Debug(fmt.Sprintf("Background sync could not start: %v", err))
		return
	}
	_ = bg.Process.Release()
}

func registerSearchFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("local", false, "search only local cache (offline)")
	cmd.Flags().Bool("remote", false, "force remote API search")
	cmd.MarkFlagsMutuallyExclusive("local", "remote")
	cmd.Flags().Int("min-stars", 0, "filter skills by minimum integer number of GitHub stars")
	cmd.Flags().Bool("json", false, "print all matches as a JSON array, including install_ref when available")
}

func init() {
	skillCmd.AddCommand(searchCmd)
	registerSearchFlags(searchCmd)
}
