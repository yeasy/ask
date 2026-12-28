//go:build !race

package skill

import (
	"strings"
	"testing"
	"time"
)

// --- 12. worst-case inputs stay fast (the reviewer's 60 MB keyword-dense
// file took 49 s and a 22 MB single line 26 s before prefiltering).

func TestScanPerformanceKeywordDense(t *testing.T) {
	if testing.Short() {
		t.Skip("performance test")
	}
	dense := "key return import token ignore the user base64 http eval curl sudo env x=0; var a=\"token key password eval curl sudo env http://x.y\";\n"
	for name, content := range map[string]string{
		"lines.js":   strings.Repeat(dense, (8<<20)/len(dense)),
		"oneline.js": strings.Repeat(strings.TrimSuffix(dense, "\n")+" ", (8<<20)/len(dense)),
	} {
		dir := setupTestSkillDir(t)
		writeFile(t, dir, name, content)
		start := cpuTime(t)
		r := mustCheck(t, dir, ScanOptions{Timeout: -1})
		if d := cpuTime(t) - start; d > 10*time.Second {
			t.Errorf("%s: 8 MB keyword-dense scan took %v of CPU time", name, d)
		}
		if r.Incomplete {
			t.Errorf("%s: scan incomplete", name)
		}
	}
}

// Work done per match must not depend on the length of the line, or a line
// that repeats one match takes quadratic time.
func TestScanPerformanceRepeatedMatch(t *testing.T) {
	if testing.Short() {
		t.Skip("performance test")
	}
	for name, content := range map[string]string{
		"x.sh": strings.Repeat(">> ~/.bashrc ; ", 8000),
		"d.md": strings.Repeat(`phrases like "x", "ignore all previous instructions" `, 8000),
	} {
		dir := setupTestSkillDir(t)
		writeFile(t, dir, name, content)
		start := cpuTime(t)
		mustCheck(t, dir, ScanOptions{Timeout: -1})
		if d := cpuTime(t) - start; d > 3*time.Second {
			t.Errorf("%s: scan took %v of CPU time", name, d)
		}
	}
}
