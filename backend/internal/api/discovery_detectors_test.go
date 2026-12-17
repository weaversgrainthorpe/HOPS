package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Discovery › Detectors on the tables (phase 3.7b step b12): the list, Add detector, Edit…, on or off,
// Delete, a built-in's copy (Reset to built-in, Keep mine, Reset all), each change backed up first (a detector is yours).

const detectorsPath = "/api/discovery/detectors"

func errText(out map[string]interface{}) string {
	s, _ := out["error"].(string)
	return s
}

// detectorPath is the address of the detector ref (path-escaped: a built-in's key has a slash), and sub after it.
func detectorPath(ref string, sub ...string) string {
	p := detectorsPath + "/" + url.PathEscape(ref)
	for _, s := range sub {
		p += "/" + s
	}
	return p
}

// detectorBody is a save's whole body: a detector of yours that matches by its page title.
func detectorBody(name string, change ...func(map[string]any)) map[string]any {
	b := map[string]any{"name": name, "description": "", "icon": "", "category": "", "urlPath": "", "confidence": "medium",
		"enabled": true, "ports": []int{8123}, "rules": map[string][]string{scanfacts.RuleTitleContains: {name + " app"}}}
	for _, c := range change {
		c(b)
	}
	return b
}

// listedDetector is the row of the list with ref, or nil.
func listedDetector(t *testing.T, c *apiClient, ref string) map[string]any {
	t.Helper()
	code, out := c.do(http.MethodGet, detectorsPath, nil)
	if code != http.StatusOK {
		t.Fatalf("the list: %d %v", code, out)
	}
	for _, d := range listOf(out, "detectors") {
		if d["ref"] == ref {
			return d
		}
	}
	return nil
}

func backupsMade(t *testing.T, r *Router) int {
	t.Helper()
	return tableCount(t, r.storeDB, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`)
}

func TestTheDetectorsListIsReadFromTheTables(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	code, out := c.do(http.MethodGet, detectorsPath, nil)
	if code != http.StatusOK {
		t.Fatalf("the list: %d %v", code, out)
	}
	if icons, ok := out["icons"].([]any); !ok || len(icons) != 0 {
		t.Errorf("icons = %v, want [] (no detector points at an icon of yours)", out["icons"])
	}
	if _, ok := out["problems"]; ok {
		t.Errorf("the list sends problems: a damaged detector fails the whole list")
	}
	anyPort := map[string]bool{}
	var pg map[string]any
	for _, d := range listOf(out, "detectors") {
		if d["anyPort"] == true {
			anyPort[d["ref"].(string)] = true
		}
		if d["ref"] == "core/pigallery2" {
			pg = d
		}
	}
	// Task 112's case, from the tables: PiGallery2 and HOPS (and OPNsense) are recognised on any port.
	if pg == nil || pg["name"] != "PiGallery2" || pg["icon"] != "app:pigallery2" || pg["category"] != "photos" || pg["builtIn"] != true ||
		pg["changed"] != false || fmt.Sprint(pg["ports"]) != "[80 3000]" {
		t.Errorf("PiGallery2 = %v", pg)
	}
	if len(anyPort) != 3 || !anyPort["core/pigallery2"] || !anyPort["core/hops"] || !anyPort["core/opnsense"] {
		t.Errorf("any-port detectors = %v", anyPort)
	}
	if code, out := c.do(http.MethodPut, detectorsPath, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("PUT on the list: %d %v", code, out)
	}
	// One detector is never read on its own; an address with a built-in's key unescaped names none.
	for _, p := range []string{detectorPath("core/plex"), detectorsPath + "/core/plex"} {
		if code, _ := c.do(http.MethodGet, p, nil); code != http.StatusMethodNotAllowed && code != http.StatusNotFound {
			t.Errorf("GET %s: %d", p, code)
		}
	}
	if code, out := c.do(http.MethodDelete, detectorsPath+"/core/plex", nil); code != http.StatusNotFound {
		t.Errorf("DELETE with the key unescaped: %d %v", code, out)
	}
}

func TestADetectorOfYoursIsAddedEditedSwitchedAndDeletedWithABackupFirst(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := backupsMade(t, r)
	code, out := c.do(http.MethodPost, detectorsPath, detectorBody("Lab thing", func(b map[string]any) {
		b["rules"] = map[string][]string{scanfacts.RuleBodyPattern: {`hello\s+world`}, scanfacts.RuleTitlePattern: {`^my app`},
			scanfacts.RuleHeaderPattern: {`server: nginx/1\.\d+`}, scanfacts.RuleCertName: {"  myapp.local "},
			scanfacts.RuleCertPattern: {`^myapp-\d+`}}
		b["category"] = "media"
		b["icon"] = "mdi:flask"
	}))
	ref, _ := out["ref"].(string)
	if code != http.StatusCreated || !strings.HasPrefix(ref, "yours:") {
		t.Fatalf("Add detector: %d %v", code, out)
	}
	d := listedDetector(t, c, ref)
	rules, _ := d["rules"].(map[string]any)
	if d == nil || d["name"] != "Lab thing" || d["builtIn"] != false || d["icon"] != "mdi:flask" || d["category"] != "media" ||
		fmt.Sprint(rules[scanfacts.RuleCertName]) != "[myapp.local]" || fmt.Sprint(rules[scanfacts.RuleBodyPattern]) != `[hello\s+world]` {
		t.Fatalf("the new detector in the list: %v", d)
	}
	if code, out := c.do(http.MethodPut, detectorPath(ref), detectorBody("Lab thing 2", func(b map[string]any) { b["ports"] = []int{80, 8123} })); code != http.StatusOK || out["ref"] != ref {
		t.Fatalf("Edit…: %d %v", code, out)
	}
	if d := listedDetector(t, c, ref); d["name"] != "Lab thing 2" || fmt.Sprint(d["ports"]) != "[80 8123]" || d["icon"] != "" {
		t.Fatalf("after Edit… (a save replaces it whole): %v", d)
	}
	if code, out := c.do(http.MethodPatch, detectorPath(ref), map[string]any{"enabled": false}); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("off: %d %v", code, out)
	}
	if d := listedDetector(t, c, ref); d["enabled"] != false {
		t.Fatalf("after off: %v", d)
	}
	if code, out := c.do(http.MethodPatch, detectorPath(ref), map[string]any{"enabled": true}); code != http.StatusOK {
		t.Fatalf("on: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPatch, detectorPath(ref), map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("on or off without saying which: %d %v", code, out)
	}
	if code, out := c.do(http.MethodDelete, detectorPath(ref), nil); code != http.StatusOK || out["results"] != float64(0) {
		t.Fatalf("Delete: %d %v", code, out)
	}
	if listedDetector(t, c, ref) != nil {
		t.Fatal("the deleted detector is still listed")
	}
	// 5 changes, 5 backups (owner, 2026-12-11: a detector is yours).
	if n := backupsMade(t, r) - before; n != 5 {
		t.Errorf("%d backups made by 5 detector changes, want 5", n)
	}
	for _, p := range []struct{ method, path string }{
		{http.MethodPut, detectorPath(ref)}, {http.MethodDelete, detectorPath(ref)},
	} {
		body := any(nil)
		if p.method == http.MethodPut {
			body = detectorBody("Gone")
		}
		if code, out := c.do(p.method, p.path, body); code != http.StatusNotFound || errText(out) != detectorGoneText {
			t.Errorf("%s of a deleted detector: %d %v", p.method, code, out)
		}
	}
	if code, out := c.do(http.MethodPatch, detectorPath(ref), map[string]any{"enabled": true}); code != http.StatusNotFound {
		t.Errorf("on for a deleted detector: %d %v", code, out)
	}
	// A refused change keeps no backup (withBackupBefore deletes the one made for it).
	if n := backupsMade(t, r) - before; n != 5 {
		t.Errorf("refused changes kept backups: %d", n-5)
	}
}

// A refusal says what to change in the edit dialog's own words, and writes nothing: never a raw error or a code.
func TestADetectorSaveIsRefusedInPlainWords(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	rules := func(kind string, v ...string) func(map[string]any) {
		return func(b map[string]any) { b["rules"] = map[string][]string{kind: v} }
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"no name", func(b map[string]any) { b["name"] = "  " }, "give it a name in Name"},
		{"no port", func(b map[string]any) { b["ports"] = []int{} }, "add at least one port in Ports"},
		{"a port out of range", func(b map[string]any) { b["ports"] = []int{70000} }, "each port in Ports must be a number from 1 to 65535"},
		{"nothing to match", rules(scanfacts.RulePath, "/login"), "add at least one thing to match"},
		{"a short page text", rules(scanfacts.RuleBodyContains, "abc"), `"Page text contains" needs at least 4 characters, and "abc" is shorter`},
		{"a pattern that matches everything", rules(scanfacts.RuleBodyPattern, ".*"), `".*" in "Page text patterns" matches every page`},
		{"a pattern HOPS can't read", rules(scanfacts.RuleTitlePattern, "foo(bar"), `"foo(bar" in "Title patterns" isn't a pattern HOPS can read`},
		{"a header pattern without its name", rules(scanfacts.RuleHeaderPattern, "nginx"), `is a header's name, a colon, then a pattern, and "nginx" isn't`},
		{"too many patterns", rules(scanfacts.RuleBodyPattern, strings.Split(strings.Repeat("abcd,", 21), ",")[:21]...), `"Page text patterns" can have at most 20 lines, and it has 21`},
		{"a page to open without /", func(b map[string]any) { b["urlPath"] = "admin" }, `"Page to open" must start with /`},
		{"an extra page with ..", func(b map[string]any) {
			b["rules"] = map[string][]string{scanfacts.RuleTitleContains: {"Lab"}, scanfacts.RulePath: {"/../etc"}}
		}, `"Extra pages to check" must start with / and can't contain ".."`},
		{"a confidence HOPS doesn't know", func(b map[string]any) { b["confidence"] = "certain" }, "Choose High or Medium in Confidence"},
		{"a category that isn't there", func(b map[string]any) { b["category"] = "yours:999" }, "the category you chose isn't there any more"},
		{"an icon HOPS doesn't have", func(b map[string]any) { b["icon"] = "mdi:nope-not-an-icon" }, "the icon you chose isn't one HOPS has or one of yours"},
		// R3.3 Q3's rule for a detector: an icon in the old library is no icon HOPS has.
		{"an old library picture", func(b map[string]any) { b["icon"] = "/icons/old1.png" }, "the icon you chose isn't one HOPS has or one of yours"},
	} {
		code, out := c.do(http.MethodPost, detectorsPath, detectorBody("Lab", tc.change))
		msg := errText(out)
		if code != http.StatusBadRequest || !strings.HasPrefix(msg, "Couldn't ") || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %d %q, want 400 saying %q", tc.name, code, msg, tc.want)
		}
		for _, raw := range []string{"regexp", "constraint", "detector_", "sql", "rule kind", "invalid"} {
			if strings.Contains(strings.ToLower(msg), raw) {
				t.Errorf("%s: the refusal shows %q: %q", tc.name, raw, msg)
			}
		}
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM detectors WHERE builtin_key IS NULL`); n != 0 {
		t.Errorf("%d detectors written by refused saves", n)
	}
	if code, out := c.do(http.MethodPost, detectorsPath, map[string]any{"name": "Lab", "ports": []int{80}, "titleContains": []string{"Lab"}}); code != http.StatusBadRequest {
		t.Errorf("the old body: %d %v", code, out)
	}
}

// One with nothing to match (its only rule was its site icons, before 3.2) can be renamed and kept off, but is
// never switched on until it has a rule.
func TestADetectorWithNothingToMatchStaysOffUntilItHasARule(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	id, err := store.SaveDetector(context.Background(), r.storeDB, store.Detector{Name: "Hashed", Confidence: "medium", Ports: []int{80}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	ref := store.YoursDetectorRef(id)
	if d := listedDetector(t, c, ref); d["nothingToMatch"] != true || d["enabled"] != false {
		t.Fatalf("listed: %v", d)
	}
	off := func(b map[string]any) { b["enabled"] = false; b["rules"] = map[string][]string{} }
	if code, out := c.do(http.MethodPut, detectorPath(ref), detectorBody("Hashed, renamed", off)); code != http.StatusOK {
		t.Fatalf("rename while off: %d %v", code, out)
	}
	code, out := c.do(http.MethodPatch, detectorPath(ref), map[string]any{"enabled": true})
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "it has nothing to match a site by, so it can't be turned on") {
		t.Fatalf("on with nothing to match: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPut, detectorPath(ref), detectorBody("Hashed", func(b map[string]any) { b["rules"] = map[string][]string{} })); code != http.StatusBadRequest ||
		!strings.Contains(errText(out), "add at least one thing to match") {
		t.Fatalf("saved On with nothing to match: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, detectorsPath, detectorBody("New", off)); code != http.StatusBadRequest {
		t.Errorf("a new one with nothing to match, even off: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodPut, detectorPath(ref), detectorBody("Hashed")); code != http.StatusOK {
		t.Fatalf("given a rule and switched on: %d", code)
	}
	if d := listedDetector(t, c, ref); d["nothingToMatch"] != false || d["enabled"] != true {
		t.Errorf("after: %v", d)
	}
}

// A built-in you change is your copy of it (its address is the key, path-escaped); Keep mine clears "out of date",
// which an edit doesn't; Reset to built-in and Reset all throw copies away.
func TestABuiltInDetectorsCopyIsKeptResetAndSaidOutOfDate(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := backupsMade(t, r)
	copyOf := func(name string) func(map[string]any) {
		return func(b map[string]any) {
			b["name"] = name
			b["icon"] = "app:pi-hole"
			b["rules"] = map[string][]string{scanfacts.RuleTitleContains: {"Pi-hole"}, scanfacts.RuleCertName: {"pihole.lan"}}
		}
	}
	if code, out := c.do(http.MethodPut, detectorPath("core/pihole"), detectorBody("", copyOf("My Pi-hole"))); code != http.StatusOK || out["ref"] != "core/pihole" {
		t.Fatalf("your copy of a built-in: %d %v", code, out)
	}
	d := listedDetector(t, c, "core/pihole")
	now, _ := d["builtInNow"].(map[string]any)
	if d["changed"] != true || d["outOfDate"] != false || d["name"] != "My Pi-hole" || d["icon"] != "app:pi-hole" || now["name"] != "Pi-hole" {
		t.Fatalf("listed: %v", d)
	}
	// Keep mine on a copy that is up to date does no harm.
	if code, out := c.do(http.MethodPost, detectorPath("core/pihole", "keep"), nil); code != http.StatusOK {
		t.Fatalf("Keep mine: %d %v", code, out)
	}
	// The built-in changed since (as a copy made in 3.1 whose built-in changed in 3.2 reads).
	if _, err := r.storeDB.Exec(`UPDATE detectors SET based_on_fingerprint = '0000000000000000' WHERE builtin_key = 'core/pihole'`); err != nil {
		t.Fatal(err)
	}
	if d := listedDetector(t, c, "core/pihole"); d["outOfDate"] != true {
		t.Fatalf("not out of date: %v", d)
	}
	if code, _ := c.do(http.MethodPut, detectorPath("core/pihole"), detectorBody("", copyOf("My Pi-hole 2"))); code != http.StatusOK {
		t.Fatal("edit")
	}
	if d := listedDetector(t, c, "core/pihole"); d["outOfDate"] != true || d["name"] != "My Pi-hole 2" {
		t.Fatalf("an edit isn't a review of the built-in's change: %v", d)
	}
	if code, _ := c.do(http.MethodPost, detectorPath("core/pihole", "keep"), nil); code != http.StatusOK {
		t.Fatal("Keep mine")
	}
	if d := listedDetector(t, c, "core/pihole"); d["outOfDate"] != false || d["name"] != "My Pi-hole 2" {
		t.Fatalf("Keep mine kept: %v", d)
	}
	if code, out := c.do(http.MethodGet, detectorPath("core/pihole", "keep"), nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET keep: %d %v", code, out)
	}
	for _, p := range []string{detectorPath("core/sonarr", "keep"), detectorPath("core/nope", "keep"), detectorPath("yours:1", "keep")} {
		if code, out := c.do(http.MethodPost, p, nil); code < 400 || code >= 500 {
			t.Errorf("Keep mine of %s: %d %v", p, code, out)
		}
	}
	if code, out := c.do(http.MethodPut, detectorPath("core/nope"), detectorBody("Nope")); code != http.StatusBadRequest ||
		!strings.Contains(errText(out), "HOPS has no built-in detector of that name any more") {
		t.Errorf("a copy of a built-in HOPS doesn't have: %d %v", code, out)
	}
	// Reset to built-in, then again (nothing of yours left: gone).
	if code, out := c.do(http.MethodDelete, detectorPath("core/pihole"), nil); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("Reset to built-in: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["changed"] != false || d["name"] != "Pi-hole" {
		t.Fatalf("after Reset: %v", d)
	}
	if code, out := c.do(http.MethodDelete, detectorPath("core/pihole"), nil); code != http.StatusNotFound {
		t.Errorf("Reset again: %d %v", code, out)
	}
	// Reset all to built-in: your two copies go, yours stay.
	for _, key := range []string{"core/pihole", "core/sonarr"} {
		if code, out := c.do(http.MethodPut, detectorPath(key), detectorBody("Copy of "+key)); code != http.StatusOK {
			t.Fatalf("copy of %s: %d %v", key, code, out)
		}
	}
	if code, _ := c.do(http.MethodPost, detectorsPath, detectorBody("Mine")); code != http.StatusCreated {
		t.Fatal("yours")
	}
	if code, out := c.do(http.MethodPost, detectorPath("reset-bundled"), nil); code != http.StatusOK || out["reset"] != float64(2) {
		t.Fatalf("Reset all: %d %v", code, out)
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM detectors WHERE changed = 1`); n != 1 {
		t.Errorf("%d definitions left after Reset all, want yours alone", n)
	}
	if code, out := c.do(http.MethodGet, detectorPath("reset-bundled"), nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET reset-bundled: %d %v", code, out)
	}
	// 9 changes went ahead (copy, Keep mine, edit, Keep mine, Reset, 2 copies, yours, Reset all), each backed up
	// first; the refused ones kept none.
	if n := backupsMade(t, r) - before; n != 9 {
		t.Errorf("%d backups, want 9", n)
	}
}

// A detector of yours whose results are in the latest scan is deleted only with them (asked by ?withResults=1);
// without, the refusal says why and what to do.
func TestADetectorWithResultsIsDeletedOnlyWithThem(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	_, out := c.do(http.MethodPost, detectorsPath, detectorBody("Lab"))
	ref, _ := out["ref"].(string)
	latestRows(t, r, store.NewResult{Name: "Lab", URL: "http://192.0.2.5/", Detector: ref}, store.NewResult{Name: "Plex", URL: "http://192.0.2.6/"})
	code, out := c.do(http.MethodDelete, detectorPath(ref), nil)
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "the latest scan has 1 result from it. Delete it with its results, or clear the scan") {
		t.Fatalf("Delete: %d %v", code, out)
	}
	if code, out := c.do(http.MethodDelete, detectorPath(ref)+"?withResults=1", nil); code != http.StatusOK || out["results"] != float64(1) {
		t.Fatalf("Delete with its results: %d %v", code, out)
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM scan_results`); n != 1 {
		t.Errorf("%d results left, want the other detector's", n)
	}
}

// The detector-icon test moved from 3.4 (R3.4, owner 2026-12-03): a detector given one of your icons by its pointer
// draws it from the list's entry, and that icon is in use by it (Settings › Icons says so, and its Delete asks).
func TestADetectorsIconOfYoursIsDrawnAndInUse(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	added, err := store.NewPictures(filepath.Join(r.config.DataDir, "pictures")).AddIcon(context.Background(), r.storeDB,
		store.NewPicture{AddedBy: store.AddedByUpload, Bytes: pngBytes(t), Name: "Lab pic"})
	if err != nil {
		t.Fatal(err)
	}
	code, out := c.do(http.MethodPost, detectorsPath, detectorBody("Lab app", func(b map[string]any) { b["icon"] = added.Ref }))
	if code != http.StatusCreated {
		t.Fatalf("Add detector with an icon of yours: %d %v", code, out)
	}
	ref := out["ref"].(string)
	_, list := c.do(http.MethodGet, detectorsPath, nil)
	icons := listOf(list, "icons")
	if d := listedDetector(t, c, ref); d["icon"] != added.Ref || len(icons) != 1 || icons[0]["ref"] != added.Ref ||
		!strings.HasPrefix(fmt_(icons[0]["address"]), "/pictures/") || icons[0]["name"] != "Lab pic" {
		t.Fatalf("listed %v with icons %v", d, icons)
	}
	_, usage := c.do(http.MethodGet, "/api/icons/usage", nil)
	if s := fmt.Sprint(usage["uses"]); !strings.Contains(s, "kind:detector name:Lab app") || !strings.Contains(s, "ref:"+added.Ref) {
		t.Errorf("the icon's uses don't name the detector: %v", usage)
	}
	if code, out := c.do(http.MethodDelete, "/api/icons/"+url.PathEscape(added.Ref), nil); code != http.StatusConflict ||
		!strings.Contains(errText(out), `is used by the detector "Lab app" on Settings › Discovery › Detectors`) {
		t.Errorf("deleting the detector's icon: %d %v", code, out)
	}
}

// A damaged detector fails the whole list in plain words (the page shows it couldn't load the list, with Retry),
// never the built-ins alone as if there were none of yours.
func TestADamagedDetectorFailsTheWholeList(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	if code, _ := c.do(http.MethodPost, detectorsPath, detectorBody("Mine")); code != http.StatusCreated {
		t.Fatal("yours")
	}
	// A port kept for a built-in's row that holds no definition: damage the read refuses, never skips.
	if _, err := r.storeDB.Exec(`INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES ('core/plex', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.storeDB.Exec(`INSERT INTO detector_ports (detector_id, port) SELECT id, 80 FROM detectors WHERE builtin_key = 'core/plex'`); err != nil {
		t.Fatal(err)
	}
	code, out := c.do(http.MethodGet, detectorsPath, nil)
	msg := errText(out)
	if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't read the detectors. Reload the page") || out["detectors"] != nil {
		t.Fatalf("a damaged detector: %d %v", code, out)
	}
	if strings.Contains(msg, "detector_ports") || strings.Contains(msg, "port of detector") {
		t.Errorf("the words show the technical cause: %q", msg)
	}
}

// Owner 2026-12-12, "off really means off": Turn off and Turn on take a built-in as they take one of yours. Off,
// the scan runs neither your copy nor HOPS's own definition; the list shows it Off. A built-in you never changed is
// not made "Customised" by Turn off (review F1 (a)): it has nothing to reset and Reset all doesn't count it; Turn on
// leaves it as HOPS has it. Reset to built-in of one you changed and switched off puts HOPS's own back, on. Each
// change makes its backup first, as every detector change does.
func TestABuiltInDetectorIsSwitchedOffAndOn(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := backupsMade(t, r)
	scanRuns := func(key string) bool {
		t.Helper()
		dets, warns := r.discoveryOrch.Registry().SpecificForScan()
		if len(warns) != 0 {
			t.Fatalf("warnings %v", warns)
		}
		for _, d := range dets {
			if d.ID() == key {
				return true
			}
		}
		return false
	}
	if !scanRuns("core/pihole") {
		t.Fatal("the built-in isn't run to begin with")
	}
	if code, out := c.do(http.MethodPatch, detectorPath("core/pihole"), map[string]any{"enabled": false}); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("Turn off a built-in: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["builtIn"] != true || d["name"] != "Pi-hole" ||
		d["changed"] != false || d["builtInNow"] != nil {
		t.Fatalf("listed after Turn off: %v", d)
	}
	if scanRuns("core/pihole") {
		t.Error("a scan still runs a built-in that is Off")
	}
	// Only switched off: nothing of yours to reset, and Reset all finds none.
	if code, out := c.do(http.MethodDelete, detectorPath("core/pihole"), nil); code != http.StatusNotFound {
		t.Errorf("Reset to built-in of a built-in only switched off: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, detectorPath("reset-bundled"), nil); code != http.StatusOK || out["reset"] != float64(0) {
		t.Fatalf("Reset all with a built-in only switched off: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false {
		t.Fatalf("Reset all switched on a built-in only switched off: %v", d)
	}
	if code, out := c.do(http.MethodPatch, detectorPath("core/pihole"), map[string]any{"enabled": true}); code != http.StatusOK {
		t.Fatalf("Turn on: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != true || d["changed"] != false || !scanRuns("core/pihole") {
		t.Fatalf("listed after Turn on: %v", d)
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM detectors WHERE builtin_key = 'core/pihole'`); n != 0 {
		t.Errorf("Turn off then Turn on left %d rows for the built-in", n)
	}
	// One you changed, then switched off: Reset to built-in puts HOPS's own back, still Off (controller, re-check
	// 2026-12-12: Reset discards your changes but keeps On or Off).
	if code, out := c.do(http.MethodPut, detectorPath("core/pihole"), detectorBody("My Pi-hole")); code != http.StatusOK {
		t.Fatalf("your copy: %d %v", code, out)
	}
	if code, _ := c.do(http.MethodPatch, detectorPath("core/pihole"), map[string]any{"enabled": false}); code != http.StatusOK {
		t.Fatal("off again")
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["changed"] != true || d["name"] != "My Pi-hole" {
		t.Fatalf("your copy switched off: %v", d)
	}
	if code, out := c.do(http.MethodDelete, detectorPath("core/pihole"), nil); code != http.StatusOK {
		t.Fatalf("Reset to built-in: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["changed"] != false || d["name"] != "Pi-hole" ||
		d["builtInNow"] != nil || scanRuns("core/pihole") {
		t.Fatalf("listed after Reset to built-in of one that was Off: %v; want HOPS's own, still Off", d)
	}
	// 6 changes went ahead (off, Reset all, on, copy, off, Reset), each backed up first; the refused Reset kept none.
	if n := backupsMade(t, r) - before; n != 6 {
		t.Errorf("%d backups made by 6 changes, want 6", n)
	}
	code, out := c.do(http.MethodPatch, detectorPath("core/not-a-built-in"), map[string]any{"enabled": false})
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "HOPS has no built-in detector of that name any more. Reload the page") {
		t.Errorf("Turn off a built-in HOPS doesn't have: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPatch, detectorPath("core/pihole"), map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("on or off without saying which: %d %v", code, out)
	}
}

func TestSmokeDetectorRoutesNoFiveHundred(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	for _, p := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, detectorsPath, nil},
		{http.MethodGet, detectorPath("core/pihole"), nil},
		{http.MethodGet, detectorPath("yours:404"), nil},
		{http.MethodPost, detectorsPath, detectorBody("smoke-test")},
		{http.MethodPost, detectorsPath, "not json"},
		{http.MethodPut, detectorPath("yours:404"), detectorBody("x")},
		{http.MethodPatch, detectorPath("core/pihole"), map[string]any{"enabled": false}},
		{http.MethodDelete, detectorPath("yours:abc"), nil},
		{http.MethodPost, detectorPath("reset-bundled"), nil},
	} {
		if code, resp := c.do(p.method, p.path, p.body); code >= 500 {
			t.Fatalf("%s %s: %d %v", p.method, p.path, code, resp)
		}
	}
}

// builtInAsEdited is the save Edit… sends for the listed built-in row d with nothing changed but On: each line
// trimmed, blank ones left out, header names in small letters (DetectorEditModal's rulesNow).
func builtInAsEdited(d map[string]any, on bool) map[string]any {
	rules := map[string][]string{}
	listed, _ := d["rules"].(map[string]any)
	for kind, v := range listed {
		lines := []string{}
		list, _ := v.([]any)
		for _, l := range list {
			s := strings.TrimSpace(fmt.Sprint(l))
			if s == "" {
				continue
			}
			if kind == scanfacts.RuleHeaderKey {
				s = strings.ToLower(s)
			}
			lines = append(lines, s)
		}
		rules[kind] = lines
	}
	ports := []int{}
	list, _ := d["ports"].([]any)
	for _, p := range list {
		f, _ := p.(float64)
		ports = append(ports, int(f))
	}
	return map[string]any{"name": strings.TrimSpace(fmt.Sprint(d["name"])), "description": strings.TrimSpace(fmt.Sprint(d["description"])),
		"icon": d["icon"], "category": d["category"], "urlPath": d["urlPath"], "confidence": d["confidence"], "enabled": on,
		"ports": ports, "rules": rules}
}

// Re-check G1 (2026-12-12): Edit… on a built-in where only On is ticked or unticked switches it as Turn off and Turn
// on do, never a Customised copy; a real change still saves a copy that keeps its On or Off. Reset all keeps Off.
func TestEditOfABuiltInThatOnlyChangesOnSwitchesIt(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := backupsMade(t, r)
	scanRuns := func(key string) bool {
		t.Helper()
		dets, _ := r.discoveryOrch.Registry().SpecificForScan()
		for _, d := range dets {
			if d.ID() == key {
				return true
			}
		}
		return false
	}
	own := listedDetector(t, c, "core/pihole")
	if code, out := c.do(http.MethodPut, detectorPath("core/pihole"), builtInAsEdited(own, false)); code != http.StatusOK {
		t.Fatalf("Edit… with On unticked: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["changed"] != false || d["builtInNow"] != nil ||
		scanRuns("core/pihole") {
		t.Fatalf("Edit… with only On unticked: %v; want HOPS's own, Off, not Customised", d)
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM detectors WHERE changed = 1`); n != 0 {
		t.Errorf("unticking On made %d copies", n)
	}
	if code, out := c.do(http.MethodPut, detectorPath("core/pihole"), builtInAsEdited(own, true)); code != http.StatusOK {
		t.Fatalf("Edit… with On ticked: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != true || d["changed"] != false || !scanRuns("core/pihole") {
		t.Fatalf("Edit… with only On ticked again: %v", d)
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM detectors WHERE builtin_key = 'core/pihole'`); n != 0 {
		t.Errorf("unticking then ticking On left %d rows", n)
	}
	// A real change, Off: a copy, Off. Reset all puts HOPS's own back and it stays Off.
	changed := builtInAsEdited(own, false)
	changed["name"] = "My Pi-hole"
	if code, out := c.do(http.MethodPut, detectorPath("core/pihole"), changed); code != http.StatusOK {
		t.Fatalf("a real change: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["changed"] != true || d["name"] != "My Pi-hole" {
		t.Fatalf("a real change, Off: %v", d)
	}
	if code, out := c.do(http.MethodPost, detectorPath("reset-bundled"), nil); code != http.StatusOK || out["reset"] != float64(1) {
		t.Fatalf("Reset all: %d %v", code, out)
	}
	if d := listedDetector(t, c, "core/pihole"); d["enabled"] != false || d["changed"] != false || d["name"] != "Pi-hole" ||
		scanRuns("core/pihole") {
		t.Fatalf("after Reset all, a changed built-in that was Off: %v; want HOPS's own, still Off", d)
	}
	// 4 saves and Reset all went ahead, each backed up first.
	if n := backupsMade(t, r) - before; n != 4 {
		t.Errorf("%d backups made by 4 changes, want 4", n)
	}
}
