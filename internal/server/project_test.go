package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"gopkg.in/yaml.v3"
)

// isolatedHome points HOME at a fresh directory so tests never touch the real
// ~/.ask, and returns its resolved path.
func isolatedHome(t *testing.T) string {
	t.Helper()
	home := realPath(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func mkdirAll(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	mkdirAll(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require privileges on Windows")
	}
	mkdirAll(t, filepath.Dir(link))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func writeConfig(t *testing.T, root string, cfg config.Config) {
	t.Helper()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "ask.yaml"), string(data))
}

func postJSON(t *testing.T, h http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h(rr, req)
	return rr
}

// jsonString returns s as a JSON string literal. Paths must be encoded rather
// than spliced into JSON: Windows paths contain backslashes.
func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func getJSON(t *testing.T, h http.HandlerFunc, path string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	h(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func newProjectServer(t *testing.T, root string) *Server {
	t.Helper()
	s := New(0, "test")
	if err := s.SetProjectRoot(root); err != nil {
		t.Fatal(err)
	}
	return s
}

// --- config update -------------------------------------------------------

func TestConfigUpdate_ValidatesBeforeMutating(t *testing.T) {
	home := isolatedHome(t)
	rootA := filepath.Join(home, "a")
	rootB := filepath.Join(home, "b")
	mkdirAll(t, rootA)
	mkdirAll(t, rootB)
	s := newProjectServer(t, rootA)

	rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"project_root":`+jsonString(rootB)+`,"agent":"bogus","enabled":true}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%s)", rr.Code, rr.Body.String())
	}
	if s.ProjectRoot() != rootA {
		t.Errorf("project root changed to %s despite invalid agent", s.ProjectRoot())
	}
	if _, err := os.Stat(filepath.Join(rootB, "ask.yaml")); !os.IsNotExist(err) {
		t.Error("ask.yaml must not be created in the new root on a failed update")
	}
	if g, err := config.LoadGlobalConfig(); err != nil || g.LastProjectRoot != "" {
		t.Errorf("LastProjectRoot persisted on a failed update: %+v %v", g, err)
	}
}

func TestConfigUpdate_SwitchRootDoesNotCreateConfig(t *testing.T) {
	home := isolatedHome(t)
	rootA := filepath.Join(home, "a")
	rootB := filepath.Join(home, "b")
	mkdirAll(t, rootA)
	mkdirAll(t, rootB)
	s := newProjectServer(t, rootA)

	rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"project_root":`+jsonString(rootB)+`}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	if s.ProjectRoot() != rootB {
		t.Errorf("project root = %s, want %s", s.ProjectRoot(), rootB)
	}
	if _, err := os.Stat(filepath.Join(rootB, "ask.yaml")); !os.IsNotExist(err) {
		t.Error("switching the project root must not create ask.yaml")
	}
	g, err := config.LoadGlobalConfig()
	if err != nil || g.LastProjectRoot != rootB {
		t.Errorf("LastProjectRoot = %q, want %q (err %v)", g.LastProjectRoot, rootB, err)
	}
	cwd, _ := os.Getwd()
	if cwd == rootB {
		t.Error("the server must not chdir")
	}
}

func TestConfigUpdate_RejectsOutsidePaths(t *testing.T) {
	home := isolatedHome(t)
	// A sibling temporary directory is outside both the (fake) home and the
	// project on every platform; "/etc" would be relative on Windows.
	outside := realPath(t.TempDir())
	s := newProjectServer(t, home)
	for _, body := range []string{
		`{"project_root":` + jsonString(outside) + `}`,
		`{"project_root":` + jsonString(filepath.Join(home, "missing")) + `}`,
		`{"skills_dir":` + jsonString(filepath.Join(outside, "skills")) + `}`,
	} {
		rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", body)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rr.Code)
		}
	}
	if s.ProjectRoot() != home {
		t.Errorf("project root changed to %s", s.ProjectRoot())
	}
}

func TestConfigUpdate_EnableAgentKeepsDefaultTarget(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	mkdirAll(t, root)
	s := newProjectServer(t, root)

	rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"agent":"claude","enabled":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	cfg, exists, err := loadProjectConfig(root)
	if err != nil || !exists {
		t.Fatalf("ask.yaml not written: exists=%v err=%v", exists, err)
	}
	targets := map[string]config.ToolTarget{}
	for _, tt := range cfg.ToolTargets {
		targets[tt.Name] = tt
	}
	if a, ok := targets["agent"]; !ok || !a.Enabled || a.SkillsDir != config.DefaultSkillsDir {
		t.Errorf("default .agents/skills target lost: %+v", cfg.ToolTargets)
	}
	if c, ok := targets["claude"]; !ok || !c.Enabled || c.SkillsDir != ".claude/skills" {
		t.Errorf("claude target not enabled: %+v", cfg.ToolTargets)
	}

	// The default target itself can be toggled by name.
	rr = postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"agent":"agent","enabled":false}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("toggling default target: status = %d (%s)", rr.Code, rr.Body.String())
	}
	cfg, _, _ = loadProjectConfig(root)
	if tgt := cfg.GetToolTargetByName("agent"); tgt == nil || tgt.Enabled {
		t.Errorf("agent target should be disabled: %+v", cfg.ToolTargets)
	}
}

func TestConfigReportsAllAgents(t *testing.T) {
	home := isolatedHome(t)
	s := newProjectServer(t, home)
	rr := getJSON(t, s.handleConfig, "/api/config")
	var info ConfigInfo
	if err := json.NewDecoder(rr.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Initialized {
		t.Error("initialized should be false without ask.yaml")
	}
	if info.ProjectRoot != home {
		t.Errorf("project_root = %s, want %s", info.ProjectRoot, home)
	}
	if info.ProjectRootDisplay != "~" {
		t.Errorf("project_root_display = %q, want ~ (the project is the home directory)", info.ProjectRootDisplay)
	}
	// One entry per skills directory: every supported agent plus the shared
	// store, with agents that read the store folded into its entry.
	dirs := map[string]bool{config.DefaultSkillsDir: true}
	for _, n := range config.GetSupportedAgentNames() {
		dirs[config.SupportedAgents[config.AgentType(n)].ProjectDir] = true
	}
	if len(info.AgentTargets) != len(dirs) {
		t.Errorf("agent_targets has %d entries, want %d (one per directory)", len(info.AgentTargets), len(dirs))
	}
	seen := map[string]bool{}
	for _, a := range info.AgentTargets {
		if seen[a.SkillsDir] {
			t.Errorf("directory %s listed twice", a.SkillsDir)
		}
		seen[a.SkillsDir] = true
		if a.DisplayName == "" {
			t.Errorf("%s has no display name", a.Name)
		}
	}
	store := info.AgentTargets[0]
	if store.Name != config.StoreTargetName || store.DisplayName != config.StoreDisplayName {
		t.Errorf("first entry = %+v, want the project store", store)
	}
	if !containsString(store.SharedWith, config.DisplayName("amp")) {
		t.Errorf("store shared_with = %v, want Amp", store.SharedWith)
	}
	if info.StoreTarget != config.StoreTargetName || info.DisplayNames["copilot"] != config.DisplayName("copilot") {
		t.Errorf("store_target = %q, display_names[copilot] = %q", info.StoreTarget, info.DisplayNames["copilot"])
	}
}

// --- symlinked skills ------------------------------------------------------

// setupLinkedProject creates a project where the installer has put "foo" in
// the central store and linked it into .claude/skills.
func setupLinkedProject(t *testing.T, enableCentral bool) (home, root string) {
	home = isolatedHome(t)
	root = filepath.Join(home, "proj")
	writeFile(t, filepath.Join(root, ".agents/skills/foo/SKILL.md"), "---\nname: foo\ndescription: Foo skill\nversion: 1.2.0\n---\n# Foo\n")
	writeFile(t, filepath.Join(root, ".agents/skills/foo/docs/guide.md"), "guide")
	symlink(t, "../../.agents/skills/foo", filepath.Join(root, ".claude/skills/foo"))

	// A symlink escaping every skills root must be ignored.
	outside := filepath.Join(home, "elsewhere/evil")
	writeFile(t, filepath.Join(outside, "SKILL.md"), "# evil")
	symlink(t, outside, filepath.Join(root, ".claude/skills/evil"))

	writeConfig(t, root, config.Config{
		Version: "1.2",
		ToolTargets: []config.ToolTarget{
			{Name: "agent", SkillsDir: ".agents/skills", Enabled: enableCentral},
			{Name: "claude", SkillsDir: ".claude/skills", Enabled: true},
		},
	})
	return home, root
}

func TestSkills_SymlinkedAgentDirs(t *testing.T) {
	_, root := setupLinkedProject(t, true)
	s := newProjectServer(t, root)

	rr := getJSON(t, s.handleSkills, "/api/skills")
	var skills []SkillInfo
	if err := json.NewDecoder(rr.Body).Decode(&skills); err != nil {
		t.Fatal(err)
	}
	var foo *SkillInfo
	for i := range skills {
		switch skills[i].Name {
		case "foo":
			foo = &skills[i]
		case "evil":
			t.Error("symlink escaping the skills roots must not be listed")
		}
	}
	if foo == nil {
		t.Fatalf("foo not listed: %+v", skills)
	}
	if strings.Join(foo.Agents, ",") != "agent,claude" {
		t.Errorf("foo agents = %v, want [agent claude] (symlinked agent dirs count)", foo.Agents)
	}
	if foo.Version != "1.2.0" || foo.Description != "Foo skill" {
		t.Errorf("metadata not read through the symlink: %+v", foo)
	}
}

func TestSkillReadmeAndFiles_ThroughSymlink(t *testing.T) {
	// Only the symlinked agent dir is enabled; this used to return 403.
	_, root := setupLinkedProject(t, false)
	s := newProjectServer(t, root)

	rr := getJSON(t, s.handleSkillReadme, "/api/skills/readme?name=foo")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "# Foo") {
		t.Fatalf("readme: status %d body %s", rr.Code, rr.Body.String())
	}
	rr = getJSON(t, s.handleSkillFiles, "/api/skills/files?skill=foo")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "guide.md") {
		t.Fatalf("tree: status %d body %s", rr.Code, rr.Body.String())
	}
	rr = getJSON(t, s.handleSkillFiles, "/api/skills/files?skill=foo&mode=content&path=docs/guide.md")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "guide") {
		t.Fatalf("content: status %d body %s", rr.Code, rr.Body.String())
	}
	rr = getJSON(t, s.handleSkillReadme, "/api/skills/readme?name=evil")
	if rr.Code != http.StatusNotFound {
		t.Errorf("escaping symlink skill: status %d, want 404", rr.Code)
	}
}

func TestSkillFiles_IntermediateSymlinkEscape(t *testing.T) {
	home, root := setupLinkedProject(t, true)
	secretDir := filepath.Join(home, "secrets")
	writeFile(t, filepath.Join(secretDir, "token.txt"), "s3cr3t")
	symlink(t, secretDir, filepath.Join(root, ".agents/skills/foo/sub"))
	// A link that stays inside the skill is fine.
	symlink(t, "docs", filepath.Join(root, ".agents/skills/foo/alias"))
	s := newProjectServer(t, root)

	for _, p := range []string{"sub/token.txt", "../../../secrets/token.txt", "/etc/passwd", "sub"} {
		rr := getJSON(t, s.handleSkillFiles, "/api/skills/files?skill=foo&mode=content&path="+p)
		if rr.Code == http.StatusOK || strings.Contains(rr.Body.String(), "s3cr3t") {
			t.Errorf("path %q escaped the skill: %d %s", p, rr.Code, rr.Body.String())
		}
	}
	rr := getJSON(t, s.handleSkillFiles, "/api/skills/files?skill=foo&mode=content&path=alias/guide.md")
	if rr.Code != http.StatusOK {
		t.Errorf("in-skill symlink: status %d (%s)", rr.Code, rr.Body.String())
	}
}

// --- path containment ------------------------------------------------------

func TestSanitizeAndRestrictPath_NonexistentBehindSymlink(t *testing.T) {
	home := isolatedHome(t)
	base := filepath.Join(home, "proj")
	mkdirAll(t, base)
	outside := realPath(t.TempDir()) // not under HOME or base
	symlink(t, outside, filepath.Join(base, "link"))

	if _, err := sanitizeAndRestrictPath(filepath.Join(base, "link", "new", "file"), base); err == nil {
		t.Error("a not-yet-existing path behind an escaping symlink must be rejected")
	}
	if _, err := sanitizeAndRestrictPath("link/new", base); err == nil {
		t.Error("relative path behind an escaping symlink must be rejected")
	}
	got, err := sanitizeAndRestrictPath("sub/new", base)
	if err != nil || got != filepath.Join(base, "sub", "new") {
		t.Errorf("relative path inside base = %q, %v", got, err)
	}
	if got, err := sanitizeAndRestrictPath("~/x", base); err != nil || got != filepath.Join(home, "x") {
		t.Errorf("~ expansion = %q, %v", got, err)
	}
}

// --- ordering ------------------------------------------------------------

func TestSkills_DeterministicOrder(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	names := []string{"zeta", "Alpha", "mike", "bravo", "echo", "delta"}
	for _, n := range names {
		writeFile(t, filepath.Join(root, ".agents/skills", n, "SKILL.md"), "# "+n)
	}
	s := newProjectServer(t, root)

	var first []string
	for i := 0; i < 5; i++ {
		var skills []SkillInfo
		if err := json.NewDecoder(getJSON(t, s.handleSkills, "/api/skills").Body).Decode(&skills); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, sk := range skills {
			got = append(got, sk.Name)
		}
		if i == 0 {
			first = got
			want := "Alpha,bravo,delta,echo,mike,zeta"
			if strings.Join(got, ",") != want {
				t.Errorf("order = %v, want %s", got, want)
			}
		} else if strings.Join(got, ",") != strings.Join(first, ",") {
			t.Fatalf("order changed between calls: %v vs %v", first, got)
		}
	}
}

// --- search --------------------------------------------------------------

type remoteCall struct {
	repos   []string
	keyword string
}

func stubRemote(t *testing.T, results []SearchResult, warnings []string) *[]remoteCall {
	t.Helper()
	calls := &[]remoteCall{}
	orig := remoteSearch
	remoteSearch = func(_ context.Context, repos []config.Repo, keyword string) ([]SearchResult, []string) {
		var names []string
		for _, r := range repos {
			names = append(names, r.Name)
		}
		*calls = append(*calls, remoteCall{repos: names, keyword: keyword})
		return results, warnings
	}
	t.Cleanup(func() { remoteSearch = orig })
	return calls
}

func searchServer(t *testing.T) *Server {
	home := isolatedHome(t)
	s := newProjectServer(t, home)
	reposDir := filepath.Join(home, ".ask", "repos")
	s.index.load = func() ([]cache.SkillEntry, map[string]cache.RepoInfo, error) {
		return []cache.SkillEntry{
			{Name: "pdf", Description: "PDF tools", Path: filepath.Join(reposDir, "anthropics", "skills", "pdf"), RepoName: "anthropics"},
			{Name: "docx", Description: "Word documents", Path: filepath.Join(reposDir, "anthropics", "skills", "docx"), RepoName: "anthropics"},
			{Name: "pdf-extra", Description: "More PDF", Path: filepath.Join(reposDir, "vercel", "pdf-extra"), RepoName: "vercel"},
		}, map[string]cache.RepoInfo{
			"anthropics": {Name: "anthropics", URL: "https://github.com/anthropics/skills", Stars: 42},
		}, nil
	}
	return s
}

func decodeSearch(t *testing.T, rr *httptest.ResponseRecorder) SearchResponse {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	var resp SearchResponse
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestSearch_RepoFilterAppliesToLocalResults(t *testing.T) {
	s := searchServer(t)
	calls := stubRemote(t, []SearchResult{{Name: "remote"}}, nil)

	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?q=pdf&repo=anthropics"))
	if resp.Source != "local" || len(resp.Results) != 1 || resp.Results[0].Name != "pdf" {
		t.Fatalf("results = %+v", resp)
	}
	r := resp.Results[0]
	if r.Install != "anthropics/skills/skills/pdf" || r.URL != "https://github.com/anthropics/skills/tree/HEAD/skills/pdf" || r.Stars != 42 {
		t.Errorf("unexpected local result metadata: %+v", r)
	}
	if len(*calls) != 0 {
		t.Error("remote search must not run when the local cache has matches")
	}
}

func TestSearch_FallsBackToRemoteWithFilter(t *testing.T) {
	s := searchServer(t)
	calls := stubRemote(t, []SearchResult{{Name: "remote-hit", RepoName: "openai", Source: "remote"}}, nil)

	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?q=zzz&repo=openai"))
	if resp.Source != "remote" || len(resp.Results) != 1 {
		t.Fatalf("results = %+v", resp)
	}
	if len(*calls) != 1 || strings.Join((*calls)[0].repos, ",") != "openai" || (*calls)[0].keyword != "zzz" {
		t.Errorf("remote calls = %+v; want only the filtered repo from cfg.Repos", *calls)
	}
}

func TestSearch_ConfiguredCacheUsesProjectAliases(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "project")
	cfg := config.Config{Version: "1.2", Repos: []config.Repo{{Name: "acme/tools", Type: "dir", URL: "acme/tools/skills"}}}
	writeConfig(t, root, cfg)
	dir := filepath.Join(home, ".ask", "repos")
	for _, p := range []string{"acme-tools/skills/pdf", "acme-tools/other/sample", "removed/unrelated"} {
		writeFile(t, filepath.Join(dir, p, "SKILL.md"), "# Skill")
	}
	s := newProjectServer(t, root)
	calls := stubRemote(t, nil, nil)
	for _, suffix := range []string{"", "?repo=acme%2Ftools"} {
		resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search"+suffix))
		if resp.Source != "local" || len(resp.Results) != 1 || resp.Results[0].RepoName != "acme/tools" ||
			resp.Results[0].Name != "pdf" || resp.Results[0].Install != "" || len(*calls) != 0 {
			t.Fatalf("a configured source should be searchable even without index.json: %+v, calls=%v", resp, *calls)
		}
	}
	// A reused snapshot must not retain the source after it is removed.
	cfg.Repos = nil
	writeConfig(t, root, cfg)
	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?repo=acme%2Ftools"))
	if len(resp.Results) != 0 || len(*calls) != 0 {
		t.Fatalf("removed source still searched: %+v, calls=%v", resp, *calls)
	}
}

func TestSearch_RemoteFailureIsAWarningNotAnError(t *testing.T) {
	s := searchServer(t)
	stubRemote(t, nil, []string{"featured: network unreachable"})

	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?q=zzz"))
	if len(resp.Results) != 0 || len(resp.Warnings) != 1 {
		t.Errorf("resp = %+v; want empty results with a warning", resp)
	}
	if resp.Results == nil {
		t.Error("results must be an empty array, not null")
	}
}

func TestSearch_OfflineSkipsRemote(t *testing.T) {
	s := searchServer(t)
	calls := stubRemote(t, []SearchResult{{Name: "remote"}}, nil)
	config.SetOffline(true)
	t.Cleanup(func() { config.SetOffline(false) })

	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?q=zzz"))
	if len(*calls) != 0 || len(resp.Results) != 0 || len(resp.Warnings) == 0 {
		t.Errorf("offline: calls=%v resp=%+v", *calls, resp)
	}
}

func TestLocalIndexCachesAndInvalidates(t *testing.T) {
	loads := 0
	li := &localIndex{load: func() ([]cache.SkillEntry, map[string]cache.RepoInfo, error) {
		loads++
		return []cache.SkillEntry{{Name: "x"}}, nil, nil
	}}
	for i := 0; i < 3; i++ {
		if _, _, err := li.snapshot(); err != nil {
			t.Fatal(err)
		}
	}
	if loads != 1 {
		t.Errorf("loads = %d, want 1 (cached)", loads)
	}
	li.invalidate()
	_, _, _ = li.snapshot()
	if loads != 2 {
		t.Errorf("loads = %d after invalidate, want 2", loads)
	}
}

// --- misc handlers ---------------------------------------------------------

func TestSkillImport_RejectsRename(t *testing.T) {
	home := isolatedHome(t)
	s := newProjectServer(t, home)
	rr := postJSON(t, s.handleSkillImport, "/api/skills/import", `{"src_path":`+jsonString(home)+`,"name":"renamed"}`)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "not supported") {
		t.Errorf("status = %d body = %s; want 400 explaining rename is unsupported", rr.Code, rr.Body.String())
	}
}

func TestCacheClear_ClearsAllCaches(t *testing.T) {
	home := isolatedHome(t)
	s := newProjectServer(t, home)
	apiEntry := filepath.Join(home, ".ask", "cache", "abc.json")
	index := filepath.Join(home, ".ask", "repos", "index.json")
	clone := filepath.Join(home, ".ask", "repos", "anthropics", "SKILL.md")
	writeFile(t, apiEntry, "{}")
	writeFile(t, index, "[]")
	writeFile(t, clone, "# keep")
	loads := 0
	s.index.load = func() ([]cache.SkillEntry, map[string]cache.RepoInfo, error) { loads++; return nil, nil, nil }
	_, _, _ = s.index.snapshot()

	rr := postJSON(t, s.handleCacheClear, "/api/cache/clear", `{}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	for _, p := range []string{apiEntry, index} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s was not cleared", p)
		}
	}
	if _, err := os.Stat(clone); err != nil {
		t.Error("synced repository clones must be kept")
	}
	_, _, _ = s.index.snapshot()
	if loads != 2 {
		t.Error("in-memory index was not invalidated")
	}
}

func TestRunCLI_SurvivesClientDisconnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	orig := askExecutable
	askExecutable = func() (string, error) { return "/bin/sh", nil }
	t.Cleanup(func() { askExecutable = orig })

	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the browser went away before the operation finished
	req := httptest.NewRequest(http.MethodPost, "/api/skills/install", nil).WithContext(ctx)

	out, err := runCLI(req, dir, "-c", "sleep 0.2; pwd; echo finished")
	if err != nil {
		t.Fatalf("subprocess was canceled with the request: %v", err)
	}
	if !strings.Contains(out, "finished") || !strings.Contains(out, filepath.Base(dir)) {
		t.Errorf("output = %q; want it to finish in the project root", out)
	}

	_, err = runCLI(req, dir, "-c", "echo 'fatal: token ghp_"+"abcdefghijklmnopqrstuvwxyz0123 rejected' >&2; exit 3")
	var ce *cliError
	if err == nil || !errors.As(err, &ce) {
		t.Fatalf("expected cliError, got %v", err)
	}
	if strings.Contains(ce.Detail, "ghp_") || !strings.Contains(ce.Detail, "rejected") {
		t.Errorf("detail = %q; want a redacted summary", ce.Detail)
	}
}

func TestWriteCLIErrorIncludesDetail(t *testing.T) {
	rr := httptest.NewRecorder()
	writeCLIError(rr, "Failed to install x", &cliError{Err: os.ErrInvalid, Detail: "repository not found"})
	var body map[string]string
	if err := json.NewDecoder(bytes.NewReader(rr.Body.Bytes())).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if rr.Code != http.StatusInternalServerError || body["error"] != "Failed to install x" || body["detail"] != "repository not found" {
		t.Errorf("got %d %v", rr.Code, body)
	}
}

func TestLocalSearchResult_OwnerRepoCacheName(t *testing.T) {
	reposDir := t.TempDir()
	e := cache.SkillEntry{
		Name:     "pdf",
		RepoName: "anthropics/skills",
		Path:     filepath.Join(reposDir, cache.RepoDirName("anthropics/skills"), "skills", "pdf"),
	}
	r := localSearchResult(e, cache.RepoInfo{URL: "https://github.com/anthropics/skills"}, reposDir)
	if r.Install != "anthropics/skills/skills/pdf" {
		t.Errorf("Install = %q, want anthropics/skills/skills/pdf", r.Install)
	}
	if r.URL != "https://github.com/anthropics/skills/tree/HEAD/skills/pdf" {
		t.Errorf("URL = %q", r.URL)
	}
}

func TestLockBrowseURL(t *testing.T) {
	cases := []struct {
		e    config.LockEntry
		want string
	}{
		{config.LockEntry{URL: "https://github.com/o/r.git", Path: "skills/pdf", Commit: "abc"}, "https://github.com/o/r/tree/abc/skills/pdf"},
		{config.LockEntry{URL: "https://github.com/o/r.git", Path: "skills/pdf", Ref: "v1"}, "https://github.com/o/r/tree/v1/skills/pdf"},
		{config.LockEntry{URL: "https://github.com/o/r.git", Path: "x"}, "https://github.com/o/r/tree/HEAD/x"},
		{config.LockEntry{URL: "https://github.com/o/r"}, "https://github.com/o/r"},
		{config.LockEntry{URL: "/tmp/x", Source: config.SourceLocal}, ""},
	}
	for _, c := range cases {
		if got := lockBrowseURL(c.e); got != c.want {
			t.Errorf("lockBrowseURL(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestSkillInstall_RegistryConfirmation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the ask executable")
	}
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(home, "fake-ask")
	// A stand-in for `ask skill install --json`: the outcome is reported in
	// the JSON document on stdout; stderr carries the human text.
	writeFile(t, script, `#!/bin/sh
json=no
for a in "$@"; do
  if [ "$a" = "--json" ]; then json=yes; fi
done
if [ "$json" != yes ]; then echo "--json missing" >&2; exit 2; fi
for a in "$@"; do
  if [ "$a" = "--yes" ]; then
    echo '{"schema_version":"1","ok":true,"skills":[{"name":"pdf","status":"installed","message":"Installed pdf","grade":"C","warnings":["W1","W2","W3","W4"]}],"summary":{"installed":1}}'
    exit 0
  fi
done
echo '✗ pdf: human text is not parsed' >&2
echo '{"schema_version":"1","ok":false,"skills":[{"input":"pdf","name":"pdf","status":"failed","code":"confirmation_required","message":"\"pdf\" was resolved via a remote registry (skillhub) to o/r/pdf; re-run with --yes to confirm, or install it by explicit source: ask install o/r/pdf"}],"summary":{"failed":1}}'
exit 1
`)
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := askExecutable
	askExecutable = func() (string, error) { return script, nil }
	t.Cleanup(func() { askExecutable = orig })
	s := newProjectServer(t, root)

	rr := postJSON(t, s.handleSkillInstall, "/api/skills/install", `{"name":"pdf"}`)
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d (%s), want 409", rr.Code, rr.Body.String())
	}
	var body map[string]string
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "confirmation_required" || !strings.Contains(body["detail"], "o/r/pdf") || strings.Contains(body["detail"], "--yes") ||
		!strings.HasPrefix(body["detail"], `"pdf" was resolved`) {
		t.Errorf("body = %v", body)
	}

	rr = postJSON(t, s.handleSkillInstall, "/api/skills/install", `{"name":"pdf","confirm":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("confirmed install: status = %d (%s)", rr.Code, rr.Body.String())
	}
	var done struct {
		Name     string   `json:"name"`
		Outcome  string   `json:"outcome"`
		Warnings []string `json:"warnings"`
		More     int      `json:"more_warnings"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &done); err != nil || done.Name != "pdf" || done.Outcome != "installed" {
		t.Errorf("missing resolved install outcome: %s", rr.Body.String())
	}
	if len(done.Warnings) != 3 || done.More != 1 {
		t.Errorf("warnings = %q and %d more, want three and one more", done.Warnings, done.More)
	}
}

func TestDetectedAgentVisibleWithoutSavingDefaults(t *testing.T) {
	root := isolatedHome(t)
	s := newProjectServer(t, root)
	writeFile(t, filepath.Join(root, ".codex/skills/demo/SKILL.md"), "# Demo")
	var cfg ConfigInfo
	if err := json.Unmarshal(getJSON(t, s.handleConfig, "/api/config").Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	var detected bool
	for _, target := range cfg.AgentTargets {
		if target.Name == "codex" {
			detected = target.Enabled && !target.Configured
		}
	}
	if !detected {
		t.Error("Codex should be detected but not explicitly configured")
	}
	var skills []SkillInfo
	if err := json.Unmarshal(getJSON(t, s.handleSkills, "/api/skills").Body.Bytes(), &skills); err != nil {
		t.Fatal(err)
	}
	if len(skills) != 1 || !containsString(skills[0].Agents, "codex") {
		t.Errorf("skills = %+v, want demo available to Codex", skills)
	}
	rr := postJSON(t, s.handleConfigUpdate, "/api/config/update", `{"agent":"claude","enabled":true}`)
	if rr.Code != http.StatusOK {
		t.Fatal(rr.Body.String())
	}
	saved, err := config.LoadConfigFrom(root)
	if err != nil || saved.GetToolTargetByName("codex") != nil {
		t.Errorf("detected agents must not be persisted on unrelated edits: %v, %v", saved, err)
	}
}

func TestSearchOrdersByRelevanceBeforeStars(t *testing.T) {
	s := searchServer(t)
	stubRemote(t, []SearchResult{
		{Name: "convert", Description: "handles csv", Stars: 200},
		{Name: "to-csv", Stars: 100}, {Name: "csv-merge", Stars: 3},
		{Name: "CSV", Stars: 1}, {Name: "csv-tools", Stars: 9},
	}, nil)
	resp := decodeSearch(t, getJSON(t, s.handleSkillSearch, "/api/skills/search?q=csv"))
	var names []string
	for _, item := range resp.Results {
		names = append(names, item.Name)
	}
	if got := strings.Join(names, ","); got != "CSV,csv-tools,csv-merge,to-csv,convert" {
		t.Errorf("unexpected order: %s", got)
	}
}

func TestLocalSearchRootSkill(t *testing.T) {
	dir := t.TempDir()
	item := localSearchResult(cache.SkillEntry{Name: "demo", RepoName: "demo", Path: filepath.Join(dir, "demo")}, cache.RepoInfo{URL: "https://github.com/org/demo.git"}, dir)
	if item.Install != "https://github.com/org/demo/tree/HEAD" || item.URL != "https://github.com/org/demo" {
		t.Errorf("root skill must not have a trailing dot segment: %+v", item)
	}
}
