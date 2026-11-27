package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 195, review 1: the fixes, each a test that failed on the reviewed code.

// F1: a write that always fails: the first start fetches, the second start (the one re-run) fetches,
// the third fetches nothing; each notice says what is true then.
func TestOutsideFix_AFailingWriteReRunsOnceThenNeverAgain(t *testing.T) {
	site := newPicSite(t)
	outsidePassBeforeCommit = func() error { return errors.New("disk full") }
	t.Cleanup(func() { outsidePassBeforeCommit = nil })
	_, h, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	first := site.hits.Load()
	if first == 0 {
		t.Fatal("the first start didn't try")
	}
	if n := outsideNotice(t, newClient(t, h), noticeOutsideFailed); n == nil || !strings.Contains(fmt.Sprint(n["text"]), "HOPS tries once more when it next starts") {
		t.Errorf("first notice: %v", n)
	}
	h = restartRouter(t, db)
	second := site.hits.Load()
	if second == first {
		t.Fatal("the second start (the one re-run) didn't try")
	}
	n := outsideNotice(t, newClient(t, h), noticeOutsideFailed)
	if n == nil || !strings.Contains(fmt.Sprint(n["text"]), "won't try again by itself") || !strings.Contains(fmt.Sprint(n["text"]), "Check database") {
		t.Errorf("second notice: %v", n)
	}
	h = restartRouter(t, db)
	if site.hits.Load() != second {
		t.Fatalf("the third start fetched: %d → %d", second, site.hits.Load())
	}
	if n := outsideNotice(t, newClient(t, h), noticeOutsideFailed); n == nil || !strings.Contains(fmt.Sprint(n["text"]), "won't try again by itself") {
		t.Errorf("third notice: %v", n)
	}
}

// F1: when HOPS can't record that it is about to try, it doesn't fetch.
func TestOutsideFix_NoFetchWhenTheTryCantBeRecorded(t *testing.T) {
	site := newPicSite(t)
	outsideMarkHook = func(state string) error {
		if strings.HasPrefix(state, "tried-") {
			return errors.New("read-only database")
		}
		return nil
	}
	t.Cleanup(func() { outsideMarkHook = nil })
	_, h, _ := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	if site.hits.Load() != 0 {
		t.Fatalf("fetched without recording the try: %d", site.hits.Load())
	}
	if n := outsideNotice(t, newClient(t, h), noticeOutsideFailed); n == nil || !strings.Contains(fmt.Sprint(n["text"]), "So it didn't try") {
		t.Errorf("notice: %v", n)
	}
}

// F3: copies that couldn't be undone are said: which stayed, and where; "nothing was changed" isn't said.
func TestOutsideFix_CopiesLeftAfterAFailedWriteAreSaid(t *testing.T) {
	site := newPicSite(t)
	outsidePassBeforeCommit = func() error { return errors.New("disk full") }
	undoCopyHook = func(string) error { return errors.New("permission denied") }
	t.Cleanup(func() { outsidePassBeforeCommit, undoCopyHook = nil, nil })
	_, h, _ := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png"), tileIcon: site.url("/moon.png")}), nil, nil, t.TempDir())
	txt := fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if strings.Contains(txt, "Nothing was changed") || !strings.Contains(txt, "Your backgrounds › Uploads") || !strings.Contains(txt, "Your icons › Uploads") {
		t.Errorf("notice: %q", txt)
	}
}

// F4: backgrounds.json is written after the commit; when that write fails, a notice says so and the
// pass's record says which entries weren't removed.
func TestOutsideFix_BackgroundsListWrittenAfterTheCommit(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	gone := site.url("/gone.png")
	r.bgMu.Lock()
	data, _ := r.loadBackgroundData()
	data.Images = append(data.Images, BackgroundImage{ID: "old", Name: "Old one", URL: gone, Category: uploadedBackgroundCategoryID, Source: "uploaded"})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Unlock()
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", database.OutsidePicturesMarker); err != nil {
		t.Fatal(err)
	}
	backgroundsSaveHook = func() error { return errors.New("disk full") }
	t.Cleanup(func() { backgroundsSaveHook = nil })
	_, h := restartRouterInDir(t, db, dir)
	backgroundsSaveHook = nil
	c := newClient(t, h)
	recs := removedList(t, c)
	if len(recs) != 1 || !strings.Contains(fmt.Sprint(recs[0]["notes"]), "Old one") {
		t.Fatalf("record: %v", recs)
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q: the commit came first", s)
	}
	found := false
	for _, n := range noticesWithPrefix(t, c, noticeBackgroundsListLeft) {
		found = found || strings.Contains(fmt.Sprint(n["text"]), "Check database")
	}
	if !found {
		t.Error("no notice for the backgrounds list left as it was")
	}
}

// F5: leading and trailing U+0000–U+0020 are dropped as a browser drops them; U+FEFF and U+0085 are not.
func TestOutsideFix_ControlCharactersAreReadAsABrowserReadsThem(t *testing.T) {
	for _, s := range []string{"\x01https://evil.example/x.jpg", "\x1fhttps://evil.example/x.jpg\x00", "\x0b//evil.example/x.jpg"} {
		if !isOutsidePicture(s) {
			t.Errorf("%q: not seen as outside", s)
		}
	}
	for _, s := range []string{"\x01/icons/a.png\x02", " /backgrounds/b.jpg "} {
		if isOutsidePicture(s) {
			t.Errorf("%q: seen as outside", s)
		}
	}
	if cleanAddr("\ufeffx") != "\ufeffx" || cleanAddr("\u0085x") != "\u0085x" {
		t.Error("U+FEFF / U+0085 must be kept (a browser keeps them)")
	}
}

// F6: a site error is said in plain words; the code stays in the log.
func TestOutsideFix_SiteErrorWords(t *testing.T) {
	o := fetchFailure(&discovery.ImageFetchError{Status: 503, Reason: "the site answered with an error (HTTP 503 Service Unavailable)"}, uploadIcon.largest, 1<<20)
	if o.Reason != "The site answered with an error instead of the picture" {
		t.Errorf("%q", o.Reason)
	}
}

// F7: the notice has a comma after the time.
func TestOutsideFix_NoticeComma(t *testing.T) {
	site := newPicSite(t)
	_, h, _ := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/gone.png")}), nil, nil, t.TempDir())
	n := noticesWithPrefix(t, newClient(t, h), noticeRemovedPrefix)
	if len(n) != 1 || !strings.Contains(fmt.Sprint(n[0]["text"]), "), HOPS removed") {
		t.Errorf("notice: %v", n)
	}
}

// F8: a damaged record is returned as damaged, the others as they are; it can still be deleted.
func TestOutsideFix_ADamagedRecordHidesNothingElse(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	for _, rows := range []string{"[]", "{not json", `[{"address":"https://192.0.2.1/a.png","why":"x","reason":"missing","picture":"icon"}]`} {
		if _, err := db.Exec(`INSERT INTO removed_pictures (at, event, removed, rows) VALUES ('2026-11-27T10:00:00Z', 'upgrade', 1, ?)`, rows); err != nil {
			t.Fatal(err)
		}
	}
	recs := removedList(t, c)
	if len(recs) != 3 {
		t.Fatalf("records: %v", recs)
	}
	damaged := 0
	for _, r := range recs {
		if r["damaged"] == true {
			damaged++
			if code, _ := c.do("DELETE", fmt.Sprintf("/api/pictures/removed/%v", r["id"]), nil); code != 200 {
				t.Errorf("delete the damaged one: %d", code)
			}
		}
	}
	if damaged != 1 {
		t.Errorf("damaged: %d", damaged)
	}
	b, _ := json.Marshal(recs)
	if strings.Contains(string(b), "is damaged") && strings.Contains(string(b), "2026-11-27T10:00:00Z is damaged") {
		t.Error("a raw stored time in words")
	}
}

// A pass that only copied adds no record to Removed pictures: its notice alone says what was copied,
// and dismissing that notice leaves nothing behind.
func TestOutsideFix_ACopyOnlyPassIsNotListed(t *testing.T) {
	site := newPicSite(t)
	_, h, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	c := newClient(t, h)
	if recs := removedList(t, c); len(recs) != 0 {
		t.Errorf("listed: %v", recs)
	}
	n := noticesWithPrefix(t, c, noticeRemovedPrefix)
	if len(n) != 1 || !strings.Contains(fmt.Sprint(n[0]["text"]), "copied 1 picture") {
		t.Fatalf("notice: %v", n)
	}
	if code, _ := c.do("POST", "/api/notices/"+fmt.Sprint(n[0]["id"])+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d", code)
	}
	var left int
	if err := db.QueryRow("SELECT COUNT(*) FROM removed_pictures").Scan(&left); err != nil || left != 0 {
		t.Errorf("rows left: %d %v", left, err)
	}
}

// F9 (a): a refused address (link-local, cloud metadata) is never connected to, in any form, in the
// pass and in an import: refused at once with why.
func TestOutsideFix_RefusedAddressNeverConnected(t *testing.T) {
	forms := []string{"http://169.254.169.254/latest/x.png", "//169.254.169.254/x.png", `https:\\169.254.169.254\x.png`}
	start := time.Now()
	stored := outsideDoc(t, outsidePlaces{dashBg: forms[0], tileIcon: forms[1], slides: []string{forms[2]}})
	_, h, db := setupTestRouterCore(t, stored, nil, nil, t.TempDir())
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("took %v: a refused address was waited on", took)
	}
	rec := removedList(t, newClient(t, h))[0]
	for _, f := range forms {
		row := rowFor(t, rec, f)
		if row["reason"] == whyTimeout || row["reason"] == whyUnreached {
			t.Errorf("%s: %v (want refused, never tried)", f, row)
		}
	}
	if strings.Contains(storedDocJSON(t, db), "169.254") {
		t.Error("still stored")
	}
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	d["iconUrl"] = forms[1]
	start = time.Now()
	if code, resp := c.importFile(v2File(d)); code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), "169.254.169.254") {
		t.Errorf("import: %d %v", code, resp["notCarried"])
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("import took %v", took)
	}
}

// F9 (b): a skipped dashboard's pictures are never fetched.
func TestOutsideFix_SkippedDashboardNeverFetched(t *testing.T) {
	site := newPicSite(t)
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	d := v2Dash("a1", "Added one", "/added")
	d["iconUrl"] = site.url("/sky.png")
	code, resp := c.importFileWith(v2File(d), map[string]string{"choices": `["skip"]`, "targets": `[""]`})
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if site.hits.Load() != 0 {
		t.Errorf("a skipped dashboard's picture was fetched %d times", site.hits.Load())
	}
}

// F9 (c): never more than 4 fetches at once (a Pi Zero).
func TestOutsideFix_FourAtATime(t *testing.T) {
	var now, most atomic.Int64
	release := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := now.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		// Held until 4 are in flight at once (then all go): a fifth at once would show in most.
		if n >= int64(bgCopyWorkers) {
			once.Do(func() { close(release) })
		}
		select {
		case <-release:
		case <-req.Context().Done():
		}
		now.Add(-1)
		http.NotFound(w, req)
	}))
	t.Cleanup(func() { once.Do(func() { close(release) }); srv.Close() })
	slides := make([]string, 10)
	for i := range slides {
		slides[i] = fmt.Sprintf("%s/s%d.png", srv.URL, i)
	}
	_, _, _ = setupTestRouterCore(t, outsideDoc(t, outsidePlaces{slides: slides}), nil, nil, t.TempDir())
	if m := most.Load(); m != int64(bgCopyWorkers) {
		t.Errorf("at most %d at once, want exactly %d", m, bgCopyWorkers)
	}
}

// F9 (d): a stop after the copies were made but before the write: the next start uses the same copies
// (no second copy of the same picture).
func TestOutsideFix_StopAfterCopiesReRunsWithoutDuplicates(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	doc := storedDoc(t, db)
	if len(doc["dashboards"].([]any)) == 0 {
		seed(t, db)
		doc = storedDoc(t, db)
	}
	firstDash(doc)["background"] = configdoc.Obj{"type": "image", "value": site.url("/sky.png")}
	firstDash(doc)["iconUrl"] = site.url("/moon.png")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	// The copies are made, then HOPS stops (nothing written).
	f := newOutsideFound()
	findOutsideInDoc(doc, f)
	r.copyOutside(context.Background(), f, copyMode{fetch: true, bgBudget: 10 * time.Second, iconBudget: 10 * time.Second})
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", database.OutsidePicturesMarker); err != nil {
		t.Fatal(err)
	}
	restartRouterInDir(t, db, dir)
	entries, _ := os.ReadDir(filepath.Join(dir, "backgrounds"))
	if len(entries) != 1 {
		t.Errorf("background files: %d, want 1", len(entries))
	}
	var icons int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url LIKE '/icons/addr-%'").Scan(&icons); err != nil || icons != 1 {
		t.Errorf("icon copies: %d %v, want 1", icons, err)
	}
}

// F9 (e): the preview counts every form of an outside picture, and leaves out a Dashboard Icon HOPS ships.
func TestOutsideFix_PreviewCounts(t *testing.T) {
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	d := firstDash(doc)
	d["background"] = configdoc.Obj{"type": "slideshow", "images": []any{"//192.0.2.1/a.jpg", `https:\\192.0.2.1\b.jpg`}}
	d["iconUrl"] = "https:192.0.2.1/i.png"
	d["tabs"].([]any)[0].(configdoc.Obj)["iconUrl"] = jellyfinCDN
	bgs, icons := importOutsideCounts([]configdoc.Obj{d})
	if bgs != 2 || icons != 1 {
		t.Errorf("counts %d backgrounds, %d icons; want 2 and 1", bgs, icons)
	}
}

// F9 (f): Remove them is refused while a dashboard is being edited; nothing is removed.
func TestOutsideFix_RemoveThemRefusedWhileEditing(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = "https://192.0.2.10/a.png"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	listed, _, _ := r.checkOutsideForDatabase(context.Background())
	id := firstDash(doc)["id"].(string)
	now := r.leases.now()
	r.leases.mu.Lock()
	r.leases.m[id] = &editLease{token: "t", session: "s", since: now, lastSeen: now, lastActive: now}
	r.leases.mu.Unlock()
	code, resp := c.do("POST", "/api/pictures/outside/remove", map[string]any{"keys": []string{listed[0].(removedPicture).Key}})
	if code < 400 || !strings.Contains(fmt.Sprint(resp["error"]), "Nothing was removed") {
		t.Errorf("remove while editing: %d %v", code, resp)
	}
	if !strings.Contains(storedDocJSON(t, db), "192.0.2.10") {
		t.Error("removed while a dashboard was being edited")
	}
}

// F10: a Discovery result's saved Edit… icon at an outside address goes through the pass and Check
// database: copied in or removed (the override dropped), listed with where it was.
func TestOutsideFix_DiscoveryResultIcon(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	scanID, rid := seedIconScan(t, db, "mdi:server")
	if err := discovery.NewStore(db).UpdateResultCurate(scanID, rid, discovery.CuratePending, map[string]any{"iconUrl": site.url("/gone.png"), "name": "My PVE"}); err != nil {
		t.Fatal(err)
	}
	listed, total, err := r.checkOutsideForDatabase(context.Background())
	if err != nil || total != 1 {
		t.Fatalf("Check database: %v %d %v", listed, total, err)
	}
	if _, err := db.Exec("DELETE FROM once_markers WHERE name = ?", database.OutsidePicturesMarker); err != nil {
		t.Fatal(err)
	}
	_, h := restartRouterInDir(t, db, dir)
	res, err := discovery.NewStore(db).GetResult(scanID, rid)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := res.CurateOverrides["iconUrl"]; has || res.CurateOverrides["name"] != "My PVE" {
		t.Errorf("overrides: %v (want iconUrl dropped, the rest kept)", res.CurateOverrides)
	}
	rec := removedList(t, newClient(t, h))[0]
	row := rowFor(t, rec, site.url("/gone.png"))
	if uses, _ := row["iconUses"].([]any); len(uses) != 1 || uses[0].(map[string]any)["kind"] != useDiscoveryResult {
		t.Errorf("row: %v", row)
	}
}

// Review 2, N1 (a): attempt 2 that fails before its try is recorded (it can't read what to copy) says
// it didn't try and tries at the next start, never "its second try … won't try again"; nothing is fetched.
func TestOutsideFix2_FailureBeforeTheTryIsRecordedSaysItDidntTry(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	putBackOutside(t, db, site.url("/moon.png"))
	if err := setOutsideState(db, triedOnce+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	hits := site.hits.Load()
	outsideFindHook = func() error { return errors.New("database is locked") }
	t.Cleanup(func() { outsideFindHook = nil })
	h := restartRouter(t, db)
	outsideFindHook = nil
	txt := fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if strings.Contains(txt, "second try") || strings.Contains(txt, "won't try again") || !strings.Contains(txt, "didn't try") || !strings.Contains(txt, "next starts") {
		t.Errorf("notice: %q", txt)
	}
	if s, _ := outsidePassState(db); s != triedOnce+eventUpgrade {
		t.Errorf("marker %q: want still tried-1 (the re-run is still owed)", s)
	}
	if site.hits.Load() != hits {
		t.Error("fetched")
	}
}

// Review 2, N1 (b): a restore whose try can't be recorded may never be tried again (the restored data's
// own marker may say done): the notice says so, and points to Check database › Remove them.
func TestOutsideFix2_RestoreTryNotRecordedSaysHowToRemove(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	putBackOutside(t, db, site.url("/moon.png"))
	// A restore applied at this start whose own marker write failed: the restored data says "done".
	restoreAppliedOverride = func() bool { return true }
	t.Cleanup(func() { restoreAppliedOverride = nil })
	outsideMarkHook = func(state string) error {
		if strings.HasPrefix(state, "tried-") {
			return errors.New("read-only database")
		}
		return nil
	}
	t.Cleanup(func() { outsideMarkHook = nil })
	h := restartRouter(t, db)
	outsideMarkHook, restoreAppliedOverride = nil, nil
	txt := fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if !strings.Contains(txt, "may not try again by itself") || !strings.Contains(txt, "Check database") || !strings.Contains(txt, "Remove them") {
		t.Errorf("notice: %q", txt)
	}
}

// putBackOutside stores an outside background on the first dashboard by hand (after the first start's pass).
func putBackOutside(t *testing.T, db *sql.DB, addr string) {
	t.Helper()
	doc := storedDoc(t, db)
	firstDash(doc)["background"] = configdoc.Obj{"type": "image", "value": addr}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}
