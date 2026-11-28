package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/installer"
	"github.com/yeasy/ask/internal/repository"
)

// Skill packs for quickstart
var skillPacks = []struct {
	Name        string
	Description string
	Skills      []string
}{
	// Explicit repository paths (verified to exist in anthropics/skills), so
	// packs do not depend on configured repository names or the local index.
	{
		Name:        "essentials",
		Description: "Document essentials for any agent (pdf, docx, xlsx)",
		Skills:      []string{"anthropics/skills/skills/pdf", "anthropics/skills/skills/docx", "anthropics/skills/skills/xlsx"},
	},
	{
		Name:        "developer",
		Description: "Developer productivity skills (mcp-builder, webapp-testing, skill-creator)",
		Skills:      []string{"anthropics/skills/skills/mcp-builder", "anthropics/skills/skills/webapp-testing", "anthropics/skills/skills/skill-creator"},
	},
}

var quickstartCmd = &cobra.Command{
	Use:   "quickstart [pack-name]",
	Short: "Install recommended skill packs",
	Long: `Quickly install curated collections of skills.

Available packs:
  essentials  - Essential skills for any agent
  developer   - Developer productivity skills

If no pack is specified, lists all available packs.`,
	Example: `  # List available packs
  ask quickstart

  # Install a pack
  ask quickstart essentials`,
	Run: func(cmd *cobra.Command, args []string) {
		if len(args) == 0 {
			fmt.Println("Available Skill Packs:")
			fmt.Println()
			for _, pack := range skillPacks {
				fmt.Printf("  %-14s %s\n", pack.Name, pack.Description)
				fmt.Printf("  %s  Skills: %s\n", strings.Repeat(" ", 14), strings.Join(pack.Skills, ", "))
				fmt.Println()
			}
			fmt.Println("Usage: ask quickstart <pack-name>")
			return
		}

		packName := args[0]
		var selectedPack *struct {
			Name        string
			Description string
			Skills      []string
		}

		for i := range skillPacks {
			if skillPacks[i].Name == packName {
				selectedPack = &skillPacks[i]
				break
			}
		}

		if selectedPack == nil {
			fmt.Printf("Unknown pack '%s'. Available packs:\n", packName)
			for _, pack := range skillPacks {
				fmt.Printf("  %s - %s\n", pack.Name, pack.Description)
			}
			os.Exit(1)
		}

		global, _ := cmd.Flags().GetBool("global")
		agents, _ := cmd.Flags().GetStringSlice("agent")

		// Ensure initialized
		if !global && !ensureInitialized() {
			os.Exit(1)
		}

		cfg, err := config.LoadConfigByScope(global)
		if err != nil {
			def := config.DefaultConfig()
			cfg = &def
		}

		ctx, stop := signalContext()
		defer stop()
		opts := installer.InstallOptions{
			Global:  global,
			Agents:  agents,
			Config:  cfg,
			Context: ctx,
		}
		trustOptions(cmd, &opts)

		fmt.Printf("Installing %s pack (%d skills)...\n\n", selectedPack.Name, len(selectedPack.Skills))
		failed := installPackSkills(ctx, selectedPack.Skills, opts)
		exitIfInterrupted(ctx)
		if failed > 0 {
			fmt.Fprintf(os.Stderr, "%d of %d skills in the %s pack failed to install.\n", failed, len(selectedPack.Skills), selectedPack.Name)
			os.Exit(1)
		}
		fmt.Println("\nUse 'ask list' to see installed skills.")
	},
}

// installPackSkills resolves and installs a pack's skills, fetching skills
// that share a repository with a single clone. It prints one line per skill
// and returns the number of failures.
func installPackSkills(ctx context.Context, inputs []string, opts installer.InstallOptions) int {
	resolver := repository.NewResolver(opts.Config)
	var reqs []installer.Request
	failed := 0
	for _, input := range inputs {
		src, err := resolver.Resolve(ctx, input)
		if err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", input, err)
			failed++
			continue
		}
		reqs = append(reqs, installer.Request{Source: src, Input: input})
	}
	return failed + printOutcomes(installer.InstallMany(reqs, opts), nil, true)
}

func init() {
	rootCmd.AddCommand(quickstartCmd)
	quickstartCmd.Flags().StringSliceP("agent", "a", []string{}, "Target agent(s)")
	registerTrustFlags(quickstartCmd)
}
