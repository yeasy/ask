package cache

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/git/gittest"
)

func TestCloneOrPull_CloneUpdateAndRecover(t *testing.T) {
	remote := gittest.New(t)
	remote.Skill("skills/pdf", "pdf", "pdf things")
	remote.Commit("one")

	rc, err := NewReposCacheAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := rc.CloneOrPull(ctx, remote.URL(), "acme/skills"); err != nil {
		t.Fatalf("clone: %v", err)
	}
	if !rc.HasRepo("acme/skills") {
		t.Fatal("repo should be cached")
	}
	if got := rc.GetCachedRepos(); len(got) != 1 || got[0] != "acme-skills" {
		t.Fatalf("internal temp/lock dirs must not be listed: %v", got)
	}

	// Upstream adds a skill: a shallow cache must still update (pull --ff-only would refuse).
	remote.Skill("skills/docx", "docx", "docs")
	remote.Commit("two")
	if err := rc.CloneOrPull(ctx, remote.URL(), "acme/skills"); err != nil {
		t.Fatalf("update: %v", err)
	}
	skills, _ := rc.ListSkills("acme/skills")
	if len(skills) != 2 {
		t.Fatalf("expected 2 skills after update, got %d", len(skills))
	}

	// A corrupt cache entry (e.g. interrupted by an old version) is re-cloned.
	repoPath := rc.RepoPath("acme/skills")
	if err := os.RemoveAll(filepath.Join(repoPath, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := rc.CloneOrPull(ctx, remote.URL(), "acme/skills"); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		t.Fatal("corrupt cache was not re-cloned")
	}
}

func TestCloneOrPull_FailedCloneLeavesNothing(t *testing.T) {
	remote := gittest.New(t) // enables file:// URLs
	base := t.TempDir()
	rc, _ := NewReposCacheAt(base)
	err := rc.CloneOrPull(context.Background(), remote.URL()+"-missing", "ghost")
	if err == nil {
		t.Fatal("expected clone failure")
	}
	if rc.HasRepo("ghost") {
		t.Fatal("a failed clone must not leave a cache entry")
	}
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temporary clone left behind: %s", e.Name())
		}
	}
}

func TestCloneOrPull_ConcurrentCallsAreSerialized(t *testing.T) {
	remote := gittest.New(t)
	remote.Skill("s", "s", "d")
	remote.Commit("one")
	rc, _ := NewReposCacheAt(t.TempDir())
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- rc.CloneOrPull(context.Background(), remote.URL(), "r")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent sync failed: %v", err)
		}
	}
	if skills, _ := rc.ListSkills("r"); len(skills) != 1 {
		t.Fatalf("cache inconsistent after concurrent syncs: %v", skills)
	}
}

func TestCloneOrPull_ChecksOutOnlySkillFiles(t *testing.T) {
	remote := gittest.New(t)
	remote.Skill("skills/pdf", "pdf", "pdf things")
	remote.Write("skills/pdf/scripts/run.py", "print()")
	remote.Write("skills/lower/skill.md", "# lower")
	remote.Write("app/main.go", "package main")
	remote.Commit("one")
	rc, err := NewReposCacheAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// A full checkout, as made by older releases, is replaced on refresh.
	repoPath := rc.RepoPath("r")
	if _, err := git.Fetch(ctx, git.FetchOptions{URL: remote.URL(), Dest: repoPath}); err != nil {
		t.Fatal(err)
	}
	for i, step := range []string{"replace full checkout", "refresh"} {
		if i == 1 {
			remote.Skill("skills/docx", "docx", "docs")
			remote.Write("app/more.go", "package main")
			remote.Commit("two")
		}
		if err := rc.CloneOrPull(ctx, remote.URL(), "r"); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		for _, p := range []string{"app", "skills/pdf/scripts"} {
			if _, err := os.Stat(filepath.Join(repoPath, p)); !os.IsNotExist(err) {
				t.Errorf("%s: %s should not be checked out (%v)", step, p, err)
			}
		}
		if skills, err := rc.ListSkills("r"); err != nil || len(skills) != 2+i {
			t.Errorf("%s: skills = %v, %v", step, skills, err)
		}
	}
}
