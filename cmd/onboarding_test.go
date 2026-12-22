package cmd

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2E_FirstRun(t *testing.T) {
	e := newSharedE2E(t)
	welcome := e.MustRun(0).Stdout
	e2eContains(t, "welcome", welcome, "Usage:", "ask init", "ask install anthropics/pdf", "ask list", "ask serve", "ask --help")
	for _, out := range []string{welcome, e.MustRun(0, "install", "--help").Stdout} {
		if strings.Contains(out, "Repository Commands") {
			t.Errorf("full command index belongs in ask --help only:\n%s", out)
		}
	}
	for _, args := range [][]string{{"list"}, {"skill", "list"}, {"list", "--global"}, {"list", "--all"}, {"list", "--agent", "claude"}} {
		res := e.MustRun(0, append(args, "--json")...)
		if strings.TrimSpace(res.Stdout) != "[]" {
			t.Errorf("expected an empty JSON array:\n%s", res)
		}
	}
	e2eContains(t, "empty project", e.MustRun(0, "list").Stdout, "(none)", "ask install anthropics/pdf")
	e2eContains(t, "empty global store", e.MustRun(0, "list", "--global").Stdout, "--global")
	if e2eExists(e.Path("ask.yaml")) || e2eExists(e.Path(".agents")) ||
		e2eExists(filepath.Join(e.Home, ".ask", "skills")) || e2eExists(filepath.Join(e.Home, ".ask", "config.yaml")) {
		t.Fatal("help and list must not initialize the project or global store")
	}

	e2eContains(t, "init", e.MustRun(0, "init", "--yes").Stdout, "ask install anthropics/pdf", "--agent claude", "ask list")
	e.Write("sample/SKILL.md", "---\nname: sample\ndescription: A local skill\n---\n")
	e.MustRun(0, "install", "./sample")
	e2eContains(t, "existing project", e.MustRun(0).Stdout, "ask outdated", "ask list")
	e2eContains(t, "store only", e.MustRun(0, "list").Stdout, "Shared", "Codex", ".agents/skills directly")
	e.MustRun(0, "install", "--agent", "codex")
	if e2eExists(e.Path(".codex")) {
		t.Error("Codex reads the store and needs no link")
	}
	e.MustRun(0, "install", "--agent", "claude")
	out := e.MustRun(0, "list").Stdout
	e2eContains(t, "linked", out, "Shared, Claude Code")
	if strings.Contains(out, "ask install --agent") {
		t.Fatalf("unexpected setup hint after linking:\n%s", out)
	}
}

func TestE2E_FirstRunAgentHints(t *testing.T) {
	e := newE2E(t)
	e.Write(".claude/settings.json", "{}")
	for _, args := range [][]string{nil, {"init", "--yes"}, {"list"}} {
		out := e.MustRun(0, args...).Stdout
		e2eContains(t, "detected agent", out, "ask install anthropics/pdf")
		if strings.Contains(out, "--agent codex") {
			t.Errorf("example overrides detected agents:\n%s", out)
		}
	}
	e2eContains(t, "global hint", e.MustRun(0, "--global").Stdout, "--agent codex --global")
}

func TestE2E_ListWithoutManifest(t *testing.T) {
	e := newE2E(t)
	e.Write(".agent/skills/project-only/SKILL.md", "# Project")
	e.Write(".agent/skills/.staging/SKILL.md", "# Hidden")
	e.Write(".agent/skills/unrelated/readme", "unrelated")
	e2eWriteFile(t, filepath.Join(e.Home, ".ask", "skills", "global-only", "SKILL.md"), "# Global")
	res := e.MustRun(0, "list", "--all", "--json")
	var items []SkillListItem
	if err := json.Unmarshal([]byte(res.Stdout), &items); err != nil || len(items) != 2 ||
		items[0].Name != "project-only" || items[0].Scope != "Project" || items[1].Name != "global-only" || items[1].Scope != "Global" {
		t.Fatalf("expected only visible skills in their own scope:\n%s", res)
	}
	if e2eExists(e.Path("ask.yaml")) || e2eExists(filepath.Join(e.Home, ".ask", "config.yaml")) {
		t.Fatal("list wrote a manifest")
	}
	if out := e.MustRun(0, "list").Stdout; strings.Contains(out, "ask install --agent") {
		t.Fatalf("cannot suggest restoring untracked skills:\n%s", out)
	}
}

func TestE2E_InstallAgentNamedSkillAfterDash(t *testing.T) {
	e := newE2E(t)
	// Web sends a literal skill after --. Do not interpret it as a
	// second agent and accidentally restore everything from ask.lock.
	e.Write("sample/SKILL.md", "---\nname: sample\ndescription: A local skill\n---\n")
	e.MustRun(0, "install", "./sample")
	e.MustRun(1, "install", "--agent", "codex", "--", "cursor")
	if e2eExists(e.Path(".codex/skills/sample")) || e2eExists(e.Path(".cursor/skills/sample")) {
		t.Error("literal skill name triggered project restore")
	}
}
