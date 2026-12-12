package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectGuide(t *testing.T) {
	home := isolatedHome(t)
	root := filepath.Join(home, "project")
	s := New(0, "test")
	const url = "/api/project/guide?lang=zh"
	const original = "# Private text\r\nLeave this alone."
	guide := filepath.Join(root, "AGENTS.md")
	writeFile(t, filepath.Join(root, "Makefile"), "test:\n\t@echo never-run\n")
	if err := s.SetProjectRoot(root); err != nil {
		t.Fatal(err)
	}
	preview := func() guidePreview {
		t.Helper()
		rr := getJSON(t, s.handleGuide, url)
		var p guidePreview
		if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &p) != nil || strings.Contains(rr.Body.String(), "Private text") {
			t.Fatalf("unsafe or invalid report: %s", rr.Body)
		}
		return p
	}
	apply := func(p guidePreview, want int) {
		t.Helper()
		rr := postJSON(t, s.handleGuide, url, `{"revision":`+jsonString(p.Revision)+`}`)
		if rr.Code != want {
			t.Fatalf("apply got %d, want %d: %s", rr.Code, want, rr.Body)
		}
	}
	first := preview()
	if first.Exists || !strings.Contains(first.Markdown, "make test") || first.Revision == "" {
		t.Fatalf("unexpected preview: %+v", first)
	}
	if _, err := os.Stat(guide); !os.IsNotExist(err) {
		t.Fatal("preview created a file")
	}
	writeFile(t, guide, original)
	apply(first, http.StatusConflict)
	existing := preview()
	writeFile(t, guide, original+" changed")
	apply(existing, http.StatusConflict)
	apply(preview(), http.StatusOK)
	apply(existing, http.StatusConflict)
	content, err := os.ReadFile(guide)
	if err != nil || !strings.HasPrefix(string(content), original+" changed\r\n\r\n") || strings.Count(string(content), "make test") != 1 || preview().Markdown != "" {
		t.Fatalf("unexpected result: %q, %v", content, err)
	}
	other := filepath.Join(home, "other")
	writeFile(t, filepath.Join(other, "Makefile"), "test:\n\t@echo never-run\n")
	if err := s.SetProjectRoot(other); err != nil {
		t.Fatal(err)
	}
	apply(first, http.StatusConflict)
	apply(preview(), http.StatusOK)
	if b, err := os.ReadFile(filepath.Join(other, "AGENTS.md")); err != nil || string(b) != first.Markdown {
		t.Fatalf("create = %q, %v", b, err)
	}
}

func TestProjectGuideRefusesSymlink(t *testing.T) {
	root := t.TempDir()
	s := New(0, "test")
	if err := s.SetProjectRoot(root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/sample\n")
	path := "/api/project/guide"
	rr := getJSON(t, s.handleGuide, path)
	var p guidePreview
	if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "external")
	writeFile(t, external, "unchanged")
	symlink(t, external, filepath.Join(root, "AGENTS.md"))
	rr = postJSON(t, s.handleGuide, path, `{"revision":`+jsonString(p.Revision)+`}`)
	b, err := os.ReadFile(external)
	if rr.Code == 200 || err != nil || string(b) != "unchanged" {
		t.Fatal("unexpected write through a link")
	}
}

func TestGuideSelection(t *testing.T) {
	root := t.TempDir()
	s := New(0, "test")
	if err := s.SetProjectRoot(root); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "AGENTS.md"), "shared")
	writeFile(t, filepath.Join(root, "CLAUDE.md"), "agent")
	writeFile(t, filepath.Join(root, "Makefile"), "test:\n")
	const path = "/api/project/guide?target="
	for _, bad := range []string{"../AGENTS.md", "README.md", "GEMINI.md"} {
		if got := getJSON(t, s.handleGuide, path+bad); got.Code != http.StatusBadRequest {
			t.Errorf("unexpected access to %s: %s", bad, got.Body)
		}
	}
	rr := getJSON(t, s.handleGuide, path+"CLAUDE.md")
	var p guidePreview
	if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil || p.Target != "CLAUDE.md" || len(p.Guides) != 2 || p.Revision == "" {
		t.Fatalf("preview: %s", rr.Body)
	}
	body := `{"revision":` + jsonString(p.Revision) + `,"markdown":"unreviewed"}`
	if got := postJSON(t, s.handleGuide, path+"AGENTS.md", body); got.Code != http.StatusConflict {
		t.Fatal("accepted a preview of another file")
	}
	if got := postJSON(t, s.handleGuide, path+"CLAUDE.md", body); got.Code != 200 {
		t.Fatal(got.Body)
	}
	for name, want := range map[string]string{"AGENTS.md": "shared", "CLAUDE.md": "agent\n\n" + p.Markdown} {
		if b, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(b) != want {
			t.Errorf("unexpected change in %s: %q", name, b)
		}
	}
}
