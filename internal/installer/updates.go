package installer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/repository"
	"golang.org/x/sync/errgroup"
)

// remoteCheckConcurrency bounds parallel ls-remote calls.
const remoteCheckConcurrency = 8

// UpdateInfo describes the remote state of one locked skill.
type UpdateInfo struct {
	Entry  config.LockEntry
	Source repository.Source
	Kind   git.RefKind

	// Wanted is the commit the locked ref resolves to now (branch/default
	// head, or the tag's current commit).
	Wanted string
	// Latest is the newest semver tag (empty if the repository has none).
	Latest       string
	LatestCommit string
	// LatestRelation says, for commit pins, how Latest relates to the
	// pinned commit. Only a tag whose commit descends from the pin is newer.
	LatestRelation TagRelation
	// RelationErr is why LatestRelation is TagRelationUnknown.
	RelationErr error

	Err error
}

// TagRelation is how a tag relates to a pinned commit.
type TagRelation int

// Tag relations for commit pins.
const (
	TagRelationNone     TagRelation = iota // not a commit pin, or no semver tag
	TagRelationSame                        // the tag points at the pinned commit
	TagRelationNewer                       // the tag's commit descends from the pin
	TagRelationNotNewer                    // the tag is older or on another line of history
	TagRelationUnknown                     // ancestry could not be determined
)

// TagMoved reports a tag that now points at a different commit than the one
// installed — a red flag worth surfacing, never auto-applied.
func (u UpdateInfo) TagMoved() bool {
	return u.Kind == git.RefTag && u.Wanted != "" && u.Entry.Commit != "" && !strings.EqualFold(u.Wanted, u.Entry.Commit)
}

// Target returns the ref and commit an update would move to, and whether an
// update is available. Branch and default-branch installs follow the branch
// head. Tag and commit pins stay put unless latest is set, in which case they
// move to the newest semver tag if it is newer: for a tag pin, a higher
// semver; for a commit pin, a tag whose commit descends from the pinned
// commit (never an older tag, one on another line of history, or one whose
// ancestry could not be verified).
func (u UpdateInfo) Target(latest bool) (ref, commit string, ok bool) {
	if u.Err != nil || u.Entry.IsLocal() {
		return "", "", false
	}
	switch u.Kind {
	case git.RefDefault, git.RefBranch:
		if u.Wanted != "" && !strings.EqualFold(u.Wanted, u.Entry.Commit) {
			return u.Entry.Ref, u.Wanted, true
		}
	case git.RefTag:
		if latest && u.Latest != "" && SemverLess(u.Entry.Ref, u.Latest) {
			return u.Latest, u.LatestCommit, true
		}
	case git.RefCommit:
		if latest && u.Latest != "" && u.LatestRelation == TagRelationNewer {
			return u.Latest, u.LatestCommit, true
		}
	}
	return "", "", false
}

// CheckUpdates queries the remotes of the given lock entries in parallel.
func CheckUpdates(ctx context.Context, entries []config.LockEntry, r *repository.Resolver) []UpdateInfo {
	infos := make([]UpdateInfo, len(entries))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(remoteCheckConcurrency)
	hist := &historyCache{}
	for i, e := range entries {
		infos[i].Entry = e
		if e.IsLocal() {
			continue
		}
		g.Go(func() error {
			infos[i] = checkOne(gctx, e, r, hist)
			return nil
		})
	}
	_ = g.Wait()
	return infos
}

// tagContains is git.TagContains; a variable so tests can count calls.
var tagContains = git.TagContains

// historyCache memoizes ancestry checks within one CheckUpdates run, so
// several skills pinned to the same commit of one repository (installed
// together) fetch that repository's history once.
type historyCache struct {
	mu sync.Mutex
	m  map[string]*historyResult
}

type historyResult struct {
	once     sync.Once
	contains bool
	err      error
}

func (h *historyCache) tagContains(ctx context.Context, url, tag, commit string, creds *git.Credentials) (bool, error) {
	key := url + "\x00" + tag + "\x00" + strings.ToLower(commit)
	h.mu.Lock()
	if h.m == nil {
		h.m = make(map[string]*historyResult)
	}
	res, ok := h.m[key]
	if !ok {
		res = &historyResult{}
		h.m[key] = res
	}
	h.mu.Unlock()
	res.once.Do(func() {
		cctx, cancel := context.WithTimeout(ctx, git.RemoteTimeout)
		defer cancel()
		res.contains, res.err = tagContains(cctx, url, tag, commit, creds)
	})
	return res.contains, res.err
}

// commitRelation classifies the newest tag against a pinned commit.
func commitRelation(ctx context.Context, info *UpdateInfo, pinned string, creds *git.Credentials, hist *historyCache) {
	switch {
	case info.Latest == "":
		info.LatestRelation = TagRelationNone
	case strings.EqualFold(info.LatestCommit, pinned):
		info.LatestRelation = TagRelationSame
	default:
		contains, err := hist.tagContains(ctx, info.Source.URL, info.Latest, pinned, creds)
		switch {
		case err != nil:
			info.LatestRelation, info.RelationErr = TagRelationUnknown, err
		case contains:
			info.LatestRelation = TagRelationNewer
		default:
			info.LatestRelation = TagRelationNotNewer
		}
	}
}

func checkOne(ctx context.Context, e config.LockEntry, r *repository.Resolver, hist *historyCache) UpdateInfo {
	info := UpdateInfo{Entry: e}
	req, err := LockRequest(ctx, e, r)
	if err != nil {
		info.Err = err
		return info
	}
	info.Source = req.Source

	cctx, cancel := context.WithTimeout(ctx, git.RemoteTimeout)
	defer cancel()
	var creds *git.Credentials
	if req.Source.Private {
		creds = req.Source.Credentials()
	}
	refs, err := git.RemoteRefs(cctx, req.Source.URL, creds)
	if err != nil && creds == nil && git.IsAuthError(err) {
		if c := req.Source.Credentials(); c != nil {
			creds = c // also used for the history fetch below
			refs, err = git.RemoteRefs(cctx, req.Source.URL, c)
		}
	}
	if err != nil {
		info.Err = err
		return info
	}

	ref := req.Source.Ref
	info.Kind = git.ClassifyRef(ref, refs)
	tags := git.Tags(refs)
	switch info.Kind {
	case git.RefDefault:
		info.Wanted = refs["HEAD"]
	case git.RefBranch:
		info.Wanted = refs["refs/heads/"+ref]
	case git.RefTag:
		info.Wanted = tags[ref]
	case git.RefCommit:
		info.Wanted = ref
	default:
		info.Err = fmt.Errorf("version %q no longer exists in %s", ref, req.Source.Display())
	}
	info.Latest = LatestSemverTag(tags)
	if info.Latest != "" {
		info.LatestCommit = tags[info.Latest]
	}
	if info.Kind == git.RefCommit {
		pinned := e.Commit
		if pinned == "" {
			pinned = ref
		}
		commitRelation(ctx, &info, pinned, creds, hist)
	}
	return info
}

// semver is a parsed MAJOR.MINOR.PATCH[-PRERELEASE] version.
type semver struct {
	nums [3]int
	pre  string
}

func parseSemver(s string) (semver, bool) {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var v semver
	core := s
	if i := strings.IndexByte(s, '-'); i >= 0 {
		core, v.pre = s[:i], s[i+1:]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semver{}, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" {
			return semver{}, false
		}
		v.nums[i] = n
	}
	return v, true
}

func (a semver) less(b semver) bool {
	for i := 0; i < 3; i++ {
		if a.nums[i] != b.nums[i] {
			return a.nums[i] < b.nums[i]
		}
	}
	if a.pre == b.pre {
		return false
	}
	if a.pre == "" {
		return false // release > prerelease
	}
	if b.pre == "" {
		return true
	}
	return a.pre < b.pre
}

// SemverLess reports whether version a sorts before b. Non-semver values
// never compare as less.
func SemverLess(a, b string) bool {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	return okA && okB && va.less(vb)
}

// LatestSemverTag returns the highest non-prerelease semver tag name.
func LatestSemverTag(tags map[string]string) string {
	best := ""
	var bestV semver
	for name := range tags {
		v, ok := parseSemver(name)
		if !ok || v.pre != "" {
			continue
		}
		if best == "" || bestV.less(v) || (!v.less(bestV) && name < best) {
			best, bestV = name, v
		}
	}
	return best
}
