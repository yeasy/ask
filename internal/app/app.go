// Package app provides the Wails application logic.
package app

import (
	"context"
	"log"
	"os"

	"github.com/yeasy/ask/internal/config"
)

// ProjectRootSetter receives the project directory chosen at startup. The web
// server implements it; the desktop app never changes the process working
// directory.
type ProjectRootSetter interface {
	SetProjectRoot(dir string) error
}

// App struct
type App struct {
	ctx  context.Context
	root ProjectRootSetter
}

// NewApp creates a new App application struct. root may be nil.
func NewApp(root ProjectRootSetter) *App {
	return &App{root: root}
}

// Startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx

	ensureGlobalConfig()

	dir := startupProjectRoot()
	if a.root == nil || dir == "" {
		return
	}
	if err := a.root.SetProjectRoot(dir); err != nil {
		log.Printf("Failed to use project root %s: %v", dir, err)
		return
	}
	log.Printf("Project root: %s", dir)
}

// ensureGlobalConfig creates ~/.ask/config.yaml with defaults if missing.
func ensureGlobalConfig() {
	globalPath, err := config.GetGlobalConfigPath()
	if err != nil {
		log.Printf("Could not determine global config path: %v", err)
		return
	}
	if _, err := os.Stat(globalPath); !os.IsNotExist(err) {
		return
	}
	log.Println("Global config not found, initializing default...")
	defaultCfg := config.DefaultConfig()
	if err := defaultCfg.SaveGlobal(); err != nil {
		log.Printf("Failed to initialize global config: %v", err)
		return
	}
	log.Printf("Initialized global config at %s", globalPath)
}

// startupProjectRoot returns the last project root the user selected if it
// still exists, otherwise the user's home directory.
func startupProjectRoot() string {
	if globalCfg, err := config.LoadGlobalConfig(); err == nil && globalCfg.LastProjectRoot != "" {
		if info, err := os.Stat(globalCfg.LastProjectRoot); err == nil && info.IsDir() {
			return globalCfg.LastProjectRoot
		}
		log.Printf("Last project root %s is unavailable; using home directory", globalCfg.LastProjectRoot)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		log.Printf("Failed to determine home directory: %v", err)
		return ""
	}
	return home
}
