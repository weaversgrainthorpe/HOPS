package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// POST /api/lookup (batch T): the tile dialog's address lookup. Protected and
// CSRF-checked through the route audit; here what it answers and its limits.
func TestLookup_Endpoint(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>My NAS - Login</title></head></html>"))
	}))
	defer site.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>Pi-hole</title></head><body>Pi-hole</body></html>"))
	}))
	defer app.Close()

	router, _ := setupTestRouter(t)
	c := newClient(t, router)

	code, resp := c.do("POST", "/api/lookup", map[string]any{"url": site.URL + "/"})
	if code != 200 || resp["reached"] != true || resp["name"] != "My NAS" || resp["nameSource"] != "title" {
		t.Fatalf("title lookup: %d %v", code, resp)
	}
	code, resp = c.do("POST", "/api/lookup", map[string]any{"url": app.URL})
	if code != 200 || resp["nameSource"] != "app" || resp["name"] != "Pi-hole" || resp["iconUrl"] != "/api/icons/dashboard/pi-hole.svg" {
		t.Fatalf("app lookup: %d %v", code, resp)
	}

	// Not reached is a 200 that says so (never an empty success).
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := "http://" + l.Addr().String() + "/"
	l.Close()
	code, resp = c.do("POST", "/api/lookup", map[string]any{"url": closed})
	if code != 200 || resp["reached"] != false || resp["error"] == nil || resp["name"] != nil {
		t.Fatalf("unreachable: %d %v", code, resp)
	}

	for _, bad := range []any{map[string]any{"url": "ftp://x/"}, map[string]any{"url": ""}, map[string]any{}, "not an object"} {
		if code, resp := c.do("POST", "/api/lookup", bad); code != 400 {
			t.Errorf("%v: %d %v, want 400", bad, code, resp)
		}
	}
	if code, _ := c.do("GET", "/api/lookup", nil); code != 405 {
		t.Errorf("GET: %d, want 405", code)
	}
	big := map[string]any{"url": "http://x/" + strings.Repeat("a", maxLookupBody)}
	if code, _ := c.do("POST", "/api/lookup", big); code != 400 {
		t.Errorf("oversized body: %d, want 400", code)
	}
}

func TestLookup_RateAndConcurrencyLimits(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<title>x</title>"))
	}))
	defer site.Close()
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)

	// All slots busy: refused at once with a reason, never queued silently.
	for i := 0; i < lookupAtOnce; i++ {
		rt.lookupSlots <- struct{}{}
	}
	if code, resp := c.do("POST", "/api/lookup", map[string]any{"url": site.URL}); code != 429 || !strings.Contains(resp["error"].(string), "already looking up") {
		t.Errorf("slots full: %d %v, want 429", code, resp)
	}
	for i := 0; i < lookupAtOnce; i++ {
		<-rt.lookupSlots
	}

	// The per-client rate (the busy-slots refusal above used one).
	ok := 0
	var last int
	for i := 0; i < lookupPerMinute+2; i++ {
		last, _ = c.do("POST", "/api/lookup", map[string]any{"url": site.URL})
		if last == 200 {
			ok++
		}
	}
	if ok != lookupPerMinute-1 || last != 429 {
		t.Errorf("%d lookups allowed (want %d), last %d (want 429)", ok, lookupPerMinute-1, last)
	}
}

// Review 3.7a N2 (R29): when HOPS can't read your detectors, Look up in the tile dialog says so in its own
// place's words: no scan is named (there is none), and one sentence, not two leads run together.
func TestLookup_SaysItCouldntReadYourDetectors(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>My NAS</title></head></html>"))
	}))
	defer site.Close()
	r, router, _ := setupTestRouterInDir(t, t.TempDir())
	db := settingsDBOf(t, r)
	if _, err := db.Exec(`ALTER TABLE detectors RENAME TO detectors_away`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`ALTER TABLE detectors_away RENAME TO detectors`) })
	code, resp := newClient(t, router).do("POST", "/api/lookup", map[string]any{"url": site.URL + "/"})
	warnings, _ := resp["warnings"].([]any)
	if code != 200 || len(warnings) != 1 {
		t.Fatalf("%d, warnings %v; want one", code, resp["warnings"])
	}
	w, _ := warnings[0].(string)
	if !strings.HasPrefix(w, "HOPS couldn't read your detectors") ||
		!strings.Contains(w, ", so it used all its built-in detectors, including any you switched off. Try again;") ||
		strings.Contains(w, "scan") || strings.Contains(w, "A detector could not be used") {
		t.Errorf("warning %q", w)
	}
}
