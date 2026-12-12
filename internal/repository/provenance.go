package repository

import (
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/filesystem"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
)

// Provenance describes the recorded origin of one installed skill. Verified
// compares files to the local lock, not to a remote or a trusted signature.
type Provenance struct {
	SourceKind   string `json:"source_kind"`
	SourceRecord string `json:"source_record,omitempty"`
	Source       string `json:"source,omitempty"`
	SourceURL    string `json:"source_url,omitempty"`
	Ref          string `json:"ref,omitempty"`
	Commit       string `json:"commit,omitempty"`
	Integrity    string `json:"integrity,omitempty"`
	Verified     string `json:"verified"`
}

// PublicSource strips credentials and URL parameters from old or hand-edited records.
func PublicSource(raw string) string {
	if !strings.Contains(raw, "://") && !strings.HasPrefix(raw, "//") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return ""
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
	return u.String()
}

// InspectSource reads local records only. A manifest can identify a declared
// source but never supplies an integrity check or an exact installed revision.
func InspectSource(dir, name string, lock *config.LockFile, cfg *config.Config, global bool) Provenance {
	p := Provenance{SourceKind: "unknown", Verified: "unknown"}
	var e *config.LockEntry
	if lock != nil {
		e = lock.GetEntry(name)
	}
	if e != nil {
		p.SourceRecord = config.LockFileName
		p.compare(dir, e.Integrity)
	} else if cfg != nil {
		if si := cfg.GetSkillInfo(name); si != nil && si.URL != "" {
			e = &config.LockEntry{URL: si.URL, Path: si.Path, Ref: si.Ref}
			p.SourceRecord = config.ConfigFileName
			if global {
				p.SourceRecord = config.GlobalConfigFileName
			}
		}
	}
	if e == nil || e.URL == "" {
		return p
	}
	kind := e.Source
	if kind == "" && filepath.IsAbs(e.URL) {
		kind = config.SourceLocal
	}
	src, err := SourceFromRecord(kind, PublicSource(e.URL), e.Path, e.Ref)
	if err != nil {
		return p
	}
	p.SourceKind, p.Source = src.Kind, src.URL
	if src.IsLocal() {
		return p
	}
	if src.Path != "" {
		p.Source = strings.TrimSuffix(src.URL, ".git") + "/" + src.Path
	}
	if git.ValidateRef(src.Ref) == nil {
		p.Ref = src.Ref
	}
	if commit := strings.ToLower(e.Commit); git.IsFullSHA(commit) {
		p.Commit = commit
		// Legacy URLs can refer to a repository alias rather than its owner.
		if !e.Legacy() && src.Host == github.DefaultHost {
			u := url.URL{Scheme: "https", Host: src.Host, Path: path.Join("/", src.Owner, src.Repo, "blob", commit, src.Path, "SKILL.md")}
			p.SourceURL = u.String()
		}
	}
	return p
}

// compare keeps the status unknown for unreadable directories, malformed
// hashes and unsupported algorithms. HashDir skips symlinks, even at its root.
func (p *Provenance) compare(dir, want string) {
	hash, ok := strings.CutPrefix(want, filesystem.HashPrefix)
	if !ok || len(hash) != base64.StdEncoding.EncodedLen(sha256.Size) {
		return
	}
	digest, err := base64.StdEncoding.Strict().DecodeString(hash)
	if err != nil || len(digest) != sha256.Size {
		return
	}
	p.Integrity = want
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	got, err := filesystem.HashDir(dir)
	if err != nil {
		return
	}
	p.Verified = "modified"
	if got == want {
		p.Verified = "ok"
	}
}
