//go:build !windows

package skill

import (
	"os"
	"path/filepath"
	"testing"
)

// --- 14. unreadable content makes the scan incomplete (fail closed)

func TestUnreadableContentFailsClosed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	dir := setupTestSkillDir(t)
	p := writeFile(t, dir, "secret.sh", revShell)
	sub := filepath.Join(dir, "locked")
	writeFile(t, dir, "locked/x.sh", revShell)
	for _, x := range []string{p, sub} {
		if err := os.Chmod(x, 0); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644); _ = os.Chmod(sub, 0o755) })

	r := mustCheck(t, dir, ScanOptions{})
	if n := len(findingsOf(r, "SCAN-UNREADABLE")); n != 2 {
		t.Errorf("want 2 SCAN-UNREADABLE findings, got %d: %+v", n, r.Findings)
	}
	if f := mustFind(t, r, "SCAN-UNREADABLE"); f.Severity != SeverityCritical || !r.Incomplete {
		t.Errorf("unreadable content must be CRITICAL and incomplete: %+v", f)
	}
	score, err := ScoreSkill(dir, nil)
	if err != nil || score.Grade != GradeF {
		t.Errorf("trust gate must fail closed on unreadable content: %+v", score)
	}

	root := t.TempDir()
	writeFile(t, root, "skills/ok/SKILL.md", "---\nname: ok\n---\n")
	hidden := filepath.Join(root, "skills", "hidden")
	writeFile(t, root, "skills/hidden/SKILL.md", "---\nname: hidden\n---\n")
	if err := os.Chmod(hidden, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })
	d := DiscoverSkillsDetailed([]string{root})
	if len(d.Unreadable) != 1 || filepath.Base(d.Unreadable[0]) != "hidden" {
		t.Errorf("unreadable directory not reported: %+v", d.Unreadable)
	}
}
