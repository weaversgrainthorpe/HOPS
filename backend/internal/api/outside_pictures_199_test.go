package api

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// Task 199: Task 195's branch-review findings (W1, W2, W5, W6, W7), each a test that failed on a26adfa8.

// cleanWords fails on the joins W1 found: "..", ".," and Settings › Logs named twice.
func cleanWords(t *testing.T, what, txt string) {
	t.Helper()
	if txt == "" {
		t.Errorf("%s: no text", what)
		return
	}
	if strings.Contains(txt, "..") || strings.Contains(txt, ".,") || strings.Count(txt, "Settings › Logs") > 1 {
		t.Errorf("%s: %q", what, txt)
	}
}

// W1: each visible text that adds its own next step to a plain failure reads as one: no "..", no ".,",
// Settings › Logs once.
func TestOutside199_W1_FailureWordsJoinCleanly(t *testing.T) {
	site := newPicSite(t)

	// The start's pass whose write failed (the first try, then the second).
	outsidePassBeforeCommit = func() error { return errors.New("database is locked") }
	t.Cleanup(func() { outsidePassBeforeCommit = nil })
	_, h, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	cleanWords(t, "first try", fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"]))
	h = restartRouter(t, db)
	cleanWords(t, "second try", fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"]))
	outsidePassBeforeCommit = nil

	// The try that couldn't be recorded.
	putBackOutside(t, db, site.url("/moon.png"))
	if err := setOutsideState(db, triedOnce+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	outsideFindHook = func() error { return errors.New("database is locked") }
	h = restartRouter(t, db)
	outsideFindHook = nil
	cleanWords(t, "try not recorded", fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"]))

	// Remove them that couldn't finish.
	c := newClient(t, h)
	outsideFindHook = func() error { return errors.New("database is locked") }
	code, resp := c.do("POST", "/api/pictures/outside/remove", map[string]any{"keys": []string{outsideKey("background", site.url("/moon.png"))}})
	outsideFindHook = nil
	if code != 500 {
		t.Fatalf("remove: %d %v", code, resp)
	}
	cleanWords(t, "Remove them", fmt.Sprint(resp["error"]))

	// The list of removed pictures that can't be read.
	if _, err := db.Exec("ALTER TABLE removed_pictures RENAME TO removed_pictures_away"); err != nil {
		t.Fatal(err)
	}
	ns := noticesWithPrefix(t, c, noticeRemovedPrefix+"unreadable")
	if len(ns) != 1 {
		t.Fatalf("unreadable list notice: %v", ns)
	}
	cleanWords(t, "list unreadable", fmt.Sprint(ns[0]["text"]))
	if _, err := db.Exec("ALTER TABLE removed_pictures_away RENAME TO removed_pictures"); err != nil {
		t.Fatal(err)
	}

	// Whether the copy has run can't be read.
	if _, err := db.Exec("ALTER TABLE once_markers RENAME TO once_markers_away"); err != nil {
		t.Fatal(err)
	}
	h = restartRouter(t, db)
	cleanWords(t, "state unreadable", fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"]))
	if _, err := db.Exec("ALTER TABLE once_markers_away RENAME TO once_markers"); err != nil {
		t.Fatal(err)
	}
}

// W1: the backgrounds list that couldn't be changed after a pass reads as one too.
func TestOutside199_W1_BackgroundsListWords(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	r.bgMu.Lock()
	data, _ := r.loadBackgroundData()
	data.Images = append(data.Images, BackgroundImage{ID: "old", Name: "Old one", URL: site.url("/gone.png"), Category: uploadedBackgroundCategoryID, Source: "uploaded"})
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
	ns := noticesWithPrefix(t, newClient(t, h), noticeBackgroundsListLeft)
	if len(ns) != 1 || !strings.Contains(fmt.Sprint(ns[0]["text"]), "Old one") {
		t.Fatalf("notice: %v", ns)
	}
	cleanWords(t, "backgrounds list", fmt.Sprint(ns[0]["text"]))
}

// W2: after the second failed try, a start looks (without fetching) at what is still stored: nothing
// left (changed by hand) is done and says nothing; what is left is counted.
func TestOutside199_W2_GivenUpLooksAtWhatIsStored(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	// Given up, and one outside picture stored: the notice counts it.
	putBackOutside(t, db, site.url("/moon.png"))
	if err := setOutsideState(db, triedTwice+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	hits := site.hits.Load()
	h := restartRouter(t, db)
	txt := fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if !strings.Contains(txt, "1 picture is still stored as it was") || !strings.Contains(txt, "won't try again by itself") {
		t.Errorf("notice: %q", txt)
	}
	if site.hits.Load() != hits {
		t.Error("fetched")
	}
	// The admin changed it by hand: nothing left, so done and no notice.
	doc := storedDoc(t, db)
	delete(firstDash(doc), "background")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	h = restartRouter(t, db)
	if n := outsideNotice(t, newClient(t, h), noticeOutsideFailed); n != nil {
		t.Errorf("a notice about pictures that are gone: %v", n)
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q, want done", s)
	}
	// Nothing left, but "done" can't be written: said.
	if err := setOutsideState(db, triedTwice+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	outsideMarkHook = func(string) error { return errors.New("read-only database") }
	t.Cleanup(func() { outsideMarkHook = nil })
	h = restartRouter(t, db)
	outsideMarkHook = nil
	txt = fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if !strings.Contains(txt, "couldn't note") || !strings.Contains(txt, "next starts") {
		t.Errorf("a failed mark isn't said: %q", txt)
	}
	cleanWords(t, "mark failed at start", txt)
}

// W2: Remove them after the start gave up, whose "done" mark can't be written, says so on screen.
func TestOutside199_W2_RemoveThemMarkFailureIsSaid(t *testing.T) {
	site := newPicSite(t)
	r, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	_ = r
	putBackOutside(t, db, site.url("/moon.png"))
	if err := setOutsideState(db, triedTwice+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	h := restartRouter(t, db)
	c := newClient(t, h)
	outsideMarkHook = func(state string) error {
		if state == database.OutsidePicturesDone {
			return errors.New("read-only database")
		}
		return nil
	}
	t.Cleanup(func() { outsideMarkHook = nil })
	code, resp := c.do("POST", "/api/pictures/outside/remove", map[string]any{"keys": []string{outsideKey("background", site.url("/moon.png"))}})
	outsideMarkHook = nil
	if code != 200 || resp["removed"] != float64(1) {
		t.Fatalf("remove: %d %v", code, resp)
	}
	txt := fmt.Sprint(outsideNotice(t, c, noticeOutsideFailed)["text"])
	if !strings.Contains(txt, "removed") || !strings.Contains(txt, "couldn't note") {
		t.Errorf("the failed mark isn't on screen: %q", txt)
	}
	cleanWords(t, "Remove them mark", txt)
	// The next start finds none left and finishes it.
	h = restartRouter(t, db)
	if n := outsideNotice(t, newClient(t, h), noticeOutsideFailed); n != nil {
		t.Errorf("next start: %v", n)
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q", s)
	}
}

// W5: a save refused for a stored outside picture names every way out.
func TestOutside199_W5_RefusalNamesEveryWayOut(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	seed(t, db)
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = "https://192.0.2.10/a.png"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	id := firstDash(doc)["id"].(string)
	body := v3Body(t, c, id)
	_, resp := v3Put(c, id, body, body["revision"])
	msg := fmt.Sprint(resp["error"])
	for _, want := range []string{"From address", "choose another icon", "Settings › Database", "Check database", "Remove them"} {
		if !strings.Contains(msg, want) {
			t.Errorf("icon: %q lacks %q", msg, want)
		}
	}
	body = v3Body(t, c, id)
	delete(body, "iconUrl")
	body["background"] = map[string]any{"type": "image", "value": "https://192.0.2.10/b.png"}
	_, resp = v3Put(c, id, body, body["revision"])
	msg = fmt.Sprint(resp["error"])
	for _, want := range []string{"From address", "choose another background", "Check database", "Remove them"} {
		if !strings.Contains(msg, want) {
			t.Errorf("background: %q lacks %q", msg, want)
		}
	}
}

// W6 (b): a restore whose try can't be recorded, of data the start had given up on, may not be tried
// again: it says so, never "it tries when HOPS next starts".
func TestOutside199_W6_RestoreOfGivenUpData(t *testing.T) {
	site := newPicSite(t)
	_, _, db := setupTestRouterCore(t, outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png")}), nil, nil, t.TempDir())
	putBackOutside(t, db, site.url("/moon.png"))
	if err := setOutsideState(db, triedTwice+eventUpgrade); err != nil {
		t.Fatal(err)
	}
	restoreAppliedOverride = func() bool { return true }
	outsideMarkHook = func(state string) error {
		if strings.HasPrefix(state, "tried-") {
			return errors.New("read-only database")
		}
		return nil
	}
	t.Cleanup(func() { outsideMarkHook, restoreAppliedOverride = nil, nil })
	h := restartRouter(t, db)
	outsideMarkHook, restoreAppliedOverride = nil, nil
	txt := fmt.Sprint(outsideNotice(t, newClient(t, h), noticeOutsideFailed)["text"])
	if !strings.Contains(txt, "may not try again by itself") || strings.Contains(txt, "It tries when HOPS next starts") {
		t.Errorf("notice: %q", txt)
	}
}

// W7: a real restore, through the backup manager and the start's own steps (FinishRestoreAtStart, as
// main.go runs them): the restored data, and the backup's backgrounds list put back with it, go through
// the pass, though the backup's own marker said done. One "restore" list.
func TestOutside199_W7_ARealRestoreGoesThroughThePass(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := restartRouterInDir(t, db, dir)
	seed(t, db)
	gone := site.url("/gone.png")
	doc := storedDoc(t, db)
	firstDash(doc)["iconUrl"] = gone
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Lock()
	data, _ := r.loadBackgroundData()
	data.Images = append(data.Images, BackgroundImage{ID: "old", Name: "Old one", URL: gone, Category: uploadedBackgroundCategoryID, Source: "uploaded"})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Unlock()
	if err := setOutsideState(db, database.OutsidePicturesDone); err != nil {
		t.Fatal(err)
	}
	bm := database.SharedBackupManager(dbPath)
	path, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	// After the backup: the live data and list no longer hold them.
	doc = storedDoc(t, db)
	delete(firstDash(doc), "iconUrl")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Lock()
	data, _ = r.loadBackgroundData()
	data.Images = data.Images[:len(data.Images)-1]
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	r.bgMu.Unlock()
	// The restore takes a new admin password; the test client signs in with "admin".
	raw, err := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.MinCost)
	hash := string(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := bm.RestoreBackup(db, filepath.Base(path), hash); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// The next start, as main.go runs it.
	res, err := database.RecoverAndApplyRestore(dbPath)
	if err != nil || res.Outcome != database.OutcomeApplied {
		t.Fatalf("apply: %+v %v", res, err)
	}
	bm.AfterRestore(true)
	db, err = database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bm.FinishRestoreAtStart(db)
	r, h := restartRouterInDir(t, db, dir)

	if _, has := firstDash(storedDoc(t, db))["iconUrl"]; has {
		t.Error("the restored dashboard's outside icon wasn't removed")
	}
	r.bgMu.Lock()
	data, _ = r.loadBackgroundData()
	r.bgMu.Unlock()
	for _, im := range data.Images {
		if im.URL == gone {
			t.Error("the restored backgrounds list kept the outside background")
		}
	}
	recs := removedList(t, newClient(t, h))
	if len(recs) != 1 || recs[0]["event"] != "restore" || len(rowsOf(recs[0])) != 2 {
		t.Fatalf("records: %v", recs)
	}
	if s, _ := outsidePassState(db); s != database.OutsidePicturesDone {
		t.Errorf("marker %q", s)
	}
}
