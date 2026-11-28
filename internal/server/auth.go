package server

import (
	"crypto/subtle"
	"net/http"
	"strconv"
)

// Login flow of the standalone server (`ask serve`), modeled on Jupyter:
//
//  1. `ask serve` prints (and opens) LoginURL: http://127.0.0.1:PORT/?token=T.
//  2. GET /?token=T with the right T sets an HttpOnly, SameSite=Strict session
//     cookie and redirects (303) to "/", so the token does not linger in the
//     address bar, history or Referer headers.
//  3. index.html, which embeds the API token, is served only to requests that
//     carry the session cookie. Everyone else gets a static page explaining
//     how to obtain the link.
//
// The API itself keeps requiring the X-Ask-Token header plus the Origin and
// Host checks. Cookies are not isolated by port, so a page on another
// localhost port may cause the browser to send the session cookie, but it
// still cannot read index.html (same-origin policy) and so never learns the
// API token.

// loginTokenParam is the query parameter carrying the launch token.
const loginTokenParam = "token"

// sessionCookieName is per port: cookies are shared between all ports of a
// host, and two ASK servers on different ports must not overwrite each
// other's session.
func (s *Server) sessionCookieName() string {
	return "ask_session_" + strconv.Itoa(s.Port())
}

// hasSession reports whether r carries this server's session cookie.
func (s *Server) hasSession(r *http.Request) bool {
	c, err := r.Cookie(s.sessionCookieName())
	if err != nil || c.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.session)) == 1
}

// validLoginToken compares a presented launch token in constant time.
func (s *Server) validLoginToken(got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.loginToken)) == 1
}

// serveIndex implements the gate in front of index.html for the standalone
// server. index is the rendered UI (with the API token), login the static
// help page (with no secrets).
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request, index, login []byte) {
	query := r.URL.Query()
	if query.Has(loginTokenParam) {
		if !s.validLoginToken(query.Get(loginTokenParam)) {
			writeHTML(w, r, http.StatusUnauthorized, login)
			return
		}
		// #nosec G124 -- the UI is served over plain HTTP on loopback only;
		// Secure would make browsers drop the cookie. HttpOnly and
		// SameSite=Strict are set.
		http.SetCookie(w, &http.Cookie{
			Name:     s.sessionCookieName(),
			Value:    s.session,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			// No Expires/Max-Age: a browser-session cookie. The server
			// generates a new secret on every launch anyway.
		})
		// Drop the token from the URL.
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !s.hasSession(r) {
		writeHTML(w, r, http.StatusUnauthorized, login)
		return
	}
	writeHTML(w, r, http.StatusOK, index)
}

// writeHTML writes an HTML document (headers only for HEAD requests).
func writeHTML(w http.ResponseWriter, r *http.Request, code int, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}
