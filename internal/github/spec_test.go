package github

import "testing"

func TestParseSpec(t *testing.T) {
	tests := []struct {
		in      string
		want    Spec
		wantErr bool
	}{
		{in: "owner/repo", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "owner/repo/skills/pdf", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "skills/pdf"}},
		{in: "owner/repo@v1.2.0", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Ref: "v1.2.0"}},
		{in: "owner/repo/skills/pdf@main", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "skills/pdf", Ref: "main"}},
		{in: "owner/repo/skills/.curated/pdf", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "skills/.curated/pdf"}},
		{in: "https://github.com/owner/repo", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "https://github.com/owner/repo.git", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "https://github.com/owner/repo/", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "https://www.github.com/Owner/Repo", want: Spec{Host: "github.com", Owner: "Owner", Repo: "Repo"}},
		{in: "http://github.com/owner/repo", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "https://github.com/owner/repo/tree/main/skills/pdf", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "skills/pdf", Ref: "main"}},
		{in: "https://github.com/owner/repo/tree/v1.0.0", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Ref: "v1.0.0"}},
		{in: "https://github.com/owner/repo/blob/main/skills/pdf/SKILL.md", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "skills/pdf", Ref: "main"}},
		{in: "https://github.com/owner/repo.git/tree/main/x", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "x", Ref: "main"}},
		{in: "https://github.com/owner/repo@v2", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Ref: "v2"}},
		// Legacy v1 lock URLs embedded the skill path after owner/repo.
		{in: "https://github.com/anthropics/skills/skills/pdf", want: Spec{Host: "github.com", Owner: "anthropics", Repo: "skills", Subdir: "skills/pdf"}},
		{in: "github.com/owner/repo/sub", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo", Subdir: "sub"}},
		{in: "git@github.com:owner/repo.git", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "ssh://git@github.com/owner/repo.git", want: Spec{Host: "github.com", Owner: "owner", Repo: "repo"}},
		{in: "https://gitlab.com/group/sub/repo.git", want: Spec{Host: "gitlab.com", Owner: "group/sub", Repo: "repo"}},
		{in: "https://gitlab.com/group/repo@v1", want: Spec{Host: "gitlab.com", Owner: "group", Repo: "repo", Ref: "v1"}},
		// Names that start with "git" are ordinary owners/repos.
		{in: "github-user/git-commit", want: Spec{Host: "github.com", Owner: "github-user", Repo: "git-commit"}},

		{in: "", wantErr: true},
		{in: "single", wantErr: true},
		{in: "owner/", wantErr: true},
		{in: "owner//repo", wantErr: true},
		{in: "owner/repo/../../etc", wantErr: true},
		{in: "owner/repo/a/./b", wantErr: true},
		{in: "owner/repo/.git/config", wantErr: true},
		{in: "owner/repo@", wantErr: true},
		{in: "owner/repo@-x", wantErr: true},
		{in: "owner/repo@a..b", wantErr: true},
		{in: "https://user:tok@github.com/owner/repo", wantErr: true},
		{in: "http://gitlab.com/owner/repo", wantErr: true},
		{in: "ftp://github.com/owner/repo", wantErr: true},
		{in: "file:///etc/passwd", wantErr: true},
		{in: "-owner/repo", wantErr: true},
		{in: "own er/repo", wantErr: true},
		{in: "https://github.com/owner/repo/tree/main@v1", wantErr: true},
		{in: "https://github.com/owner", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseSpec(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseSpec(%q) = %+v, want error", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSpec(%q) error: %v", tt.in, err)
			}
			if got != tt.want {
				t.Fatalf("ParseSpec(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSpecRendering(t *testing.T) {
	s := Spec{Host: "github.com", Owner: "anthropics", Repo: "skills", Subdir: "skills/pdf", Ref: "v1"}
	if got := s.CloneURL(); got != "https://github.com/anthropics/skills.git" {
		t.Errorf("CloneURL = %s", got)
	}
	if got := s.String(); got != "anthropics/skills/skills/pdf@v1" {
		t.Errorf("String = %s", got)
	}
	if got := s.PolicyPath(); got != "anthropics/skills/skills/pdf" {
		t.Errorf("PolicyPath = %s", got)
	}
	if got := s.Name(); got != "pdf" {
		t.Errorf("Name = %s", got)
	}
	if NormalizeRepoURL("https://github.com/Anthropics/Skills.git") != NormalizeRepoURL("anthropics/skills") {
		t.Error("NormalizeRepoURL should be case- and form-insensitive")
	}
	gl := Spec{Host: "gitlab.com", Owner: "g/s", Repo: "r"}
	if gl.PolicyPath() != "gitlab.com/g/s/r" || gl.CloneURL() != "https://gitlab.com/g/s/r.git" {
		t.Errorf("non-GitHub rendering wrong: %s %s", gl.PolicyPath(), gl.CloneURL())
	}
}
