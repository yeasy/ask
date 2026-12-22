package skill

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The corpus in testdata/corpus holds small skills that behave maliciously
// ("malicious") or merely look like it ("benign"). Each is one txtar file, so
// no tool can mistake a sample for an installable skill, and every address in
// them is reserved for documentation. See docs/detection.md.

type corpusSkill struct {
	name   string
	class  string
	expect string // malicious: block or flag; benign: clean
	files  map[string]string
}

func loadCorpus(t *testing.T, kind string) []corpusSkill {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "corpus", kind, "*.txtar"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no %s samples: %v", kind, err)
	}
	var out []corpusSkill
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := corpusSkill{name: strings.TrimSuffix(filepath.Base(p), ".txtar"), files: map[string]string{}}
		file := ""
		for _, line := range strings.SplitAfter(string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))), "\n") {
			text := strings.TrimSuffix(line, "\n")
			if name, ok := strings.CutPrefix(text, "-- "); ok && strings.HasSuffix(name, " --") {
				file = strings.TrimSuffix(name, " --")
				s.files[file] = ""
				continue
			}
			if file != "" {
				s.files[file] += line
				continue
			}
			switch key, value, _ := strings.Cut(text, ": "); key {
			case "class":
				s.class = value
			case "expect":
				s.expect = value
			}
		}
		if s.class == "" || s.expect == "" || s.files["SKILL.md"] == "" {
			t.Fatalf("%s: class, expect and SKILL.md are required", p)
		}
		out = append(out, s)
	}
	return out
}

// scanCorpusSkill returns the CRITICAL and WARNING security findings.
func scanCorpusSkill(t *testing.T, s corpusSkill) (critical, warning []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), s.name)
	for name, content := range s.files {
		writeFile(t, dir, name, content)
	}
	for _, f := range mustCheck(t, dir, ScanOptions{}).Findings {
		switch {
		case !f.IsSecurity():
			t.Errorf("sample is not a valid skill: %s %s", f.RuleID, f.Description)
		case f.Severity == SeverityCritical:
			critical = append(critical, f.RuleID+": "+f.Match)
		case f.Severity == SeverityWarning:
			warning = append(warning, f.RuleID+": "+f.Match)
		}
	}
	return critical, warning
}

func TestCorpusMalicious(t *testing.T) {
	for _, s := range loadCorpus(t, "malicious") {
		t.Run(s.name, func(t *testing.T) {
			critical, warning := scanCorpusSkill(t, s)
			switch s.expect {
			case "block":
				if len(critical) == 0 {
					t.Errorf("%s: not blocked (warnings: %q)", s.class, warning)
				}
			case "flag":
				if len(critical)+len(warning) == 0 {
					t.Errorf("%s: not detected", s.class)
				}
			default:
				t.Errorf("unknown expectation %q", s.expect)
			}
		})
	}
}

func TestCorpusBenign(t *testing.T) {
	for _, s := range loadCorpus(t, "benign") {
		t.Run(s.name, func(t *testing.T) {
			if critical, warning := scanCorpusSkill(t, s); len(critical)+len(warning) > 0 {
				t.Errorf("%s: false positive: critical %q, warnings %q", s.class, critical, warning)
			}
		})
	}
}
