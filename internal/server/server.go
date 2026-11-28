// Package server provides an embedded HTTP server for the ask web UI.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/ask/internal/server/web"
)

const (
	// tokenHeader carries the per-launch API token on every /api/ request.
	tokenHeader = "X-Ask-Token"

	// tokenPlaceholder is replaced with the API token when index.html is
	// served. Only same-origin pages can read that response, so the token is
	// unavailable to other local web pages.
	tokenPlaceholder = "__ASK_API_TOKEN__" // #nosec G101 -- template marker, not a credential

	// maxRequestBodySize limits the maximum size of request bodies (1MB)
	maxRequestBodySize = 1 << 20

	serverReadHeaderTimeout = 10 * time.Second
	serverReadTimeout       = 30 * time.Second
	// serverWriteTimeout applies to ordinary requests. Handlers that run
	// subprocesses extend their own deadline (see extendWriteDeadline).
	serverWriteTimeout = 60 * time.Second
	serverIdleTimeout  = 120 * time.Second
)

// contentSecurityPolicy restricts the UI to its own scripts and styles. Images
// may additionally come from GitHub avatars (owner icons) and data: URIs
// (emoji icons).
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self' data: https://github.com https://avatars.githubusercontent.com; " +
	"connect-src 'self'; " +
	"font-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// wailsOrigins are the origins used by the Wails desktop webview on the
// supported platforms.
var wailsOrigins = []string{
	"wails://wails",
	"wails://wails.localhost",
	"http://wails.localhost",
	"https://wails.localhost",
}

// Server represents the HTTP server
type Server struct {
	port    int
	version string
	// token is the API token embedded in index.html and required as
	// X-Ask-Token on every /api/ request.
	token string
	// loginToken is the launch token carried by the URL `ask serve` prints
	// (/?token=...). Presenting it creates a browser session.
	loginToken string
	// session is the value of the session cookie issued for a valid
	// loginToken. The standalone server serves index.html (and with it the
	// API token) only to requests that carry it.
	session string

	mu       sync.Mutex
	server   *http.Server
	listener net.Listener
	closed   bool

	rootMu sync.RWMutex
	root   string

	index localIndex
}

// New creates a new Server instance. The project root defaults to the current
// working directory; use SetProjectRoot to change it.
func New(port int, version string) *Server {
	root, err := os.Getwd()
	if err != nil {
		root = "."
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return &Server{
		port:       port,
		version:    version,
		token:      newToken(),
		loginToken: newToken(),
		session:    newToken(),
		root:       root,
	}
}

// newToken returns 32 random bytes, hex encoded.
func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b)
}

// Listen binds the server's TCP listener on 127.0.0.1. When the configured
// port is 0 an ephemeral port is chosen and reported by Port and URL.
func (s *Server) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(s.port)))
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.listener = ln
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	}
	s.mu.Unlock()
	return ln, nil
}

// Port returns the port the server listens on.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// URL returns the address of the web UI, without credentials. Opening it
// without a session shows how to obtain the login link (see LoginURL).
func (s *Server) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/", s.Port())
}

// LoginURL returns the address of the web UI including the per-launch login
// token. Opening it signs the browser in (see handleIndex). Treat it like a
// password: anyone who has it can use the UI while the server runs.
func (s *Server) LoginURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?%s=%s", s.Port(), loginTokenParam, s.loginToken)
}

// Serve serves HTTP on ln until Stop is called. It returns
// http.ErrServerClosed after a graceful shutdown.
func (s *Server) Serve(ln net.Listener) error {
	handler, err := s.standaloneHandler()
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       serverIdleTimeout,
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = ln.Close()
		return http.ErrServerClosed
	}
	s.server = srv
	s.mu.Unlock()

	return srv.Serve(ln)
}

// Start listens on the configured port and serves until Stop is called.
func (s *Server) Start() error {
	ln, err := s.Listen()
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Stop gracefully stops the server. It is safe to call before Serve has
// started; a later Serve then returns http.ErrServerClosed immediately.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	srv := s.server
	ln := s.listener
	s.mu.Unlock()

	if srv != nil {
		return srv.Shutdown(ctx)
	}
	if ln != nil {
		if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			return err
		}
	}
	return nil
}

// routes returns the mux with API routes and static assets.
//
// requireSession selects the standalone behavior: index.html (which embeds
// the API token) is served only to browsers holding the session cookie. The
// Wails handler passes false; it is reachable only from the in-process
// webview, never over TCP.
func (s *Server) routes(requireSession bool) (*http.ServeMux, error) {
	static, err := s.staticHandler(requireSession)
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/skills", s.handleSkills)
	mux.HandleFunc("/api/skills/search", s.handleSkillSearch)
	mux.HandleFunc("/api/skills/install", s.handleSkillInstall)
	mux.HandleFunc("/api/skills/uninstall", s.handleSkillUninstall)
	mux.HandleFunc("/api/skills/link", s.handleSkillLink)
	mux.HandleFunc("/api/skills/scan", s.handleSkillScan)
	mux.HandleFunc("/api/skills/import", s.handleSkillImport)
	mux.HandleFunc("/api/skills/files", s.handleSkillFiles)
	mux.HandleFunc("/api/skills/readme", s.handleSkillReadme)
	mux.HandleFunc("/api/repos", s.handleRepos)
	mux.HandleFunc("/api/repos/add", s.handleRepoAdd)
	mux.HandleFunc("/api/repos/remove", s.handleRepoRemove)
	mux.HandleFunc("/api/repos/sync", s.handleRepoSync)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/config/update", s.handleConfigUpdate)
	mux.HandleFunc("/api/cache/clear", s.handleCacheClear)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		jsonError(w, "Not found", http.StatusNotFound)
	})
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.Handle("/", static)
	return mux, nil
}

// standaloneHandler is the handler used by `ask serve` on a real TCP socket.
//
// It always requires the session cookie for index.html; nothing in a request
// can switch that off (the Wails behavior exists only in Handler, which is
// never attached to a socket).
func (s *Server) standaloneHandler() (http.Handler, error) {
	mux, err := s.routes(true)
	if err != nil {
		return nil, err
	}
	port := s.Port()
	origins := []string{
		fmt.Sprintf("http://127.0.0.1:%d", port),
		fmt.Sprintf("http://localhost:%d", port),
		fmt.Sprintf("http://[::1]:%d", port),
	}
	return securityHeadersMiddleware(
		s.hostCheckMiddleware(
			originMiddleware(origins,
				s.tokenMiddleware(mux)))), nil
}

// Handler returns the HTTP handler for the Wails desktop app. It serves both
// the UI assets (with the API token injected into index.html) and the API,
// so the desktop app must not configure separate static Assets.
func (s *Server) Handler() http.Handler {
	mux, err := s.routes(false)
	if err != nil {
		// The embedded assets are part of the binary; failing here is a
		// build defect, not a runtime condition.
		panic(err)
	}
	return securityHeadersMiddleware(originMiddleware(wailsOrigins, s.tokenMiddleware(mux)))
}

// staticHandler serves the embedded web UI. index.html is rendered once with
// the API token substituted. When requireSession is set, index.html is gated
// by the login flow (see serveIndex).
func (s *Server) staticHandler(requireSession bool) (http.Handler, error) {
	raw, err := fs.ReadFile(web.Assets, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded index.html: %w", err)
	}
	if !bytes.Contains(raw, []byte(tokenPlaceholder)) {
		return nil, errors.New("embedded index.html is missing the API token placeholder")
	}
	index := bytes.ReplaceAll(raw, []byte(tokenPlaceholder), []byte(s.token))
	login, err := fs.ReadFile(web.Assets, "login.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded login.html: %w", err)
	}
	files := http.FileServer(http.FS(web.Assets))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if requireSession {
				s.serveIndex(w, r, index, login)
				return
			}
			writeHTML(w, r, http.StatusOK, index)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r) // no directory listings
			return
		}
		files.ServeHTTP(w, r)
	}), nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// pid lets `ask service start` confirm that the process answering on the
	// port is the one it just launched (and not another ASK server).
	jsonResponse(w, map[string]any{"status": "ok", "service": "ask", "version": s.version, "pid": os.Getpid()})
}

// OpenBrowser opens the default browser to the server URL
func OpenBrowser(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http and https URLs are supported")
	}

	// Reject URLs with characters that could be interpreted as shell metacharacters
	// on Windows (cmd.exe). url.Parse is lenient and allows characters like |, >, <
	// which cmd.exe would interpret as command operators. Also reject () to prevent
	// command grouping, ^ (cmd.exe escape char), ! (delayed expansion), and %
	// (environment variable expansion).
	safeURL := u.String()
	if strings.ContainsAny(safeURL, "|><\"'`()^!%") {
		return fmt.Errorf("URL contains unsafe characters")
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", safeURL)
	case "linux":
		cmd = exec.Command("xdg-open", safeURL)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", strings.ReplaceAll(safeURL, "&", "^&"))
	default:
		return fmt.Errorf("unsupported platform")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap child to avoid zombie process
	return nil
}

// maxSkillNameLength is the maximum allowed length for a skill name.
const maxSkillNameLength = 255

// validateSkillName checks if a skill name is safe (alphanumeric, -, _, ., /, @)
func validateSkillName(name string) error {
	if name == "" {
		return fmt.Errorf("skill name is required")
	}
	if len(name) > maxSkillNameLength {
		return fmt.Errorf("skill name too long (max %d characters)", maxSkillNameLength)
	}
	// Strictly allow only a safe set; this also rules out shell metacharacters.
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' && r != '/' && r != '@' {
			return fmt.Errorf("invalid character in skill name: %c", r)
		}
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("directory traversal not allowed")
	}
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") {
		return fmt.Errorf("invalid skill name")
	}
	return nil
}

// resolveExistingPrefix resolves symlinks in the longest existing prefix of p
// and re-appends the remaining (not yet existing) components. This ensures a
// containment check on a path that does not exist yet still sees through
// symlinked parent directories.
func resolveExistingPrefix(p string) string {
	cur := p
	var rest []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, rest[i])
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
}

// sanitizeAndRestrictPath resolves rawPath (relative paths are relative to
// base, the project root) to an absolute, symlink-resolved path and restricts
// it to the user's home directory or base.
func sanitizeAndRestrictPath(rawPath, base string) (string, error) {
	if strings.ContainsRune(rawPath, 0) {
		return "", fmt.Errorf("invalid path")
	}
	p := rawPath
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve home directory")
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		if base == "" {
			return "", fmt.Errorf("invalid path")
		}
		p = filepath.Join(base, p)
	}
	cleanPath := resolveExistingPrefix(filepath.Clean(p))

	var bases []string
	if home, err := os.UserHomeDir(); err == nil {
		bases = append(bases, realPath(home))
	}
	if base != "" {
		bases = append(bases, realPath(base))
	}
	if len(bases) == 0 {
		return "", fmt.Errorf("cannot determine safe base directory")
	}
	for _, b := range bases {
		if isWithin(cleanPath, b) {
			return cleanPath, nil
		}
	}
	return "", fmt.Errorf("path must be within home directory or project directory")
}

// hostCheckMiddleware rejects requests whose Host header is not a loopback
// address. The server binds to 127.0.0.1, but that alone does not stop a
// DNS-rebinding attack: a remote page can rebind its own hostname to 127.0.0.1
// and reach this server as a same-origin request. Validating the Host header
// closes that gap.
//
// This is applied only to the standalone `ask serve` server (a real TCP socket
// reachable by a browser), not the Wails desktop Handler(), whose webview uses
// a non-loopback Host such as "wails.localhost".
func (s *Server) hostCheckMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host, s.Port()) {
			jsonError(w, "Invalid Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackHost reports whether an HTTP Host header refers to the loopback
// interface (localhost / 127.0.0.1 / ::1). When a port is present it must match
// the server's port. An empty Host is permitted for non-browser clients; a
// DNS-rebinding attack always carries the attacker's hostname in Host.
func isLoopbackHost(host string, port int) bool {
	if host == "" {
		return true
	}
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		// No port component in the Host header.
		h, p = host, ""
	}
	switch h {
	case "localhost", "127.0.0.1", "::1":
	default:
		return false
	}
	if p != "" && p != strconv.Itoa(port) {
		return false
	}
	return true
}

// securityHeadersMiddleware adds security headers to prevent clickjacking,
// script injection and other attacks.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// originMiddleware enforces an exact-match Origin allowlist. Requests that
// carry an Origin header not in the list are rejected outright (browsers
// always send Origin on cross-origin fetches and on POSTs). Requests without
// an Origin header are same-origin navigations or non-browser clients; those
// are still subject to the API token check.
func originMiddleware(allowed []string, next http.Handler) http.Handler {
	allow := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		allow[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !allow[origin] {
				jsonError(w, "Cross-origin request rejected", http.StatusForbidden)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, "+tokenHeader)
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tokenMiddleware requires the per-launch API token on every /api/ request.
func (s *Server) tokenMiddleware(next http.Handler) http.Handler {
	want := []byte(s.token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			got := []byte(r.Header.Get(tokenHeader))
			if len(got) == 0 || subtle.ConstantTimeCompare(got, want) != 1 {
				jsonError(w, "Missing or invalid API token. Reload the page to continue.", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// limitRequestBody is a helper to limit request body size for POST handlers
func limitRequestBody(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
	}
}

// requireJSONContentType checks that POST requests have Content-Type: application/json.
// Cross-origin requests with non-simple content types trigger a CORS preflight,
// which adds a layer of defense on top of the Origin and token checks.
// Returns true if the request is valid; writes an error response and returns false otherwise.
func requireJSONContentType(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return true
	}
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	// Accept "application/json" optionally followed by parameters (e.g., "; charset=utf-8")
	if ct != "application/json" && !strings.HasPrefix(ct, "application/json;") {
		jsonError(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

// JSON response helpers.
// Marshals to buffer first to avoid partial writes on encoding errors.
func jsonResponse(w http.ResponseWriter, data any) {
	buf, err := json.Marshal(data)
	if err != nil {
		log.Printf("failed to encode response: %v", err)
		jsonError(w, "Failed to encode response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	buf = append(buf, '\n')
	_, _ = w.Write(buf)
}

func jsonError(w http.ResponseWriter, message string, code int) {
	jsonErrorDetail(w, message, "", code)
}

// jsonErrorDetail writes {"error": message, "detail": detail}. detail is an
// optional, already-sanitized explanation (e.g. the tail of CLI output).
func jsonErrorDetail(w http.ResponseWriter, message, detail string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	body := map[string]string{"error": message}
	if detail != "" {
		body["detail"] = detail
	}
	buf, err := json.Marshal(body)
	if err != nil {
		_, _ = w.Write([]byte(`{"error":"internal error"}` + "\n"))
		return
	}
	_, _ = w.Write(append(buf, '\n'))
}
