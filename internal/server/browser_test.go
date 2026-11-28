package server

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// privateLoginPages points login pages at a temporary base directory and
// records browser launches instead of opening a browser.
func privateLoginPages(t *testing.T) (base string, launched *[]string) {
	t.Helper()
	base = filepath.Join(t.TempDir(), "cache", "ask")
	origBase, origStart := loginPageBaseDir, startBrowser
	var targets []string
	loginPageBaseDir = func() (string, bool) { return base, true }
	startBrowser = func(target string) error { targets = append(targets, target); return nil }
	t.Cleanup(func() { loginPageBaseDir, startBrowser = origBase, origStart })
	return base, &targets
}

const testLoginURL = "http://127.0.0.1:8125/?token=0123456789abcdef"

func TestOpenLoginPage_KeepsTokenOffTheCommandLine(t *testing.T) {
	base, launched := privateLoginPages(t)

	page, err := OpenLoginPage(testLoginURL, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Remove()

	if len(*launched) != 1 {
		t.Fatalf("browser launched %d times, want 1", len(*launched))
	}
	target := (*launched)[0]
	if strings.Contains(target, "token") || strings.Contains(target, "0123456789abcdef") {
		t.Errorf("launcher argument %q contains the login token", target)
	}
	if !strings.HasPrefix(target, "file:///") || !strings.HasSuffix(target, "/"+loginPageName) {
		t.Errorf("launcher argument = %q, want a file:// URL of the login page", target)
	}
	if !strings.HasPrefix(page.Path(), base+string(filepath.Separator)) {
		t.Errorf("page %s is not under %s", page.Path(), base)
	}

	data, err := os.ReadFile(page.Path())
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	escaped := "http://127.0.0.1:8125/?token=0123456789abcdef"
	if !strings.Contains(body, `<meta http-equiv="refresh" content="0;url=`+escaped+`">`) ||
		!strings.Contains(body, `<a href="`+escaped+`">`) {
		t.Errorf("page does not redirect to the login URL:\n%s", body)
	}
	if strings.Contains(strings.ToLower(body), "<script") {
		t.Error("login page must not contain script")
	}

	if runtime.GOOS != "windows" {
		fi, err := os.Stat(page.Path())
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("page mode = %v, want 0600", fi.Mode().Perm())
		}
		di, err := os.Stat(filepath.Dir(page.Path()))
		if err != nil {
			t.Fatal(err)
		}
		if di.Mode().Perm() != 0o700 {
			t.Errorf("page directory mode = %v, want 0700", di.Mode().Perm())
		}
	}

	page.Remove()
	page.Remove() // idempotent
	if _, err := os.Stat(filepath.Dir(page.Path())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("page directory still exists after Remove (err = %v)", err)
	}
}

func TestLoginPage_EscapesURL(t *testing.T) {
	privateLoginPages(t)
	page, err := NewLoginPage("http://127.0.0.1:8125/?token=abc&next=%2F")
	if err != nil {
		t.Fatal(err)
	}
	defer page.Remove()
	data, err := os.ReadFile(page.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "?token=abc&amp;next=%2F") {
		t.Errorf("& is not HTML-escaped:\n%s", data)
	}
	if strings.Contains(string(data), "abc&next") {
		t.Errorf("raw & in page:\n%s", data)
	}
}

func TestLoginPage_RejectsUnsafeURLs(t *testing.T) {
	privateLoginPages(t)
	for _, raw := range []string{
		"javascript:alert(1)",
		"file:///etc/passwd",
		"/relative",
		"http://127.0.0.1:1/?q='x'",
	} {
		if page, err := NewLoginPage(raw); err == nil {
			page.Remove()
			t.Errorf("NewLoginPage(%q) succeeded", raw)
		}
	}
}

func TestLoginPage_EncodesMarkupInPath(t *testing.T) {
	privateLoginPages(t)
	page, err := NewLoginPage(`http://127.0.0.1:1/"><script>`)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Remove()
	data, err := os.ReadFile(page.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"><script>`) || !strings.Contains(string(data), "%22%3E%3Cscript%3E") {
		t.Errorf("markup in the URL path is not encoded:\n%s", data)
	}
}

func TestLoginPage_RemovedAfterDelay(t *testing.T) {
	privateLoginPages(t)
	page, err := OpenLoginPage(testLoginURL, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(page.Path()); errors.Is(err, os.ErrNotExist) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("login page was not removed after its delay")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOpenLoginPage_LaunchFailureCleansUp(t *testing.T) {
	base, _ := privateLoginPages(t)
	startBrowser = func(string) error { return errors.New("no browser") }
	if _, err := OpenLoginPage(testLoginURL, time.Hour); err == nil {
		t.Fatal("expected an error")
	}
	entries, _ := os.ReadDir(base)
	if len(entries) != 0 {
		t.Errorf("leftover login page directories: %v", entries)
	}
}

func TestLoginPage_SweepsStalePages(t *testing.T) {
	base, _ := privateLoginPages(t)
	stale := filepath.Join(base, loginPageDirPrefix+"old")
	fresh := filepath.Join(base, loginPageDirPrefix+"new")
	other := filepath.Join(base, "unrelated")
	for _, d := range []string{stale, fresh, other} {
		mkdirAll(t, d)
	}
	old := time.Now().Add(-2 * staleLoginPageAge)
	for _, d := range []string{stale, other} {
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
	page, err := NewLoginPage(testLoginURL)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Remove()
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Error("stale login page directory was not removed")
	}
	for _, d := range []string{fresh, other} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was removed: %v", d, err)
		}
	}
}

func TestFileURL(t *testing.T) {
	if runtime.GOOS == "windows" {
		if got, want := fileURL(`C:\Users\A B\x.html`), "file:///C:/Users/A%20B/x.html"; got != want {
			t.Errorf("fileURL = %q, want %q", got, want)
		}
		return
	}
	if got, want := fileURL("/tmp/a b/x#1.html"), "file:///tmp/a%20b/x%231.html"; got != want {
		t.Errorf("fileURL = %q, want %q", got, want)
	}
}
