package safemode

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// cookieNamed is the cookie called name that rec sets (nil if none).
func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Task 5.A4b §0.1: the safe-mode page's two cookies follow HOPS's own rule for Secure (api.SecureBehind, passed in
// as Options.Secure; with none, the connection's own TLS): plain HTTP gets no Secure, HTTPS does, for the form
// token when the page is shown, the sign-in when it is made, and the sign-in's clearing at Sign out. The form
// token is HttpOnly as well: the page runs no script (its CSP is default-src 'none') and the token reaches the
// form from the server, so nothing on the page reads the cookie.
func TestSafeModeCookiesAreSecureExactlyOnHTTPS(t *testing.T) {
	for _, c := range []struct {
		name   string
		opts   Options
		https  func(*http.Request)
		secure bool
	}{
		{"plain HTTP, no rule given", Options{}, func(*http.Request) {}, false},
		{"direct HTTPS, no rule given", Options{}, func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, true},
		{"the rule says HTTPS", Options{Secure: func(r *http.Request) bool { return r.Header.Get("X-Forwarded-Proto") == "https" }},
			func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }, true},
		{"the rule says plain HTTP", Options{Secure: func(*http.Request) bool { return false }}, func(*http.Request) {}, false},
	} {
		h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: oldFormDB(t)}, c.opts)
		send := func(method, path string, body url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
			var req *http.Request
			if body == nil {
				req = httptest.NewRequest(method, path, nil)
			} else {
				req = httptest.NewRequest(method, path, strings.NewReader(body.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			c.https(req)
			for _, k := range cookies {
				req.AddCookie(k)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		check := func(what string, k *http.Cookie) {
			t.Helper()
			if k == nil {
				t.Fatalf("%s: %s not set", c.name, what)
			}
			if k.Secure != c.secure || !k.HttpOnly || k.SameSite != http.SameSiteStrictMode || k.Path != "/" {
				t.Fatalf("%s: %s is %+v; want Secure %v, HttpOnly, SameSite Strict, Path /", c.name, what, k, c.secure)
			}
		}
		token := cookieNamed(send(http.MethodGet, "/", nil), csrfCookie)
		check("the form token", token)
		in := send(http.MethodPost, "/safe-mode/sign-in", url.Values{"password": {"the-admin-password"}, csrfField: {token.Value}}, token)
		session := cookieNamed(in, sessionCookie)
		check("the sign-in", session)
		if in.Code != http.StatusSeeOther || session.Value == "" {
			t.Fatalf("%s: not signed in: %d %s", c.name, in.Code, in.Body.String())
		}
		out := send(http.MethodPost, "/safe-mode/sign-out", url.Values{csrfField: {token.Value}}, token, session)
		cleared := cookieNamed(out, sessionCookie)
		check("the sign-in's clearing", cleared)
		if cleared.MaxAge >= 0 || cleared.Value != "" {
			t.Fatalf("%s: Sign out didn't clear the sign-in: %+v", c.name, cleared)
		}
	}
}
