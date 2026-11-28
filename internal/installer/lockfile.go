package installer

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/repository"
)

// LockRequest converts an ask.lock entry into a request that reproduces it
// exactly: same repository, path and commit, verified against the recorded
// content hash. Names are never re-resolved for v2 entries.
//
// Legacy (v1) entries recorded imprecise URLs (e.g. github.com/<repo-name>/
// <skill> for skills installed through a configured repository). They are
// re-resolved with local-only resolution, where configured repository names
// take precedence, and marked Force so the entry is upgraded in place.
func LockRequest(ctx context.Context, e config.LockEntry, r *repository.Resolver) (Request, error) {
	if err := config.ValidateSkillName(e.Name); err != nil {
		return Request{}, fmt.Errorf("ask.lock: %w", err)
	}
	if !e.Legacy() {
		src, err := repository.SourceFromRecord(kindOf(&e), e.URL, e.Path, e.Ref)
		if err != nil {
			return Request{}, fmt.Errorf("ask.lock entry %q: %w", e.Name, err)
		}
		return Request{Source: src, Name: e.Name, Commit: e.Commit, Integrity: e.Integrity, Input: e.Name}, nil
	}

	input, urlRef, err := legacyInput(e.URL)
	if err != nil {
		return Request{}, fmt.Errorf("ask.lock entry %q (legacy format): %w", e.Name, err)
	}
	rr := *r
	rr.AllowRemote = false
	src, err := rr.Resolve(ctx, input)
	if err != nil {
		return Request{}, fmt.Errorf("ask.lock entry %q (legacy format, %s): %w", e.Name, e.URL, err)
	}
	// The version is the recorded ref, else the one embedded in the URL
	// (e.g. .../tree/<ref>/skills/pdf).
	switch {
	case e.Ref != "":
		src.Ref = e.Ref
	case urlRef != "":
		src.Ref = urlRef
	}
	req := Request{Source: src, Name: e.Name, Input: e.Name, Force: true}
	switch {
	case git.IsFullSHA(strings.ToLower(src.Ref)):
		req.Source.Ref = strings.ToLower(src.Ref)
		req.Commit = req.Source.Ref // a full commit SHA is an exact pin
	case e.Commit != "" && src.Path == "":
		req.Commit = e.Commit // v1 recorded commits only for whole-repository installs
	}
	return req, nil
}

// legacyInput turns a v1 lock/config URL into resolver input (without a
// version) and returns the version embedded in the URL, if any (browser URLs
// such as https://github.com/o/r/tree/<ref>/path, or o/r/path@ref).
func legacyInput(raw string) (input, ref string, err error) {
	if raw == "" {
		return "", "", fmt.Errorf("no URL recorded")
	}
	if filepath.IsAbs(raw) {
		return raw, "", nil
	}
	spec, err := github.ParseSpec(raw)
	if err != nil {
		return "", "", err
	}
	ref, spec.Ref = spec.Ref, ""
	if spec.IsGitHub() {
		return spec.PolicyPath(), ref, nil
	}
	return spec.CloneURL(), ref, nil
}

// ConfigRequest builds a request from an ask.yaml skills_info record when no
// lock entry exists. Records with a canonical URL are used as-is; legacy
// records are re-resolved locally (never through remote registries).
func ConfigRequest(ctx context.Context, si config.SkillInfo, r *repository.Resolver) (Request, error) {
	if err := config.ValidateSkillName(si.Name); err != nil {
		return Request{}, fmt.Errorf("ask.yaml: %w", err)
	}
	rr := *r
	rr.AllowRemote = false
	if si.URL == "" {
		src, err := rr.Resolve(ctx, si.Name)
		if err != nil {
			return Request{}, fmt.Errorf("%s has no recorded source in ask.yaml and could not be found locally: %w", si.Name, err)
		}
		return Request{Source: src, Name: si.Name, Input: si.Name}, nil
	}
	if filepath.IsAbs(si.URL) {
		src, err := repository.SourceFromRecord(config.SourceLocal, si.URL, "", "")
		if err != nil {
			return Request{}, err
		}
		return Request{Source: src, Name: si.Name, Input: si.Name}, nil
	}
	if strings.HasSuffix(si.URL, ".git") || si.Path != "" {
		src, err := repository.SourceFromRecord(config.SourceGit, si.URL, si.Path, si.Ref)
		if err != nil {
			return Request{}, fmt.Errorf("ask.yaml entry %q: %w", si.Name, err)
		}
		return Request{Source: src, Name: si.Name, Input: si.Name}, nil
	}
	input, urlRef, err := legacyInput(si.URL)
	if err != nil {
		return Request{}, fmt.Errorf("ask.yaml entry %q: %w", si.Name, err)
	}
	src, err := rr.Resolve(ctx, input)
	if err != nil {
		return Request{}, fmt.Errorf("ask.yaml entry %q (%s): %w", si.Name, si.URL, err)
	}
	switch {
	case si.Ref != "":
		src.Ref = si.Ref
	case urlRef != "":
		src.Ref = urlRef
	}
	req := Request{Source: src, Name: si.Name, Input: si.Name}
	if git.IsFullSHA(strings.ToLower(src.Ref)) {
		req.Source.Ref = strings.ToLower(src.Ref)
		req.Commit = req.Source.Ref
	}
	return req, nil
}
