package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/ui"
)

var scoreCmd = &cobra.Command{
	Use:   "score <path | https://github.com/owner/repo[/tree/ref/path]>",
	Short: "Compute a trust score for a skill",
	Long: `Compute a comprehensive trust score for a skill, evaluating:
  - Security: static analysis for secrets, malware, and dangerous commands
  - Quality: SKILL.md metadata, README, prompts structure
  - Publisher: GitHub account reputation, stars, organization status
  - Transparency: data exfiltration patterns and obfuscated code

The score ranges from 0-100 with grades A/B/C/D/F (A >= 90, B >= 80,
C >= 70, D >= 60). Any CRITICAL security finding forces grade F. When
publisher information is unavailable (local or non-GitHub sources, or the
GitHub API cannot be reached) that category is shown
as "n/a (unknown, not counted)" and does not lower the score.

Remote sources are fetched only when asked for explicitly: an https:// URL,
or --remote with owner/repo[/path][@ref]. A local path that does not exist
is an error.

Use --batch to score every skill directly below a directory.

EXIT CODES
  0  every scored skill meets --min-grade (default D)
  1  a skill scored below --min-grade (grade F always fails by default)
  2  usage error, target not found or scoring failed`,
	Example: `  # Score a local skill directory
  ask skill score ./my-skill

  # Score with JSON output
  ask skill score ./my-skill --json

  # Score a remote skill (only that directory is fetched)
  ask skill score https://github.com/anthropics/skills/tree/main/skills/pdf
  ask skill score --remote anthropics/skills/skills/pdf

  # Require grade B or better (exit 1 otherwise)
  ask skill score ./my-skill --min-grade B

  # Batch score all skills in a directory
  ask skill score --batch ./skills-dir

  # Batch score a remote repo with multiple skills
  ask skill score --batch --remote anthropics/skills/skills --json`,
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) != 1 {
			return checkUsageError(cmd, fmt.Errorf("accepts 1 argument, received %d", len(args)))
		}
		return nil
	},
	Run: runScore,
}

// resolveScoreTarget returns the directory to score: a local path, or a
// remote source fetched to a temporary directory (cleanup removes it).
func resolveScoreTarget(target string, remote bool) (dir string, publisher *skill.PublisherInfo, cleanup func(), code int) {
	cleanup = func() {}
	if !remote && !isExplicitRemote(target) {
		info, err := os.Stat(target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v%s\n", ui.Sanitize(target), statErrText(err), remoteHint(target))
			return "", nil, cleanup, exitCheckError
		}
		if !info.IsDir() {
			fmt.Fprintf(os.Stderr, "Error: %s is not a directory\n", ui.Sanitize(target))
			return "", nil, cleanup, exitCheckError
		}
		return target, nil, cleanup, 0
	}
	if config.IsOffline() {
		fmt.Fprintf(os.Stderr, "Error: %s is a remote source and offline mode prevents fetching it\n", ui.Sanitize(target))
		return "", nil, cleanup, exitCheckError
	}
	fmt.Fprintf(os.Stderr, "Fetching %s...\n", ui.Sanitize(target))
	root, dir, src, _, err := fetchRemoteTarget(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot fetch %s: %v\n", ui.Sanitize(target), err)
		return "", nil, cleanup, exitCheckError
	}
	// Publisher signals come from the GitHub API; other hosts and local
	// sources have none (the category is then not counted).
	if strings.EqualFold(src.Host, "github.com") && !src.IsLocal() && !strings.HasPrefix(src.URL, "file://") && src.Owner != "" && src.Repo != "" {
		publisher = fetchPublisherInfo(src.Owner + "/" + src.Repo)
	}
	return dir, publisher, func() { _ = os.RemoveAll(root) }, 0
}

func scoreMinGrade(cmd *cobra.Command) (skill.ScoreGrade, bool) {
	g, _ := cmd.Flags().GetString("min-grade")
	switch grade := skill.ScoreGrade(strings.ToUpper(strings.TrimSpace(g))); grade {
	case skill.GradeA, skill.GradeB, skill.GradeC, skill.GradeD, skill.GradeF:
		return grade, true
	}
	return "", false
}

func runScore(cmd *cobra.Command, args []string) {
	minGrade, ok := scoreMinGrade(cmd)
	if !ok {
		_ = checkUsageError(cmd, fmt.Errorf("--min-grade must be one of A, B, C, D, F"))
		return
	}
	batch, _ := cmd.Flags().GetBool("batch")
	if batch {
		runBatchScore(cmd, args, minGrade)
		return
	}

	jsonOutput, _ := cmd.Flags().GetBool("json")
	remote, _ := cmd.Flags().GetBool("remote")
	skillPath, publisher, cleanup, code := resolveScoreTarget(args[0], remote)
	if code != 0 {
		os.Exit(code)
	}

	result, err := skill.ScoreSkill(skillPath, publisher)
	cleanup()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error computing score: %v\n", err)
		os.Exit(exitCheckError)
	}

	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if encErr := encoder.Encode(result); encErr != nil {
			fmt.Fprintf(os.Stderr, "Error encoding JSON: %v\n", encErr)
		}
	} else {
		printScoreResult(result)
	}
	if skill.GradeBelowThreshold(result.Grade, minGrade) {
		fmt.Fprintf(os.Stderr, "Grade %s is below the minimum grade %s.\n", result.Grade, minGrade)
		os.Exit(exitCheckFindings)
	}
}

// BatchScoreResult holds results for batch scoring
type BatchScoreResult struct {
	Source string              `json:"source"`
	Total  int                 `json:"total"`
	Scores []skill.ScoreResult `json:"scores"`
	Stats  BatchStats          `json:"stats"`
}

// BatchStats summarizes batch scoring statistics
type BatchStats struct {
	Average float64        `json:"average"`
	Grades  map[string]int `json:"grades"`
}

func runBatchScore(cmd *cobra.Command, args []string, minGrade skill.ScoreGrade) {
	target := args[0]
	jsonOutput, _ := cmd.Flags().GetBool("json")
	remote, _ := cmd.Flags().GetBool("remote")
	baseDir, publisher, cleanup, code := resolveScoreTarget(target, remote)
	if code != 0 {
		os.Exit(code)
	}
	defer cleanup()

	// Find all skill subdirectories (those containing SKILL.md)
	skillDirs := discoverSkillDirs(baseDir)
	if len(skillDirs) == 0 {
		fmt.Fprintf(os.Stderr, "Error: no skills found in %s\n", ui.Sanitize(target))
		cleanup()
		os.Exit(exitCheckError)
	}

	fmt.Fprintf(os.Stderr, "Found %d skills. Scoring...\n\n", len(skillDirs))

	batchResult := BatchScoreResult{
		Source: target,
		Total:  len(skillDirs),
		Stats: BatchStats{
			Grades: make(map[string]int),
		},
	}

	// Score each skill
	var totalScore float64
	failed, below := 0, 0
	for _, dir := range skillDirs {
		result, scoreErr := skill.ScoreSkill(dir, publisher)
		if scoreErr != nil {
			fmt.Fprintf(os.Stderr, "Error: failed to score %s: %v\n", filepath.Base(dir), scoreErr)
			failed++
			continue
		}
		if skill.GradeBelowThreshold(result.Grade, minGrade) {
			below++
		}
		batchResult.Scores = append(batchResult.Scores, *result)
		totalScore += result.TotalScore
		batchResult.Stats.Grades[string(result.Grade)]++
	}

	if len(batchResult.Scores) > 0 {
		batchResult.Stats.Average = totalScore / float64(len(batchResult.Scores))
	}

	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if encErr := encoder.Encode(batchResult); encErr != nil {
			fmt.Fprintf(os.Stderr, "Error encoding JSON: %v\n", encErr)
		}
	} else {
		// Pretty print batch results as table
		printBatchResult(&batchResult)
	}
	switch {
	case failed > 0:
		cleanup()
		os.Exit(exitCheckError)
	case below > 0:
		fmt.Fprintf(os.Stderr, "%d skill(s) scored below the minimum grade %s.\n", below, minGrade)
		cleanup()
		os.Exit(exitCheckFindings)
	}
}

func discoverSkillDirs(baseDir string) []string {
	var dirs []string

	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return dirs
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		subDir := filepath.Join(baseDir, e.Name())
		if !skill.IsDirFollow(subDir) {
			continue
		}
		// Check if this subdirectory looks like a skill (has SKILL.md)
		if skill.FindSkillMD(subDir) {
			dirs = append(dirs, subDir)
		}
	}

	return dirs
}

func printBatchResult(batch *BatchScoreResult) {
	bold := color.New(color.Bold)
	green := color.New(color.FgGreen)
	yellow := color.New(color.FgYellow)
	red := color.New(color.FgRed)

	_, _ = bold.Printf("\n  Batch Score Report: %s\n", batch.Source)
	fmt.Printf("  %d skills scored\n\n", len(batch.Scores))

	// Table header
	_, _ = bold.Printf("  %-30s  %6s  %5s  %s\n", "SKILL", "SCORE", "GRADE", "ISSUES")
	fmt.Printf("  %s\n", strings.Repeat("─", 70))

	sort.Slice(batch.Scores, func(i, j int) bool {
		return batch.Scores[i].TotalScore < batch.Scores[j].TotalScore
	})
	for _, r := range batch.Scores {
		grade := string(r.Grade)
		var gradeStr string
		switch r.Grade {
		case skill.GradeA, skill.GradeB:
			gradeStr = green.Sprint(grade)
		case skill.GradeC:
			gradeStr = yellow.Sprint(grade)
		default:
			gradeStr = red.Sprint(grade)
		}

		issues := 0
		for _, cat := range r.Categories {
			issues += len(cat.Deducts)
		}

		name := truncateStr(ui.Sanitize(r.SkillName), 30)
		fmt.Printf("  %-30s  %5.1f   %s      %d\n", name, r.TotalScore, gradeStr, issues)
	}

	// Summary
	fmt.Printf("\n  %s\n", strings.Repeat("─", 70))
	fmt.Printf("  Average: %.1f/100", batch.Stats.Average)

	if len(batch.Stats.Grades) > 0 {
		fmt.Printf("  |  ")
		for _, g := range []string{"A", "B", "C", "D", "F"} {
			if count, ok := batch.Stats.Grades[g]; ok && count > 0 {
				fmt.Printf("%s:%d  ", g, count)
			}
		}
	}
	fmt.Printf("\n\n")
}

func printScoreResult(result *skill.ScoreResult) {
	bold := color.New(color.Bold)
	green := color.New(color.FgGreen, color.Bold)
	yellow := color.New(color.FgYellow, color.Bold)
	red := color.New(color.FgRed, color.Bold)

	fmt.Println()
	_, _ = bold.Printf("  Trust Score: %s %s\n", ui.Sanitize(result.SkillName), formatGrade(result))
	fmt.Println()

	if len(result.Blockers) > 0 {
		_, _ = red.Println("  Blocking issues (grade forced to F):")
		for _, b := range result.Blockers {
			fmt.Printf("    ✗ %s\n", ui.Sanitize(b))
		}
		fmt.Println()
	}

	if len(result.Warnings) > 0 {
		_, _ = yellow.Println("  Security warnings:")
		for _, w := range result.Warnings {
			fmt.Printf("    ! %s\n", ui.Sanitize(w))
		}
		fmt.Println()
	}

	// Score bar
	barLen := 40
	filled := int(result.TotalScore / 100 * float64(barLen))
	if filled > barLen {
		filled = barLen
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barLen-filled)
	fmt.Printf("  [%s] %.1f/100\n\n", bar, result.TotalScore)

	// Category breakdown
	for _, cat := range result.Categories {
		if cat.Skipped {
			fmt.Printf("  - %-14s  %s\n", cat.Name, cat.DisplayScore())
			if cat.Details != "" {
				fmt.Printf("    %s\n", cat.Details)
			}
			fmt.Println()
			continue
		}
		icon := "✓"
		printer := green
		if cat.Score < 70 {
			icon = "⚠"
			printer = yellow
		}
		if cat.Score < 50 {
			icon = "✗"
			printer = red
		}

		_, _ = printer.Printf("  %s %-14s", icon, cat.Name)
		fmt.Printf("  %5.1f / 100  (weight: %.0f%%)\n", cat.Score, cat.Weight*100)

		if cat.Details != "" {
			fmt.Printf("    %s\n", cat.Details)
		}
		for _, d := range cat.Deducts {
			_, _ = red.Printf("    -%.*f  ", 0, d.Points)
			fmt.Printf("%s\n", ui.Sanitize(d.Reason))
		}
		fmt.Println()
	}

	// Summary
	fmt.Printf("  %s\n\n", result.Summary)
}

func formatGrade(result *skill.ScoreResult) string {
	green := color.New(color.FgGreen, color.Bold)
	yellow := color.New(color.FgYellow, color.Bold)
	red := color.New(color.FgRed, color.Bold)

	grade := string(result.Grade)
	switch result.Grade {
	case skill.GradeA, skill.GradeB:
		return green.Sprint(grade)
	case skill.GradeC:
		return yellow.Sprint(grade)
	default:
		return red.Sprint(grade)
	}
}

func fetchPublisherInfo(target string) *skill.PublisherInfo {
	// Extract owner from target like "owner/repo" or "owner/repo/path"
	parts := strings.Split(strings.TrimPrefix(target, "https://github.com/"), "/")
	if len(parts) < 2 {
		return nil
	}
	owner := parts[0]
	repo := parts[1]

	if owner == "" || repo == "" || config.IsOffline() {
		return nil
	}

	// Fetch repo metadata via GitHub API. Without it (rate limit, offline,
	// proxy) the publisher is unknown: return nil so the category is not
	// counted, rather than scoring an unknown publisher as 0 stars / 0 years,
	// which would make the grade depend on network luck.
	repoInfo, err := github.NewClient().GetRepoInfo(owner, repo)
	if err != nil || repoInfo == nil {
		ui.Debug(fmt.Sprintf("publisher info for %s/%s unavailable: %v", owner, repo, err))
		return nil
	}
	return &skill.PublisherInfo{
		Owner:      owner,
		RepoStars:  repoInfo.Stars,
		IsOrg:      repoInfo.IsOrg,
		HasLicense: repoInfo.HasLicense,
		AccountAge: repoInfo.OwnerAge,
		RepoForks:  repoInfo.Forks,
	}
}

func init() {
	skillCmd.AddCommand(scoreCmd)
	scoreCmd.Flags().Bool("json", false, "Output score as JSON")
	scoreCmd.Flags().Bool("batch", false, "Batch score all skills in a directory")
	scoreCmd.Flags().Bool("remote", false, "Treat the target as a remote source (owner/repo[/path][@ref]) and fetch it")
	scoreCmd.Flags().String("min-grade", string(skill.GradeD), "Exit 1 if a skill scores below this grade (A, B, C, D or F)")
	scoreCmd.SetFlagErrorFunc(checkUsageError)
}
