package safemode

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The page's sign-in asks only for the password, like HOPS's own (owner, 2026-12-13): no username to type, and
// the one admin is signed in whatever its name, in both forms of the database.
func TestSafeModeSignInAsksOnlyForThePassword(t *testing.T) {
	for _, c := range []struct {
		name, rename string
		db           func(*testing.T) string
	}{
		{"old form", `UPDATE users SET username = 'keeper'`, oldFormDB},
		{"new form", `UPDATE admin SET username = 'keeper'`, newFormDB},
	} {
		path := c.db(t)
		db, err := database.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(c.rename); err != nil {
			t.Fatal(err)
		}
		db.Close()
		h := Handler(&database.UnsafeStartError{Msg: "x", Lead: "y", DB: path}, Options{})
		page := httptest.NewRecorder()
		h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
		body := page.Body.String()
		if strings.Contains(body, ">Username<") || !strings.Contains(body, `autocomplete="username"`) ||
			!strings.Contains(body, " hidden") {
			t.Fatalf("%s: the page asks for a username, or carries no hidden name for password managers:\n%s", c.name, body)
		}
		token := ""
		for _, k := range page.Result().Cookies() {
			if k.Name == csrfCookie {
				token = k.Value
			}
		}
		rec := postForm(h, "/safe-mode/sign-in", token, token, url.Values{"password": {"the-admin-password"}})
		signed := false
		for _, k := range rec.Result().Cookies() {
			if k.Name == sessionCookie && k.Value != "" {
				signed = true
			}
		}
		if !signed {
			t.Fatalf("%s: the admin's password alone didn't sign in: %s", c.name, rec.Body.String())
		}
		if strings.Contains(strings.ToLower(wrongSignInText), "user") {
			t.Fatalf("the wrong-password words mention a username: %q", wrongSignInText)
		}
	}
}
