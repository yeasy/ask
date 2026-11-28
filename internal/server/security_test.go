package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/ask/internal/server/web"
)

// newTestServer returns a server whose standalone handler believes it listens
// on port 8125.
func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	s := New(0, "test")
	s.port = 8125
	h, err := s.standaloneHandler()
	if err != nil {
		t.Fatalf("standaloneHandler: %v", err)
	}
	return s, h
}

func doRequest(h http.Handler, method, target string, headers map[string]string, body string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.Host = "127.0.0.1:8125"
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestNewTokenIsRandom(t *testing.T) {
	a, b := New(0, "x").token, New(0, "x").token
	if len(a) != 64 {
		t.Errorf("token length = %d, want 64 hex chars (32 bytes)", len(a))
	}
	if a == b {
		t.Error("two servers generated the same token")
	}
}

func TestTokenEnforcement(t *testing.T) {
	s, h := newTestServer(t)

	tests := []struct {
		name       string
		method     string
		path       string
		headers    map[string]string
		body       string
		wantStatus int
	}{
		{"api without token", "GET", "/api/config", nil, "", http.StatusUnauthorized},
		{"api with wrong token", "GET", "/api/config", map[string]string{tokenHeader: "nope"}, "", http.StatusUnauthorized},
		{"api with token of wrong length", "GET", "/api/config", map[string]string{tokenHeader: s.token + "x"}, "", http.StatusUnauthorized},
		{"api with token", "GET", "/api/config", map[string]string{tokenHeader: s.token}, "", http.StatusOK},
		{"unknown api path still needs token", "GET", "/api/nope", nil, "", http.StatusUnauthorized},
		{"unknown api path with token", "GET", "/api/nope", map[string]string{tokenHeader: s.token}, "", http.StatusNotFound},
		{"mutation without token", "POST", "/api/cache/clear", map[string]string{"Content-Type": "application/json"}, "{}", http.StatusUnauthorized},
		{"mutation from other origin with token", "POST", "/api/config/update",
			map[string]string{tokenHeader: s.token, "Content-Type": "application/json", "Origin": "http://localhost:3000"}, `{"agent":"claude"}`, http.StatusForbidden},
		{"same-origin mutation with token reaches handler", "POST", "/api/config/update",
			map[string]string{tokenHeader: s.token, "Content-Type": "application/json", "Origin": "http://127.0.0.1:8125"}, `{"agent":"not-an-agent"}`, http.StatusBadRequest},
		{"dns rebinding host rejected", "GET", "/api/config", map[string]string{tokenHeader: s.token, "Host": "evil.example:8125"}, "", http.StatusForbidden},
		{"health needs no token", "GET", "/healthz", nil, "", http.StatusOK},
		{"index without session shows the login page", "GET", "/", nil, "", http.StatusUnauthorized},
		{"static asset", "GET", "/js/app.js", nil, "", http.StatusOK},
		{"no directory listing", "GET", "/js/", nil, "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := doRequest(h, tt.method, tt.path, tt.headers, tt.body)
			if rr.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", rr.Code, tt.wantStatus, rr.Body.String())
			}
		})
	}
}

func TestIndexCarriesTokenAndStrictCSP(t *testing.T) {
	s, h := newTestServer(t)
	cookie := s.sessionCookieName() + "=" + s.session
	for _, path := range []string{"/", "/index.html"} {
		rr := doRequest(h, "GET", path, map[string]string{"Cookie": cookie}, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, `<meta name="ask-api-token" content="`+s.token+`">`) {
			t.Errorf("GET %s: token meta tag missing", path)
		}
		if strings.Contains(body, tokenPlaceholder) {
			t.Errorf("GET %s: placeholder not replaced", path)
		}
		csp := rr.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "connect-src 'self'",
			"frame-ancestors 'none'", "base-uri 'none'", "object-src 'none'", "form-action 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("CSP %q missing %q", csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("CSP must not allow unsafe-inline/unsafe-eval: %q", csp)
		}
	}
}

func TestLoginFlow(t *testing.T) {
	s, h := newTestServer(t)

	// No session: the static help page, which must not leak any secret.
	for _, path := range []string{"/", "/index.html"} {
		rr := doRequest(h, "GET", path, nil, "")
		body := rr.Body.String()
		if rr.Code != http.StatusUnauthorized || !strings.Contains(body, "ask service status") {
			t.Errorf("GET %s without session: status %d, body %.80q", path, rr.Code, body)
		}
		for name, secret := range map[string]string{"API token": s.token, "login token": s.loginToken, "session": s.session} {
			if strings.Contains(body, secret) {
				t.Errorf("GET %s without session leaks the %s", path, name)
			}
		}
		if strings.Contains(body, "ask-api-token") || rr.Header().Get("Set-Cookie") != "" {
			t.Errorf("GET %s without session served the app or set a cookie", path)
		}
	}

	// Wrong token or wrong cookie: still the help page.
	for _, hdr := range []map[string]string{
		nil,
		{"Cookie": s.sessionCookieName() + "=" + s.loginToken},
		{"Cookie": "ask_session_9999=" + s.session},
	} {
		rr := doRequest(h, "GET", "/?token=bad", hdr, "")
		if rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), s.token) || rr.Header().Get("Set-Cookie") != "" {
			t.Errorf("bad token (%v): status %d, Set-Cookie %q", hdr, rr.Code, rr.Header().Get("Set-Cookie"))
		}
	}
	rr := doRequest(h, "GET", "/", map[string]string{"Cookie": s.sessionCookieName() + "=wrong"}, "")
	if rr.Code != http.StatusUnauthorized || strings.Contains(rr.Body.String(), s.token) {
		t.Errorf("wrong session cookie: status %d", rr.Code)
	}

	// The printed login URL signs the browser in and strips the token.
	u, err := url.Parse(s.LoginURL())
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "127.0.0.1:8125" || u.Query().Get("token") != s.loginToken {
		t.Fatalf("LoginURL = %s", s.LoginURL())
	}
	rr = doRequest(h, "GET", u.RequestURI(), nil, "")
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/" {
		t.Fatalf("login: status %d, Location %q; want 303 to /", rr.Code, rr.Header().Get("Location"))
	}
	if strings.Contains(rr.Body.String(), s.token) {
		t.Error("login redirect must not contain the API token")
	}
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login set %d cookies, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != "ask_session_8125" || c.Value != s.session || c.Value == s.loginToken || !c.HttpOnly ||
		c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("session cookie = %+v; want HttpOnly, SameSite=Strict, Path=/", c)
	}

	// With the cookie: the app, carrying the API token.
	rr = doRequest(h, "GET", "/", map[string]string{"Cookie": c.Name + "=" + c.Value}, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `content="`+s.token+`"`) {
		t.Errorf("with session: status %d, token present %v", rr.Code, strings.Contains(rr.Body.String(), s.token))
	}

	// The session cookie alone does not authorize the API.
	rr = doRequest(h, "GET", "/api/config", map[string]string{"Cookie": c.Name + "=" + c.Value}, "")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("API with cookie but without X-Ask-Token: status %d, want 401", rr.Code)
	}
	rr = doRequest(h, "GET", "/api/config", map[string]string{"Cookie": c.Name + "=" + c.Value, tokenHeader: s.token}, "")
	if rr.Code != http.StatusOK {
		t.Errorf("API with token: status %d", rr.Code)
	}

	// The login token is not an API token, nor the other way round.
	rr = doRequest(h, "GET", "/api/config", map[string]string{tokenHeader: s.loginToken}, "")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("login token accepted as API token: status %d", rr.Code)
	}
	rr = doRequest(h, "GET", "/?token="+s.token, nil, "")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("API token accepted as login token: status %d", rr.Code)
	}

	// HEAD of the login page sends no body.
	rr = doRequest(h, "HEAD", "/", nil, "")
	if rr.Code != http.StatusUnauthorized || rr.Body.Len() != 0 {
		t.Errorf("HEAD /: status %d, %d body bytes", rr.Code, rr.Body.Len())
	}
}

// TestStandaloneHandlerCannotBeTreatedAsWails makes sure nothing a TCP client
// sends (Wails host names or origins) skips the session requirement.
func TestStandaloneHandlerCannotBeTreatedAsWails(t *testing.T) {
	s, h := newTestServer(t)
	for _, hdr := range []map[string]string{
		{"Host": "wails.localhost"},
		{"Host": "wails"},
		{"Origin": "wails://wails"},
		{"Origin": "http://wails.localhost"},
		{"User-Agent": "wails.io"},
	} {
		rr := doRequest(h, "GET", "/", hdr, "")
		if rr.Code == http.StatusOK || strings.Contains(rr.Body.String(), s.token) {
			t.Errorf("%v: status %d; the app must not be served without a session", hdr, rr.Code)
		}
	}
}

func TestSessionCookieIsPerPort(t *testing.T) {
	a, b := New(0, "x"), New(0, "x")
	a.port, b.port = 8125, 8126
	if a.sessionCookieName() == b.sessionCookieName() {
		t.Error("servers on different ports must use different cookie names")
	}
	if a.loginToken == a.token || a.loginToken == a.session || a.session == a.token {
		t.Error("login token, session secret and API token must be independent")
	}
}

// TestWebAssetsHaveNoInlineCode guards the CSP: inline handlers, inline
// <script>/<style> blocks and style attributes would be blocked by it, and
// innerHTML-based rendering is how the earlier XSS bugs crept in.
func TestWebAssetsHaveNoInlineCode(t *testing.T) {
	index, err := fs.ReadFile(web.Assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(index, []byte(tokenPlaceholder)); n != 1 {
		t.Errorf("index.html contains the token placeholder %d times, want 1", n)
	}
	checks := map[string]*regexp.Regexp{
		"inline event handler": regexp.MustCompile(`(?i)\son[a-z]+\s*=`),
		"style attribute":      regexp.MustCompile(`(?i)\sstyle\s*=`),
		"inline script":        regexp.MustCompile(`(?i)<script(?:\s[^>]*)?>\s*[^<\s]`),
		"style element":        regexp.MustCompile(`(?i)<style`),
		"javascript: URL":      regexp.MustCompile(`(?i)javascript:`),
		"remote script":        regexp.MustCompile(`(?i)<script[^>]+src="https?:`),
		"remote stylesheet":    regexp.MustCompile(`(?i)<link[^>]+href="https?:`),
	}
	for name, re := range checks {
		if loc := re.FindIndex(index); loc != nil {
			t.Errorf("index.html contains %s: %q", name, index[loc[0]:min(loc[1]+40, len(index))])
		}
	}

	login, err := fs.ReadFile(web.Assets, "login.html")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(login, []byte(tokenPlaceholder)) || bytes.Contains(login, []byte("<script")) {
		t.Error("login.html must be static: no token placeholder and no script")
	}
	for name, re := range checks {
		if loc := re.FindIndex(login); loc != nil {
			t.Errorf("login.html contains %s", name)
		}
	}

	js, err := fs.ReadFile(web.Assets, "js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if bytes.Contains(js, []byte(banned)) {
			t.Errorf("app.js uses %s; build DOM nodes with h() instead", banned)
		}
	}
}

func TestWailsHandler(t *testing.T) {
	s := New(0, "test")
	h := s.Handler()

	// The desktop webview serves the UI from the handler too.
	rr := doRequest(h, "GET", "/", map[string]string{"Host": "wails.localhost"}, "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), s.token) {
		t.Fatalf("index via Wails handler: status %d, token present %v", rr.Code, strings.Contains(rr.Body.String(), s.token))
	}
	for _, origin := range wailsOrigins {
		rr := doRequest(h, "GET", "/api/config", map[string]string{"Host": "wails.localhost", "Origin": origin, tokenHeader: s.token}, "")
		if rr.Code != http.StatusOK {
			t.Errorf("origin %s: status %d", origin, rr.Code)
		}
	}
	rr = doRequest(h, "GET", "/api/config", map[string]string{"Host": "wails.localhost"}, "")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Wails API without token: status %d, want 401", rr.Code)
	}
	rr = doRequest(h, "POST", "/api/cache/clear", map[string]string{"Origin": "http://localhost:8125", tokenHeader: s.token, "Content-Type": "application/json"}, "{}")
	if rr.Code != http.StatusForbidden {
		t.Errorf("Wails handler accepted foreign origin: status %d", rr.Code)
	}
}

func TestStopBeforeServe(t *testing.T) {
	s := New(0, "test")
	ln, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	if s.Port() == 0 {
		t.Error("Listen should record the ephemeral port")
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("Serve after Stop = %v, want ErrServerClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after Stop")
	}
}

func TestServeAndShutdown(t *testing.T) {
	s := New(0, "test")
	ln, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()

	resp, err := http.Get(s.URL() + "healthz")
	if err != nil {
		t.Fatalf("GET healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("healthz status = %d", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve returned %v", err)
	}
}

// TestExtendWriteDeadline verifies that long operations can outlive the
// server-wide WriteTimeout.
func TestExtendWriteDeadline(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		extendWriteDeadline(w)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte("done"))
	}))
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "done" {
		t.Errorf("body = %q, err = %v; want the response to survive the write timeout", body, err)
	}
}
