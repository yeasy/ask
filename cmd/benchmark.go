// Package cmd provides the command line interface logic for ask.
package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
)

// benchmarkCmd represents the benchmark command
var benchmarkCmd = &cobra.Command{
	Use:   "benchmark",
	Short: "Run performance benchmarks",
	Long: `Measure the performance of ASK's local operations: configuration loading,
installed-skill discovery and the security scanner (on a generated
synthetic skill, so results are comparable between machines and runs).

No network requests are made; remote search latency depends on GitHub and
your connection rather than on ASK.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		size, _ := cmd.Flags().GetInt("size")
		if size < 1 {
			size = 1
		}
		if err := runBenchmark(size); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	},
}

func runBenchmark(sizeMiB int) error {
	fmt.Println("Running benchmarks (local operations only)...")
	fmt.Println()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "OPERATION\tTIME\tNOTES")

	// 1. Configuration load.
	start := time.Now()
	_, cfgErr := config.LoadConfig()
	note := "ask.yaml"
	if cfgErr != nil {
		note = "ask.yaml not found (defaults)"
	}
	_, _ = fmt.Fprintf(w, "Config load\t%v\t%s\n", time.Since(start).Round(time.Microsecond), note)

	// 2. Installed skill discovery (project + global).
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	start = time.Now()
	project, _ := skill.DiscoverSkills(installedSkillRoots(cwd, false))
	global, _ := skill.DiscoverSkills(installedSkillRoots(cwd, true))
	_, _ = fmt.Fprintf(w, "Skill discovery\t%v\t%d project, %d global skill(s)\n",
		time.Since(start).Round(time.Microsecond), len(project), len(global))

	// 3. Security scan throughput on a synthetic skill.
	dir, err := os.MkdirTemp("", "ask-bench-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	files, bytes, err := writeSyntheticSkill(dir, sizeMiB)
	if err != nil {
		return err
	}
	start = time.Now()
	result, err := skill.CheckSafety(dir)
	if err != nil {
		return err
	}
	elapsed := time.Since(start)
	mibps := float64(bytes) / (1 << 20) / elapsed.Seconds()
	_, _ = fmt.Fprintf(w, "Security scan\t%v\t%d files, %.1f MiB, %.1f MiB/s, %d finding(s)\n",
		elapsed.Round(time.Millisecond), files, float64(bytes)/(1<<20), mibps, len(result.Findings))

	// 4. Security scan of installed skills (real-world content).
	if len(project)+len(global) > 0 {
		start = time.Now()
		var scanned int64
		for _, d := range append(project, global...) {
			if r, scanErr := skill.CheckSafety(d.Path); scanErr == nil {
				scanned += r.Stats.BytesScanned
			}
		}
		_, _ = fmt.Fprintf(w, "Scan installed skills\t%v\t%d skill(s), %.1f MiB\n",
			time.Since(start).Round(time.Millisecond), len(project)+len(global), float64(scanned)/(1<<20))
	}

	_ = w.Flush()
	fmt.Println()
	fmt.Println("Done.")
	return nil
}

// writeSyntheticSkill creates a skill of roughly sizeMiB with realistic
// content (markdown, scripts, a long minified line) and returns file and byte counts.
func writeSyntheticSkill(dir string, sizeMiB int) (int, int64, error) {
	md := "---\nname: " + filepath.Base(dir) + "\ndescription: Synthetic skill used by ask benchmark to measure scanner throughput.\n---\n# Benchmark\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(md), 0o600); err != nil {
		return 0, 0, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		return 0, 0, err
	}
	script := strings.Repeat("import os, json, subprocess\nresult = subprocess.run(['ls', '-la'], capture_output=True)\nprint(json.dumps({'out': result.stdout.decode()}))\n", 200)
	minified := strings.Repeat("function a(b){return b.map(function(c){return c*2})};", 2000) + "\n"
	target := int64(sizeMiB) << 20
	var total int64
	files := 1
	for i := 0; total < target; i++ {
		name := filepath.Join(dir, "scripts", fmt.Sprintf("tool_%03d.py", i))
		content := script
		if i%5 == 4 {
			name = filepath.Join(dir, "scripts", fmt.Sprintf("bundle_%03d.min.js", i))
			content = minified
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			return 0, 0, err
		}
		total += int64(len(content))
		files++
	}
	return files, total + int64(len(md)), nil
}

func init() {
	rootCmd.AddCommand(benchmarkCmd)
	benchmarkCmd.Flags().Int("size", 8, "Size of the synthetic skill to scan, in MiB")
}
