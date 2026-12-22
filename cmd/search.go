package cmd

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
	"github.com/yeasy/ask/internal/ui"
)

const (
	defaultSearchLimit      = 20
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
Every word must appear in the name or description, in any order.
In a terminal, results are numbered and you can install them by number.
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
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 0 {
		fmt.Fprintln(os.Stderr, "Error: --limit must be 0 (no limit) or a positive number.")
		os.Exit(1)
	}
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
	remaining := cfg.Repos
	if !forceRemote {
		repos, remaining, err = searchCache(cfg, keyword, localOnly)
		if err != nil {
			ui.Warn("Cannot search local cache: " + ui.Sanitize(err.Error()))
		}
	}
	if len(repos) == 0 && !localOnly {
		repos = searchRemote(remaining, keyword)
	}
	rows := searchRows(repos, cfg, keyword, minStars)
	if jsonOutput {
		if cmd.Flags().Changed("limit") && limit > 0 {
			rows = rows[:min(limit, len(rows))]
		}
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
		if len(repos) == 0 {
			if similar := similarSkillNames(cfg, keyword); len(similar) > 0 {
				fmt.Printf("Did you mean: %s?\n", strings.Join(similar, ", "))
			} else if len(strings.Fields(keyword)) > 1 {
				fmt.Println("Tip: Results must contain every word. Try fewer words.")
			}
			if localOnly {
				fmt.Println("Tip: Run 'ask repo sync' when online to refresh the local cache.")
			}
		}
		return
	}
	ask := stdinIsTerminal() && ui.StdoutWidth() > 0
	shown := displaySearchResults(rows, keyword == "", limit, global, ask)
	if ask {
		if picked := promptSelection(os.Stdin, os.Stdout, shown); len(picked) > 0 {
			os.Exit(installPicked(picked, global))
		}
	}
}

// promptSelection asks which of the numbered rows to install. An empty line
// selects none.
func promptSelection(in io.Reader, out io.Writer, rows []searchRow) []searchRow {
	reader := bufio.NewReader(in)
	for {
		_, _ = fmt.Fprint(out, "Install by number (such as 1 or 1 3), or press Enter to skip: ")
		line, err := reader.ReadString('\n')
		picked, parseErr := parseSelection(line, len(rows))
		if parseErr == nil {
			selected := make([]searchRow, len(picked))
			for i, n := range picked {
				selected[i] = rows[n-1]
			}
			return selected
		}
		_, _ = fmt.Fprintln(out, ui.Sanitize(parseErr.Error()))
		if err != nil {
			return nil // end of input
		}
	}
}

// parseSelection reads numbers from 1 to count separated by spaces or commas.
func parseSelection(line string, count int) ([]int, error) {
	var picked []int
	for _, field := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > count {
			return nil, fmt.Errorf("%q is not a number from 1 to %d", field, count)
		}
		if !slices.Contains(picked, n) {
			picked = append(picked, n)
		}
	}
	return picked, nil
}

// installPicked installs the selected results and returns the exit code.
func installPicked(rows []searchRow, global bool) int {
	args := []string{"install"}
	if global {
		args = append(args, "--global")
	}
	code := 0
	var refs []string
	for _, row := range rows {
		if row.InstallRef == "" {
			fmt.Fprintf(os.Stderr, "✗ %s: this source cannot be installed from search results; see `ask install --help`\n", ui.Sanitize(row.Name))
			code = 1
			continue
		}
		refs = append(refs, row.InstallRef)
	}
	if len(refs) == 0 {
		return code
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	// #nosec G204 -- re-invokes this binary; install refs match safeSearchRef.
	c := exec.Command(exe, append(args, refs...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	var exit *exec.ExitError
	if err := c.Run(); errors.As(err, &exit) {
		return max(exit.ExitCode(), 1)
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return code
}

// searchCache searches the local cache, creating it on first use. It also
// returns the configured repositories that the cache could not answer for.
func searchCache(cfg *config.Config, keyword string, localOnly bool) ([]github.Repository, []config.Repo, error) {
	rc, err := cache.NewReposCache()
	if err != nil {
		return nil, cfg.Repos, err
	}
	infos, _ := rc.LoadIndex()
	if !localOnly && len(infos) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, cfg.Repos, err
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
	}

	index := make(map[string]cache.RepoInfo, len(infos))
	for _, info := range infos {
		index[info.Name] = info
	}
	scope := repository.NewCacheScope(cfg.Repos, index)
	if !localOnly {
		for dir := range scope {
			if info, ok := index[dir]; ok && time.Since(info.LastSyncedAt) > cacheStalenessThreshold {
				ui.Debug("Cache is stale, refreshing in the background...")
				startBackgroundSync()
				break
			}
		}
	}
	skills, err := rc.SearchSkills("")
	if err != nil {
		return nil, cfg.Repos, err
	}
	var repos []github.Repository
	for _, skill := range skills {
		info := index[skill.RepoName]
		skill, rel, ok := scope.Skill(skill)
		if !ok || !repository.MatchSearch(keyword, skill.Name, skill.Description) {
			continue
		}
		repos = append(repos, github.Repository{
			Name: skill.Name, Description: skill.Description, Source: skill.RepoName,
			CloneURL: info.URL, Path: rel, StargazersCount: info.Stars,
		})
	}
	return repos, scope.Unsearched(cfg.Repos, index), nil
}

// similarSkillNames suggests cached skills whose name is a typo away.
func similarSkillNames(cfg *config.Config, keyword string) []string {
	rc, err := cache.NewReposCache()
	if err != nil {
		return nil
	}
	index := make(map[string]cache.RepoInfo)
	infos, _ := rc.LoadIndex()
	for _, info := range infos {
		index[info.Name] = info
	}
	scope := repository.NewCacheScope(cfg.Repos, index)
	skills, _ := rc.SearchSkills("")
	var names []string
	for _, e := range skills {
		if e, _, ok := scope.Skill(e); ok && config.ValidateSkillName(e.Name) == nil {
			names = append(names, ui.Sanitize(e.Name))
		}
	}
	return repository.ClosestNames(strings.Join(strings.Fields(keyword), "-"), names, 3)
}

func searchRemote(sources []config.Repo, keyword string) []github.Repository {
	var allRepos []github.Repository
	var searchErrors []string
	ui.Debug(fmt.Sprintf("Searching for skills matching '%s'...", keyword))

	// Create progress bar for scanning sources
	bar := ui.NewProgressBar(len(sources), "Scanning sources")

	// Search sources in parallel
	type searchResult struct {
		source string
		repos  []github.Repository
		err    error
	}

	results := make(chan searchResult, len(sources))

	// Overall timeout for all remote search goroutines
	searchCtx, searchCancel := context.WithTimeout(context.Background(), searchTimeout)
	defer searchCancel()

	// Limit concurrent goroutines to avoid excessive parallel requests
	sem := make(chan struct{}, maxConcurrentSearches)
	for _, repo := range sources {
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
					for _, rp := range repos {
						if repository.MatchSearch(keyword, rp.Name, rp.Description) {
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
	// is buffered to len(sources), so any goroutines still running after a
	// timeout finish and exit without blocking (no leak).
collect:
	for i := 0; i < len(sources); i++ {
		select {
		case result := <-results:
			_ = bar.Add(1)
			if result.err != nil {
				searchErrors = append(searchErrors, fmt.Sprintf("%s: %v", result.source, result.err))
			} else {
				allRepos = append(allRepos, result.repos...)
			}
		case <-searchCtx.Done():
			remaining := len(sources) - i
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

// displaySearchResults prints the first limit rows and returns them. With
// numbered, each row starts with its number, for promptSelection.
func displaySearchResults(rows []searchRow, overview bool, limit int, global, numbered bool) []searchRow {
	total := len(rows)
	if limit > 0 {
		rows = rows[:min(limit, total)]
	}
	if overview {
		fmt.Println("Popular Skills:")
	}
	table := searchTable(rows, numbered)
	if width := ui.StdoutWidth(); width > 0 && tableWidth(table) > width {
		fmt.Print(searchCards(rows, width, numbered))
	} else {
		fmt.Print(table)
	}

	switch {
	case len(rows) < total:
		advice := "Add words to narrow the search, or use --limit 0 to show all."
		if overview {
			advice = "Use 'ask search <keyword>' to narrow results."
		}
		fmt.Printf("\nShowing %d of %d skills. %s\n", len(rows), total, advice)
	default:
		fmt.Printf("\nFound %d %s.\n", total, plural(total, "skill", "skills"))
	}
	if ref := rows[0].InstallRef; !numbered && ref != "" && !rows[0].Installed {
		scope := ""
		if global {
			scope = " --global"
		}
		fmt.Printf("Install the first result: ask install%s %s\n", scope, ref)
	}
	return rows
}

func searchTable(rows []searchRow, numbered bool) string {
	var out strings.Builder
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	if numbered {
		_, _ = fmt.Fprint(w, "#\t")
	}
	_, _ = fmt.Fprintln(w, "NAME\tSOURCE\tINSTALLED\tSTARS\tDESCRIPTION")
	for i, row := range rows {
		if numbered {
			_, _ = fmt.Fprintf(w, "%d\t", i+1)
		}
		installed := ""
		if row.Installed {
			installed = "✓"
		}
		stars := "-"
		if row.Stars > 0 {
			stars = fmt.Sprint(row.Stars)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", ui.Sanitize(row.Name), row.displaySource(), installed, stars, ellipsize(ui.Sanitize(row.Description), 40))
	}
	_ = w.Flush()
	return out.String()
}

func tableWidth(table string) int {
	width := 0
	for line := range strings.Lines(table) {
		width = max(width, runewidth.StringWidth(strings.TrimRight(line, "\n")))
	}
	return width
}

// searchCards lists results on separate lines for terminals too narrow for
// the table, which would wrap in the middle of its columns. The source is
// never shortened: it is what users review and copy.
func searchCards(rows []searchRow, width int, numbered bool) string {
	var out strings.Builder
	for i, row := range rows {
		if i > 0 {
			out.WriteByte('\n')
		}
		if numbered {
			fmt.Fprintf(&out, "%d. ", i+1)
		}
		out.WriteString(ui.Sanitize(row.Name))
		if row.Stars > 0 {
			fmt.Fprintf(&out, "  ★ %d", row.Stars)
		}
		if row.Installed {
			out.WriteString("  ✓ installed")
		}
		out.WriteByte('\n')
		if row.Description != "" {
			fmt.Fprintf(&out, "  %s\n", runewidth.Truncate(ui.Sanitize(row.Description), max(width-2, 20), "…"))
		}
		fmt.Fprintf(&out, "  %s\n", row.displaySource())
	}
	return out.String()
}

func (row searchRow) displaySource() string {
	return cmp.Or(row.InstallRef, ui.Sanitize(row.Source))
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
	cmd.Flags().Int("limit", defaultSearchLimit, "maximum number of results to show (0 for all; --json prints all unless set)")
	cmd.Flags().Int("min-stars", 0, "filter skills by minimum integer number of GitHub stars")
	cmd.Flags().Bool("json", false, "print matches as a JSON array, including install_ref when available")
}

func init() {
	skillCmd.AddCommand(searchCmd)
	registerSearchFlags(searchCmd)
}
