//go:build desktop

package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/yeasy/ask/internal/app"
	"github.com/yeasy/ask/internal/server"
)

// In the desktop build, starting the binary without a command (a double-click
// in Finder or Explorer, a Dock or Start-menu launch) opens the GUI instead of
// printing the CLI help. Every command, including `ask --help`, behaves as in
// the CLI build.
func init() {
	// Old macOS versions pass a process serial number (-psn_0_12345) to
	// apps started from Finder; it is not a CLI flag.
	os.Args = append(os.Args[:1:1], stripLaunchServicesArgs(os.Args[1:])...)
	rootCmd.Run = func(_ *cobra.Command, _ []string) {
		startGUI()
	}
}

// startGUI launches the native desktop window. Compiled only into desktop
// builds (`wails build` / `make build-desktop`), which set the `desktop` tag.
func startGUI() {
	// The server is used only as an http.Handler inside the webview; it
	// never opens a TCP port (port 0 is unused).
	srv := server.New(0, Version)
	desktop := app.NewApp(srv)

	err := wails.Run(&options.App{
		Title:  "Ask",
		Width:  1024,
		Height: 768,
		AssetServer: &assetserver.Options{
			// No static Assets: the server handler serves the UI too, so
			// index.html carries the per-launch API token exactly as in
			// `ask serve`.
			Handler: srv.Handler(),
		},
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
		OnStartup:        desktop.Startup,
	})

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error starting application: %v\n", err)
		os.Exit(1)
	}
}
