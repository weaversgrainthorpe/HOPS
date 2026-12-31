package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Check database on the new tables (phase 3.6d): Settings › Database reads the store's check, the start runs it,
// and what it found is said in plain words: problems (the owner's words), damage (the one red notice) and what
// couldn't be checked; never "no problems" for what wasn't checked.

// checkStatus is GET /api/backups/check.
func checkStatus(t *testing.T, h http.Handler, session string) (int, map[string]any) {
	t.Helper()
	code, body, _ := getJSON(t, h, "/api/backups/check", session)
	return code, body
}

// noticeTexts are the admin's notices (id → the notice).
func noticesByText(t *testing.T, h http.Handler, session string) []map[string]any {
	t.Helper()
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	var out []map[string]any
	for _, raw := range body["notices"].([]any) {
		out = append(out, raw.(map[string]any))
	}
	return out
}

func noticeStarting(ns []map[string]any, prefix string) map[string]any {
	for _, n := range ns {
		if strings.HasPrefix(fmt.Sprint(n["text"]), prefix) {
			return n
		}
	}
	return nil
}

func TestTheStartCheckAndCheckDatabaseReadTheNewTables(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	session := loginTestUser(t, h)
	code, body := checkStatus(t, h, session)
	last, _ := body["last"].(map[string]any)
	if code != http.StatusOK || last == nil || last["trigger"] != dbcheck.CheckAtStart || len(last["parts"].([]any)) != len(dbcheck.CheckParts) {
		t.Fatalf("%d %v: want the start check's result", code, body)
	}
	csrfSession, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/backups/check", nil, csrfSession, csrf))
	var started map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || w.Code != http.StatusOK || started["started"] != true {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	<-waitChecks(r)
	_, body = checkStatus(t, h, session)
	last, _ = body["last"].(map[string]any)
	if last["trigger"] != dbcheck.CheckByButton || last["full"] != true || len(last["parts"].([]any)) != len(dbcheck.CheckParts)+1 ||
		body["lastFullAt"] == nil {
		t.Fatalf("%v: want Check database's full result, with the outside pictures and the backups", body)
	}
}

// laterStart is a start after the one that upgraded the data (its report's file is written): the check's notices say
// what it finds.
func laterStart(r *Router) {
	r.writeReports()
	r.SetUpgradeOutcome(UpgradeOutcome{})
}

// waitChecks is a channel closed once the running check (if any) has ended.
func waitChecks(r *Router) <-chan struct{} { return r.dbChecks().Done() }

func TestProblemsFoundAreOneNoticeInTheOwnersWordsUntilAChangePutsThemRight(t *testing.T) {
	// The fixture's link tiles with no address are problems (owner, 2026-11-29: kept, and found by the check).
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	found := r.dbChecks().Facts().Problems
	if found < 2 {
		t.Fatalf("the fixture's tiles with no address: %d problems", found)
	}
	session := loginTestUser(t, h)
	n := noticeStarting(noticesByText(t, h, session), "HOPS found ")
	want := databaseProblemsText(found, store.MomentMark)
	if n == nil || n["text"] != want || n["at"] == nil || n["sticky"] != true || n["level"] != "warning" {
		t.Fatalf("%v: want %q", n, want)
	}
	if got := databaseProblemsText(1, "x"); got != "HOPS found 1 problem in your saved data on x. HOPS changed nothing and keeps "+
		"making backups. To see the problem and what to do: Settings › Database." {
		t.Fatalf("one %q", got)
	}
	if got := databaseProblemsText(1234, "x"); got != "HOPS found 1,234 problems in your saved data on x. HOPS changed nothing "+
		"and keeps making backups. To see the problems and what to do: Settings › Database." {
		t.Fatalf("plural %q", got)
	}
	// Put right: the check after the next change finds none, and the notice goes.
	mustExecT(t, storeDB, `UPDATE link_tiles SET url = 'https://fixed.example.com' WHERE url IS NULL`)
	r.recheckTablesAfterChange()
	<-waitChecks(r) // it runs after the change's answer
	if n := noticeStarting(noticesByText(t, h, session), "HOPS found "); n != nil {
		t.Fatalf("the notice stayed: %v", n)
	}
}

func TestADamagedDatabaseIsOneRedNoticeForTheAdminOnly(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `DROP TABLE trusted_proxies`) // the fixture's tiles with no address are problems too
	laterStart(r)
	<-waitChecks(r)
	session := loginTestUser(t, h)
	ns := noticesByText(t, h, session)
	red := noticeStarting(ns, "HOPS's database is damaged.")
	if red == nil || red["level"] != "error" || red["sticky"] != true {
		t.Fatalf("%v", ns)
	}
	reds := 0
	for _, n := range ns {
		if n["level"] == "error" {
			reds++
		}
	}
	if reds != 1 {
		t.Fatalf("%d red notices: %v", reds, ns)
	}
	// "HOPS keeps making backups" would be untrue: no problems notice while the database is damaged.
	if n := noticeStarting(ns, "HOPS found "); n != nil {
		t.Fatalf("a problems notice beside the damage: %v", n)
	}
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", "")
	if strings.Contains(jsonText(t, body["notices"]), "damaged") {
		t.Fatalf("a visitor is told about the damage: %v", body["notices"])
	}
	_, st := checkStatus(t, h, session)
	if st["damaged"] == nil || st["cleanupHeld"] != true {
		t.Fatalf("status %v", st)
	}
}

// The database's record of damage can't be read: the page and the notices say so, never "no problems".
func TestAHealthRecordThatCantBeReadIsSaidNeverNoProblems(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	mustExecT(t, storeDB, `DROP TABLE db_health`)
	session := loginTestUser(t, h)
	code, body, _ := getJSON(t, h, "/api/backups/check", session)
	if code != http.StatusInternalServerError || body["error"] != healthUnreadText {
		t.Fatalf("%d %v", code, body)
	}
	if n := noticeStarting(noticesByText(t, h, session), "HOPS couldn't read its record of whether its database was found damaged"); n == nil ||
		n["sticky"] != true {
		t.Fatal("no notice says the record can't be read")
	}
}

// A check that couldn't run says which part and why, at its time, as a notice; never "no problems".
func TestACheckThatCouldntRunIsSaidWithWhichPart(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	live := store.LiveDBPath(r.config.DataDir)
	if err := os.Rename(live, live+".away"); err != nil { // the check opens the file afresh, so it can't
		t.Fatal(err)
	}
	_, err := r.dbChecks().Run(context.Background(), false, dbcheck.CheckAtStart)
	if back := os.Rename(live+".away", live); err != nil || back != nil {
		t.Fatal(err, back)
	}
	session := loginTestUser(t, h)
	ns := noticesByText(t, h, session)
	n := noticeStarting(ns, "HOPS couldn't check its database when it started")
	if n == nil || !strings.Contains(fmt.Sprint(n["text"]), "the database file: HOPS couldn't open its database file") ||
		n["at"] == nil {
		t.Fatalf("%v", ns)
	}
}

// R29-4: what the check at the start of an upgrade (or a restore) found is a line of that start's report, in its
// To look at group, and no notice of its own; a check at another time says it in its notice.
func TestTheStartCheckOfAnUpgradeIsALineOfItsReport(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Reported: true}) // the start that upgraded the data
	session := loginTestUser(t, h)
	found := r.dbChecks().Facts().Problems
	ns := noticesByText(t, h, session)
	if n := noticeStarting(ns, "HOPS found "); n != nil {
		t.Fatalf("a notice of its own beside the report: %v", n)
	}
	report := noticeStarting(ns, "HOPS upgraded your data")
	if report == nil {
		t.Fatalf("no report: %v", ns)
	}
	want := fmt.Sprintf("HOPS checked it when it started and found %d problems. The check changed nothing, "+
		"and HOPS keeps making backups. To see the problems and what to do: Settings › Database.", found)
	var line map[string]any
	for _, raw := range report["lines"].([]any) {
		if l := raw.(map[string]any); l["text"] == want && l["topic"] == "Your saved data" {
			line = l
		}
	}
	if line == nil || line["group"] != string(store.LineGroup(true)) || strings.Contains(fmt.Sprint(report["text"]), "nothing for you to do") {
		t.Fatalf("report %v: want the line %q to look at", report, want)
	}
	// Its file has the line too.
	files, _ := filepath.Glob(filepath.Join(r.config.DataDir, store.ReportsFolder, "*"))
	if len(files) != 1 {
		t.Fatalf("report files %v", files)
	}
	if b, err := os.ReadFile(files[0]); err != nil || !strings.Contains(string(b), want) {
		t.Fatalf("the report's file lacks the line: %s %v", b, err)
	}
	// A check at another time: its notice says what it found.
	if _, err := r.dbChecks().Run(context.Background(), false, dbcheck.CheckAfterSave); err != nil {
		t.Fatal(err)
	}
	if n := noticeStarting(noticesByText(t, h, session), "HOPS found "); n == nil {
		t.Fatal("a later check's problems aren't said")
	}
}

// The quick check again after a save (while problems are on record) runs after the save's answer,
// never holding it up: with the check held at its data part, the answer still comes, and the check then finishes.
func TestASavesAnswerDoesntWaitForTheCheckAfterIt(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	if !r.dbChecks().HasDataProblems() {
		t.Fatal("the fixture's tiles with no address: want problems on record, so a save runs the check again")
	}
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.dbChecks().SetPartHook(func(_ context.Context, part string) {
		if part == dbcheck.PartData {
			once.Do(func() { close(held) })
			<-release
		}
	})
	session, csrf := loginTestUserWithCSRF(t, h)
	answered := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/dashboards", strings.NewReader(`{"name":"Garage","path":"/garage"}`), session, csrf))
		answered <- w.Code
	}()
	select {
	case <-held:
	case <-time.After(20 * time.Second):
		t.Fatal("the save ran no check after it")
	}
	select {
	case code := <-answered:
		if code != http.StatusOK {
			t.Fatalf("the save answered %d", code)
		}
	case <-time.After(20 * time.Second):
		close(release)
		t.Fatal("the save's answer waited for the check after it")
	}
	close(release)
	<-waitChecks(r)
	if last := r.dbChecks().Last(); last == nil || last.Trigger != dbcheck.CheckAfterSave {
		t.Fatalf("last %+v: want the check after the save, finished", last)
	}
}

// Review 3.6d-fixes E2: a save during Check database leaves the quick check waiting for it; HOPS then stopping (a
// restart from Settings › Global settings) stops the running check, and no check starts after it, the waiting one
// included. Nothing about it is said: a check refused because HOPS is stopping is nothing to do.
func TestNoCheckStartsAfterHOPSStopsTheChecks(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	if !r.dbChecks().HasDataProblems() {
		t.Fatal("the fixture's tiles with no address: want problems on record, so a save runs the check again")
	}
	held := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	starts := 0
	r.dbChecks().SetPartHook(func(ctx context.Context, part string) {
		switch part {
		case dbcheck.PartFile:
			mu.Lock()
			starts++
			mu.Unlock()
		case dbcheck.PartData:
			once.Do(func() {
				close(held)
				<-ctx.Done() // Check database is held here until HOPS stops it
			})
		}
	})
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/backups/check", nil, session, csrf))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("Check database: %d %s", w.Code, w.Body.String())
	}
	<-held
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/dashboards", strings.NewReader(`{"name":"Garage","path":"/garage"}`), session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("the save answered %d", w.Code)
	}
	r.Stop()
	mu.Lock()
	n := starts
	mu.Unlock()
	if n != 1 {
		t.Fatalf("%d checks started: want only Check database, which HOPS stopped", n)
	}
	if last := r.dbChecks().Last(); last == nil || last.Trigger != dbcheck.CheckByButton {
		t.Fatalf("last %+v: want the stopped Check database, no check after it", last)
	}
}

// How long the whole-data check takes on the 3.1 fixture (the quick check after a save, while
// problems are on record), for the report.
func TestTheCheckAfterASaveTakesOnThe31Fixture(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	res, err := r.dbChecks().Run(context.Background(), false, dbcheck.CheckAfterSave)
	if err != nil || !res.DataChecked {
		t.Fatalf("%+v %v", res, err)
	}
	t.Logf("the quick check after a save on v2_basic.v31: %d ms (%d problems)", res.TookMs, res.Count)
}

// "This start's report" is the report this start made (it upgraded the data or applied a restore),
// never "a report with no file yet": a report whose file couldn't be written at its start keeps no file, and a later
// ordinary start's findings go to the notices, never into that old report.
func TestALaterStartsFindingsNeverGoIntoAnOldReportWithNoFile(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	// The reports folder can't be made: a file has its name.
	if err := os.WriteFile(filepath.Join(r.config.DataDir, store.ReportsFolder), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{Reported: true}) // the start that upgraded the data
	session := loginTestUser(t, h)
	lines := func() int {
		report := noticeStarting(noticesByText(t, h, session), "HOPS upgraded your data")
		if report == nil {
			t.Fatal("no report")
		}
		n := 0
		for _, raw := range report["lines"].([]any) {
			if strings.HasPrefix(fmt.Sprint(raw.(map[string]any)["text"]), "HOPS checked it when it started") {
				n++
			}
		}
		return n
	}
	if got := lines(); got != 1 {
		t.Fatalf("the upgrade's report has %d lines of its start check, want 1", got)
	}
	if n := noticeStarting(noticesByText(t, h, session), "HOPS found "); n != nil {
		t.Fatalf("a notice beside the report: %v", n)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{}) // an ordinary start; the report's file still can't be written
	<-waitChecks(r)
	if got := lines(); got != 1 {
		t.Fatalf("the old report gained this start's findings: %d lines", got)
	}
	if n := noticeStarting(noticesByText(t, h, session), "HOPS found "); n == nil {
		t.Fatal("this start's problems aren't said in a notice")
	}
}

// reportLine is the line of report rep (a wire notice) that starts with prefix (nil: none).
func reportLine(rep map[string]any, prefix string) map[string]any {
	for _, raw := range rep["lines"].([]any) {
		if l := raw.(map[string]any); strings.HasPrefix(fmt.Sprint(l["text"]), prefix) {
			return l
		}
	}
	return nil
}

// The check at the start that applied a restore is a line of the restore's report (the restored data
// keeps the fixture's tiles with no address), and no notice of its own.
func TestTheStartCheckOfARestoreIsALineOfItsReport(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
	laterStart(r)
	<-waitChecks(r)
	ctx := context.Background()
	made, err := r.backups.Make(ctx, store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.backups.StageRestore(ctx, made.Backup.FileName, "$2a$10$restoredrestoredrestoredrestoredrestoredrestored12"); err != nil {
		t.Fatal(err)
	}
	r.dbChecks().Stop()
	_ = storeDB.Close()
	dir := r.config.DataDir
	fetch := func(context.Context, string, io.Writer) error { return io.ErrUnexpectedEOF } // no network in tests
	applied, err := store.ApplyRestore(ctx, dir, "3.2.0", fetch)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hops.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Close() })
	current, _, err := store.CurrentForm(fixtureDocument(t, "v2_basic.v31.json"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := json.Marshal(current)
	r2, h2, _ := setupTestRouterCfg(t, string(cur), nil, nil, dir, nil, live)
	r2.SetUpgradeOutcome(UpgradeOutcome{Reported: true}) // the start that applied the restore
	found := r2.dbChecks().Facts().Problems
	if found < 2 {
		t.Fatalf("the restored data's tiles with no address: %d problems", found)
	}
	session := loginTestUser(t, h2)
	ns := noticesByText(t, h2, session)
	if n := noticeStarting(ns, "HOPS found "); n != nil {
		t.Fatalf("a notice of its own beside the restore's report: %v", n)
	}
	report := noticeStarting(ns, "HOPS restored the backup from ")
	if report == nil {
		t.Fatalf("no restore report: %v", ns)
	}
	want := fmt.Sprintf("HOPS checked it when it started and found %d problems. The check changed nothing, "+
		"and HOPS keeps making backups. To see the problems and what to do: Settings › Database.", found)
	if l := reportLine(report, "HOPS checked it"); l == nil || l["topic"] != "Your saved data" || l["text"] != want || l["group"] != string(store.LineGroup(true)) {
		t.Fatalf("report %v: want the line %q to look at", report, want)
	}
}

// Damage the check at an upgrade's start finds is the report's line, saying how to put it right with
// the report's moment, and exactly one red notice (the standing condition), with no problems notice beside it.
func TestDamageAtAnUpgradesStartIsItsReportLineAndOneRedNotice(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `DROP TABLE trusted_proxies`)
	r.SetUpgradeOutcome(UpgradeOutcome{Reported: true}) // the start that upgraded the data
	session := loginTestUser(t, h)
	ns := noticesByText(t, h, session)
	report := noticeStarting(ns, "HOPS upgraded your data")
	if report == nil {
		t.Fatalf("no report: %v", ns)
	}
	l := reportLine(report, "HOPS checked it when it started and found it damaged.")
	if l == nil || l["topic"] != "Your database" || l["group"] != string(store.LineGroup(true)) || l["atText"] != store.MomentMark || l["at"] != report["at"] ||
		!strings.Contains(fmt.Sprint(l["text"]), "Restore a recent backup: on Settings › Backups, click "+dbcheck.RestoreButton+
			" on the row of one from before "+store.MomentMark+".") {
		t.Fatalf("report %v: want the damage line, with how to put it right at the report's moment", report)
	}
	reds := 0
	for _, n := range ns {
		if n["level"] == "error" {
			reds++
		}
	}
	if reds != 1 || noticeStarting(ns, "HOPS's database is damaged.") == nil {
		t.Fatalf("%d red notices, want the one: %v", reds, ns)
	}
	if n := noticeStarting(ns, "HOPS found "); n != nil {
		t.Fatalf("a problems notice beside the damage: %v", n)
	}
	// The report's file says it with the moment in words.
	files, _ := filepath.Glob(filepath.Join(r.config.DataDir, store.ReportsFolder, "*"))
	if len(files) != 1 {
		t.Fatalf("report files %v", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(b), "found it damaged. Restore a recent backup") || strings.Contains(string(b), store.MomentMark) {
		t.Fatalf("the report's file: %s %v", b, err)
	}
}
