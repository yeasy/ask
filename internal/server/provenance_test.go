package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
)

func TestReadmeProvenance(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "project")
	dir := filepath.Join(root, ".agent/skills/foo")
	writeFile(t, filepath.Join(dir, "SKILL.md"), "# Foo")
	s := newProjectServer(t, root)
	detail := func() map[string]string {
		t.Helper()
		rr := getJSON(t, s.handleSkillReadme, "/api/skills/readme?name=foo")
		var fields map[string]string
		if err := json.Unmarshal(rr.Body.Bytes(), &fields); err != nil || fields["content"] != "# Foo" {
			t.Fatalf("readme: %s", rr.Body.String())
		}
		return fields
	}
	if f := detail(); f["source_kind"] != "unknown" || f["verified"] != "unknown" {
		t.Fatalf("untracked: %v", f)
	}
	writeConfig(t, root, config.Config{SkillsInfo: []config.SkillInfo{{Name: "foo", URL: "https://user:secret@github.com/owner/config-only.git?key=secret"}}})
	if f := detail(); f["source_record"] != "ask.yaml" || f["source_url"] != "" || f["verified"] != "unknown" || strings.Contains(f["source"], "secret") {
		t.Fatalf("configured: %v", f)
	}
	hash, err := filesystem.HashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	writeFile(t, filepath.Join(root, "ask.lock"), "version: 2\nskills:\n- name: foo\n  url: https://token:secret@github.com/owner/upstream.git?access=secret\n  path: skills/foo\n  ref: v1\n  commit: "+sha+"\n  integrity: "+hash+"\n")
	f := detail()
	if f["source_kind"] != "git" || f["source_record"] != "ask.lock" || f["source"] != "https://github.com/owner/upstream/skills/foo" ||
		f["source_url"] != "https://github.com/owner/upstream/blob/"+sha+"/skills/foo/SKILL.md" || f["commit"] != sha || f["ref"] != "v1" || f["verified"] != "ok" {
		t.Fatalf("locked: %v", f)
	}
	if rr := getJSON(t, s.handleSkills, "/api/skills"); strings.Contains(rr.Body.String(), "secret") {
		t.Error("installed skill list exposed source credentials")
	}
	writeFile(t, filepath.Join(dir, "notes.txt"), "edits")
	if f := detail(); f["verified"] != "modified" {
		t.Fatalf("modified: %v", f)
	}
	writeFile(t, filepath.Join(root, "ask.lock"), "version: 2\nskills:\n- name: foo\n  source: local\n  url: "+jsonString(home)+"\n")
	if f := detail(); f["source_kind"] != "local" || f["source"] != home || f["source_url"] != "" || f["verified"] != "unknown" {
		t.Fatalf("local: %v", f)
	}
}

func TestReadmeUsesGlobalLockForGlobalSkill(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "project")
	writeFile(t, filepath.Join(root, "ask.lock"), "version: 2\nskills:\n- name: foo\n  url: https://github.com/owner/project.git\n")
	writeFile(t, filepath.Join(home, ".ask/skills/foo/SKILL.md"), "# Global")
	writeFile(t, filepath.Join(home, ".ask/ask.lock"), "version: 2\nskills:\n- name: foo\n  url: https://github.com/owner/global.git\n")
	s := newProjectServer(t, root)
	rr := getJSON(t, s.handleSkillReadme, "/api/skills/readme?name=foo")
	if !strings.Contains(rr.Body.String(), "owner/global") || strings.Contains(rr.Body.String(), "owner/project") {
		t.Fatalf("mixed scopes: %s", rr.Body.String())
	}
}
