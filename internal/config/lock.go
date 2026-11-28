package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/filesystem"
	"gopkg.in/yaml.v3"
)

// LockFileName is the name of the lock file
const LockFileName = "ask.lock"

// LockVersion is the current ask.lock schema version.
//
// Version 2 records each skill's canonical clone URL, its path inside the
// repository, the requested ref, the resolved commit and a content hash, so
// installs are reproducible and verifiable. Version 1 files (url + optional
// commit/version only) are still read and are upgraded on the next write.
const LockVersion = 2

// Lock entry source kinds.
const (
	SourceGit   = "git"
	SourceLocal = "local"
)

// LockEntry represents a locked skill version
type LockEntry struct {
	Name string `yaml:"name"`
	// Source is the kind of source: "git" (default) or "local".
	Source string `yaml:"source,omitempty"`
	// URL is the canonical clone URL (https://github.com/owner/repo.git), or
	// the absolute directory for local sources.
	URL string `yaml:"url"`
	// Path is the skill's directory inside the repository ("" = repo root).
	Path string `yaml:"path,omitempty"`
	// Ref is the requested tag or branch ("" = remote default branch).
	Ref string `yaml:"ref,omitempty"`
	// Commit is the full commit SHA that was installed.
	Commit string `yaml:"commit,omitempty"`
	// Integrity is the content hash of the installed files ("h1:...").
	Integrity string `yaml:"integrity,omitempty"`
	// Version is the requested version written by lock format v1. It is read
	// for compatibility and folded into Ref.
	Version     string    `yaml:"version,omitempty"`
	InstalledAt time.Time `yaml:"installed_at"`

	legacy bool // loaded from a v1 lock file
}

// Legacy reports whether the entry was read from a v1 lock file. Legacy
// entries may lack a path and integrity and their URL may be imprecise.
func (e LockEntry) Legacy() bool { return e.legacy }

// IsLocal reports whether the entry was installed from a local directory.
func (e LockEntry) IsLocal() bool { return e.Source == SourceLocal }

// LockFile represents the ask.lock file structure
type LockFile struct {
	Version int         `yaml:"version"`
	Skills  []LockEntry `yaml:"skills"`
}

// NewLockFile returns an empty lock file at the current schema version.
func NewLockFile() *LockFile {
	return &LockFile{Version: LockVersion, Skills: []LockEntry{}}
}

// maxLockFileSize limits the lock file size to prevent OOM on malformed files
const maxLockFileSize = 1024 * 1024 // 1MB

// loadLockFromPath loads a lock file from the given path with size validation.
// Uses Lstat pre-check for symlinks, then open-then-fstat for size validation.
func loadLockFromPath(path string) (*LockFile, error) {
	// Pre-check for symlinks (Lstat does not follow symlinks)
	linfo, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return NewLockFile(), nil
		}
		return nil, fmt.Errorf("read lock file: %w", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read lock file: %w", err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat lock file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular file: %s", path)
	}
	if info.Size() > maxLockFileSize {
		return nil, fmt.Errorf("lock file too large: %d bytes (max %d)", info.Size(), maxLockFileSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLockFileSize))
	if err != nil {
		return nil, fmt.Errorf("read lock file: %w", err)
	}

	var lock LockFile
	if err := yaml.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parse lock file %s: %w (fix or delete it, then run `ask install`)", path, err)
	}
	if lock.Version > LockVersion {
		return nil, fmt.Errorf("%s uses lock format version %d, but this ask supports up to %d: upgrade ask", path, lock.Version, LockVersion)
	}
	if lock.Skills == nil {
		lock.Skills = []LockEntry{}
	}
	if lock.Version < LockVersion {
		for i := range lock.Skills {
			e := &lock.Skills[i]
			// Entries written by this version always carry an integrity hash;
			// anything else in a v1 file is a legacy entry.
			e.legacy = e.Integrity == ""
			if e.Ref == "" && e.Version != "" && !strings.EqualFold(e.Version, e.Commit) {
				e.Ref = e.Version
			}
		}
	}
	return &lock, nil
}

// LoadLockFile loads the ask.lock file
func LoadLockFile() (*LockFile, error) {
	return loadLockFromPath(LockFileName)
}

// LoadLockFileFrom loads <dir>/ask.lock. A missing file yields an empty lock.
func LoadLockFileFrom(dir string) (*LockFile, error) {
	return loadLockFromPath(filepath.Join(dir, LockFileName))
}

// marshal writes the lock at the current schema version. While any legacy
// entry remains (not yet reinstalled), the file keeps version 1 so those
// entries are still recognized as imprecise on the next load.
func (l *LockFile) marshal() ([]byte, error) {
	out := LockFile{Version: LockVersion, Skills: make([]LockEntry, 0, len(l.Skills))}
	for _, e := range l.Skills {
		if e.legacy {
			out.Version = 1
		}
		if e.Ref != "" && e.Version == e.Ref {
			e.Version = ""
		}
		out.Skills = append(out.Skills, e)
	}
	return yaml.Marshal(&out)
}

// Save saves the lock file to disk atomically
func (l *LockFile) Save() error {
	data, err := l.marshal()
	if err != nil {
		return fmt.Errorf("marshal lock file: %w", err)
	}
	if err := filesystem.AtomicWriteFile(LockFileName, data, 0600); err != nil {
		return fmt.Errorf("write lock file: %w", err)
	}
	l.syncVersion()
	return nil
}

// syncVersion updates l.Version to what marshal wrote.
func (l *LockFile) syncVersion() {
	l.Version = LockVersion
	for _, e := range l.Skills {
		if e.legacy {
			l.Version = 1
			return
		}
	}
}

// AddEntry adds or updates a lock entry
func (l *LockFile) AddEntry(entry LockEntry) {
	entry.legacy = false
	for i, e := range l.Skills {
		if e.Name == entry.Name {
			l.Skills[i] = entry
			return
		}
	}
	l.Skills = append(l.Skills, entry)
}

// RemoveEntry removes a lock entry by name
func (l *LockFile) RemoveEntry(name string) {
	for i, e := range l.Skills {
		if e.Name == name {
			l.Skills = append(l.Skills[:i], l.Skills[i+1:]...)
			return
		}
	}
}

// GetEntry gets a lock entry by name
func (l *LockFile) GetEntry(name string) *LockEntry {
	for i := range l.Skills {
		if l.Skills[i].Name == name {
			return &l.Skills[i]
		}
	}
	return nil
}

// LoadGlobalLockFile loads the global lock file (~/.ask/ask.lock)
func LoadGlobalLockFile() (*LockFile, error) {
	path, err := GetGlobalLockPath()
	if err != nil {
		return nil, err
	}
	return loadLockFromPath(path)
}

// SaveGlobal saves the lock file to the global location (~/.ask/ask.lock) atomically
func (l *LockFile) SaveGlobal() error {
	if err := EnsureGlobalDirExists(); err != nil {
		return fmt.Errorf("ensure global dir: %w", err)
	}

	path, err := GetGlobalLockPath()
	if err != nil {
		return fmt.Errorf("resolve global lock path: %w", err)
	}

	data, err := l.marshal()
	if err != nil {
		return fmt.Errorf("marshal global lock file: %w", err)
	}
	if err := filesystem.AtomicWriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write global lock file: %w", err)
	}
	l.syncVersion()
	return nil
}

// LoadLockFileByScope loads lock file based on global flag
func LoadLockFileByScope(global bool) (*LockFile, error) {
	if global {
		return LoadGlobalLockFile()
	}
	return LoadLockFile()
}

// SaveByScope saves lock file based on global flag
func (l *LockFile) SaveByScope(global bool) error {
	if global {
		return l.SaveGlobal()
	}
	return l.Save()
}

// stateLockTimeout bounds how long a command waits for another ask process
// to finish updating ask.yaml / ask.lock.
const stateLockTimeout = 2 * time.Minute

// LocksDir returns the directory holding ASK's inter-process lock files
// (~/.ask/locks).
func LocksDir() (string, error) {
	dir, err := GetGlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "locks"), nil
}

// LockScope acquires the inter-process lock guarding ask.yaml/ask.lock (and
// installed skill directories) for the given scope. Project scope is keyed by
// the absolute working directory, so the lock file lives under ~/.ask/locks
// rather than in the project. Callers must call the returned unlock function.
func LockScope(ctx context.Context, global bool) (unlock func(), err error) {
	dir, err := LocksDir()
	if err != nil {
		return nil, err
	}
	name := "global.lock"
	if !global {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("get working directory: %w", err)
		}
		if abs, err := filepath.EvalSymlinks(wd); err == nil {
			wd = abs
		}
		sum := sha256.Sum256([]byte(wd))
		name = "project-" + hex.EncodeToString(sum[:8]) + ".lock"
	}
	ctx, cancel := context.WithTimeout(ctx, stateLockTimeout)
	defer cancel()
	return filesystem.Lock(ctx, filepath.Join(dir, name))
}
