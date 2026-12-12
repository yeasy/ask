package repository

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
)

func TestInspectSourceIncompleteRecords(t *testing.T) {
	dir := t.TempDir()
	hash, err := filesystem.HashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := config.LockEntry{Name: "foo", URL: "https://github.com/o/r.git", Commit: strings.Repeat("a", 40), Integrity: hash}
	inspect := func(d string) Provenance {
		return InspectSource(d, e.Name, &config.LockFile{Skills: []config.LockEntry{e}}, nil, false)
	}
	if got := inspect(filepath.Join(dir, "missing")); got.Verified != "unknown" || got.Integrity != hash {
		t.Fatalf("missing directory is not evidence of edits: %+v", got)
	}
	e.Integrity, e.Commit = "h1:invalid", "feature"
	if got := inspect(dir); got.Verified != "unknown" || got.SourceURL != "" || got.Commit != "" {
		t.Fatalf("invalid lock metadata: %+v", got)
	}
	e.URL, e.Commit = "https://git.example.com/org/repo.git", strings.Repeat("a", 40)
	if got := inspect(dir); got.SourceURL != "" || got.Source != e.URL || got.SourceKind != "git" {
		t.Fatalf("non-GitHub URL must not generate a GitHub link: %+v", got)
	}
	e.URL, e.Path = "https://github.com/o/r.git", "../escape"
	if got := inspect(dir); got.SourceURL != "" || got.SourceKind != "unknown" {
		t.Fatalf("invalid path: %+v", got)
	}
	e.Path = "skills/folder #1"
	if got := inspect(dir); !strings.HasSuffix(got.SourceURL, "/skills/folder%20%231/SKILL.md") {
		t.Fatalf("unescaped link: %+v", got)
	}
}
