package filesystem

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// WarningOutput receives warnings that do not fail an operation (e.g. a
// previous version that could not be cleaned up). Tests may replace it.
var WarningOutput io.Writer = os.Stderr

// Swap is a directory replacement in progress (see SwapDir). The new
// directory is already in place; the previous one, if any, is kept aside
// until Commit discards it or Rollback restores it.
type Swap struct {
	dst   string
	aside string // "" when dst did not exist
	done  bool
}

// SwapDir moves the directory src to dst as atomically as the platform
// allows. If dst already exists it is first renamed aside (a hidden sibling
// of dst); if moving src into place fails the original is restored. src and
// dst must be on the same filesystem. The caller must finish the swap with
// Commit or Rollback.
func SwapDir(src, dst string) (*Swap, error) {
	if _, err := os.Lstat(dst); err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		if err := os.Rename(src, dst); err != nil {
			return nil, fmt.Errorf("move %s into place: %w", dst, err)
		}
		return &Swap{dst: dst}, nil
	}

	aside := asidePath(dst, "old")
	if err := os.Rename(dst, aside); err != nil {
		return nil, fmt.Errorf("move existing %s aside: %w", dst, err)
	}
	if err := os.Rename(src, dst); err != nil {
		if restoreErr := os.Rename(aside, dst); restoreErr != nil {
			return nil, fmt.Errorf("move %s into place: %w (and restoring the previous version failed: %v; it is at %s)", dst, err, restoreErr, aside)
		}
		return nil, fmt.Errorf("move %s into place: %w", dst, err)
	}
	return &Swap{dst: dst, aside: aside}, nil
}

// Replaced reports whether a previous directory existed at the destination.
func (s *Swap) Replaced() bool { return s.aside != "" }

// Commit discards the previous version. The new version is already in place,
// so failing to delete the old copy is not an error: it is reported through
// the returned warning (nil on success) and the copy is left where it is.
func (s *Swap) Commit() (warning error) {
	if s.done {
		return nil
	}
	s.done = true
	if s.aside == "" {
		return nil
	}
	if err := os.RemoveAll(s.aside); err != nil {
		return fmt.Errorf("%s was updated, but its previous version could not be removed (%v); it is safe to delete %s", s.dst, err, s.aside)
	}
	return nil
}

// Rollback undoes the swap: the previous version is moved back into place,
// or, when there was none, the new directory is removed.
func (s *Swap) Rollback() error {
	if s.done {
		return nil
	}
	s.done = true
	if s.aside == "" {
		if err := os.RemoveAll(s.dst); err != nil {
			return fmt.Errorf("remove %s: %w", s.dst, err)
		}
		return nil
	}
	discard := asidePath(s.dst, "failed")
	if err := os.Rename(s.dst, discard); err != nil {
		return fmt.Errorf("move %s aside to restore its previous version: %w (the previous version is at %s)", s.dst, err, s.aside)
	}
	if err := os.Rename(s.aside, s.dst); err != nil {
		_ = os.Rename(discard, s.dst)
		return fmt.Errorf("restore the previous version of %s: %w (it is at %s)", s.dst, err, s.aside)
	}
	_ = os.RemoveAll(discard)
	return nil
}

// ReplaceDir moves the directory src to dst (see SwapDir) and discards the
// previous version. Failing to delete the previous version only prints a
// warning to WarningOutput: the new version is in place either way.
func ReplaceDir(src, dst string) error {
	s, err := SwapDir(src, dst)
	if err != nil {
		return err
	}
	if w := s.Commit(); w != nil {
		_, _ = fmt.Fprintf(WarningOutput, "Warning: %v\n", w)
	}
	return nil
}

func asidePath(dst, kind string) string {
	return filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+"."+kind+"-"+randomSuffix())
}

func randomSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
