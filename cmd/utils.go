package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/installer"
	"golang.org/x/term"
)

// truncateStr truncates s to maxLen characters, appending "..." if truncated.
func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen < 4 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

// ensureInitialized checks if ask.yaml exists. If not, auto-initializes.
// Returns true if initialization succeeded, false otherwise.
func ensureInitialized() bool {
	if _, err := os.Stat("ask.yaml"); err == nil {
		return true // Already initialized
	}

	// Auto-initialize without prompting
	fmt.Println("Project not initialized. Initializing...")
	return runInit()
}

// runInit executes the initialization logic. Returns true on success.
func runInit() bool {
	skillsDir := config.DefaultSkillsDir
	if err := os.MkdirAll(skillsDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating skills directory: %v\n", err)
		return false
	}

	if err := config.CreateDefaultConfig(); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating ask.yaml: %v\n", err)
		return false
	}

	fmt.Println("✓ Initialized ASK project")
	fmt.Printf("  Created: ask.yaml, %s/\n", skillsDir)
	return true
}

// signalContext returns a context canceled on Ctrl-C / SIGTERM so that
// in-flight installs stop and clean up their temporary files.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// exitInterrupted exits with the conventional status for SIGINT.
func exitIfInterrupted(ctx context.Context) {
	if code := interruptedCode(ctx); code != 0 {
		os.Exit(code)
	}
}

// interruptedCode reports an interrupted command: it prints the notice and
// returns 130, or returns 0 when ctx was not canceled.
func interruptedCode(ctx context.Context) int {
	if errors.Is(ctx.Err(), context.Canceled) {
		fmt.Fprintln(os.Stderr, "\nInterrupted; no partial installs were left behind.")
		return 130
	}
	return 0
}

// stdinIsTerminal reports whether stdin is an interactive terminal.
func stdinIsTerminal() bool {
	// Not os.ModeCharDevice: /dev/null, the usual stdin in CI, has it too.
	return term.IsTerminal(int(os.Stdin.Fd())) // #nosec G115 -- file descriptors are small
}

// confirmFunc returns an interactive yes/no prompt, or nil when stdin is not
// a terminal (callers must then require --yes).
func confirmFunc() func(string) bool {
	if !stdinIsTerminal() {
		return nil
	}
	reader := bufio.NewReader(os.Stdin)
	return func(prompt string) bool {
		fmt.Printf("%s [y/N] ", prompt)
		line, err := reader.ReadString('\n')
		if err != nil {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true
		}
		return false
	}
}

// registerTrustFlags adds the trust-gate flags shared by install-like commands.
func registerTrustFlags(cmd *cobra.Command) {
	cmd.Flags().String("min-score", "D", "Minimum acceptable trust grade (A/B/C/D/F); grade F is always blocked")
	cmd.Flags().Bool("allow-untrusted", false, "Install even if the trust grade is below --min-score (prints a warning)")
	cmd.Flags().Bool("skip-score", false, "Deprecated: same as --allow-untrusted")
	_ = cmd.Flags().MarkDeprecated("skip-score", "use --allow-untrusted (the trust score is always computed)")
}

// trustOptions reads the trust-gate flags into opts.
func trustOptions(cmd *cobra.Command, opts *installer.InstallOptions) {
	opts.MinScore, _ = cmd.Flags().GetString("min-score")
	opts.AllowUntrusted, _ = cmd.Flags().GetBool("allow-untrusted")
	opts.SkipScore, _ = cmd.Flags().GetBool("skip-score")
}

// printOutcomes prints a summary of install outcomes and returns the number
// of failures among them. earlier lists inputs that already failed before
// installation (e.g. resolution errors) so the summary is complete.
func printOutcomes(outcomes []installer.Outcome, earlier []string, verbose bool) int {
	var installed, unchanged []string
	failed := append([]string(nil), earlier...)
	for _, o := range outcomes {
		label := o.Request.Input
		if label == "" {
			label = o.Request.Source.Display()
		}
		switch {
		case o.Err != nil:
			failed = append(failed, label)
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", label, o.Err)
		case o.Result != nil && o.Result.Status == installer.StatusUnchanged:
			unchanged = append(unchanged, o.Result.Name)
			fmt.Printf("• %s is already installed (%s)\n", o.Result.Name, shortCommit(o.Result.Commit))
		case o.Result != nil:
			installed = append(installed, o.Result.Name)
		}
	}
	if verbose || len(outcomes)+len(earlier) > 1 {
		fmt.Println()
		fmt.Printf("Summary: %d installed, %d already up to date, %d failed\n", len(installed), len(unchanged), len(failed))
		if len(failed) > 0 {
			fmt.Printf("  Failed: %s\n", strings.Join(failed, ", "))
		}
	}
	return len(failed) - len(earlier)
}

func shortCommit(c string) string {
	if c == "" {
		return "local"
	}
	if len(c) > 7 {
		return c[:7]
	}
	return c
}
