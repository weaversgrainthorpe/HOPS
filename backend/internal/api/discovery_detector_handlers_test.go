package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

func errText(out map[string]interface{}) string {
	s, _ := out["error"].(string)
	return s
}

func detectorListRaw(t *testing.T, c *apiClient) string {
	t.Helper()
	req := authedRequest("GET", "/api/discovery/detectors", strings.NewReader(""), c.token, c.csrf)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestCreateDetectorWithPatterns(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "pat-test", "ports": []int{8123},
		"bodyPatterns":   []string{`hello\s+world`},
		"titlePatterns":  []string{`^my app`},
		"headerPatterns": []string{`server: nginx/1\.\d+`},
		"certNames":      []string{"myapp.local"},
		"certPatterns":   []string{`^myapp-\d+`},
	})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	// Read back through the list the Discovery settings page reads.
	code, list := c.do("GET", "/api/discovery/detectors", nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d", code)
	}
	var got map[string]interface{}
	for _, d := range list["detectors"].([]interface{}) {
		if m := d.(map[string]interface{}); m["id"] == out["id"] {
			got = m
		}
	}
	if got == nil {
		t.Fatalf("created detector %v is not in the list", out["id"])
	}
	// One detector is never read on its own: a GET of its address is a 404.
	if code, _ := c.do("GET", "/api/discovery/detectors/"+out["id"].(string), nil); code != http.StatusNotFound {
		t.Errorf("GET one detector: %d, want 404", code)
	}
	for k, want := range map[string]string{
		"bodyPatterns": `hello\s+world`, "titlePatterns": `^my app`,
		"headerPatterns": `server: nginx/1\.\d+`, "certNames": "myapp.local",
		"certPatterns": `^myapp-\d+`,
	} {
		l, _ := got[k].([]interface{})
		if len(l) != 1 || l[0] != want {
			t.Errorf("%s = %v, want [%s]", k, got[k], want)
		}
	}
}

func TestCreateDetectorRefusesEmptyMatchingPattern(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-empty", "ports": []int{8123}, "bodyPatterns": []string{".*"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "matches the empty string") {
		t.Errorf("error = %q", msg)
	}
	if strings.Contains(detectorListRaw(t, c), "bad-empty") {
		t.Error("refused detector was stored")
	}
}

func TestCreateDetectorRefusesBadRegexp(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-re", "ports": []int{8123}, "bodyPatterns": []string{"("},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "does not compile") {
		t.Errorf("error = %q", msg)
	}
}

func TestCreateDetectorRefusesMalformedHeaderPattern(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-hdr", "ports": []int{8123}, "headerPatterns": []string{"nocolonhere"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
}

func TestOverrideAcceptsCertRules(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("PATCH", "/api/discovery/detectors/core/unifi", map[string]interface{}{
		"name": "UniFi", "ports": []int{8443}, "bodyContains": []string{"unifi"},
		"certNames": []string{"unifi"},
	})
	if code != http.StatusOK {
		t.Fatalf("patch: %d %v", code, out)
	}
	if l, _ := out["certNames"].([]interface{}); len(l) != 1 {
		t.Errorf("certNames = %v", out["certNames"])
	}
}

func TestListBundledHasEmptyArraysNotNull(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	var resp struct {
		Detectors []map[string]json.RawMessage `json:"detectors"`
	}
	if err := json.Unmarshal([]byte(detectorListRaw(t, c)), &resp); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range resp.Detectors {
		var src string
		_ = json.Unmarshal(d["source"], &src)
		if src != "bundled" {
			continue
		}
		n++
		for _, k := range []string{"bodyPatterns", "titlePatterns", "headerPatterns", "certNames", "certPatterns"} {
			if v, ok := d[k]; !ok || string(v) == "null" {
				t.Errorf("bundled %s: %s = %s", d["id"], k, v)
			}
		}
	}
	if n == 0 {
		t.Fatal("no bundled detectors in list (response shape changed?)")
	}
}

// A released detector whose only rule was its favicon hashes is listed with
// "nothingToMatch":true (and no problem); one with a rule left is not.
func TestListDetectorsNothingToMatchFlag(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO user_detectors (id, name, ports, favicon_hashes, enabled) VALUES ('user/hashed', 'Hashed', '[80]', '[123]', 1)`); err != nil {
		t.Fatal(err)
	}
	if code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{"name": "Titled", "ports": []int{8123}, "titleContains": []string{"Titled app"}}); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	raw := detectorListRaw(t, c)
	if !strings.Contains(raw, `"id":"user/hashed"`) || !strings.Contains(raw, `"nothingToMatch":true`) {
		t.Errorf("list: %s", raw)
	}
	if d := detectorFromList(t, c, "user/hashed"); d["nothingToMatch"] != true {
		t.Errorf("user/hashed: nothingToMatch = %v", d["nothingToMatch"])
	}
	if d := detectorFromList(t, c, "user/titled"); d["nothingToMatch"] != false {
		t.Errorf("user/titled: nothingToMatch = %v", d["nothingToMatch"])
	}
	var resp struct {
		Problems []interface{} `json:"problems"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil || len(resp.Problems) != 0 {
		t.Errorf("problems: %v %v", resp.Problems, err)
	}
	if strings.Contains(raw, "faviconHashes") || strings.Contains(raw, "faviconPictured") {
		t.Error("the list still sends site icon fields")
	}
}

func detectorFromList(t *testing.T, c *apiClient, id string) map[string]interface{} {
	t.Helper()
	var resp struct {
		Detectors []map[string]interface{} `json:"detectors"`
	}
	if err := json.Unmarshal([]byte(detectorListRaw(t, c)), &resp); err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Detectors {
		if d["id"] == id {
			return d
		}
	}
	t.Fatalf("%s not in list", id)
	return nil
}

func bundledHashOf(t *testing.T, id string) string {
	t.Helper()
	for _, d := range discovery.NewRegistry(nil).BundledSpecific() {
		if d.ID() == id {
			return discovery.BundledHash(d)
		}
	}
	t.Fatalf("no bundled %s", id)
	return ""
}

func baseHashInDB(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var h string
	if err := db.QueryRow(`SELECT base_hash FROM user_detectors WHERE id = ?`, id).Scan(&h); err != nil {
		t.Fatal(err)
	}
	return h
}

var overrideBody = map[string]interface{}{
	"name": "Pi-hole mine", "ports": []int{80}, "bodyContains": []string{"my-pihole"},
}

func TestSaveOverrideStampsBase(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody); code != http.StatusOK {
		t.Fatalf("create override: %d %v", code, out)
	}
	if got, want := baseHashInDB(t, db, "core/pihole"), bundledHashOf(t, "core/pihole"); got != want {
		t.Fatalf("base_hash after create = %q, want %q", got, want)
	}
	// Re-saving a current override leaves it current.
	if code, out := c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody); code != http.StatusOK {
		t.Fatalf("update override: %d %v", code, out)
	}
	if got, want := baseHashInDB(t, db, "core/pihole"), bundledHashOf(t, "core/pihole"); got != want {
		t.Fatalf("base_hash after update = %q, want %q", got, want)
	}
	if d := detectorFromList(t, c, "core/pihole"); d["updatedSinceCustomised"] != false {
		t.Errorf("current override flagged after PATCH: %v", d["updatedSinceCustomised"])
	}
}

func TestPatchStaleOverrideStaysFlagged(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody)
	for _, stale := range []string{"", "oldoldoldoldold1"} {
		if _, err := db.Exec(`UPDATE user_detectors SET base_hash = ? WHERE id = 'core/pihole'`, stale); err != nil {
			t.Fatal(err)
		}
		edit := map[string]interface{}{"name": "Pi-hole mine", "ports": []int{80}, "bodyContains": []string{"my-pihole"}, "description": "edited " + stale}
		if code, out := c.do("PATCH", "/api/discovery/detectors/core/pihole", edit); code != http.StatusOK {
			t.Fatalf("patch: %d %v", code, out)
		}
		if got := baseHashInDB(t, db, "core/pihole"); got != stale {
			t.Errorf("PATCH changed a stale base %q to %q", stale, got)
		}
		d := detectorFromList(t, c, "core/pihole")
		if d["updatedSinceCustomised"] != true || d["description"] != "edited "+stale {
			t.Errorf("stale %q: flag %v description %v", stale, d["updatedSinceCustomised"], d["description"])
		}
	}
	// Keep mine is what clears it.
	if code, _ := c.do("POST", "/api/discovery/detectors/core/pihole/keep", nil); code != http.StatusOK {
		t.Fatal("keep failed")
	}
	if detectorFromList(t, c, "core/pihole")["updatedSinceCustomised"] != false {
		t.Error("keep did not clear the flag")
	}
}

func TestOverrideStaleWhenBuiltinChanges(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody)
	if _, err := db.Exec(`UPDATE user_detectors SET base_hash = 'fakefakefakefake' WHERE id = 'core/pihole'`); err != nil {
		t.Fatal(err)
	}
	d := detectorFromList(t, c, "core/pihole")
	if d["updatedSinceCustomised"] != true {
		t.Fatalf("updatedSinceCustomised = %v, want true", d["updatedSinceCustomised"])
	}
	b, _ := d["builtin"].(map[string]interface{})
	if b == nil || b["id"] != "core/pihole" || b["name"] == "Pi-hole mine" {
		t.Errorf("builtin should hold the current built-in definition, got %v", b)
	}
	// Unmodified built-ins are never flagged and carry no builtin.
	other := detectorFromList(t, c, "core/sonarr")
	if other["updatedSinceCustomised"] != false || other["builtin"] != nil {
		t.Errorf("unmodified built-in: flag %v builtin %v", other["updatedSinceCustomised"], other["builtin"])
	}
}

func TestKeepMineClearsFlagAndKeepsFields(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody)
	db.Exec(`UPDATE user_detectors SET base_hash = '' WHERE id = 'core/pihole'`)
	if detectorFromList(t, c, "core/pihole")["updatedSinceCustomised"] != true {
		t.Fatal("legacy row should be flagged")
	}
	code, out := c.do("POST", "/api/discovery/detectors/core/pihole/keep", nil)
	if code != http.StatusOK {
		t.Fatalf("keep: %d %v", code, out)
	}
	if out["updatedSinceCustomised"] != false {
		t.Errorf("keep response still flagged")
	}
	d := detectorFromList(t, c, "core/pihole")
	if d["updatedSinceCustomised"] != false || d["name"] != "Pi-hole mine" {
		t.Errorf("after keep: flag %v name %v", d["updatedSinceCustomised"], d["name"])
	}
	if l, _ := d["bodyContains"].([]interface{}); len(l) != 1 || l[0] != "my-pihole" {
		t.Errorf("fields changed by keep: %v", d["bodyContains"])
	}
	if baseHashInDB(t, db, "core/pihole") != bundledHashOf(t, "core/pihole") {
		t.Error("keep did not stamp the current hash")
	}
	// No override, or not a built-in: refused, not silently accepted.
	if code, _ := c.do("POST", "/api/discovery/detectors/core/sonarr/keep", nil); code != http.StatusNotFound {
		t.Errorf("keep without override = %d, want 404", code)
	}
	if code, _ := c.do("POST", "/api/discovery/detectors/core/nope/keep", nil); code != http.StatusNotFound {
		t.Errorf("keep unknown = %d, want 404", code)
	}
	if code, _ := c.do("GET", "/api/discovery/detectors/core/pihole/keep", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET keep = %d, want 405", code)
	}
}

func TestResetRemovesOverride(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	c.do("PATCH", "/api/discovery/detectors/core/pihole", overrideBody)
	db.Exec(`UPDATE user_detectors SET base_hash = '' WHERE id = 'core/pihole'`)
	if code, _ := c.do("DELETE", "/api/discovery/detectors/core/pihole", nil); code != http.StatusNoContent {
		t.Fatalf("reset: %d", code)
	}
	d := detectorFromList(t, c, "core/pihole")
	if d["overridden"] != false || d["updatedSinceCustomised"] != false || d["builtin"] != nil {
		t.Errorf("after reset: %v %v %v", d["overridden"], d["updatedSinceCustomised"], d["builtin"])
	}
}

func TestDetectorSaveErrorsAre400WithReasonAndStoreErrorIs500(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	cases := []struct {
		name string
		body map[string]interface{}
		want string
	}{
		{"empty header key", map[string]interface{}{"name": "hk", "ports": []int{80}, "headerKeys": []string{""}}, "header key cannot be empty"},
		{"name too long", map[string]interface{}{"name": strings.Repeat("n", 201), "ports": []int{80}, "bodyContains": []string{"signature"}}, "name too long (max 200)"},
		{"no port", map[string]interface{}{"name": "np", "bodyContains": []string{"signature"}}, "at least one port is required"},
		{"bad pattern", map[string]interface{}{"name": "bp", "ports": []int{80}, "bodyPatterns": []string{"("}}, "does not compile"},
		{"no signature", map[string]interface{}{"name": "ns", "ports": []int{80}}, "Add at least one thing to match"},
	}
	for _, tc := range cases {
		for _, m := range []struct{ method, path string }{
			{"POST", "/api/discovery/detectors"},
			{"PATCH", "/api/discovery/detectors/core/sonarr"},
		} {
			code, out := c.do(m.method, m.path, tc.body)
			msg, _ := out["error"].(string)
			if code != http.StatusBadRequest || !strings.Contains(msg, tc.want) {
				t.Errorf("%s %s: %d %q, want 400 containing %q", tc.name, m.method, code, msg, tc.want)
			}
		}
	}
	// A storage failure is not the admin's mistake: 500, no reason leaked.
	if _, err := db.Exec(`CREATE TRIGGER no_insert BEFORE INSERT ON user_detectors BEGIN SELECT RAISE(ABORT, 'disk says no'); END`); err != nil {
		t.Fatal(err)
	}
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "fine", "ports": []int{80}, "bodyContains": []string{"signature"},
	})
	if code != http.StatusInternalServerError {
		t.Errorf("store error: %d %v, want 500", code, out)
	}
}

// A detector's icon is what the icon editor gives (an Iconify name, an icon
// library picture, a packaged Dashboard Icons picture), a packaged slug, or
// none; anything else is refused in words, on create and on edit.
func TestDetectorIconShapes(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	names, err := shippedDashboardIcons()
	if err != nil || len(names) == 0 {
		t.Fatalf("no packaged icons: %v", err)
	}
	db.Exec("INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('addr-ab12','A','', 'uploads','/icons/addr-ab12.png')")
	n := 0
	create := func(icon string) (int, map[string]interface{}) {
		n++
		return c.do("POST", "/api/discovery/detectors", map[string]interface{}{
			"name": "icon-shape-" + strings.Repeat("x", n), "ports": []int{8123}, "titleContains": []string{"Icon shape"}, "icon": icon,
		})
	}
	for _, ok := range []string{"", "mdi:server", names[0], "/api/icons/dashboard/" + names[0] + ".svg", "/icons/addr-ab12.png"} {
		code, out := create(ok)
		if code != http.StatusCreated || out["icon"] != ok {
			t.Errorf("%q: %d %v", ok, code, out)
		}
	}
	for _, bad := range []string{"/icons/not-in-the-library.png", "/etc/passwd", "https://example.invalid/x.png", "no-such-packaged-icon-zzz"} {
		code, out := create(bad)
		if code != http.StatusBadRequest || !strings.Contains(errText(out), "choose one with Edit icon beside Icon") {
			t.Errorf("%q should be refused: %d %v", bad, code, out)
		}
	}
	code, out := create("mdi:server")
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	code, out = c.do("PATCH", "/api/discovery/detectors/"+id, map[string]interface{}{
		"name": "icon-shape-edit", "ports": []int{8123}, "titleContains": []string{"Icon shape"}, "icon": "/etc/passwd",
	})
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "choose one with Edit icon beside Icon") {
		t.Errorf("edit with a bad icon: %d %v", code, out)
	}
}

// An icon is stored as it will draw: names in lower case; a bare icon id is refused; a detector
// whose own icon was deleted since is told which icon, not refused in general words (Task 68b fix
// round 1, GO3 and GO5).
func TestDetectorIconNormalisedAndStale(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	body := func(name, icon string) map[string]interface{} {
		return map[string]interface{}{"name": name, "ports": []int{8123}, "titleContains": []string{"Icon shape"}, "icon": icon}
	}
	code, out := c.do("POST", "/api/discovery/detectors", body("icon-case", "MDI:Server"))
	if code != http.StatusCreated || out["icon"] != "mdi:server" {
		t.Errorf("mixed case: %d %v", code, out)
	}
	// A well-formed name that isn't a real icon draws nothing: refused (Task 80 fix round 1, C5). A name
	// of a set HOPS doesn't include is refused too, naming the sets that can be used (Task 166: it would
	// be fetched from a third party).
	code, out = c.do("POST", "/api/discovery/detectors", body("icon-nope", "mdi:nope-not-an-icon"))
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "That icon (mdi:nope-not-an-icon) can't be used for a detector") {
		t.Errorf("unknown name: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/discovery/detectors", body("icon-other", "fa:home")); code != http.StatusBadRequest ||
		!strings.Contains(errText(out), "That icon (fa:home) can't be used for a detector: it isn't from an icon set HOPS includes; only names starting mdi:") {
		t.Errorf("another collection: %d %v", code, out)
	}
	db.Exec("INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('old1','Old','', 'uploads','/icons/old1.png')")
	code, out = c.do("POST", "/api/discovery/detectors", body("icon-id", "old1"))
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "That icon (old1) can't be used for a detector") {
		t.Errorf("bare id: %d %v", code, out)
	}
	code, out = c.do("POST", "/api/discovery/detectors", body("icon-stale", "/icons/old1.png"))
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	db.Exec("DELETE FROM icons WHERE id = 'old1'")
	code, out = c.do("PATCH", "/api/discovery/detectors/"+id, body("icon-stale renamed", "/icons/old1.png"))
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "This detector's icon (/icons/old1.png) no longer exists") {
		t.Errorf("stale icon: %d %v", code, out)
	}
}

// Fix round 1: a detector left with nothing to match can always be switched
// off and deleted; saving or switching it on with no rules is refused with
// the plain "Add at least one thing to match" message.
func TestNothingToMatchDetectorOffOnAndDelete(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO user_detectors (id, name, ports, favicon_hashes, enabled) VALUES ('user/hashed', 'Hashed', '[80]', '[123]', 1)`); err != nil {
		t.Fatal(err)
	}
	path := "/api/discovery/detectors/user/hashed"
	body := func(enabled bool) map[string]interface{} {
		return map[string]interface{}{"name": "Hashed", "ports": []int{80}, "enabled": enabled}
	}

	// Switch off: accepted, and stored off.
	if code, out := c.do("PATCH", path, body(false)); code != http.StatusOK {
		t.Fatalf("switch off: %d %v", code, out)
	}
	var enabled int
	if err := db.QueryRow(`SELECT enabled FROM user_detectors WHERE id = 'user/hashed'`).Scan(&enabled); err != nil || enabled != 0 {
		t.Errorf("after switch off: enabled=%d %v", enabled, err)
	}

	// Switch on (or save on) with no rules: refused, and still off.
	code, out := c.do("PATCH", path, body(true))
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "Add at least one thing to match") {
		t.Errorf("switch on: %d %v", code, out)
	}
	if err := db.QueryRow(`SELECT enabled FROM user_detectors WHERE id = 'user/hashed'`).Scan(&enabled); err != nil || enabled != 0 {
		t.Errorf("after refused switch on: enabled=%d %v", enabled, err)
	}

	// A new detector with no rules is refused even when off.
	if code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{"name": "Bare", "ports": []int{80}, "enabled": false}); code != http.StatusBadRequest || !strings.Contains(errText(out), "Add at least one thing to match") {
		t.Errorf("create with no rules: %d %v", code, out)
	}

	// Delete works, on or off.
	if _, err := db.Exec(`INSERT INTO user_detectors (id, name, ports, favicon_hashes, enabled) VALUES ('user/hashed-on', 'Hashed on', '[80]', '[7]', 1)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"user/hashed", "user/hashed-on"} {
		if code, out := c.do("DELETE", "/api/discovery/detectors/"+id, nil); code != http.StatusNoContent && code != http.StatusOK {
			t.Errorf("delete %s: %d %v", id, code, out)
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM user_detectors WHERE id = ?`, id).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s still there: %d %v", id, n, err)
		}
	}
}

// PW3-29, fix round 25 (owner, 2026-12-08: "failure technical details should go"): an unreadable saved detector is
// listed by its id and name alone (the page says what that means in plain words); its raw error goes to the log, once
// while HOPS runs, however often the page is opened.
func TestListDetectorsUnreadableIsLoggedNotSent(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO user_detectors (id, name, ports, enabled) VALUES ('user/broken', 'Broken', '[not json', 1)`); err != nil {
		t.Fatal(err)
	}
	logs := captureLog(t)
	raw := detectorListRaw(t, c)
	_ = detectorListRaw(t, c)
	var resp struct {
		Problems []map[string]any `json:"problems"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil || len(resp.Problems) != 1 {
		t.Fatalf("problems: %s %v", raw, err)
	}
	if p := resp.Problems[0]; p["id"] != "user/broken" || p["name"] != "Broken" || len(p) != 2 {
		t.Errorf("problem sent = %v, want its id and name alone", p)
	}
	loggedOnce(t, "the unreadable detector", logs, `msg="discovery: a saved detector can't be read"`)
	if !strings.Contains(logs.String(), "id=user/broken") {
		t.Errorf("the log doesn't name the detector:\n%s", logs.String())
	}
}

// Task 112: the Detectors page is told PiGallery2 and HOPS are recognised on
// any port (their wire "anyPort"), and no other built-in is.
func TestDetectorListSaysWhichBuiltinsRecogniseAnyPort(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	var list struct {
		Detectors []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Icon     string `json:"icon"`
			Category string `json:"category"`
			Ports    []int  `json:"ports"`
			AnyPort  bool   `json:"anyPort"`
		} `json:"detectors"`
	}
	if err := json.Unmarshal([]byte(detectorListRaw(t, c)), &list); err != nil {
		t.Fatal(err)
	}
	anyPort := map[string]bool{}
	found := false
	for _, d := range list.Detectors {
		if d.AnyPort {
			anyPort[d.ID] = true
		}
		if d.ID == "core/pigallery2" {
			found = true
			if d.Name != "PiGallery2" || d.Icon != "app:pigallery2" || d.Category != "photos" || len(d.Ports) != 2 || d.Ports[0] != 80 || d.Ports[1] != 3000 {
				t.Errorf("PiGallery2 = %+v", d)
			}
		}
	}
	if !found || len(anyPort) != 3 || !anyPort["core/pigallery2"] || !anyPort["core/hops"] || !anyPort["core/opnsense"] {
		t.Errorf("found %v; any-port detectors = %v, want core/hops, core/opnsense and core/pigallery2", found, anyPort)
	}
}
