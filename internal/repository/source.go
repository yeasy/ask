package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/yeasy/ask/internal/cache"
	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/git"
	"github.com/yeasy/ask/internal/github"
	"github.com/yeasy/ask/internal/skill"
	"github.com/yeasy/ask/internal/skillhub"
	"github.com/yeasy/ask/internal/ui"
)

// cacheStaleAfter is the age after which a cached repository is refreshed
// before it is used to resolve a skill name.
const cacheStaleAfter = 24 * time.Hour

// maxSourceLength bounds user-supplied source strings.
const maxSourceLength = 512

// Source is a fully resolved skill source: exactly which repository, which
// directory inside it and which version to install. It is what ask.yaml and
// ask.lock record, and it never depends on how the user spelled the input.
type Source struct {
	Kind  string // config.SourceGit or config.SourceLocal
	URL   string // canonical clone URL (git) or absolute directory (local)
	Host  string // git host (git sources)
	Owner string
	Repo  string
	Path  string // directory of the skill inside the repository ("" = root)
	Ref   string // tag, branch or commit ("" = default branch)
	Name  string // default skill name (last path segment or repo name)

	Private bool   // authenticate from the first request
	Origin  string // how the input was resolved, for messages
	Remote  bool   // resolved through a remote registry; needs user confirmation
}

// IsLocal reports whether the source is a local directory.
func (s Source) IsLocal() bool { return s.Kind == config.SourceLocal }

// Display renders the source for humans, e.g.
// "github.com/anthropics/skills/skills/pdf@v1.0.0".
func (s Source) Display() string {
	if s.IsLocal() {
		return s.URL
	}
	out := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s.URL, "https://"), "file://"), ".git")
	if s.Path != "" {
		out += "/" + s.Path
	}
	if s.Ref != "" {
		out += "@" + s.Ref
	}
	return out
}

// PolicyPath is the string matched against enterprise allowed_sources:
// "owner/repo[/path]" for github.com, "host/owner/repo[/path]" otherwise.
func (s Source) PolicyPath() string {
	if s.IsLocal() {
		return s.URL
	}
	spec := github.Spec{Host: s.Host, Owner: s.Owner, Repo: s.Repo, Subdir: s.Path}
	return spec.PolicyPath()
}

// RepoKey identifies the repository independent of spelling and case.
func (s Source) RepoKey() string {
	if s.IsLocal() || s.Host == "" {
		return strings.TrimSuffix(s.URL, ".git")
	}
	return strings.ToLower(s.Host + "/" + s.Owner + "/" + s.Repo)
}

// SameLocation reports whether two sources refer to the same skill directory
// in the same repository (versions are not compared).
func (s Source) SameLocation(o Source) bool {
	return s.Kind == o.Kind && s.RepoKey() == o.RepoKey() && strings.Trim(s.Path, "/") == strings.Trim(o.Path, "/")
}

// Credentials returns credentials for the source's host, or nil.
func (s Source) Credentials() *git.Credentials {
	if s.IsLocal() || s.Host == "" || strings.HasPrefix(s.URL, "file://") {
		return nil
	}
	return github.CredentialsFor(s.Host)
}

// fromSpec converts a parsed spec into a Source.
func fromSpec(spec github.Spec) Source {
	return Source{
		Kind:  config.SourceGit,
		URL:   spec.CloneURL(),
		Host:  spec.Host,
		Owner: spec.Owner,
		Repo:  spec.Repo,
		Path:  spec.Subdir,
		Ref:   spec.Ref,
		Name:  spec.Name(),
	}
}

// SourceFromRecord rebuilds a Source from what ask.lock / ask.yaml recorded
// (canonical URL, path and ref) without any name resolution.
func SourceFromRecord(kind, rawURL, subdir, ref string) (Source, error) {
	if kind == config.SourceLocal {
		if !filepath.IsAbs(rawURL) {
			return Source{}, fmt.Errorf("local source %q is not an absolute path", rawURL)
		}
		return Source{Kind: config.SourceLocal, URL: rawURL, Name: filepath.Base(rawURL)}, nil
	}
	if strings.HasPrefix(strings.ToLower(rawURL), "file://") {
		if !git.LocalURLsAllowed() {
			return Source{}, fmt.Errorf("unsupported repository URL %q: only https:// URLs are allowed", rawURL)
		}
		if err := git.ValidateSubdir(subdir); err != nil {
			return Source{}, err
		}
		name := strings.TrimSuffix(path.Base(rawURL), ".git")
		if subdir != "" {
			name = path.Base(subdir)
		}
		return Source{Kind: config.SourceGit, URL: rawURL, Path: subdir, Ref: ref, Name: name}, nil
	}
	spec, err := github.ParseSpec(rawURL)
	if err != nil {
		return Source{}, err
	}
	if subdir != "" {
		if spec.Subdir != "" {
			return Source{}, fmt.Errorf("source %q has both an embedded path and path %q", rawURL, subdir)
		}
		if err := git.ValidateSubdir(subdir); err != nil {
			return Source{}, err
		}
		spec.Subdir = subdir
	}
	if ref != "" {
		spec.Ref = ref
	}
	return fromSpec(spec), nil
}

// SourceInRepo builds the source for the skill at rel (slash-separated,
// relative to the repository root; "" = root) inside the repository spec,
// on spec's host. Ref and Subdir of spec are ignored.
func SourceInRepo(spec github.Spec, rel string) (Source, error) {
	rel = strings.Trim(rel, "/")
	if err := git.ValidateSubdir(rel); err != nil {
		return Source{}, err
	}
	spec.Subdir, spec.Ref = rel, ""
	return fromSpec(spec), nil
}

// RepoSpec parses a configured "dir" repository (url "owner/repo[/base]" or an
// https URL) into a spec whose Subdir is the base path skills live under. For
// repositories with a GitHub Enterprise base_url the host is taken from it.
func RepoSpec(repo config.Repo) (github.Spec, error) {
	spec, err := github.ParseSpec(repo.URL)
	if err != nil {
		return github.Spec{}, fmt.Errorf("repository %q has an invalid url %q: %w", repo.Name, repo.URL, err)
	}
	if repo.BaseURL != "" && spec.IsGitHub() && !github.LooksLikeURL(repo.URL) {
		spec.Host = github.EnterpriseHost(repo.BaseURL)
	}
	return spec, nil
}

// CacheName is the name under which a configured repository is cached in
// ~/.ask/repos.
func CacheName(repo config.Repo) string {
	if repo.Name != "" {
		return repo.Name
	}
	if spec, err := RepoSpec(repo); err == nil {
		return spec.Owner + "-" + spec.Repo
	}
	return "unknown-repo"
}

// Resolver turns user input into a Source.
type Resolver struct {
	Config *config.Config
	// Cache is the local repository index; nil disables index lookups.
	Cache *cache.ReposCache
	// AllowRemote permits resolving bare names missing from the index through
	// the configured registries, then SkillHub.
	AllowRemote bool
	// Refresh updates stale cached repositories before using them.
	Refresh bool
	// SkillHub overrides the SkillHub client (tests).
	SkillHub *skillhub.Client
	// ListSkillDirs overrides the GitHub tree listing (tests). It returns the
	// directories containing SKILL.md in owner/repo at ref.
	ListSkillDirs func(ctx context.Context, owner, repo, ref string) ([]string, error)
}

// NewResolver returns a resolver using the user's repository cache.
func NewResolver(cfg *config.Config) *Resolver {
	rc, err := cache.NewReposCache()
	if err != nil {
		ui.Debug(fmt.Sprintf("repository cache unavailable: %v", err))
		rc = nil
	}
	return &Resolver{Config: cfg, Cache: rc, AllowRemote: true, Refresh: !config.IsOffline()}
}

// ResolveSource resolves input with the default resolver. See Resolver.Resolve.
func ResolveSource(ctx context.Context, input string, cfg *config.Config) (Source, error) {
	return NewResolver(cfg).Resolve(ctx, input)
}

var bareNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Resolve turns any supported input into a Source. Accepted forms, in order:
//
//   - local directory: /abs/path, ./rel, ../rel, ~/path (must contain SKILL.md)
//   - URL: https://github.com/o/r[.git], .../tree/<ref>/<path>, git@github.com:o/r.git,
//     github.com/o/r/path, https://other.host/group/repo.git
//   - <configured-repo>/<skill>[@ref]  (e.g. "anthropics/pdf" with the default
//     "anthropics" repo), located through the local index or the GitHub tree
//   - owner/repo[/path][@ref]
//   - <skill>[@ref]  bare name: exactly one match in the local index, or, if
//     AllowRemote, in the configured registries, or else a SkillHub entry
//     (flagged Remote: it needs confirmation)
func (r *Resolver) Resolve(ctx context.Context, input string) (Source, error) {
	in := strings.TrimSpace(input)
	if in == "" {
		return Source{}, fmt.Errorf("no skill specified")
	}
	if len(in) > maxSourceLength {
		return Source{}, fmt.Errorf("source is too long (max %d characters)", maxSourceLength)
	}

	if isLocalPath(in) {
		return resolveLocal(in)
	}
	if strings.HasPrefix(strings.ToLower(in), "file://") {
		return resolveFileURL(in)
	}
	if github.LooksLikeURL(in) {
		spec, err := github.ParseSpec(in)
		if err != nil {
			return Source{}, err
		}
		src := fromSpec(spec)
		src.Origin = "URL"
		return src, nil
	}

	body, ref := in, ""
	if i := strings.LastIndex(in, "@"); i >= 0 {
		body, ref = in[:i], in[i+1:]
		if body == "" || ref == "" {
			return Source{}, fmt.Errorf("invalid source %q: expected name@version", input)
		}
		if err := git.ValidateRef(ref); err != nil {
			return Source{}, fmt.Errorf("invalid version in %q: %w", input, err)
		}
	}

	if strings.Contains(body, "/") {
		if repo, skillName, ok := r.matchConfiguredRepo(body); ok {
			return r.resolveInRepo(ctx, *repo, skillName, ref)
		}
		spec, err := github.ParseSpec(body)
		if err != nil {
			return Source{}, err
		}
		spec.Ref = ref
		src := fromSpec(spec)
		src.Origin = "GitHub"
		return src, nil
	}

	if !bareNameRe.MatchString(body) {
		return Source{}, kindErrorf(ErrInvalidName, "invalid skill name %q", body)
	}
	return r.resolveBareName(ctx, body, ref)
}

func isLocalPath(in string) bool {
	return strings.HasPrefix(in, "/") || strings.HasPrefix(in, "./") || strings.HasPrefix(in, "../") ||
		strings.HasPrefix(in, "~/") || in == "." || in == ".." || filepath.IsAbs(in) ||
		strings.HasPrefix(in, `.\`) || strings.HasPrefix(in, `..\`)
}

func resolveLocal(in string) (Source, error) {
	p := in
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return Source{}, fmt.Errorf("expand %s: %w", in, err)
		}
		p = filepath.Join(home, p[2:])
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return Source{}, fmt.Errorf("invalid path %q: %w", in, err)
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.IsDir() {
		return Source{}, fmt.Errorf("local path %q is not a directory", in)
	}
	if !skill.FindSkillMD(abs) {
		return Source{}, kindErrorf(ErrNotASkill, "local path %q is not a skill: it has no SKILL.md", in)
	}
	return Source{Kind: config.SourceLocal, URL: abs, Name: filepath.Base(abs), Origin: "local directory"}, nil
}

// resolveFileURL handles file:// remotes, which are accepted only in tests.
// A "//" separates the repository from the skill path, and "@ref" may follow:
// file:///tmp/repo.git//skills/pdf@v1.
func resolveFileURL(in string) (Source, error) {
	if !git.LocalURLsAllowed() {
		return Source{}, fmt.Errorf("unsupported repository URL %q: only https:// URLs are allowed", in)
	}
	body, ref := in, ""
	if i := strings.LastIndex(in, "@"); i > len("file://") {
		body, ref = in[:i], in[i+1:]
	}
	rest := strings.TrimPrefix(body, "file://")
	repoPath, subdir, _ := strings.Cut(rest, "//")
	return SourceFromRecord(config.SourceGit, "file://"+repoPath, subdir, ref)
}

// matchConfiguredRepo matches "<repo-name>/<skill>" against configured "dir"
// repositories, preferring the longest repository name (names may contain
// "/" since repos are now named owner/repo).
func (r *Resolver) matchConfiguredRepo(body string) (*config.Repo, string, bool) {
	if r.Config == nil {
		return nil, "", false
	}
	var best *config.Repo
	var skillName string
	for i := range r.Config.Repos {
		repo := &r.Config.Repos[i]
		if repo.Type != "dir" || repo.Name == "" || !strings.HasPrefix(body, repo.Name+"/") {
			continue
		}
		rest := strings.TrimPrefix(body, repo.Name+"/")
		if rest == "" || strings.Contains(rest, "/") {
			continue
		}
		if best == nil || len(repo.Name) > len(best.Name) {
			best, skillName = repo, rest
		}
	}
	return best, skillName, best != nil
}

// resolveInRepo locates skillName inside a configured repository.
func (r *Resolver) resolveInRepo(ctx context.Context, repo config.Repo, skillName, ref string) (Source, error) {
	if !bareNameRe.MatchString(skillName) {
		return Source{}, kindErrorf(ErrInvalidName, "invalid skill name %q", skillName)
	}
	spec, err := RepoSpec(repo)
	if err != nil {
		return Source{}, err
	}
	base := spec.Subdir
	spec.Ref = ref
	src := fromSpec(spec)
	src.Name = skillName
	src.Private = repo.Private
	src.Origin = fmt.Sprintf("repo %q", repo.Name)

	// 1. Local index (refreshed when stale).
	if r.Cache != nil {
		r.refreshIfStale(ctx, repo, spec)
		if p, ok := r.findInCache(CacheName(repo), skillName); ok && underBase(p, base) {
			src.Path = p
			return src, nil
		}
	}
	// 2. GitHub tree listing (one API call).
	if spec.IsGitHub() && !config.IsOffline() {
		var dirs []string
		if r.ListSkillDirs != nil {
			dirs, err = r.ListSkillDirs(ctx, spec.Owner, spec.Repo, ref)
		} else {
			dirs, err = github.ListSkillDirsUnder(ctx, spec.Owner, spec.Repo, ref, base)
		}
		if err == nil {
			p, err := pickSkillDir(dirs, base, skillName)
			switch {
			case err == nil:
				src.Path = p
				return src, nil
			case errors.Is(err, errNoSkillDir):
				return Source{}, kindErrorf(ErrNotFound, "skill %q not found in repo %q (%s); list its skills with `ask repo list %s`", skillName, repo.Name, spec.Slug(), repo.Name)
			default:
				return Source{}, fmt.Errorf("resolve %s/%s: %w", repo.Name, skillName, err)
			}
		}
		ui.Debug(fmt.Sprintf("could not list %s via the GitHub API: %v", spec.Slug(), err))
	}
	// 3. Conventional layout: <base>/<skill>. The fetch step verifies it exists.
	src.Path = path.Join(base, skillName)
	return src, nil
}

func underBase(p, base string) bool {
	return base == "" || p == base || strings.HasPrefix(p, base+"/")
}

var errNoSkillDir = errors.New("no matching skill directory")

// Resolution failure kinds, matched with errors.Is; the error message is the
// human-readable explanation.
var (
	ErrNotFound    = errors.New("skill not found")
	ErrNotASkill   = errors.New("not a skill")
	ErrInvalidName = errors.New("invalid skill name")
	ErrUnavailable = errors.New("skill registry unavailable")
)

// kindError tags an error message with a failure kind for errors.Is.
type kindError struct {
	kind error
	err  error
}

func (e *kindError) Error() string   { return e.err.Error() }
func (e *kindError) Unwrap() []error { return []error{e.kind, e.err} }

func kindErrorf(kind error, format string, args ...any) error {
	return &kindError{kind: kind, err: fmt.Errorf(format, args...)}
}

// pickSkillDir chooses the directory for skillName among dirs containing
// SKILL.md: <base>/<skill> wins; otherwise exactly one directory under base
// whose last segment is skillName.
func pickSkillDir(dirs []string, base, skillName string) (string, error) {
	want := path.Join(base, skillName)
	var matches []string
	for _, d := range dirs {
		if d == want {
			return d, nil
		}
		if path.Base(d) == skillName && underBase(d, base) {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 0:
		return "", errNoSkillDir
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("skill name %q is ambiguous: found at %s; install by explicit path", skillName, strings.Join(matches, ", "))
	}
}

// findInCache looks up skillName in one cached repository and returns its
// path relative to the repository root.
func (r *Resolver) findInCache(cacheName, skillName string) (string, bool) {
	if r.Cache == nil || !r.Cache.HasRepo(cacheName) {
		return "", false
	}
	skills, err := r.Cache.ListSkills(cacheName)
	if err != nil {
		return "", false
	}
	root := r.Cache.RepoPath(cacheName)
	var found []string
	for _, s := range skills {
		if s.Name != skillName {
			continue
		}
		rel, err := filepath.Rel(root, s.Path)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		found = append(found, filepath.ToSlash(rel))
	}
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// refreshIfStale updates a cached repository older than cacheStaleAfter.
func (r *Resolver) refreshIfStale(ctx context.Context, repo config.Repo, spec github.Spec) {
	name := CacheName(repo)
	if !r.Refresh || config.IsOffline() || r.Cache == nil || !r.Cache.HasRepo(name) || !r.Cache.IsStale(name, cacheStaleAfter) {
		return
	}
	ui.Debug(fmt.Sprintf("Refreshing stale repository cache %q...", name))
	cctx, cancel := context.WithTimeout(ctx, git.CloneTimeout)
	defer cancel()
	url := spec.CloneURL()
	var creds *git.Credentials
	if repo.Private {
		creds = github.CredentialsFor(spec.Host)
	}
	if err := r.Cache.CloneOrPullAuth(cctx, url, name, creds); err != nil {
		ui.Debug(fmt.Sprintf("refresh of %q failed (using cached copy): %v", name, err))
		return
	}
	if err := r.Cache.MarkSynced(name, url); err != nil {
		ui.Debug(fmt.Sprintf("could not update repository index: %v", err))
	}
}

// configRepoForCacheDir finds the configured repository cached under dir.
func (r *Resolver) configRepoForCacheDir(dir string) (*config.Repo, bool) {
	if r.Config == nil {
		return nil, false
	}
	for i := range r.Config.Repos {
		if cache.DirName(CacheName(r.Config.Repos[i])) == dir {
			return &r.Config.Repos[i], true
		}
	}
	return nil, false
}

// resolveBareName resolves "<skill>" via the local index, the configured
// registries, then SkillHub.
func (r *Resolver) resolveBareName(ctx context.Context, name, ref string) (Source, error) {
	if r.Cache != nil {
		matches, _ := r.Cache.SearchSkills(name)
		seen := map[string]bool{}
		var exact []cache.SkillEntry
		for _, m := range matches {
			key := m.RepoName + "\x00" + m.Path
			if m.Name == name && !seen[key] {
				seen[key] = true
				exact = append(exact, m)
			}
		}
		if len(exact) > 1 {
			var opts []string
			for _, m := range exact {
				label := m.RepoName
				if repo, ok := r.configRepoForCacheDir(m.RepoName); ok {
					label = repo.Name
				}
				opts = append(opts, label+"/"+name)
			}
			sort.Strings(opts)
			return Source{}, fmt.Errorf("skill name %q is ambiguous; it exists in several repositories: %s; specify one, e.g. `ask install %s`", name, strings.Join(opts, ", "), opts[0])
		}
		if len(exact) == 1 {
			m := exact[0]
			if repo, ok := r.configRepoForCacheDir(m.RepoName); ok && repo.Type == "dir" {
				return r.resolveInRepo(ctx, *repo, name, ref)
			}
			return r.sourceFromIndexEntry(m, ref)
		}
	}

	if !r.AllowRemote || config.IsOffline() {
		return Source{}, kindErrorf(ErrNotFound, "skill %q not found in the local index%s: run `ask repo sync` to refresh it, `ask search %s` to find it, or install by explicit source (owner/repo/path)", name, r.didYouMean(name), name)
	}
	if src, ok, err := r.resolveInRegistries(name, ref); ok || err != nil {
		return src, err
	}
	return r.resolveSkillHub(ctx, name, ref)
}

// resolveInRegistries looks name up in the configured registries, such as the
// default "featured" one. An unreachable registry is skipped.
func (r *Resolver) resolveInRegistries(name, ref string) (Source, bool, error) {
	if r.Config == nil {
		return Source{}, false, nil
	}
	var found Source
	var labels []string
	seen := map[string]bool{}
	for _, repo := range r.Config.Repos {
		if repo.Type != "registry" {
			continue
		}
		skills, err := FetchSkillsFromRegistry(repo.URL, "")
		if err != nil {
			ui.Debug(fmt.Sprintf("registry %s: %v", repo.Name, err))
			continue
		}
		for _, s := range skills {
			if s.Name != name {
				continue
			}
			spec, err := github.ParseSpec(s.HTMLURL)
			if err != nil {
				continue
			}
			if ref != "" {
				spec.Ref = ref
			}
			src := fromSpec(spec)
			if seen[src.Display()] {
				continue
			}
			seen[src.Display()] = true
			src.Origin = fmt.Sprintf("registry %q", repo.Name)
			found = src
			labels = append(labels, src.Display())
		}
	}
	if len(labels) > 1 {
		return Source{}, false, fmt.Errorf("skill name %q is ambiguous; registries list several: %s; install one of these instead", name, strings.Join(labels, ", "))
	}
	return found, len(labels) == 1, nil
}

// didYouMean suggests similarly named skills of the local index as an error
// message fragment, or "" when there are none.
func (r *Resolver) didYouMean(name string) string {
	if r.Cache == nil {
		return ""
	}
	skills, _ := r.Cache.SearchSkills("")
	names := make([]string, 0, len(skills))
	for _, s := range skills {
		// Directory names come from remote repositories; keep only names
		// that are safe to print and to paste into a command.
		if bareNameRe.MatchString(s.Name) {
			names = append(names, s.Name)
		}
	}
	similar := ClosestNames(name, names, 3)
	if len(similar) == 0 {
		return ""
	}
	return " (did you mean " + strings.Join(similar, ", ") + "?)"
}

// sourceFromIndexEntry builds a source for a cached repo that is no longer
// configured, using the URL recorded in the index.
func (r *Resolver) sourceFromIndexEntry(m cache.SkillEntry, ref string) (Source, error) {
	infos, err := r.Cache.LoadIndex()
	if err != nil {
		return Source{}, fmt.Errorf("skill %q found in cached repo %q but the index is unreadable: run `ask repo sync`", m.Name, m.RepoName)
	}
	for _, info := range infos {
		if info.Name != m.RepoName || info.URL == "" {
			continue
		}
		rel, err := filepath.Rel(r.Cache.RepoPath(m.RepoName), m.Path)
		if err != nil || strings.HasPrefix(rel, "..") {
			break
		}
		if rel == "." {
			rel = ""
		}
		src, err := SourceFromRecord(config.SourceGit, info.URL, filepath.ToSlash(rel), ref)
		if err != nil {
			return Source{}, err
		}
		src.Name = m.Name
		src.Origin = fmt.Sprintf("local index (%s)", m.RepoName)
		return src, nil
	}
	return Source{}, fmt.Errorf("skill %q found in cached repo %q, whose URL is unknown: run `ask repo sync` or install by explicit source", m.Name, m.RepoName)
}

// resolveSkillHub resolves a bare name through the SkillHub API.
func (r *Resolver) resolveSkillHub(ctx context.Context, name, ref string) (Source, error) {
	client := r.SkillHub
	if client == nil {
		client = skillhub.NewClient()
	}
	detail, err := client.FindByName(name)
	if err != nil {
		if errors.Is(err, skillhub.ErrNotFound) {
			return Source{}, kindErrorf(ErrNotFound, "skill %q not found in the local index or on SkillHub%s: check the spelling, run `ask search %s`, or install by explicit source (owner/repo/path)", name, r.didYouMean(name), name)
		}
		return Source{}, kindErrorf(ErrUnavailable, "skill %q not found in the local index%s, and SkillHub could not be checked (%w): run `ask search %s`, or install by explicit source (owner/repo/path)", name, r.didYouMean(name), err, name)
	}
	spec, err := github.ParseSpec(detail.RepoURL)
	if err != nil {
		return Source{}, fmt.Errorf("SkillHub entry %q: %w", detail.Slug, err)
	}
	list := r.ListSkillDirs
	if list == nil {
		list = github.ListSkillDirs
	}
	dirs, err := list(ctx, spec.Owner, spec.Repo, ref)
	if err != nil {
		return Source{}, fmt.Errorf("SkillHub entry %q points to %s, but its skills could not be listed: %w", detail.Slug, spec.Slug(), err)
	}
	subdir, err := locateHintedDir(dirs, detail.PathHint, detail.Name)
	if err != nil {
		return Source{}, fmt.Errorf("SkillHub entry %q points to %s: %w; install it by explicit path (owner/repo/path)", detail.Slug, spec.Slug(), err)
	}
	spec.Subdir = subdir
	spec.Ref = ref
	src := fromSpec(spec)
	src.Name = path.Base(subdir)
	if subdir == "" {
		src.Name = spec.Repo
	}
	src.Origin = fmt.Sprintf("SkillHub (%s)", detail.Slug)
	src.Remote = true
	return src, nil
}

// locateHintedDir maps SkillHub's path hint (directory with "/" replaced by
// "-") to a real directory containing SKILL.md.
func locateHintedDir(dirs []string, hint, name string) (string, error) {
	if hint == "" {
		for _, d := range dirs {
			if d == "" {
				return "", nil
			}
		}
	}
	var hinted, named []string
	for _, d := range dirs {
		if hint != "" && strings.ReplaceAll(d, "/", "-") == hint {
			hinted = append(hinted, d)
		}
		if d != "" && path.Base(d) == name {
			named = append(named, d)
		}
	}
	if len(hinted) == 1 {
		return hinted[0], nil
	}
	if len(named) == 1 {
		return named[0], nil
	}
	if len(hinted) > 1 || len(named) > 1 {
		return "", fmt.Errorf("the skill location is ambiguous")
	}
	return "", fmt.Errorf("no directory with a SKILL.md matches skill %q", name)
}
