package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/ask/internal/config"
)

type recordingSetter struct {
	dirs []string
	err  error
}

func (r *recordingSetter) SetProjectRoot(dir string) error {
	r.dirs = append(r.dirs, dir)
	return r.err
}

// setHome points the user's home directory at dir for the duration of the
// test. os.UserHomeDir reads HOME on Unix and USERPROFILE on Windows, so both
// are set to keep the real ~/.ask untouched on every platform.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

func TestNewApp(t *testing.T) {
	if NewApp(nil) == nil {
		t.Error("NewApp() returned nil")
	}
}

func TestNewApp_ReturnsDistinctInstances(t *testing.T) {
	a1, a2 := NewApp(nil), NewApp(nil)
	if a1 == a2 {
		t.Error("NewApp() should return distinct instances")
	}
}

func TestApp_Startup(t *testing.T) {
	setHome(t, t.TempDir())
	app := NewApp(nil)
	ctx := context.TODO()
	app.Startup(ctx)
	if app.ctx != ctx {
		t.Error("Startup did not save the context")
	}
}

func TestApp_Startup_WithLastProjectRoot(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	// Redirect HOME so we never touch the real ~/.ask/config.yaml
	setHome(t, t.TempDir())
	projectDir := t.TempDir()
	_ = config.EnsureGlobalDirExists()

	cfg := config.DefaultConfig()
	cfg.LastProjectRoot = projectDir
	if err := cfg.SaveGlobal(); err != nil {
		t.Fatalf("failed to save global config: %v", err)
	}

	setter := &recordingSetter{}
	NewApp(setter).Startup(context.Background())

	if len(setter.dirs) != 1 || !sameDir(t, setter.dirs[0], projectDir) {
		t.Errorf("SetProjectRoot calls = %v, want [%s]", setter.dirs, projectDir)
	}

	// The process working directory must not change.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if cwd != origDir {
		t.Errorf("Startup changed the working directory to %s", cwd)
	}
}

func TestApp_Startup_WithInvalidLastProjectRoot(t *testing.T) {
	fakeHome := t.TempDir()
	setHome(t, fakeHome)
	_ = config.EnsureGlobalDirExists()

	cfg := config.DefaultConfig()
	cfg.LastProjectRoot = "/nonexistent/path/that/does/not/exist"
	if err := cfg.SaveGlobal(); err != nil {
		t.Fatalf("failed to save global config: %v", err)
	}

	setter := &recordingSetter{}
	NewApp(setter).Startup(context.Background())

	if len(setter.dirs) != 1 || !sameDir(t, setter.dirs[0], fakeHome) {
		t.Errorf("expected fallback to home %s, got %v", fakeHome, setter.dirs)
	}
}

func TestApp_Startup_SetterErrorIsNotFatal(t *testing.T) {
	setHome(t, t.TempDir())
	setter := &recordingSetter{err: errors.New("boom")}
	NewApp(setter).Startup(context.Background()) // must not panic
	if len(setter.dirs) != 1 {
		t.Errorf("expected one SetProjectRoot call, got %d", len(setter.dirs))
	}
}

func TestApp_Startup_CreatesGlobalConfig(t *testing.T) {
	setHome(t, t.TempDir())
	NewApp(nil).Startup(context.Background())
	path, err := config.GetGlobalConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("global config not created: %v", err)
	}
}
