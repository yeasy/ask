package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
)

func TestValidateInstallRef(t *testing.T) {
	hosts := installHosts(&config.Config{Repos: []config.Repo{
		{Name: "corp", Type: "dir", URL: "https://git.corp.example/team/skills"},
	}})
	valid := []string{
		"pdf",
		"pdf@v1.0.0",
		"anthropics/skills",
		"anthropics/skills/skills/pdf",
		"anthropics/skills/skills/pdf@main",
		"owner/repo@feature/x",
		"https://github.com/anthropics/skills",
		"https://github.com/anthropics/skills.git",
		"https://github.com/anthropics/skills/tree/main/skills/pdf",
		"https://github.com/o/r/tree/0123456789abcdef0123456789abcdef01234567/skills/pdf",
		"https://GitHub.com/o/r",
		"https://www.github.com/o/r",
		"https://git.corp.example/team/skills.git",
	}
	for _, ref := range valid {
		if err := validateInstallRef(ref, hosts); err != nil {
			t.Errorf("validateInstallRef(%q) = %v, want nil", ref, err)
		}
	}
	invalid := []string{
		"",
		strings.Repeat("a", maxInstallRefLength+1),
		"-rf",
		"--help",
		"skill;rm -rf /",
		"my skill",
		"skill\necho",
		"skill\t",
		"skill\x00",
		"skillé",
		"../../../etc/passwd",
		"./local",
		"/abs/path",
		"~/skills/x",
		`C:\skills\x`,
		`owner\repo`,
		"owner//repo",
		"owner/../repo",
		"owner/./repo",
		"$HOME",
		"a|b",
		"http://github.com/o/r",
		"file:///tmp/repo",
		"ssh://git@github.com/o/r.git",
		"git@github.com:o/r.git",
		"https://user:pass@github.com/o/r",
		"https://token@github.com/o/r",
		"https://github.com/o/r?x=1",
		"https://github.com/o/r#readme",
		"https://github.com:8443/o/r",
		"https://evil.example/o/r",
		"https://github.com.evil.example/o/r",
		"https://github.com/o/r/../../x",
		"https://github.com/o/%2e%2e/r",
		"https://github.com",
		"https:///o/r",
		"javascript:alert(1)",
	}
	for _, ref := range invalid {
		if err := validateInstallRef(ref, hosts); err == nil {
			t.Errorf("validateInstallRef(%q) = nil, want an error", ref)
		}
	}
}

func TestHandleSkillInstall_AcceptsURLs(t *testing.T) {
	home := isolatedHome(t)
	s := newProjectServer(t, home)
	orig := askExecutable
	// The executable does not exist, so runCLI fails after validation
	// passed; nothing is installed.
	askExecutable = func() (string, error) { return filepath.Join(home, "no-such-ask"), nil }
	t.Cleanup(func() { askExecutable = orig })

	for _, ref := range []string{
		"https://github.com/anthropics/skills/tree/main/skills/pdf",
		"anthropics/skills/skills/pdf@v1",
	} {
		body, _ := json.Marshal(map[string]string{"name": ref})
		rr := postJSON(t, s.handleSkillInstall, "/api/skills/install", string(body))
		// Validation passed: the request reached the (missing) CLI.
		if rr.Code == http.StatusBadRequest {
			t.Errorf("%s rejected: %s", ref, rr.Body.String())
		}
	}
	for _, ref := range []string{"https://user@github.com/o/r", "/etc", "git@github.com:o/r.git"} {
		body, _ := json.Marshal(map[string]string{"name": ref})
		rr := postJSON(t, s.handleSkillInstall, "/api/skills/install", string(body))
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", ref, rr.Code)
		}
	}
}

func TestSkillInstallRef(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		url, path, ref, commit string
		want                   string
	}{
		{"https://github.com/o/r.git", "skills/pdf", "", sha, "https://github.com/o/r/tree/" + sha + "/skills/pdf"},
		{"https://github.com/o/r.git", "skills/pdf", "v1.2.0", sha, "https://github.com/o/r/tree/v1.2.0/skills/pdf"},
		{"https://github.com/o/r.git", "skills/pdf", "feature/x", sha, "https://github.com/o/r/tree/" + sha + "/skills/pdf"},
		{"https://github.com/o/r.git", "skills/pdf", "feature/x", "", ""},
		{"https://github.com/o/r.git", "skills/pdf", "", "", "https://github.com/o/r/tree/HEAD/skills/pdf"},
		{"https://github.com/o/r.git", "", "", "", "https://github.com/o/r"},
		{"https://github.com/o/r.git", "", "", sha, "https://github.com/o/r/tree/" + sha},
		{"https://git.corp.example/team/skills.git", "", "", sha, "https://git.corp.example/team/skills.git"},
		{"https://git.corp.example/team/skills.git", "x", "", sha, ""},
		{"/home/me/skills/x", "", "", "", ""},
		{"owner/repo", "", "", "", ""},
	}
	for _, c := range cases {
		if got := skillInstallRef(c.url, c.path, c.ref, c.commit); got != c.want {
			t.Errorf("skillInstallRef(%q, %q, %q, %q) = %q, want %q", c.url, c.path, c.ref, c.commit, got, c.want)
		}
		if got := skillInstallRef(c.url, c.path, c.ref, c.commit); got != "" {
			if err := validateInstallRef(got, installHosts(&config.Config{Repos: []config.Repo{{URL: "https://git.corp.example/team/skills"}}})); err != nil {
				t.Errorf("install ref %q does not pass validation: %v", got, err)
			}
		}
	}
	if got := lockInstallRef(config.LockEntry{Source: config.SourceLocal, URL: "/x"}); got != "" {
		t.Errorf("local lock entry: %q", got)
	}
}

func TestCollectSkills_InstallRefFromLock(t *testing.T) {
	root, _ := newLinkProject(t)
	data := "version: 2\nskills:\n  - name: foo\n    url: https://github.com/o/r.git\n    path: skills/foo\n    commit: " + strings.Repeat("a", 40) + "\n"
	writeFile(t, filepath.Join(root, "ask.lock"), data)
	cfg, _, _ := loadProjectConfig(root)
	for _, info := range collectSkills(root, cfg) {
		if info.Name == "foo" {
			want := "https://github.com/o/r/tree/" + strings.Repeat("a", 40) + "/skills/foo"
			if info.Install != want {
				t.Errorf("Install = %q, want %q", info.Install, want)
			}
			return
		}
	}
	t.Fatal("skill foo not listed")
}

// The scan dialog reads meta.name / meta.description.
func TestScanResultJSONUsesSnakeCase(t *testing.T) {
	data, err := json.Marshal(skill.ScanResult{Path: "/x", Meta: &skill.Meta{Name: "n", Description: "d", AllowedTools: []string{"Bash"}}})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Meta map[string]any `json:"meta"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	meta := got.Meta
	if meta["name"] != "n" || meta["description"] != "d" || meta["allowed_tools"] == nil {
		t.Errorf("meta JSON = %s", data)
	}
	if _, ok := meta["Name"]; ok {
		t.Errorf("meta JSON uses Go field names: %s", data)
	}
}

func TestConfigUpdate_StoresSkillsDirRelativeToProject(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	mkdirAll(t, root)
	s := newProjectServer(t, root)

	rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"skills_dir":`+jsonString(filepath.Join(root, "custom", "skills"))+`}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	cfg, _, _ := loadProjectConfig(root)
	if cfg.SkillsDir != "custom/skills" {
		t.Errorf("skills_dir = %q, want custom/skills", cfg.SkillsDir)
	}

	rr = postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"skills_dir":"rel/dir"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	cfg, _, _ = loadProjectConfig(root)
	if cfg.SkillsDir != "rel/dir" {
		t.Errorf("skills_dir = %q, want rel/dir", cfg.SkillsDir)
	}

	outside := filepath.Join(home, "shared-skills")
	rr = postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"skills_dir":`+jsonString(outside)+`}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	cfg, _, _ = loadProjectConfig(root)
	if !filepath.IsAbs(cfg.SkillsDir) {
		t.Errorf("skills_dir outside the project = %q, want an absolute path", cfg.SkillsDir)
	}
}

func TestRegistryInstallRef(t *testing.T) {
	const url = "https://github.com/example/toolkit/tree/v2/skills/places"
	for _, tc := range []struct{ url, want string }{
		{url, url},
		{"https://github.com/example/places", "https://github.com/example/places/tree/HEAD"},
		{"https://example.org/other/repo", ""},
		{"https://github.com/example/repo?key=hidden", ""},
		{"https://user@github.com/example/toolkit", ""},
		{"../local", ""},
	} {
		if got := registryInstallRef(tc.url); got != tc.want {
			t.Errorf("ref for %s = %s, want %s", tc.url, got, tc.want)
		}
	}
}
