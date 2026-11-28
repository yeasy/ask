package skillhub

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewClient(t *testing.T) {
	c := NewClient()
	if c == nil {
		t.Fatal("NewClient returned nil")
	} else if c.HTTPClient == nil {
		t.Fatal("HTTPClient is nil")
	}
}

func TestSearch_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/search/quick") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		q := r.URL.Query().Get("q")
		if q == "" {
			t.Error("expected non-empty query parameter")
		}
		resp := searchResponse{
			Skills: []Skill{
				{ID: "1", Name: "browser-use", Slug: "browser-use", Description: "Browser automation"},
				{ID: "2", Name: "web-search", Slug: "web-search", Description: "Web search"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}

	skills, err := c.Search("browser")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(skills) != 2 {
		t.Fatalf("expected 2 skills, got %d", len(skills))
	}
	if skills[0].Name != "browser-use" {
		t.Errorf("expected first skill name 'browser-use', got %q", skills[0].Name)
	}
}

func TestSearch_EmptyQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		if q != "agent" {
			t.Errorf("expected default query 'agent' for empty input, got %q", q)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(searchResponse{Skills: []Skill{}})
	}))
	defer srv.Close()

	c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := c.Search("")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
}

func TestSearch_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := c.Search("test")
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected error to mention status 500, got: %v", err)
	}
}

func TestLookup_StructuredAPI(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		ctype    string
		wantURL  string
		wantHint string
		wantErr  bool
	}{
		{
			name:     "repo with path fragment",
			body:     `{"skill":{"name":"pdf","slug":"anthropics-skills-pdf","repo_url":"https://github.com/anthropics/skills#skills-pdf"}}`,
			wantURL:  "https://github.com/anthropics/skills",
			wantHint: "skills-pdf",
		},
		{
			name:    "repo root",
			body:    `{"skill":{"name":"tool","slug":"o-tool","repo_url":"https://github.com/o/tool.git"}}`,
			wantURL: "https://github.com/o/tool",
		},
		{name: "non-github host", body: `{"skill":{"slug":"x","repo_url":"https://evil.example/o/r"}}`, wantErr: true},
		{name: "credentials in URL", body: `{"skill":{"slug":"x","repo_url":"https://u:p@github.com/o/r"}}`, wantErr: true},
		{name: "deep path instead of repo", body: `{"skill":{"slug":"x","repo_url":"https://github.com/o/r/tree/main/x"}}`, wantErr: true},
		{name: "missing skill", body: `{}`, wantErr: true},
		{name: "html instead of json", body: `<a href="https://github.com/o/r">x</a>`, ctype: "text/html", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/skills/test-skill" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				ct := tt.ctype
				if ct == "" {
					ct = "application/json"
				}
				w.Header().Set("Content-Type", ct)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}
			d, err := c.Lookup("test-skill")
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error, got %+v", d)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lookup failed: %v", err)
			}
			if d.RepoURL != tt.wantURL || d.PathHint != tt.wantHint {
				t.Errorf("got (%q, %q), want (%q, %q)", d.RepoURL, d.PathHint, tt.wantURL, tt.wantHint)
			}
			if u, err := c.Resolve("test-skill"); err != nil || u != tt.wantURL {
				t.Errorf("Resolve = %q, %v", u, err)
			}
		})
	}
}

func TestFindByName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/skills/o-unique":
			_, _ = w.Write([]byte(`{"skill":{"name":"unique","slug":"o-unique","repo_url":"https://github.com/o/r#skills-unique"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/skills/"):
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/api/search/quick":
			switch r.URL.Query().Get("q") {
			case "unique":
				_, _ = w.Write([]byte(`{"skills":[{"name":"unique","slug":"o-unique","author":"o"},{"name":"unique-ish","slug":"z"}]}`))
			case "dup":
				_, _ = w.Write([]byte(`{"skills":[{"name":"dup","slug":"a-dup","author":"a"},{"name":"dup","slug":"b-dup","author":"b"}]}`))
			default:
				_, _ = w.Write([]byte(`{"skills":[]}`))
			}
		}
	}))
	defer srv.Close()
	c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}

	d, err := c.FindByName("unique")
	if err != nil || d.Slug != "o-unique" || d.PathHint != "skills-unique" {
		t.Fatalf("FindByName(unique) = %+v, %v", d, err)
	}
	if _, err := c.FindByName("dup"); err == nil || !strings.Contains(err.Error(), "a-dup") || !strings.Contains(err.Error(), "b-dup") {
		t.Fatalf("ambiguous names must list candidates, got %v", err)
	}
	if _, err := c.FindByName("typo-name"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestValidateResolvedURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{name: "valid GitHub URL", url: "https://github.com/owner/repo", wantErr: false},
		{name: "GitHub URL with extra path", url: "https://github.com/owner/repo/tree/main/path", wantErr: true},
		{name: "HTTP not HTTPS", url: "http://github.com/owner/repo", wantErr: true},
		{name: "not github.com", url: "https://evil.com/owner/repo", wantErr: true},
		{name: "no repo path", url: "https://github.com/owner", wantErr: true},
		{name: "empty path", url: "https://github.com/", wantErr: true},
		{name: "path traversal", url: "https://github.com/owner/../secret", wantErr: true},
		{name: "invalid URL", url: "://not-a-url", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateResolvedURL(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateResolvedURL(%q) error = %v, wantErr %v", tt.url, err, tt.wantErr)
			}
		})
	}
}

func TestResolve_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := &Client{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := c.Resolve("nonexistent")
	if err == nil {
		t.Fatal("expected error for 404 response")
	}
}
