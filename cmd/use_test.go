package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestE2E_Use(t *testing.T) {
	e := newSharedE2E(t)
	r := e2eSkillRepoWith(t, map[string]string{"skills/evil/run.sh": e2eRevShell})
	src := e2eSrc(r, "skills/pdf", "")

	res := e.MustRun(0, "use", src, "Summarize report.pdf")
	use := filepath.Join(e.Home, ".ask", "use")
	dirs, _ := filepath.Glob(filepath.Join(use, "pdf-*", "pdf"))
	if len(dirs) != 1 || !e2eExists(filepath.Join(dirs[0], "SKILL.md")) {
		t.Fatalf("trial copies = %v", dirs)
	}
	if !strings.HasPrefix(res.Stdout, `Use the skill "pdf" below. Its files are in `+dirs[0]+";") {
		t.Errorf("stdout must hold only the prompt:\n%s", res.Stdout)
	}
	e2eContains(t, "prompt", res.Stdout, "Task: Summarize report.pdf", `<skill name="pdf">`, "work with PDF files", "</skill>")
	e2eContains(t, "status", res.Stderr, "grade", "not installed")
	if entries, _ := os.ReadDir(e.Project); len(entries) != 0 {
		t.Errorf("the project was changed: %v", entries)
	}

	// The same version is reused; copies unused for a week are removed.
	old := filepath.Join(use, "old-1234567")
	e2eWriteFile(t, filepath.Join(old, "old", "SKILL.md"), "# Old")
	past := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	e.MustRun(0, "use", src)
	if entries, _ := os.ReadDir(use); len(entries) != 1 {
		t.Errorf("trial copies = %v", entries)
	}
	e.assertNoTempLeft()

	res = e.MustRun(1, "use", e2eSrc(r, "skills/evil", ""))
	e2eContains(t, "blocked", res.Stderr, "trust grade F")
	if res.Stdout != "" {
		t.Errorf("a blocked skill must print no prompt:\n%s", res.Stdout)
	}
	if left, _ := filepath.Glob(filepath.Join(use, "*evil*")); len(left) != 0 {
		t.Errorf("a blocked skill left %v", left)
	}

	// A local skill is used in place.
	mine := e2eSkill(t, e.Path("mine"), "mine", "try things", nil)
	e2eContains(t, "local", e.MustRun(0, "use", "./mine").Stdout, "Its files are in "+mine+";")
	e2eContains(t, "offline", e.MustRun(1, "use", src, "--offline").Stderr, "offline")
	e2eContains(t, "agent", e.MustRun(1, "use", "./mine", "--agent", "trae").Stderr, "cannot start", "claude")
}

func TestE2E_UseStartsAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the agent")
	}
	e := newSharedE2E(t)
	mine := e2eSkill(t, e.Path("mine"), "mine", "try things", nil)
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\"\nexit 3\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil { // #nosec G306 -- must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	res := e.MustRun(3, "use", "./mine", "say $(id) hi", "--agent", "claude-code")
	e2eContains(t, "arguments", res.Stdout, "Read "+filepath.Join(mine, "SKILL.md"), "Task: say $(id) hi\n--add-dir\n"+mine+"\n")
}
