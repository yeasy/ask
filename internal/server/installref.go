package server

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/yeasy/ask/internal/config"
	"github.com/yeasy/ask/internal/github"
)

// maxInstallRefLength matches the CLI's limit on source strings.
const maxInstallRefLength = 512

// validateInstallRef checks a reference sent to POST /api/skills/install
// before it is handed to `ask skill install`. The CLI does the real
// resolution; this only makes sure the argument is one of the remote forms
// the UI offers and cannot be mistaken for a flag or a local path:
//
//	<name>[@ref]                       bare skill name
//	owner/repo[/path][@ref]            GitHub shorthand (or <repo>/<skill>)
//	https://<host>/owner/repo[...]     URL on github.com or a configured host
//
// Local directories, file://, ssh and git@ URLs, credentials in URLs, query
// strings and fragments are rejected.
func validateInstallRef(ref string, allowedHosts map[string]bool) error {
	if ref == "" {
		return errors.New("a skill name, owner/repo or URL is required")
	}
	if len(ref) > maxInstallRefLength {
		return fmt.Errorf("reference is too long (max %d characters)", maxInstallRefLength)
	}
	for _, r := range ref {
		// Printable ASCII only: no whitespace, control or look-alike characters.
		if r <= 0x20 || r >= 0x7f {
			return errors.New("reference must not contain spaces or special characters")
		}
	}
	if strings.HasPrefix(ref, "-") {
		return errors.New("reference must not start with '-'")
	}
	if strings.Contains(ref, "://") {
		return validateInstallURL(ref, allowedHosts)
	}
	if strings.ContainsAny(ref, `:\`) {
		return errors.New("unsupported reference; use owner/repo[/path] or an https:// URL")
	}
	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, ".") || strings.HasPrefix(ref, "~") {
		return errors.New("local paths cannot be installed here; use Scan & Import instead")
	}
	if !isSafeRefText(ref) {
		return errors.New("reference contains unsupported characters")
	}
	body, _, _ := strings.Cut(ref, "@")
	if err := checkRefPath(body); err != nil {
		return err
	}
	return nil
}

// validateInstallURL accepts only https URLs on github.com or a configured
// host, without credentials, query or fragment.
func validateInstallURL(raw string, allowedHosts map[string]bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid URL")
	}
	if u.Scheme != "https" {
		return errors.New("only https:// URLs are supported")
	}
	if u.User != nil {
		return errors.New("URLs must not contain credentials")
	}
	if u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(raw, "?#") {
		return errors.New("URLs must not contain a query or fragment")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || !allowedHosts[host] {
		return fmt.Errorf("unsupported host %q: use github.com or a host of a configured repository", u.Host)
	}
	if u.Port() != "" {
		return errors.New("URLs must not contain a port")
	}
	if !isSafeRefText(u.Path) || strings.Contains(u.Path, "%") {
		return errors.New("URL path contains unsupported characters")
	}
	return checkRefPath(strings.TrimPrefix(u.Path, "/"))
}

// isSafeRefText reports whether s uses only characters that appear in
// repository names, paths and git refs.
func isSafeRefText(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("-._/@+", r):
		default:
			return false
		}
	}
	return true
}

// checkRefPath rejects empty and traversal segments in a slash-separated path.
func checkRefPath(p string) error {
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return errors.New("reference is missing a name")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.New("reference must not contain empty, '.' or '..' path segments")
		}
	}
	return nil
}

// installHosts returns the hosts install URLs may point at: github.com plus
// the hosts of configured repositories and the enterprise registry.
func installHosts(cfg *config.Config) map[string]bool {
	hosts := map[string]bool{"github.com": true, "www.github.com": true}
	add := func(raw string) {
		if !strings.HasPrefix(strings.ToLower(raw), "https://") {
			return
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			hosts[strings.ToLower(u.Hostname())] = true
		}
	}
	if cfg == nil {
		return hosts
	}
	for _, r := range cfg.Repos {
		add(r.URL)
		add(r.BaseURL)
	}
	if cfg.Enterprise != nil {
		add(cfg.Enterprise.PrivateRegistry)
	}
	return hosts
}

// skillInstallRef returns a reference that makes `ask skill install` fetch
// exactly the recorded skill again (same repository, directory and version),
// or "" when the record cannot be expressed as a remote reference (local
// imports, legacy lock entries, non-GitHub sub-paths).
//
// GitHub sources become https://github.com/owner/repo/tree/<rev>/<path>,
// where rev is the requested ref, or the installed commit when the skill
// tracks the default branch.
func skillInstallRef(rawURL, subdir, ref, commit string) string {
	lower := strings.ToLower(rawURL)
	if !strings.HasPrefix(lower, "https://") {
		return "" // local directory or unsupported scheme
	}
	subdir = strings.Trim(subdir, "/")
	if strings.HasPrefix(lower, "https://github.com/") || strings.HasPrefix(lower, "https://www.github.com/") {
		slug, ok := githubRepoSlug(rawURL)
		if !ok {
			return ""
		}
		base := "https://github.com/" + slug
		rev := ref
		if rev == "" || strings.Contains(rev, "/") {
			// Tree URLs cannot express refs containing "/" unambiguously;
			// the commit pins the same content.
			rev = commit
		}
		if rev == "" && (ref != "" || subdir != "") {
			if ref != "" {
				return ""
			}
			rev = "HEAD"
		}
		if rev == "" {
			return base
		}
		out := base + "/tree/" + rev
		if subdir != "" {
			out += "/" + subdir
		}
		return out
	}
	// Other hosts: whole repositories on the default branch only.
	if subdir != "" || ref != "" {
		return ""
	}
	return rawURL
}

// lockInstallRef is skillInstallRef for an ask.lock entry.
func lockInstallRef(e config.LockEntry) string {
	if e.IsLocal() || e.Legacy() {
		return ""
	}
	return skillInstallRef(e.URL, e.Path, e.Ref, e.Commit)
}

// Registry labels are not repository aliases. Use only the validated upstream
// URL, never a registry's install_cmd or a guessed owner/skill pair.
func registryInstallRef(raw string) string {
	spec, err := github.ParseSpec(raw)
	if err != nil || !spec.IsGitHub() || !strings.HasPrefix(raw, "https://") {
		return ""
	}
	if spec.Subdir == "" && spec.Ref == "" {
		raw = strings.TrimSuffix(raw, "/") + "/tree/HEAD"
	}
	if validateInstallRef(raw, map[string]bool{github.DefaultHost: true}) != nil {
		return ""
	}
	return raw
}
