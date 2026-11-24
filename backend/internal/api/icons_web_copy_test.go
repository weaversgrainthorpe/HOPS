package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 156: an icon that arrives as a web address is copied into Your icons by HOPS itself, through
// the icon From address fetcher. Every site here is the test's own server on loopback (newBgSite:
// /sky.png a picture, /gone.png a 404 until fixed).

// setWebIcons gives the first dashboard's first tab and first tile web-address icons.
func setWebIcons(d configdoc.Obj, tabIcon, tileIcon string) {
	d["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"] = tabIcon
	done := false
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if !done && n["kind"] == "tile" {
			n["iconUrl"] = tileIcon
			done = true
		}
		return true
	})
}

func firstTileIcon(doc configdoc.Obj) string {
	var out string
	configdoc.Walk(configdoc.Obj{"dashboards": []any{firstDash(doc)}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if out == "" && n["kind"] == "tile" {
			out, _ = n["iconUrl"].(string)
		}
		return true
	})
	return out
}

func webIconDoc(t *testing.T, tabIcon, tileIcon string) string {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	setWebIcons(firstDash(doc), tabIcon, tileIcon)
	b, _ := json.Marshal(doc)
	return string(b)
}

// Import: copied into Your icons (Uploads, named after the address); a failed fetch is a line and
// the import succeeds; a refused address is reported and never fetched; the same address twice is
// one copy and one fetch.
func TestIconWebCopy_Import(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	gone := site.srv.URL + "/gone.png"

	var env map[string]any
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj(env["config"].(map[string]any))
	d := firstDash(cfg)
	setWebIcons(d, sky, sky)
	d["iconUrl"] = gone
	file, _ := json.Marshal(env)
	code, resp := c.importFile(file)
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	lines := fmt.Sprint(resp["notCarried"])
	for _, want := range []string{
		fmt.Sprintf("(%s): couldn't copy it into HOPS (the site answered with an error (HTTP 404 Not Found)). It shows HOPS's generic icon until a copy works; Retry on Settings › Icons.", gone),
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("result lacks %q\ngot %s", want, lines)
		}
	}
	if n := site.hits.Load(); n != 2 {
		t.Errorf("fetches: %d, want 2 (sky once, gone once, the refused one never)", n)
	}
	doc := storedDoc(t, db)
	dashes := doc["dashboards"].([]any)
	imp := dashes[len(dashes)-1].(configdoc.Obj)
	tabIcon, _ := imp["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string)
	if !strings.HasPrefix(tabIcon, "/icons/addr-") || firstTileIcon(configdoc.Obj{"dashboards": []any{imp}}) != tabIcon {
		t.Errorf("tab %q / tile %q: want one copy in Your icons", tabIcon, firstTileIcon(configdoc.Obj{"dashboards": []any{imp}}))
	}
	var name, cat string
	if err := db.QueryRow("SELECT name, category_id FROM icons WHERE image_url = ?", tabIcon).Scan(&name, &cat); err != nil || name != "sky" || cat != "uploads" {
		t.Errorf("icon row: %q %q %v", name, cat, err)
	}
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "1 picture couldn't be copied (icons: 1, see Settings › Icons)") {
		t.Errorf("notice: %q", txt)
	}
}

// The upgrade pass runs before serving, is marked done and never runs again; its notice has both
// counts; Retry copies a failed one.
func TestIconWebCopy_UpgradeOnceAndTryAgain(t *testing.T) {
	site := newBgSite(t)
	sky, gone := site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"
	r, h, db := setupTestRouterCore(t, webIconDoc(t, sky, gone), nil, nil, t.TempDir())

	doc := storedDoc(t, db)
	tab, _ := firstDash(doc)["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"].(string)
	if !strings.HasPrefix(tab, "/icons/addr-") || firstTileIcon(doc) != gone {
		t.Fatalf("before serving: tab %q, tile %q", tab, firstTileIcon(doc))
	}
	if rev, _ := intRevision(firstDash(doc)["revision"]); rev != 2 {
		t.Errorf("revision %d, want 2", rev)
	}
	c := newClient(t, h)
	want := "Copied 1 picture into HOPS from other sites when HOPS was updated; 1 picture couldn't be copied (icons: 1, see Settings › Icons), each with why and Retry. Until then an icon shows HOPS's generic icon: HOPS never loads a picture from another site."
	if txt := noticeText(t, c, noticePictureCopy); txt != want {
		t.Errorf("notice:\n got %q\nwant %q", txt, want)
	}
	hits := site.hits.Load()
	if res := r.upgradeIconCopy(); res.Ran || site.hits.Load() != hits {
		t.Fatalf("ran again: %+v", res)
	}
	site.fix()
	code, resp := c.do("POST", "/api/icons/web-addresses", map[string]any{"url": gone})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[gone] == nil {
		t.Fatalf("try again: %d %v", code, resp)
	}
	if got := firstTileIcon(storedDoc(t, db)); got != copied[gone] {
		t.Errorf("tile icon %q, want %v", got, copied[gone])
	}
	if txt := noticeText(t, c, noticePictureCopy); txt != "" {
		t.Errorf("warning still shown: %q", txt)
	}
	if txt := noticeText(t, c, noticePictureCopyDone); txt != "Copied 1 picture into HOPS from other sites when HOPS was updated (icons: 1): they are in Your icons (Uploads) and now show with no internet." {
		t.Errorf("copied notice: %q", txt)
	}
	if _, list := c.do("GET", "/api/icons/web-addresses", nil); fmt.Sprint(list["addresses"]) != "[]" {
		t.Errorf("still listed: %v", list)
	}
}

// The icons' own time cap holds against a site that never answers.
func TestIconWebCopy_UpgradeTimeCap(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-req.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release); slow.Close() })
	old := iconUpgradeBudget
	iconUpgradeBudget = 300 * time.Millisecond
	t.Cleanup(func() { iconUpgradeBudget = old })
	start := time.Now()
	_, _, db := setupTestRouterCore(t, webIconDoc(t, slow.URL+"/a.png", slow.URL+"/b.png"), nil, nil, t.TempDir())
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the start took %v", took)
	}
	rec, err := loadCopyRecord(db, iconCopyMarker)
	// A hanging site is an answer (failed): done.
	if err != nil || !rec.Done || rec.NetworkDown || len(rec.Failed) != 2 {
		t.Fatalf("record: %+v %v", rec, err)
	}
	for a, f := range rec.Failed {
		if f.Reason != bgOutOfTime {
			t.Errorf("%s: %q", a, f.Reason)
		}
	}
}

// Retry never fetches a refused address (link-local: the dialer refuses it before connecting),
// and says why.
func TestIconWebCopy_TryAgainRefusedAddress(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	res, busy, err := r.tryAgainIconCopy(context.Background(), refusedBg)
	if err != nil || busy || len(res.Copied) != 0 || len(res.Failed) != 1 || res.Failed[refusedBg] != "HOPS does not connect to that kind of address" {
		t.Fatalf("%+v %v %v", res, busy, err)
	}
}

// A Homer file's logo address (a converted file, not a HOPS export) is copied in the same way.
func TestIconWebCopy_HomerLogo(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	site := newBgSite(t)
	homer := fmt.Sprintf("title: Home\nservices:\n  - name: Media\n    items:\n      - name: Plex\n        logo: %s/sky.png\n        url: http://plex.example.invalid\n", site.srv.URL)
	code, resp := c.importFile([]byte(homer))
	if code != 200 || resp["success"] != true {
		t.Fatalf("import: %d %v", code, resp)
	}
	var icon string
	configdoc.Walk(storedDoc(t, db), func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["name"] == "Plex" {
			icon, _ = n["iconUrl"].(string)
		}
		return true
	})
	if !strings.HasPrefix(icon, "/icons/addr-") {
		t.Errorf("Plex icon %q, want a copy in Your icons", icon)
	}
}

// The preview counts the icons that will be copied in; a failed import's created icons are removed
// (row and file), never one that was already in Your icons.
func TestIconWebCopy_PreviewCountAndRemoveCreated(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	d := v2Dash("a1", "Added one", "/added")
	d["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = "https://a.example.invalid/logo.png"
	code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
	if ci, _ := prev["copyIn"].(map[string]any); code != 200 || ci["icons"] != float64(1) {
		t.Errorf("preview: %d %v", code, prev["copyIn"])
	}
	site := newBgSite(t)
	first := r.copyIconIn(context.Background(), site.srv.URL+"/sky.png")
	again := r.copyIconIn(context.Background(), site.srv.URL+"/sky.png")
	if !first.Created || again.Created || again.URL != first.URL {
		t.Fatalf("first %+v again %+v", first, again)
	}
	r.removeCreatedIcons([]string{first.URL})
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url = ?", first.URL).Scan(&n); err != nil || n != 0 {
		t.Errorf("row left: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "icons", filepath.Base(first.URL))); !os.IsNotExist(err) {
		t.Errorf("file left: %v", err)
	}
}

// Only the dashboards imported are copied from: a skipped one's icon is never fetched.
func TestIconWebCopy_ImportSkipsSkipped(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	site := newBgSite(t)
	skipped, added := v2Dash("s1", "Skipped one", "/skipped"), v2Dash("a1", "Added one", "/added")
	skipped["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = site.srv.URL + "/gone.png"
	added["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = site.srv.URL + "/sky.png"
	code, res := c.importFileWith(v2File(skipped, added), map[string]string{"choices": `["skip","add"]`, "targets": `["",""]`})
	if code != 200 || site.hits.Load() != 1 || strings.Contains(fmt.Sprint(res["notCarried"]), "gone.png") {
		t.Errorf("import %d, fetches %d, result %v", code, site.hits.Load(), res["notCarried"])
	}
}

// Rulings: older data's detector and category icons stored as web addresses are copied at the
// upgrade too (icon categories, Discovery categories, detectors, background categories), and one
// notice counts backgrounds and icons together, with links to both pages.
func TestIconWebCopy_DetectorAndCategoryIcons(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	site := newBgSite(t)
	sky, gone := site.srv.URL+"/sky.png", site.srv.URL+"/gone.png"
	for _, q := range []string{
		"INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('pets', 'Pets', '" + sky + "', 99, 0)",
		"INSERT INTO discovery_categories (slug, name, icon) VALUES ('labs', 'Labs', '" + sky + "')",
		"INSERT INTO user_detectors (id, name, icon) VALUES ('my-app', 'My app', '" + gone + "')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Categories = append(data.Categories, BackgroundCategory{ID: "trips", Name: "Trips", Icon: sky})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	// A background on another site too, so the one notice counts both kinds.
	doc := storedDoc(t, db)
	if dashes, _ := doc["dashboards"].([]any); len(dashes) == 0 {
		seed(t, db)
		doc = storedDoc(t, db)
	}
	setWebBackgrounds(firstDash(doc), gone)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{iconCopyMarker, bgCopyMarker} {
		if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", m); err != nil {
			t.Fatal(err)
		}
	}
	r.upgradeBackgroundCopy()
	res := r.upgradeIconCopy()
	if !res.Ran || len(res.Copied) != 1 || len(res.Failed) != 1 {
		t.Fatalf("pass: %+v", res)
	}
	copied := res.Copied[sky]
	var a, b, d string
	_ = db.QueryRow("SELECT icon FROM icon_categories WHERE id = 'pets'").Scan(&a)
	_ = db.QueryRow("SELECT icon FROM discovery_categories WHERE slug = 'labs'").Scan(&b)
	_ = db.QueryRow("SELECT icon FROM user_detectors WHERE id = 'my-app'").Scan(&d)
	if a != copied || b != copied || d != gone {
		t.Errorf("icon category %q, Discovery category %q, detector %q (copy %q)", a, b, d, copied)
	}
	data, _ = r.loadBackgroundData()
	foundTrips := false
	for _, c := range data.Categories {
		if c.ID == "trips" {
			foundTrips = true
			if c.Icon != copied {
				t.Errorf("background category icon %q", c.Icon)
			}
		}
	}
	if !foundTrips {
		t.Error("the background category \"trips\" is gone")
	}
	c := newClient(t, h)
	code, cfg := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatal(code)
	}
	var found map[string]any
	for _, n := range cfg["notices"].([]any) {
		if m, _ := n.(map[string]any); m["id"] == noticePictureCopy {
			found = m
		}
	}
	want := "Copied 1 picture into HOPS from other sites when HOPS was updated; 2 pictures couldn't be copied (backgrounds: 1, see Settings › Backgrounds; icons: 1, see Settings › Icons), each with why and Retry. Until then a background shows only the colour behind it and an icon shows HOPS's generic icon: HOPS never loads a picture from another site."
	if found == nil || found["text"] != want {
		t.Fatalf("notice:\n got %v\nwant %q", found, want)
	}
	if links := fmt.Sprint(found["links"]); !strings.Contains(links, "/settings/backgrounds") || !strings.Contains(links, "/settings/icons") {
		t.Errorf("links: %s", links)
	}
	// Settings › Icons lists the detector's icon with its place.
	_, list := c.do("GET", "/api/icons/web-addresses", nil)
	if s := fmt.Sprint(list["addresses"]); !strings.Contains(s, gone) || !strings.Contains(s, "kind:detector") {
		t.Errorf("list: %s", s)
	}
}

// Fix round 2, I1: the lock order. A Retry never holds the database while it waits for bgMu (the
// pool has one connection): while another request holds bgMu, the database still answers. Before
// the fix the Retry opened its transaction and then waited for bgMu, and this read hung.
func TestIconWebCopy_LockOrderNeverHoldsTheDatabase(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	site := newBgSite(t)
	r.bgMu.Lock()
	locked := true
	defer func() {
		if locked {
			r.bgMu.Unlock()
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = r.tryAgainIconCopy(context.Background(), site.srv.URL+"/sky.png")
	}()
	time.Sleep(300 * time.Millisecond) // the Retry is now waiting for bgMu
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var n int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM icons").Scan(&n)
	r.bgMu.Unlock()
	locked = false
	if err != nil {
		t.Fatalf("the database didn't answer while a Retry waited for bgMu (lock order broken): %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the Retry never finished")
	}
}

// Fix round 2, I2: a copied icon that can't be put in place in your background categories (an
// unwritable backgrounds.json) is recorded as failed with the true reason: listed, counted, never
// "hasn't tried yet".
func TestIconWebCopy_BackgroundCategoryPlaceFailureIsRecorded(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Categories = append(data.Categories, BackgroundCategory{ID: "trips", Name: "Trips", Icon: sky})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	res, _, err := r.tryAgainIconCopy(context.Background(), sky)
	if err != nil || res.Failed[sky] != placeNotPossible {
		t.Fatalf("retry: %+v %v", res, err)
	}
	// Follow-up, N2: failed only, never copied as well.
	if _, both := res.Copied[sky]; both {
		t.Errorf("counted as copied and failed: %+v", res)
	}
	_ = os.Chmod(dir, 0o755)
	if rec, _ := loadCopyRecord(db, iconCopyMarker); rec.Failed[sky].Reason != placeNotPossible {
		t.Errorf("record: %+v", rec)
	}
	c := newClient(t, h)
	_, list := c.do("GET", "/api/icons/web-addresses", nil)
	if s := fmt.Sprint(list["addresses"]); !strings.Contains(s, "couldn't put it in place in your background categories") || !strings.Contains(s, "kind:background-category") {
		t.Errorf("list: %s", s)
	}
	if txt := noticeText(t, c, noticePictureCopy); !strings.Contains(txt, "icons: 1, see Settings › Icons") {
		t.Errorf("notice: %q", txt)
	}
}

// Fix round 2, M9: Retry for a detector's icon copies it and puts the copy in the detector.
func TestIconWebCopy_RetryForADetectorIcon(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	if _, err := db.Exec("INSERT INTO user_detectors (id, name, icon) VALUES ('my-app', 'My app', ?)", sky); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, h)
	code, resp := c.do("POST", "/api/icons/web-addresses", map[string]any{"url": sky})
	copied, _ := resp["copied"].(map[string]any)
	if code != 200 || copied[sky] == nil {
		t.Fatalf("retry: %d %v", code, resp)
	}
	var icon string
	if err := db.QueryRow("SELECT icon FROM user_detectors WHERE id = 'my-app'").Scan(&icon); err != nil || icon != copied[sky] {
		t.Errorf("detector icon %q (%v), want %v", icon, err, copied[sky])
	}
}

// Fix round 2, M9: the icons' pass reaching no network is tried at up to 3 starts in all.
func TestIconWebCopy_NetworkDownAtMostThreeStarts(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	dead := closed.URL
	closed.Close()
	r, _, db := setupTestRouterCore(t, webIconDoc(t, dead+"/a.png", dead+"/b.png"), nil, nil, t.TempDir())
	if rec, _ := loadCopyRecord(db, iconCopyMarker); rec.Done || rec.Attempts != 1 {
		t.Fatalf("after start 1: %+v", rec)
	}
	r.upgradeIconCopy()
	r.upgradeIconCopy()
	if rec, _ := loadCopyRecord(db, iconCopyMarker); !rec.Done || rec.Attempts != 3 || len(rec.Failed) != 2 {
		t.Fatalf("after start 3: %+v", rec)
	}
	if res := r.upgradeIconCopy(); res.Ran {
		t.Errorf("start 4 ran")
	}
}

// Follow-up, N2: in the upgrade, an icon copied but not put in place counts as failed only: the
// notice's "copied" count leaves it out.
func TestIconWebCopy_UpgradeCountsAnUnplacedIconAsFailedOnly(t *testing.T) {
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	site := newBgSite(t)
	sky := site.srv.URL + "/sky.png"
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Categories = append(data.Categories, BackgroundCategory{ID: "trips", Name: "Trips", Icon: sky})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", iconCopyMarker); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	res := r.upgradeIconCopy()
	_ = os.Chmod(dir, 0o755)
	rec, _ := loadCopyRecord(db, iconCopyMarker)
	if len(res.Copied) != 0 || rec.Copied != 0 || rec.Failed[sky].Reason != placeNotPossible {
		t.Errorf("result %+v, record %+v", res, rec)
	}
}

// Follow-up, N3: when the background categories can't be read to put a copy in place, each copied
// address they held is recorded as failed, with why (never "hasn't tried yet").
func TestIconWebCopy_PlacementReadFailureIsRecorded(t *testing.T) {
	dir := t.TempDir()
	r, _, _ := setupTestRouterInDir(t, dir)
	sky := "https://a.example.invalid/sky.png"
	outside := []BackgroundCategory{{ID: "trips", Name: "Trips", Icon: sky}}
	path := filepath.Join(dir, "backgrounds.json")
	if err := os.WriteFile(path, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	failed := r.placeBackgroundCategoryIcons(map[string]string{sky: "/icons/addr-1.png"}, outside)
	if failed[sky] != placeNotReadable {
		t.Errorf("failed: %v", failed)
	}
}

// Follow-up, N1: the limit answer is true (one limit shared by Retry, From address and address
// lookups, per browser) and says what to do once.
func TestIconWebCopy_LimitWords(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	var code int
	var resp map[string]any
	for i := 0; i <= lookupPerMinute; i++ {
		code, resp = c.do("POST", "/api/icons/web-addresses", map[string]any{"url": refusedBg})
	}
	want := fmt.Sprintf("This browser has reached HOPS's limit of %d fetches from other sites a minute (Retry, From address and address lookups count together). Wait a minute, then click Retry.", lookupPerMinute)
	if code != http.StatusTooManyRequests || resp["error"] != want {
		t.Errorf("%d %v", code, resp)
	}
}
