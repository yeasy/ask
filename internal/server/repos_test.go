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

// TestHandleStats_SyncedReposMatchesRepositoriesPage pins the dashboard's
// "Synced repos" to the Repositories page: it counts configured cloned
// repositories whose index entry has a last-sync time — not cache folders
// (a leftover clone of a removed repo, or a clone never recorded as synced,
// does not count) and never live registries/searches.
func TestHandleStats_SyncedReposMatchesRepositoriesPage(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	writeConfig(t, root, config.Config{
		Version: "1.2",
		Repos: []config.Repo{
			{Name: "anthropics", Type: "dir", URL: "anthropics/skills/skills"},
			{Name: "owner/slashed", Type: "dir", URL: "owner/slashed"},
			{Name: "never", Type: "dir", URL: "owner/never"},
			{Name: "featured", Type: "registry", URL: "yeasy/awesome-agent-skills/registry/index.json"},
			{Name: "community", Type: "topic", URL: "agent-skill OR topic:agent-skills"},
		},
	})
	synced := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339)
	reposDir := filepath.Join(home, ".ask", "repos")
	// A leftover clone of a repo that is no longer configured, and a clone
	// of "never" with no recorded sync: neither counts.
	mkdirAll(t, filepath.Join(reposDir, "removed"))
	mkdirAll(t, filepath.Join(reposDir, "never"))
	writeFile(t, filepath.Join(reposDir, "index.json"), `[
		{"name":"anthropics","last_synced_at":"`+synced+`"},
		{"name":"owner-slashed","last_synced_at":"`+synced+`"},
		{"name":"never","last_synced_at":"0001-01-01T00:00:00Z"},
		{"name":"removed","last_synced_at":"`+synced+`"},
		{"name":"featured","last_synced_at":"`+synced+`"}
	]`)

	s := newProjectServer(t, root)
	rr := getJSON(t, s.handleStats, "/api/stats")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rr.Code, rr.Body.String())
	}
	var stats StatsInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	// (ConfiguredRepos also includes the built-in default sources.)
	if stats.SyncedRepos != 2 {
		t.Errorf("stats = %+v, want 2 synced", stats)
	}

	// The Repositories page shows a "Last synced" time for exactly the
	// cloned repositories the dashboard counts.
	rr = getJSON(t, s.handleRepos, "/api/repos")
	var repos []RepoInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &repos); err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, r := range repos {
		if r.LastSynced != nil && !isLiveRepo(r.Type) {
			shown++
		}
	}
	if shown != stats.SyncedRepos {
		t.Errorf("Repositories page shows %d synced, dashboard says %d", shown, stats.SyncedRepos)
	}
}

func TestHandleStats_NoIndexMeansNothingSynced(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "proj")
	writeConfig(t, root, config.Config{
		Version: "1.2",
		Repos:   []config.Repo{{Name: "anthropics", Type: "dir", URL: "anthropics/skills"}},
	})
	// A cloned folder alone (no index entry) is not a recorded sync.
	mkdirAll(t, filepath.Join(home, ".ask", "repos", "anthropics"))
	s := newProjectServer(t, root)
	rr := getJSON(t, s.handleStats, "/api/stats")
	var stats StatsInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.SyncedRepos != 0 {
		t.Errorf("synced_repos = %d, want 0", stats.SyncedRepos)
	}
}
