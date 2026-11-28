package server

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Opening the login URL directly would put the secret login token on the
// browser launcher's command line (open / xdg-open / rundll32), where other
// local users can read it from the process list. Instead, like Jupyter, the
// URL is written to a private HTML file that redirects to it, and the
// browser is pointed at that file. The file is deleted shortly afterwards.

const (
	// loginPageDirPrefix names the private directories holding login pages.
	loginPageDirPrefix = "login-"
	// loginPageName is the redirect file inside such a directory.
	loginPageName = "ask-login.html"
	// staleLoginPageAge is the age after which leftover login pages (from a
	// server that was killed) are removed by the next launch.
	staleLoginPageAge = time.Hour
)

// LoginPage is a private local HTML file that redirects the browser to the
// server's login URL.
type LoginPage struct {
	dir  string
	path string
	once sync.Once
	mu   sync.Mutex
	tm   *time.Timer
}

// startBrowser launches the default browser on target (a file:// URL). It is
// a variable so tests can observe the launch without opening a browser.
var startBrowser = launchBrowser

// loginPageBaseDir returns the per-user directory for login pages; it is a
// variable for tests.
var loginPageBaseDir = func() (string, bool) {
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ask"), true
	}
	return "", false
}

// OpenLoginPage writes a redirect page for loginURL and opens it in the
// default browser. The page is removed after keep, or when Remove is called
// (e.g. on shutdown), whichever comes first. Only the file's path appears on
// the launcher's command line.
func OpenLoginPage(loginURL string, keep time.Duration) (*LoginPage, error) {
	page, err := NewLoginPage(loginURL)
	if err != nil {
		return nil, err
	}
	if err := startBrowser(page.URL()); err != nil {
		page.Remove()
		return nil, err
	}
	page.RemoveAfter(keep)
	return page, nil
}

// NewLoginPage writes a redirect page for loginURL into a new private
// directory (mode 0700; the file is 0600) under the user's cache directory,
// falling back to the system temporary directory.
func NewLoginPage(loginURL string) (*LoginPage, error) {
	target, err := validateLoginURL(loginURL)
	if err != nil {
		return nil, err
	}

	dir, err := makeLoginPageDir()
	if err != nil {
		return nil, fmt.Errorf("create login page directory: %w", err)
	}
	page := &LoginPage{dir: dir, path: filepath.Join(dir, loginPageName)}
	f, err := os.OpenFile(page.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		page.Remove()
		return nil, fmt.Errorf("create login page: %w", err)
	}
	_, werr := f.WriteString(loginPageHTML(target))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		page.Remove()
		return nil, fmt.Errorf("write login page: %w", werr)
	}
	return page, nil
}

// validateLoginURL accepts only absolute http(s) URLs without characters
// that would need care inside an HTML attribute or a meta refresh value.
func validateLoginURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid login URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("invalid login URL: only absolute http and https URLs are supported")
	}
	s := u.String()
	if strings.ContainsAny(s, "\"'<>\\` ") || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", errors.New("invalid login URL: unexpected characters")
	}
	return s, nil
}

// loginPageHTML renders the redirect page. It needs no script: a meta
// refresh redirects immediately and the link is a fallback.
func loginPageHTML(target string) string {
	esc := html.EscapeString(target)
	return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="referrer" content="no-referrer">
<meta http-equiv="refresh" content="0;url=` + esc + `">
<title>Opening ASK</title>
</head>
<body style="font-family: system-ui, sans-serif; margin: 3rem; color: #333;">
<p>Opening the ASK web UI&hellip;</p>
<p>If nothing happens, <a href="` + esc + `">continue to ASK</a>.</p>
</body>
</html>
`
}

// makeLoginPageDir creates a fresh private directory for a login page,
// sweeping leftovers of servers that did not shut down cleanly.
func makeLoginPageDir() (string, error) {
	if base, ok := loginPageBaseDir(); ok {
		if err := os.MkdirAll(base, 0o700); err == nil {
			sweepStaleLoginPages(base)
			if dir, err := os.MkdirTemp(base, loginPageDirPrefix); err == nil {
				return dir, nil
			}
		}
	}
	// os.MkdirTemp creates the directory with mode 0700.
	return os.MkdirTemp("", "ask-"+loginPageDirPrefix)
}

// sweepStaleLoginPages removes login page directories in base (a per-user
// directory) that are older than staleLoginPageAge.
func sweepStaleLoginPages(base string) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), loginPageDirPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < staleLoginPageAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(base, e.Name()))
	}
}

// Path returns the page's file path.
func (p *LoginPage) Path() string { return p.path }

// URL returns the page's file:// URL.
func (p *LoginPage) URL() string { return fileURL(p.path) }

// RemoveAfter schedules Remove after d.
func (p *LoginPage) RemoveAfter(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tm != nil {
		p.tm.Stop()
	}
	p.tm = time.AfterFunc(d, p.Remove)
}

// Remove deletes the page and its directory. It is safe to call more than
// once and from several goroutines.
func (p *LoginPage) Remove() {
	p.mu.Lock()
	if p.tm != nil {
		p.tm.Stop()
	}
	p.mu.Unlock()
	p.once.Do(func() { _ = os.RemoveAll(p.dir) })
}

// fileURL converts an absolute file path to a file:// URL, e.g.
// /tmp/a b/x.html -> file:///tmp/a%20b/x.html and
// C:\Users\a\x.html -> file:///C:/Users/a/x.html.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// launchBrowser opens target in the default browser without involving a
// shell, so nothing in the URL is interpreted as a command.
func launchBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap the launcher
	return nil
}
