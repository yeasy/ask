package installer

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/skill"
)

// trialAge is how long an unused trial copy is kept.
const trialAge = 7 * 24 * time.Hour

// Fetch puts the skill of req under root without installing it and returns
// its directory. It applies the same source policy and trust gate as an
// install, on the exact files it returns. A local skill is used in place.
func Fetch(req Request, root string, opts InstallOptions) (*Result, string, error) {
	ctx := opts.ctx()
	p := &plan{opts: opts}
	if err := p.authorize(&req, "Use"); err != nil {
		return nil, "", err
	}
	co, err := p.checkout(ctx, req.Source, req.Commit, []string{req.Source.Path})
	if err != nil {
		return nil, "", err
	}
	defer co.cleanup()
	srcDir, err := co.locate(ctx, req.Source)
	if err != nil {
		return nil, "", err
	}
	name := p.nameFor(req)
	if meta, err := skill.ParseSkillMD(srcDir); err == nil && meta != nil {
		name = cmp.Or(sanitizeSkillName(meta.Name), name)
	}
	if err := config.ValidateSkillName(name); err != nil {
		return nil, "", withCode(CodeInvalidName, err)
	}
	res := &Result{Name: name, Source: req.Source, Commit: co.commit}

	if req.Source.IsLocal() {
		gate, err := p.trustGate(name, srcDir)
		res.Grade, res.Score, res.Warnings = gate.grade, gate.score, gate.warnings
		return res, srcDir, err
	}

	removeOldTrials(root)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, "", fmt.Errorf("create %s: %w", root, err)
	}
	tmp, err := os.MkdirTemp(root, ".new-*")
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	stage := filepath.Join(tmp, name)
	if err := filesystem.CopyDir(srcDir, stage); err != nil {
		return nil, "", fmt.Errorf("copy %s: %w", req.Source.Display(), err)
	}
	if res.Integrity, err = filesystem.HashDir(stage); err != nil {
		return nil, "", err
	}
	gate, err := p.trustGate(name, stage)
	if err != nil {
		return nil, "", err
	}
	res.Grade, res.Score, res.Warnings = gate.grade, gate.score, gate.warnings

	// One directory per version; the same content is kept, so that an agent
	// still using it is not disturbed.
	parent := filepath.Join(root, name+"-"+shortSHA(co.commit))
	dest := filepath.Join(parent, name)
	if h, err := filesystem.HashDir(dest); err != nil || h != res.Integrity {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return nil, "", err
		}
		swap, err := filesystem.SwapDir(stage, dest)
		if err != nil {
			return nil, "", err
		}
		_ = swap.Commit()
	}
	now := time.Now()
	_ = os.Chtimes(parent, now, now)
	return res, dest, nil
}

// removeOldTrials deletes trial copies that were not used for trialAge.
func removeOldTrials(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && e.IsDir() && time.Since(info.ModTime()) > trialAge {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}
