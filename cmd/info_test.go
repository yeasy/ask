package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestE2E_InfoWithoutManifest(t *testing.T) {
	e := newE2E(t)
	e.Write(".agent/skills/pdf/SKILL.md", "# PDF")
	inspect := func() map[string]any {
		t.Helper()
		out := e.MustRun(0, "skill", "info", "--json", "pdf").Stdout
		var info map[string]any
		if err := json.Unmarshal([]byte(out), &info); err != nil {
			t.Fatalf("expected clean JSON: %s", out)
		}
		return info
	}
	if got := inspect(); got["source_kind"] != "unknown" || got["verified"] != "unknown" || e2eExists(e.Path("ask.yaml")) {
		t.Fatalf("untracked skill inspection must be read-only: %v", got)
	}
	sha := strings.Repeat("b", 40)
	e.Write("ask.lock", "version: 2\nskills:\n- name: pdf\n  url: https://token:secret@github.com/owner/pdf.git?key=secret\n  commit: "+sha+"\n")
	link := "https://github.com/owner/pdf/blob/" + sha + "/SKILL.md"
	if got := inspect(); got["source_kind"] != "git" || got["source_url"] != link || got["verified"] != "unknown" {
		t.Fatalf("source: %v", got)
	}
	out := e.MustRun(0, "skill", "info", "pdf").Stdout
	if !strings.Contains(out, link) || strings.Contains(out, "secret") {
		t.Fatalf("expected a sanitized upstream URL: %s", out)
	}
}
