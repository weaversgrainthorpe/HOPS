package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const chromeOnWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// fakeClock is a movable clock for the lease store.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// leaseSetup is a router with d1 (and d2) seeded, two signed-in clients
// (editor A on Chrome on Windows, B elsewhere) and a movable clock.
func leaseSetup(t *testing.T) (*Router, http.Handler, *apiClient, *apiClient, *fakeClock) {
	t.Helper()
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	seed(t, db)
	addD2(t, db)
	clk := &fakeClock{t: time.Date(2026, 11, 13, 10, 42, 0, 0, time.Local)}
	r.leases.now = clk.now
	a := newClient(t, h)
	a.ua = chromeOnWindows
	b := newClient(t, h)
	b.ua = "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
	return r, h, a, b, clk
}

// take takes (or renews, with c.lease set) the lease on id as c, and keeps the token.
func take(t *testing.T, c *apiClient, id string, active bool) (int, map[string]interface{}) {
	t.Helper()
	code, resp := c.do("POST", "/api/dashboards/"+id+"/edit-lease", map[string]interface{}{"token": c.lease, "active": active})
	if code == 200 {
		c.lease, _ = resp["token"].(string)
	}
	return code, resp
}

func release(t *testing.T, c *apiClient, id string) map[string]interface{} {
	t.Helper()
	code, resp := c.do("DELETE", "/api/dashboards/"+id+"/edit-lease", map[string]interface{}{"token": c.lease})
	if code != 200 {
		t.Fatalf("release: %d %v", code, resp)
	}
	return resp
}

const wantRefusal = "\"First\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first."

// assertLeaseRefusal checks a 409 lease refusal and its words.
func assertLeaseRefusal(t *testing.T, what string, code int, resp map[string]interface{}, want string) {
	t.Helper()
	if code != http.StatusConflict || resp["editLease"] != true || resp["error"] != want || resp["detail"] != want {
		t.Fatalf("%s: want 409 %q, got %d %v", what, want, code, resp)
	}
	if resp["holderLabel"] != "Chrome on Windows" || resp["sinceText"] != "10:42" || resp["since"] == "" {
		t.Fatalf("%s: lease fields: %v", what, resp)
	}
}

func TestEditLease_TakeRenewRelease(t *testing.T) {
	_, _, a, b, clk := leaseSetup(t)

	code, resp := take(t, a, "d1", true)
	if code != 200 || !editLeaseToken.MatchString(a.lease) || resp["holderLabel"] != "Chrome on Windows" || resp["retaken"] != false {
		t.Fatalf("take: %d %v", code, resp)
	}
	since := resp["since"]

	// B can't take it: the refusal names the dashboard, the browser and the time.
	code, resp = take(t, b, "d1", true)
	assertLeaseRefusal(t, "B's take", code, resp, wantRefusal)
	if b.lease != "" {
		t.Fatal("a refused take gave a token")
	}
	// Another dashboard is free.
	if code, resp := take(t, b, "d2", true); code != 200 {
		t.Fatalf("B on d2: %d %v", code, resp)
	}

	// A renews: same token, same "since".
	clk.add(90 * time.Second)
	tok := a.lease
	code, resp = take(t, a, "d1", false)
	if code != 200 || a.lease != tok || resp["since"] != since || resp["retaken"] != false {
		t.Fatalf("renew: %d %v", code, resp)
	}
	// Still A's, 90 s after the renewal (the 2-minute window counts from it).
	clk.add(90 * time.Second)
	b.lease = ""
	if code, resp := take(t, b, "d1", true); code != 409 {
		t.Fatalf("after a renewal B took it: %d %v", code, resp)
	}

	// Releasing with a token that doesn't hold it releases nothing.
	other := &apiClient{t: t, h: b.h, token: b.token, csrf: b.csrf, lease: strings.Repeat("ab", 16)}
	if r := release(t, other, "d1"); r["released"] != false {
		t.Fatalf("a wrong token released it: %v", r)
	}
	if r := release(t, a, "d1"); r["released"] != true {
		t.Fatalf("release: %v", r)
	}
	b.lease = ""
	if code, resp := take(t, b, "d1", true); code != 200 {
		t.Fatalf("after release: %d %v", code, resp)
	}

	// Bad requests.
	if code, _ := a.do("POST", "/api/dashboards/d1/edit-lease", map[string]interface{}{"token": "guess"}); code != 400 {
		t.Errorf("a token HOPS didn't make: %d", code)
	}
	if code, _ := a.do("POST", "/api/dashboards/nope/edit-lease", map[string]interface{}{"token": ""}); code != 404 {
		t.Errorf("unknown dashboard: %d", code)
	}
	if code, _ := a.do("DELETE", "/api/dashboards/d1/edit-lease", map[string]interface{}{}); code != 400 {
		t.Errorf("release without a token: %d", code)
	}
	if code, _ := a.do("PUT", "/api/dashboards/d1/edit-lease", map[string]interface{}{}); code != 405 {
		t.Errorf("PUT: %d", code)
	}
}

// Admin-only and CSRF-checked, like every dashboard write.
func TestEditLease_AdminOnlyAndCSRF(t *testing.T) {
	_, h, a, _, _ := leaseSetup(t)
	for _, m := range []string{"POST", "DELETE"} {
		req := httptest.NewRequest(m, "/api/dashboards/d1/edit-lease", strings.NewReader(`{"token":""}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s signed out: %d", m, w.Code)
		}
		req = httptest.NewRequest(m, "/api/dashboards/d1/edit-lease", strings.NewReader(`{"token":""}`))
		req.Header.Set("Authorization", "Bearer "+a.token)
		req.Header.Set("Content-Type", "application/json")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s without CSRF: %d", m, w.Code)
		}
	}
}

func TestEditLease_Expiry(t *testing.T) {
	r, _, a, b, clk := leaseSetup(t)

	// 2 minutes without a renewal.
	take(t, a, "d1", true)
	clk.add(119 * time.Second)
	if code, _ := take(t, b, "d1", true); code != 409 {
		t.Fatalf("expired early: %d", code)
	}
	clk.add(time.Second)
	if code, resp := take(t, b, "d1", true); code != 200 {
		t.Fatalf("not expired after 2 minutes: %d %v", code, resp)
	}
	// A's renewal now finds B holding it.
	code, resp := take(t, a, "d1", false)
	if code != 409 || resp["editLease"] != true {
		t.Fatalf("A renewed over B: %d %v", code, resp)
	}
	release(t, b, "d1")

	// A renewal of a lost lease (a restart) takes it again with the same token.
	tok := a.lease
	r.leases.mu.Lock()
	r.leases.m = map[string]*editLease{}
	r.leases.mu.Unlock()
	code, resp = take(t, a, "d1", false)
	if code != 200 || resp["retaken"] != true || a.lease != tok {
		t.Fatalf("retake: %d %v", code, resp)
	}

	// The dashboard's edit idle timeout: renewals without changes don't keep it.
	if code, resp := putSettings(t, b, "d2", map[string]interface{}{"editIdleTimeoutMinutes": 1}, 1); code != 200 {
		t.Fatalf("idle setting: %d %v", code, resp)
	}
	a.lease = ""
	take(t, a, "d2", true)
	clk.add(50 * time.Second)
	take(t, a, "d2", false) // a timer renewal: no change made
	clk.add(15 * time.Second)
	b.lease = ""
	if code, resp := take(t, b, "d2", true); code != 200 {
		t.Fatalf("idle lease still held: %d %v", code, resp)
	}
	// An active renewal (an apply) keeps it.
	release(t, b, "d2")
	a.lease = ""
	take(t, a, "d2", true)
	clk.add(50 * time.Second)
	take(t, a, "d2", true)
	clk.add(15 * time.Second)
	b.lease = ""
	if code, _ := take(t, b, "d2", true); code != 409 {
		t.Fatalf("an active lease expired: %d", code)
	}
}

// leaseWrite is one write that a lease guards. do runs it as c against the
// current stored state (fresh revision) and returns the answer.
type leaseWrite struct {
	name string
	do   func(t *testing.T, c *apiClient) (int, map[string]interface{})
}

func currentRev(t *testing.T, c *apiClient, id string) int {
	t.Helper()
	n, _ := intRevision(v3Body(t, c, id)["revision"])
	return n
}

func leaseWrites() []leaseWrite {
	return []leaseWrite{
		{"dashboard PUT", func(t *testing.T, c *apiClient) (int, map[string]interface{}) {
			d := v3Body(t, c, "d1")
			d["name"] = "First"
			return v3Put(c, "d1", d, d["revision"])
		}},
		{"DELETE", func(t *testing.T, c *apiClient) (int, map[string]interface{}) {
			return c.do("DELETE", fmt.Sprintf("/api/dashboards/d1?revision=%d", currentRev(t, c, "d1")), nil)
		}},
		{"dashboard PUT with its settings", func(t *testing.T, c *apiClient) (int, map[string]interface{}) {
			return putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, currentRev(t, c, "d1"))
		}},
		{"remove unknown fields", func(t *testing.T, c *apiClient) (int, map[string]interface{}) {
			return c.do("POST", "/api/dashboards/d1/unknown-fields/remove", map[string]interface{}{"revision": currentRev(t, c, "d1")})
		}},
	}
}

// Each guarded write is refused with the words while another token holds the
// lease (nothing written), and allowed under the holder's own token, after a
// release and after an expiry.
func TestEditLease_WritesRefusedUnderAnotherToken(t *testing.T) {
	for _, wr := range leaseWrites() {
		for _, then := range []string{"same token", "release", "expiry"} {
			t.Run(wr.name+"/"+then, func(t *testing.T) {
				r, _, a, b, clk := leaseSetup(t)
				take(t, a, "d1", true)

				before := storedRaw(r.db)
				code, resp := wr.do(t, b) // no token
				assertLeaseRefusal(t, wr.name+" without a token", code, resp, wantRefusal)
				b.lease = strings.Repeat("cd", 16) // someone else's token
				code, resp = wr.do(t, b)
				assertLeaseRefusal(t, wr.name+" under another token", code, resp, wantRefusal)
				if storedRaw(r.db) != before {
					t.Fatalf("%s: a refused write changed the stored document", wr.name)
				}

				switch then {
				case "same token":
					b.lease = a.lease
				case "release":
					release(t, a, "d1")
					b.lease = ""
				case "expiry":
					clk.add(editLeaseRenewWindow)
					b.lease = ""
				}
				if code, resp := wr.do(t, b); code != 200 {
					t.Fatalf("%s after %s: %d %v", wr.name, then, code, resp)
				}
			})
		}
	}
}

// Restore and factory reset replace every dashboard: refused while any lease
// is live, naming the first and counting the rest; allowed once released.
// On the tables (phase 3.9 b12u).
func TestEditLease_RestoreAndResetRefusedWhileAnyLeaseIsLive(t *testing.T) {
	_, h, a, b, clk := leaseSetupTables(t)
	code, made := b.do("POST", "/api/backups", map[string]string{"reason": "by-you"})
	name, _ := made["name"].(string)
	if code != 200 || name == "" {
		t.Fatalf("create backup: %d %v", code, made)
	}
	take(t, a, "d1", true)

	code, resp := b.do("POST", "/api/backups/"+name, restoreBody)
	assertLeaseRefusal(t, "restore", code, resp, "Nothing was restored: "+wantRefusal)
	code, resp = b.do("POST", "/api/config/reset", nil)
	assertLeaseRefusal(t, "reset", code, resp, "Nothing was reset: "+wantRefusal)

	// Two dashboards: the one edited longest is named, the other counted.
	clk.add(time.Minute)
	b.ua = chromeOnWindows
	take(t, b, "d2", true)
	c := newClient(t, h) // a third sign-in: both leases are someone else's
	code, resp = c.do("POST", "/api/config/reset", nil)
	want := "Nothing was reset: \"First\" is being edited in another browser (Chrome on Windows, since 10:42), and so is 1 other dashboard. Save or discard there first."
	assertLeaseRefusal(t, "reset, two leases", code, resp, want)
	if resp["others"] != float64(1) {
		t.Fatalf("others: %v", resp)
	}

	release(t, a, "d1")
	release(t, b, "d2")
	if code, resp := b.do("POST", "/api/config/reset", nil); code != 200 {
		t.Fatalf("reset after release: %d %v", code, resp)
	}
	if code, resp := b.do("POST", "/api/backups/"+name, restoreBody); code != 200 {
		t.Fatalf("restore after release: %d %v", code, resp)
	}
}

func TestHolderLabel(t *testing.T) {
	for ua, want := range map[string]string{
		chromeOnWindows: "Chrome on Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15":                      "Safari on macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1": "Safari on iPhone",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":           "Edge on Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                  "Firefox on Linux",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36":                   "Chrome on Android",
		"curl/8.5.0": "an unknown browser",
		"":           "an unknown browser",
		// Nothing of the header itself ever comes out.
		"Secret-Token-abc123 (Windows)": "a browser on Windows",
	} {
		if got := holderLabel(ua); got != want {
			t.Errorf("holderLabel(%q) = %q, want %q", ua, got, want)
		}
	}
}

// A signed-out editor holds nothing: its lease stops blocking at once, not two minutes later.
func TestEditLease_EndsWithItsSignIn(t *testing.T) {
	_, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	if code, _ := take(t, b, "d1", true); code != 409 {
		t.Fatalf("not held: %d", code)
	}
	if code, resp := a.do("POST", "/api/auth/logout", nil); code != 200 {
		t.Fatalf("logout: %d %v", code, resp)
	}
	if code, resp := take(t, b, "d1", true); code != 200 {
		t.Fatalf("a signed-out editor's lease still blocks: %d %v", code, resp)
	}
}

// The lease refuses another sign-in only: the holder's own sign-in (another tab of the same
// browser, whose own check refuses first) is not refused by the server, token or not.
func TestEditLease_SameSignInIsNotRefused(t *testing.T) {
	_, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	same := &apiClient{t: t, h: a.h, token: a.token, csrf: a.csrf} // the same sign-in, no token
	for _, wr := range leaseWrites() {
		if wr.name == "DELETE" {
			continue // ends d1
		}
		if code, resp := wr.do(t, same); code != 200 {
			t.Fatalf("%s from the holder's own sign-in: %d %v", wr.name, code, resp)
		}
	}
	_ = b
	// Import Replace and the factory reset: TestEditLeaseTables_SameSignInIsNotRefused (on the tables).
}

// The holder's own sign-in, on the tables (phase 3.9 b12u; was the import Replace and reset parts of
// TestEditLease_SameSignInIsNotRefused): an import Replace of the dashboard it holds, and a factory reset (only other
// sign-ins' leases count), are not refused.
func TestEditLeaseTables_SameSignInIsNotRefused(t *testing.T) {
	_, _, a, _, _ := leaseSetupTables(t)
	take(t, a, "d1", true)
	same := &apiClient{t: t, h: a.h, token: a.token, csrf: a.csrf} // the same sign-in, no token
	if code, resp := chooseTables(t, same, same.export("?scope=dashboards"), "replace", "skip", "skip"); code != 200 {
		t.Fatalf("import Replace from the holder's own sign-in: %d %v", code, resp)
	}
	if code, resp := same.do("POST", "/api/config/reset", nil); code != 200 {
		t.Fatalf("reset from the holder's own sign-in: %d %v", code, resp)
	}
}

// An import Replace is refused with the words while another token holds the lease (nothing changed), and goes ahead
// under the holder's own token, after a release and after an expiry (phase 3.9 b12u; was the "import Replace" row of
// TestEditLease_WritesRefusedUnderAnotherToken, on the old copy).
func TestEditLeaseTables_ImportReplaceRefusedUnderAnotherToken(t *testing.T) {
	for _, then := range []string{"same token", "release", "expiry"} {
		t.Run(then, func(t *testing.T) {
			r, _, a, b, clk := leaseSetupTables(t)
			take(t, a, "d1", true)
			replace := func() (int, map[string]interface{}) {
				return chooseTables(t, b, b.export("?scope=dashboards"), "replace", "skip", "skip")
			}
			before := tablesDump(t, r.storeDB)
			code, resp := replace() // no token
			assertLeaseRefusal(t, "import Replace without a token", code, resp, wantRefusal)
			b.lease = strings.Repeat("cd", 16) // someone else's token
			code, resp = replace()
			assertLeaseRefusal(t, "import Replace under another token", code, resp, wantRefusal)
			if tablesDump(t, r.storeDB) != before {
				t.Fatal("a refused import Replace changed the dashboards")
			}
			switch then {
			case "same token":
				b.lease = a.lease
			case "release":
				release(t, a, "d1")
				b.lease = ""
			case "expiry":
				clk.add(editLeaseRenewWindow)
				b.lease = ""
			}
			if code, resp := replace(); code != 200 {
				t.Fatalf("import Replace after %s: %d %v", then, code, resp)
			}
		})
	}
}

// Review I-1: a lease that lapsed through idleness is not revived by a renewal without a change,
// so an idle editor stops blocking others; a change brings it back.
func TestEditLease_IdleLapseIsNotRevivedByTimerRenewals(t *testing.T) {
	_, _, a, b, clk := leaseSetup(t)
	if code, resp := putSettings(t, b, "d2", map[string]interface{}{"editIdleTimeoutMinutes": 1}, 1); code != 200 {
		t.Fatalf("idle setting: %d %v", code, resp)
	}
	take(t, a, "d2", true)
	for i := 0; i < 4; i++ { // timer renewals every 50 s, no change: idle since the take
		clk.add(50 * time.Second)
		code, resp := take(t, a, "d2", false)
		if code != 200 {
			t.Fatalf("renewal %d: %d %v", i, code, resp)
		}
		if i >= 1 && resp["idle"] != true {
			t.Fatalf("renewal %d after the idle timeout should say idle: %v", i, resp)
		}
	}
	// Idle for 200 s with renewals all along: B is not refused.
	if code, resp := putSettings(t, b, "d2", map[string]interface{}{"statusCheckIntervalMinutes": 9}, currentRev(t, b, "d2")); code != 200 {
		t.Fatalf("an idle lease refused a write: %d %v", code, resp)
	}
	// A change on A brings it back (nobody took it meanwhile).
	if code, resp := take(t, a, "d2", true); code != 200 || resp["idle"] == true {
		t.Fatalf("active renewal: %d %v", code, resp)
	}
	b.lease = ""
	if code, _ := take(t, b, "d2", true); code != 409 {
		t.Fatalf("a revived lease didn't block: %d", code)
	}
}

// With the idle timeout at 0 (none), a lease still lapses after an hour without a change.
func TestEditLease_NoIdleTimeoutStillLapsesAfterAnHour(t *testing.T) {
	_, _, a, b, clk := leaseSetup(t)
	if code, resp := putSettings(t, b, "d2", map[string]interface{}{"editIdleTimeoutMinutes": 0}, 1); code != 200 {
		t.Fatalf("idle setting: %d %v", code, resp)
	}
	take(t, a, "d2", true)
	for elapsed := time.Duration(0); elapsed < editLeaseNoIdleCap-time.Minute; elapsed += time.Minute {
		clk.add(time.Minute)
		take(t, a, "d2", false)
	}
	if code, _ := take(t, b, "d2", true); code != 409 {
		t.Fatalf("lapsed before the hour: %d", code)
	}
	for i := 0; i < 2; i++ { // still renewed every minute, still no change
		clk.add(time.Minute)
		take(t, a, "d2", false)
	}
	if code, resp := take(t, b, "d2", true); code != 200 {
		t.Fatalf("still held after an hour without a change: %d %v", code, resp)
	}
}

// Take over editing: another sign-in ends the lease and takes it. The old holder's renewals and
// saves are refused in words (it keeps its changes); admin-only and CSRF-checked like the rest.
func TestEditLease_TakeOver(t *testing.T) {
	_, h, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	aTok := a.lease

	// Without CSRF: refused before anything.
	req := httptest.NewRequest("POST", "/api/dashboards/d1/edit-lease", strings.NewReader(`{"token":"","takeOver":true}`))
	req.Header.Set("Authorization", "Bearer "+b.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("take over without CSRF: %d", rec.Code)
	}

	code, resp := b.do("POST", "/api/dashboards/d1/edit-lease", map[string]interface{}{"token": "", "takeOver": true})
	if code != 200 || resp["takenOver"] != true || resp["token"] == aTok {
		t.Fatalf("take over: %d %v", code, resp)
	}
	b.lease = resp["token"].(string)

	// A's renewal and A's save are refused, saying it was taken over.
	want := "Editing \"First\" was taken over in another browser (Firefox on Linux, at 10:42). Your changes here were not saved there."
	code, resp = take(t, a, "d1", false)
	if code != 409 || resp["takenOver"] != true || resp["error"] != want {
		t.Fatalf("A's renewal: %d %v", code, resp)
	}
	d := v3Body(t, a, "d1")
	code, resp = v3Put(a, "d1", d, d["revision"]) // a.lease is still A's old token
	if code != 409 || resp["error"] != want {
		t.Fatalf("A's save: %d %v", code, resp)
	}
	// A third sign-in is now refused by B's lease; B's own save works.
	c := newClient(t, h)
	if code, _ := c.do("DELETE", fmt.Sprintf("/api/dashboards/d1?revision=%d", currentRev(t, c, "d1")), nil); code != 409 {
		t.Fatalf("B's lease didn't block: %d", code)
	}
	if code, resp := v3Put(b, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("B's save: %d %v", code, resp)
	}
	// Without a live lease there is nothing to take over: a plain take.
	release(t, b, "d1")
	b.lease = ""
	if code, resp := b.do("POST", "/api/dashboards/d2/edit-lease", map[string]interface{}{"token": "", "takeOver": true}); code != 200 || resp["takenOver"] != false {
		t.Fatalf("take over of a free dashboard: %d %v", code, resp)
	}
}

// Review M-5: a password change ends every other sign-in's leases and keeps the caller's.
func TestEditLease_PasswordChangeKeepsOnlyTheCallersLeases(t *testing.T) {
	r, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	take(t, b, "d2", true)
	if code, resp := a.do("POST", "/api/auth/change-password", map[string]interface{}{"oldPassword": "admin", "newPassword": "a-new-password-1"}); code != 200 {
		t.Fatalf("change password: %d %v", code, resp)
	}
	r.leases.mu.Lock()
	defer r.leases.mu.Unlock()
	if _, ok := r.leases.m["d2"]; ok {
		t.Fatal("another sign-in's lease outlived the password change")
	}
	if l, ok := r.leases.m["d1"]; !ok || l.session == a.token {
		t.Fatalf("the caller's lease was dropped or not moved to its new sign-in: %+v", l)
	}
}

// Restart HOPS applies a waiting restore, which replaces every dashboard: refused, like Restore, while
// any dashboard is being edited (Task 62). With no restore waiting a restart changes no data, so no lease
// stops it.
func TestEditLease_RestartRefusedWhileARestoreWaitsAndALeaseIsLive(t *testing.T) {
	old := restartDelay.Load()
	restartDelay.Store(int64(time.Hour)) // never actually shut the test router down
	t.Cleanup(func() { restartDelay.Store(old) })
	_, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	if code, resp := b.do("POST", "/api/restart", nil); code != 200 {
		t.Fatalf("restart with no restore waiting: %d %v", code, resp)
	}
	release(t, a, "d1")
	_, _, name := backupsOf(t, b)
	if code, resp := b.do("POST", "/api/backups/"+name, restoreBody); code != 200 {
		t.Fatalf("restore: %d %v", code, resp)
	}
	take(t, a, "d1", true)
	code, resp := b.do("POST", "/api/restart", nil)
	assertLeaseRefusal(t, "restart with a restore waiting", code, resp, "Not restarted, so the waiting restore wasn't applied: "+wantRefusal)
	release(t, a, "d1")
	if code, resp := b.do("POST", "/api/restart", nil); code != 200 {
		t.Fatalf("restart after release: %d %v", code, resp)
	}
}
