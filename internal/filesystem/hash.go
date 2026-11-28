package filesystem

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// HashPrefix identifies the content-hash algorithm used by HashDir.
const HashPrefix = "h1:"

// HashDir returns a deterministic content hash of the regular files under
// dir, in the same format as Go's dirhash.Hash1: the SHA-256 of a summary
// with one "<sha256-hex>  <slash/relative/path>\n" line per file, sorted by
// path, base64-encoded and prefixed with "h1:".
//
// Symlinks and ".git" entries are excluded (ASK never installs them), as is a
// top-level ".env" file, which holds user-local configuration that ASK may
// create from ".env.example" after installation.
func HashDir(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" && p != dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".env" {
			return nil
		}
		if strings.Contains(rel, "\n") {
			return fmt.Errorf("file name contains newline: %q", rel)
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", dir, err)
	}
	sort.Strings(files)

	summary := sha256.New()
	for _, rel := range files {
		sum, err := hashFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", fmt.Errorf("hash %s: %w", rel, err)
		}
		_, _ = fmt.Fprintf(summary, "%x  %s\n", sum, rel)
	}
	return HashPrefix + base64.StdEncoding.EncodeToString(summary.Sum(nil)), nil
}

func hashFile(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}
