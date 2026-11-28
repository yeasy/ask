package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/server"
	"github.com/yeasy/ask/internal/ui"
)

const (
	serverShutdownTimeout = 5 * time.Second

	// loginPageLifetime is how long the browser has to load the private
	// redirect page before it is deleted (it is also deleted on shutdown).
	loginPageLifetime = 30 * time.Second
)

var (
	servePort    int
	noOpen       bool
	loginURLFile string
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

The server only listens on 127.0.0.1 and is protected by a per-launch login
link of the form http://127.0.0.1:8125/?token=<random>. The link is printed
when the server starts and opened in your browser unless --no-open is given
(through a short-lived private redirect file, so the token never appears on
a process command line); opening it signs the browser in with a session cookie. Without it, the page
only explains how to get the link, so other users of the machine cannot use
the UI. Keep the link private. When ASK runs as a background service,
"ask service status" prints the link.

API requests must also come from the UI itself: they carry a separate
per-launch API token, and cross-origin requests are rejected.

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

	url := srv.LoginURL()
	if loginURLFile != "" {
		// Written before serving starts, so `ask service start` finds it
		// as soon as the health check answers.
		if err := filesystem.AtomicWriteFile(loginURLFile, []byte(url+"\n"), 0o600); err != nil {
			_ = ln.Close()
			return fmt.Errorf("cannot write login URL file: %w", err)
		}
		defer removeLoginURLFile(loginURLFile, url)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	if loginURLFile != "" {
		// Background service: the output goes to a log file, so the secret
		// link is kept out of it (it is in the 0600 login URL file).
		fmt.Printf("ASK Web UI v%s listening on %s (project: %s)\n", Version, srv.URL(), srv.ProjectRoot())
	} else {
		printServeBanner(srv.ProjectRoot(), url)
		if !noOpen {
			// The browser is pointed at a private redirect file, so the
			// token never appears on the launcher's command line.
			page, err := server.OpenLoginPage(url, loginPageLifetime)
			if err != nil {
				ui.Debug("Failed to open browser", "error", err)
				fmt.Println("  Could not open a browser; open the link above to sign in.")
			} else {
				defer page.Remove()
				fmt.Println("  Opening it in your browser...")
			}
		}
		fmt.Println()
		fmt.Println("  Press Ctrl+C to stop.")
		fmt.Println()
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
	fmt.Println("\nStopping the ASK Web UI...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), serverShutdownTimeout)
	defer cancel()
	if err := srv.Stop(shutdownCtx); err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server error: %w", err)
	}
	fmt.Println("Stopped.")
	return nil
}

// printServeBanner prints the startup summary of `ask serve`: where it runs
// and the private sign-in link, which is only ever written to the terminal.
func printServeBanner(projectRoot, loginURL string) {
	title := "ASK Web UI v" + Version
	fmt.Printf("\n  %s\n  %s\n\n", title, strings.Repeat("─", utf8.RuneCountInString(title)))
	printField("Project", ui.TildePath(projectRoot))
	printField("Sign in", loginURL)
	fmt.Println()
	fmt.Println("  The sign-in link is private and works until the server stops; don't share it.")
}

// printField prints an aligned "  Label     value" line, as used by the
// `ask serve` and `ask service` summaries.
func printField(label, value string) {
	fmt.Printf("  %-9s %s\n", label, value)
}

// removeLoginURLFile deletes the login URL file on shutdown, unless another
// server instance has replaced it in the meantime.
func removeLoginURLFile(path, url string) {
	data, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(data)) != url {
		return
	}
	_ = os.Remove(path)
}

func init() {
	rootCmd.AddCommand(serveCmd)

	serveCmd.Flags().IntVarP(&servePort, "port", "p", 8125, "Port to run the server on")
	serveCmd.Flags().BoolVar(&noOpen, "no-open", false, "Don't open browser automatically")
	// Used by `ask service start` to learn the login URL of the background
	// server; the file is created with mode 0600.
	serveCmd.Flags().StringVar(&loginURLFile, "login-url-file", "", "write the login URL to this file (used by 'ask service')")
	_ = serveCmd.Flags().MarkHidden("login-url-file")
}
