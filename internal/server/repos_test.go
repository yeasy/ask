package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeasy/ask/internal/config"
)

func TestGithubBrowseURL(t *testing.T) {
	tests := []struct {
		ref    string
		isFile bool
		want   string
	}{
		{"anthropics/skills", false, "https://github.com/anthropics/skills"},
		{"anthropics/skills/skills", false, "https://github.com/anthropics/skills/tree/HEAD/skills"},
		{"owner/repo/a/b@v1.2.0", false, "https://github.com/owner/repo/tree/v1.2.0/a/b"},
		{"yeasy/awesome-agent-skills/registry/index.json", true, "https://github.com/yeasy/awesome-agent-skills/blob/HEAD/registry/index.json"},
		{"https://github.com/o/r", false, ""},
		{"agent-skill OR topic:agent-skills", false, ""},
		{"owner/repo/../x", false, ""},
		{"single", false, ""},
	}
	for _, tt := range tests {
		if got := githubBrowseURL(tt.ref, tt.isFile); got != tt.want {
			t.Errorf("githubBrowseURL(%q, %v) = %q, want %q", tt.ref, tt.isFile, got, tt.want)
		}
	}
}

func TestHandleRepos_PathAndLastSynced(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	writeConfig(t, root, config.Config{
		Version: "1.2",
		Repos: []config.Repo{
			{Name: "anthropics", Type: "dir", URL: "anthropics/skills/skills"},
			{Name: "featured", Type: "registry", URL: "yeasy/awesome-agent-skills/registry/index.json"},
			{Name: "community", Type: "topic", URL: "agent-skill OR topic:agent-skills"},
		},
	})
	synced := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	index := `[{"name":"anthropics","url":"https://github.com/anthropics/skills","stars":7,"last_synced_at":"` + synced.Format(time.RFC3339) + `"}]`
	writeFile(t, filepath.Join(home, ".ask", "repos", "index.json"), index)

	s := newProjectServer(t, root)
	rr := getJSON(t, s.handleRepos, "/api/repos")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	var repos []RepoInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &repos); err != nil {
		t.Fatal(err)
	}
	byName := map[string]RepoInfo{}
	for _, r := range repos {
		byName[r.Name] = r
	}
	a := byName["anthropics"]
	if a.URL != "https://github.com/anthropics/skills/tree/HEAD/skills" || a.Stars != 7 || a.LastSynced == nil || !a.LastSynced.Equal(synced) {
		t.Errorf("anthropics = %+v", a)
	}
	if f := byName["featured"]; f.URL != "https://github.com/yeasy/awesome-agent-skills/blob/HEAD/registry/index.json" || f.LastSynced != nil {
		t.Errorf("featured = %+v", f)
	}
	if c := byName["community"]; c.URL != "agent-skill OR topic:agent-skills" {
		t.Errorf("community = %+v", c)
	}
}
