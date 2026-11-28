package ui

import (
	"os"
	"path/filepath"
	"strings"
)

// TildePath abbreviates a path under the user's home directory for display:
// "/Users/me/projects/x" -> "~/projects/x", the home directory itself -> "~".
// Other paths, and every path when the home directory is unknown, are
// returned unchanged. Only whole path components match, so "/Users/meg" is
// not abbreviated for home "/Users/me".
func TildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return tildePath(path, home)
}

func tildePath(path, home string) string {
	if path == "" || home == "" || !filepath.IsAbs(path) {
		return path
	}
	home = filepath.Clean(home)
	clean := filepath.Clean(path)
	if clean == home {
		return "~"
	}
	prefix := home
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if rest, ok := strings.CutPrefix(clean, prefix); ok && rest != "" {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}
