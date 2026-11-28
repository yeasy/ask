package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/server"
	"github.com/yeasy/ask/internal/ui"
)

const serverShutdownTimeout = 5 * time.Second

var (
	servePort int
	noOpen    bool
)

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:   "serve [path]",
	Short: "Start the web UI server",
	Long: `Start a local web server that provides a modern UI for managing skills and repositories.

The web interface allows you to:
  - View installed skills and their details
  - Search and install new skills
  - Manage skill repositories
  - View configuration and statistics

If a path is provided, the server manages the project in that directory.
Otherwise, it defaults to the current directory.

The server only listens on 127.0.0.1. API requests must come from the UI
itself: each launch generates a random API token that is embedded in the page
and checked on every request, and cross-origin requests are rejected.

Examples:
  ask serve              # Start server in current directory
  ask serve ./my-proj    # Start server in ./my-proj directory
  ask serve --port 3000  # Use custom port`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE:         runServe,
}

func runServe(cmd *cobra.Command, args []string) error {
	if servePort < 1 || servePort > 65535 {
		return fmt.Errorf("invalid port %d: must be between 1 and 65535", servePort)
	}

	srv := server.New(servePort, Version)

	if len(args) > 0 {
		targetDir, err := filepath.Abs(args[0])
		if err != nil {
			return fmt.Errorf("invalid project directory %q: %w", args[0], err)
		}
		if err := srv.SetProjectRoot(targetDir); err != nil {
			return fmt.Errorf("cannot use project directory %q: %w", args[0], err)
		}
		fmt.Printf("📂 Project directory: %s\n", srv.ProjectRoot())
	}

	// Bind first so failures (e.g. port in use) are reported before the URL
	// is announced or a browser is opened.
	ln, err := srv.Listen()
	if err != nil {
		return fmt.Errorf("cannot listen on 127.0.0.1:%d: %w", servePort, err)
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	url := srv.URL()
	fmt.Printf("\n🌐 ASK Web UI is ready at %s\n", url)
	fmt.Println("   Press Ctrl+C to stop the server")

	if !noOpen {
		if err := server.OpenBrowser(url); err != nil {
			ui.Debug("Failed to open browser", "error", err)
		}
	}

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server error: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	stop() // restore default signal handling: a second Ctrl+C exits immediately
	ui.Info("Shutting down server...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), serverShutdownTimeout)
	defer cancel()
	if err := srv.Stop(shutdownCtx); err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server error: %w", err)
	}
	fmt.Println("Server stopped.")
	return nil
}

func init() {
	rootCmd.AddCommand(serveCmd)

	serveCmd.Flags().IntVarP(&servePort, "port", "p", 8125, "Port to run the server on")
	serveCmd.Flags().BoolVar(&noOpen, "no-open", false, "Don't open browser automatically")
}
