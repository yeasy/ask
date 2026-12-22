package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/skill"
)

// newLinkProject creates a project with a skill "foo" in the central store
// and the agent, claude and cursor targets enabled.
func newLinkProject(t *testing.T) (root string, s *Server) {
	t.Helper()
	home := isolatedHome(t)
	root = filepath.Join(home, "proj")
	writeConfig(t, root, config.Config{
		Version: "1.2",
		ToolTargets: []config.ToolTarget{
			{Name: "agent", SkillsDir: ".agents/skills", Enabled: true},
			{Name: "claude", SkillsDir: ".claude/skills", Enabled: true},
			{Name: "cursor", SkillsDir: ".cursor/skills", Enabled: true},
			{Name: "trae", SkillsDir: ".trae/skills", Enabled: true},
			{Name: "codex", SkillsDir: ".codex/skills", Enabled: false},
		},
	})
	writeFile(t, filepath.Join(root, ".agents/skills/foo/SKILL.md"), "---\nname: foo\ndescription: Foo\n---\n# Foo\n")
	return root, newProjectServer(t, root)
}

func decodeBody(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rr.Body.String(), err)
	}
	return body
}

func TestSkillLink_LinksStoreCopyWithoutNetwork(t *testing.T) {
	root, s := newLinkProject(t)
	// The ask executable must never be run for a link.
	orig := askExecutable
	askExecutable = func() (string, error) { t.Fatal("link must not run the CLI"); return "", nil }
	t.Cleanup(func() { askExecutable = orig })

	rr := postJSON(t, s.handleSkillLink, "/api/skills/link", `{"name":"foo","agent":"claude"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	if body := decodeBody(t, rr); body["linked"] != true {
		t.Errorf("body = %v; want linked=true", body)
	}
	dest := filepath.Join(root, ".claude/skills/foo")
	if !skill.FindSkillMD(dest) {
		t.Fatal("skill not available in the claude directory")
	}
	if runtime.GOOS != "windows" && !isSymlink(dest) {
		t.Error("expected a symlink to the store copy")
	}

	// The skill now shows up for claude.
	cfg, _, _ := loadProjectConfig(root)
	for _, info := range collectSkills(root, cfg) {
		if info.Name == "foo" && !containsString(info.Agents, "claude") {
			t.Errorf("agents = %v; want claude", info.Agents)
		}
	}

	// Idempotent.
	rr = postJSON(t, s.handleSkillLink, "/api/skills/link", `{"name":"foo","agent":"claude"}`)
	if runtime.GOOS != "windows" {
		if rr.Code != http.StatusOK || decodeBody(t, rr)["linked"] != false {
			t.Errorf("second link: status %d (%s)", rr.Code, rr.Body.String())
		}
	}

	// The central store itself is the "agent" target.
	rr = postJSON(t, s.handleSkillLink, "/api/skills/link", `{"name":"foo","agent":"agent"}`)
	if rr.Code != http.StatusOK || decodeBody(t, rr)["linked"] != false {
		t.Errorf("link into the store: status %d (%s)", rr.Code, rr.Body.String())
	}
}

func TestSkillLink_RefusesForeignDestination(t *testing.T) {
	root, s := newLinkProject(t)
	mine := filepath.Join(root, ".trae/skills/foo/notes.md")
	writeFile(t, mine, "my own skill")

	rr := postJSON(t, s.handleSkillLink, "/api/skills/link", `{"name":"foo","agent":"trae"}`)
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d (%s), want 409", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), ".trae/skills/foo") {
		t.Errorf("error should name the conflicting path: %s", rr.Body.String())
	}
	if data, err := os.ReadFile(mine); err != nil || string(data) != "my own skill" {
		t.Error("existing files must be left alone")
	}
}

func TestSkillLink_StoreReadersNeedNoLink(t *testing.T) {
	root, s := newLinkProject(t)
	writeFile(t, filepath.Join(root, ".cursor/skills/mine/SKILL.md"), "# Mine")
	rr := postJSON(t, s.handleSkillLink, "/api/skills/link", `{"name":"foo","agent":"cursor"}`)
	if rr.Code != http.StatusOK || decodeBody(t, rr)["linked"] != false || skill.FindSkillMD(filepath.Join(root, ".cursor/skills/foo")) {
		t.Errorf("status %d (%s), want no link", rr.Code, rr.Body.String())
	}
	cfg, _, _ := loadProjectConfig(root)
	got := map[string][]string{}
	for _, info := range collectSkills(root, cfg) {
		got[info.Name] = info.Agents
	}
	// Skills in the agent's own directory stay visible.
	if !containsString(got["foo"], "cursor") || containsString(got["foo"], "codex") || containsString(got["foo"], "claude") || !containsString(got["mine"], "cursor") {
		t.Errorf("agents = %v", got)
	}
	for _, a := range agentTargets(cfg, cfg.ProjectTargets(root)) {
		if want := a.Name != "agent" && a.Name != "claude" && config.SupportedAgents[config.AgentType(a.Name)].ReadsShared; a.ReadsStore != want {
			t.Errorf("%s: reads_store = %v", a.Name, a.ReadsStore)
		}
	}
}

func TestSkillLink_Validation(t *testing.T) {
	_, s := newLinkProject(t)
	tests := []struct {
		body     string
		want     int
		wantCode string
	}{
		{`{"name":"missing","agent":"claude"}`, http.StatusNotFound, "not_installed"},
		{`{"name":"foo","agent":"codex"}`, http.StatusBadRequest, ""},      // known but disabled
		{`{"name":"foo","agent":"nonsense"}`, http.StatusBadRequest, ""},   // unknown agent
		{`{"name":"foo","agent":""}`, http.StatusBadRequest, ""},           // no agent
		{`{"name":"../foo","agent":"claude"}`, http.StatusBadRequest, ""},  // traversal
		{`{"name":"a/b","agent":"claude"}`, http.StatusBadRequest, ""},     // not one segment
		{`{"name":".hidden","agent":"claude"}`, http.StatusBadRequest, ""}, // hidden
		{`{"name":"-rf","agent":"claude"}`, http.StatusBadRequest, ""},     // flag-like
		{`{"name":"foo;rm","agent":"claude"}`, http.StatusBadRequest, ""},  // metacharacters
		{`not json`, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		rr := postJSON(t, s.handleSkillLink, "/api/skills/link", tt.body)
		if rr.Code != tt.want {
			t.Errorf("%s: status = %d (%s), want %d", tt.body, rr.Code, rr.Body.String(), tt.want)
			continue
		}
		if tt.wantCode != "" && decodeBody(t, rr)["code"] != tt.wantCode {
			t.Errorf("%s: body %s, want code %s", tt.body, rr.Body.String(), tt.wantCode)
		}
	}

	rr := getJSON(t, s.handleSkillLink, "/api/skills/link")
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", rr.Code)
	}
}

func TestSkillUninstall_NotInstalled(t *testing.T) {
	_, s := newLinkProject(t)
	orig := askExecutable
	askExecutable = func() (string, error) { t.Fatal("must not run the CLI for an unknown skill"); return "", nil }
	t.Cleanup(func() { askExecutable = orig })

	rr := postJSON(t, s.handleSkillUninstall, "/api/skills/uninstall", `{"name":"nope"}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d (%s), want 404", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "nope is not installed") {
		t.Errorf("body = %s", rr.Body.String())
	}
}

func TestIsSkillInstalled(t *testing.T) {
	root, _ := newLinkProject(t)
	cfg, _, _ := loadProjectConfig(root)
	if !isSkillInstalled(root, cfg, "foo") {
		t.Error("skill in the central store must count as installed")
	}
	cfg.SkillsInfo = append(cfg.SkillsInfo, config.SkillInfo{Name: "recorded"})
	if !isSkillInstalled(root, cfg, "recorded") {
		t.Error("skill recorded in ask.yaml must count as installed")
	}
	if isSkillInstalled(root, cfg, "nope") {
		t.Error("unknown skill reported as installed")
	}
}

func TestLinkOnlyInReviewedProjectAndAgentDirectory(t *testing.T) {
	root, s := newLinkProject(t)
	for _, scope := range []struct {
		root, dir string
		want      int
	}{
		{t.TempDir(), ".claude/skills", http.StatusConflict},
		{root, ".cursor/skills", http.StatusConflict},
		{root, ".claude/skills", http.StatusOK},
	} {
		body, err := json.Marshal(map[string]string{"agent": "claude", "name": "foo", "project_root": scope.root, "skills_dir": scope.dir})
		if err != nil {
			t.Fatal(err)
		}
		res := postJSON(t, s.handleSkillLink, "/api/skills/link", string(body))
		if res.Code != scope.want || skill.FindSkillMD(filepath.Join(root, ".claude/skills/foo")) != (scope.want == http.StatusOK) {
			t.Fatalf("unexpected link status for %+v: %d %s", scope, res.Code, res.Body.String())
		}
	}
}
