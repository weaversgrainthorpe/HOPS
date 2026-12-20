package safemode

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// wantPageHeaders: the headers every HOPS answer carries (the main app's, api.setSecurityHeaders, shared through
// SetSharedHeaders): no sniffing, no framing by another site, the address never sent to another site, no camera,
// microphone or the like; and, on a page, a CSP that also says who may frame it.
func wantPageHeaders(t *testing.T, what string, h http.Header, page bool) {
	t.Helper()
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "SAMEORIGIN",
		"Referrer-Policy": "same-origin", "X-XSS-Protection": "0"} {
		if got := h.Get(k); got != v {
			t.Errorf("%s: %s is %q, want %q", what, k, got, v)
		}
	}
	if pp := h.Get("Permissions-Policy"); !strings.Contains(pp, "camera=()") || !strings.Contains(pp, "microphone=()") {
		t.Errorf("%s: Permissions-Policy %q", what, pp)
	}
	if page {
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self'") || !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: CSP %q, want default-src 'none' and frame-ancestors 'self'", what, csp)
		}
	}
}

// Task 5.A4b §6: the can't-start page (with its sign-in form) and the updating page carry the main app's frame,
// referrer, sniffing and permissions rules on every answer: the page, its JSON, its probe picture, and the
// sign-in's answers. Another site can't frame the sign-in.
func TestSafeModeAndUpdatingPagesCarryThePageHeaders(t *testing.T) {
	h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: oldFormDB(t)}, Options{})
	for _, c := range []struct {
		what string
		req  *http.Request
		page bool
	}{
		{"the can't-start page", httptest.NewRequest(http.MethodGet, "/", nil), true},
		{"its JSON", httptest.NewRequest(http.MethodGet, "/api/health", nil), false},
		{"its probe picture", httptest.NewRequest(http.MethodGet, restartProbePath+"?not=x", nil), false},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, c.req)
		wantPageHeaders(t, c.what, rec.Header(), c.page)
	}
	wantPageHeaders(t, "a wrong sign-in", postSignIn(h, "wrong").Header(), true)
	wantPageHeaders(t, "a sign-in", postSignIn(h, "the-admin-password").Header(), false)
	wantPageHeaders(t, "a stale sign-out form", postForm(h, "/safe-mode/sign-out", "", "", url.Values{}).Header(), true)

	started := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	u := UpdatingHandler(started, func() time.Time { return started.Add(time.Minute) })
	for _, c := range []struct {
		what string
		path string
		page bool
	}{{"the updating page", "/", true}, {"its JSON", "/api/health", false}, {"its probe picture", restartProbePath + "?not=x", false}} {
		rec := httptest.NewRecorder()
		u.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		wantPageHeaders(t, "updating: "+c.what, rec.Header(), c.page)
	}
}
