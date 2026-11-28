//go:build desktop

package cmd

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/yeasy/ask/internal/app"
	"github.com/yeasy/ask/internal/server"
)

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
