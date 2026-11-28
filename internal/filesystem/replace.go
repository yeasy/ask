package filesystem

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// ReplaceDir moves the directory src to dst as atomically as the platform
// allows. If dst already exists it is first renamed aside, then src is
// renamed into place, then the old copy is removed; if the second rename
// fails the original is restored. src and dst must be on the same filesystem.
func ReplaceDir(src, dst string) error {
	if _, err := os.Lstat(dst); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("move %s into place: %w", dst, err)
		}
		return nil
	}

	aside := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".old-"+randomSuffix())
	if err := os.Rename(dst, aside); err != nil {
		return fmt.Errorf("move existing %s aside: %w", dst, err)
	}
	if err := os.Rename(src, dst); err != nil {
		if restoreErr := os.Rename(aside, dst); restoreErr != nil {
			return fmt.Errorf("move %s into place: %w (and restoring the previous version failed: %v; it is at %s)", dst, err, restoreErr, aside)
		}
		return fmt.Errorf("move %s into place: %w", dst, err)
	}
	if err := os.RemoveAll(aside); err != nil {
		return fmt.Errorf("remove previous version at %s: %w", aside, err)
	}
	return nil
}

func randomSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
