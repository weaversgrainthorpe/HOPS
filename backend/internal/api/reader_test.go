package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// The reader (Task 5.A7b, owner 2026-12-21: "1 - a"): the reads a viewer's page makes go through a second, read-only
// way into hops.db, so they never wait for the one connection HOPS saves through; a viewer who loads after a save sees
// the save; a reader that can't be opened, or fails, is a failed read, said as one, never an empty dashboard.

// readerRig is a test HOPS on hops.db in its data folder, in WAL as HOPS runs it, with its reader.
type readerRig struct {
	r      *Router
	h      http.Handler
	main   *sql.DB
	reader *sql.DB
	path   string
}

func newReaderRig(t *testing.T) *readerRig {
	t.Helper()
	dir := t.TempDir()
	path := store.LiveDBPath(dir)
	main, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = main.Close() })
	if err := store.FreshInstall(context.Background(), main, dir, version.String(), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r, h, _ := setupTestRouterCfg(t, "", nil, nil, dir, nil, main)
	reader, err := sqlitefile.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	r.UseReader(reader, nil)
	return &readerRig{r: r, h: h, main: main, reader: reader, path: path}
}

// viewerGet is a viewer's GET (no sign-in), answered within limit or the test fails.
func viewerGet(t *testing.T, h http.Handler, path string, limit time.Duration) *httptest.ResponseRecorder {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		done <- w
	}()
	select {
	case w := <-done:
		return w
	case <-time.After(limit):
		t.Fatalf("GET %s waited more than %v", path, limit)
		return nil
	}
}

// A viewer's page (the dashboard, the whole setup for search, the status dots, a picture) is answered while the
// connection HOPS saves through is busy: here it is held for the whole test, as a long save or a backup holds it.
func TestAViewersPageDoesntWaitForTheConnectionHOPSSavesThrough(t *testing.T) {
	rig := newReaderRig(t)
	index, _, err := store.ReadAll(context.Background(), rig.main)
	if err != nil || len(index) == 0 {
		t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
	}
	held, err := rig.main.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	for _, path := range []string{"/api/config", "/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID,
		"/api/status?id=nothing-here", "/pictures/" + strings.Repeat("a", 64) + ".png"} {
		w := viewerGet(t, rig.h, path, 3*time.Second)
		if w.Code != http.StatusOK && w.Code != http.StatusNotFound {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
	}
}

// The stale-data rule: a viewer who loads straight after a save sees the save.
func TestAViewerWhoLoadsAfterASaveSeesIt(t *testing.T) {
	rig := newReaderRig(t)
	session, csrf := loginTestUserWithCSRF(t, rig.h)
	for i, name := range []string{"Garage", "Attic", "Shed"} {
		path := "/" + strings.ToLower(name)
		req := authedRequest(http.MethodPost, "/api/dashboards", bytes.NewBufferString(`{"name":"`+name+`","path":"`+path+`"}`), session, csrf)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rig.h.ServeHTTP(w, req)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("adding %q: %d %s", name, w.Code, w.Body.String())
		}
		for _, get := range []string{"/api/config", "/api/config?dashboard=" + path} {
			w := viewerGet(t, rig.h, get, 3*time.Second)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"`+name+`"`) {
				t.Fatalf("save %d: GET %s straight after adding %q: %d, the dashboard not in it", i+1, get, name, w.Code)
			}
		}
	}
}

// A reader that couldn't be opened at the start, or whose read fails later, is a failed read: the viewer's page is
// told HOPS couldn't read its dashboards (with Retry, as any failed read), the status dots and pictures fail as theirs
// do; never an empty dashboard, never read from the other connection instead.
func TestAReaderThatFailsIsAFailedReadNeverAnEmptyOne(t *testing.T) {
	for _, c := range []struct {
		name   string
		break_ func(rig *readerRig)
	}{
		{"couldn't be opened at the start", func(rig *readerRig) { rig.r.UseReader(nil, errors.New("too many open files")) }},
		{"fails later", func(rig *readerRig) { _ = rig.reader.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := newReaderRig(t)
			index, _, err := store.ReadAll(context.Background(), rig.main)
			if err != nil || len(index) == 0 {
				t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
			}
			c.break_(rig)
			for _, path := range []string{"/api/config", "/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID} {
				w := viewerGet(t, rig.h, path, 3*time.Second)
				if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), publicLoadErrText) {
					t.Fatalf("GET %s: %d %s, want the failed read's 500 and words", path, w.Code, w.Body.String())
				}
			}
			if w := viewerGet(t, rig.h, "/api/status?id=nothing-here", 3*time.Second); w.Code != http.StatusServiceUnavailable ||
				!strings.Contains(w.Body.String(), statusTilesUnreadable) {
				t.Fatalf("status: %d %s, want the status dots' failure", w.Code, w.Body.String())
			}
			if w := viewerGet(t, rig.h, "/pictures/"+strings.Repeat("a", 64)+".png", 3*time.Second); w.Code != http.StatusInternalServerError {
				t.Fatalf("picture: %d %s, want the failed lookup's 500", w.Code, w.Body.String())
			}
		})
	}
}

// Task 5.A7c (R29, R2): when the reader couldn't be opened at the start, no dashboard can be shown to anyone until
// HOPS restarts. The signed-in admin is told so, with what to do and where the reason is; a visitor or viewer gets
// only the plain failed-read words (the why is the admin's alone, owner 2026-11-30). Restart HOPS, on Settings ›
// Global settings, never reads through the reader, so it still works.
func TestAnAdminIsToldToRestartWhenTheReaderCouldntBeOpened(t *testing.T) {
	rig := newReaderRig(t)
	index, _, err := store.ReadAll(context.Background(), rig.main)
	if err != nil || len(index) == 0 {
		t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
	}
	session, csrf := loginTestUserWithCSRF(t, rig.h)
	rig.r.UseReader(nil, errors.New("too many open files"))
	const want = "HOPS couldn't open its database to show dashboards when it started, so no one, you included, can " +
		"see a dashboard until HOPS restarts. Restart HOPS from Settings › Global settings. Settings › Logs has the " +
		"technical reason, until HOPS next restarts."
	for _, path := range []string{"/api/config", "/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID} {
		w := httptest.NewRecorder()
		rig.h.ServeHTTP(w, authedRequest(http.MethodGet, path, nil, session, csrf))
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("the admin's GET %s: %d %s\nwant the words %q", path, w.Code, w.Body.String(), want)
		}
		w = viewerGet(t, rig.h, path, 3*time.Second)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), publicLoadErrText) ||
			strings.Contains(w.Body.String(), "Restart") || strings.Contains(w.Body.String(), "database") {
			t.Fatalf("a visitor's GET %s: %d %s, want only the plain failed-read words", path, w.Code, w.Body.String())
		}
	}
	// The admin's status dots say the same; a visitor's keep their own words.
	w := httptest.NewRecorder()
	rig.h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/status?id=nothing-here", nil, session, csrf))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), want) {
		t.Fatalf("the admin's status dots: %d %s", w.Code, w.Body.String())
	}
	if w := viewerGet(t, rig.h, "/api/status?id=nothing-here", 3*time.Second); w.Code != http.StatusServiceUnavailable ||
		!strings.Contains(w.Body.String(), statusTilesUnreadable) || strings.Contains(w.Body.String(), "Restart") {
		t.Fatalf("a visitor's status dots: %d %s", w.Code, w.Body.String())
	}
	// Settings › Global settings and its Restart HOPS still answer.
	for _, path := range []string{"/api/settings", "/api/also-affected"} {
		w := httptest.NewRecorder()
		rig.h.ServeHTTP(w, authedRequest(http.MethodGet, path, nil, session, csrf))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s with the reader unopened: %d %s", path, w.Code, w.Body.String())
		}
	}
	old := restartDelay.Load()
	restartDelay.Store(int64(time.Hour)) // never actually shut the test router down
	t.Cleanup(func() { restartDelay.Store(old) })
	w = httptest.NewRecorder()
	rig.h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/restart", nil, session, csrf))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"restarting":true`) {
		t.Fatalf("Restart HOPS with the reader unopened: %d %s", w.Code, w.Body.String())
	}
}

// Task 9.59 (3): a dashboard that can't be read because the database is damaged says so to the signed-in admin, with the way
// back (Restore), as Settings › Backups does, and never to try again, reload, restart or report it, which don't help. Any other
// failure never says "damaged", and its advice is said once, as whole sentences. A visitor is told neither.
func TestTheAdminIsToldTheDatabaseIsDamagedWhenTheDashboardsCantBeRead(t *testing.T) {
	const damaged = "HOPS's database is damaged. Restore a recent backup: on Settings › Backups, click the circular-arrow button (Restore) " +
		"on the row of the one you want. Until then HOPS keeps running, makes no new backups and deletes no old ones."
	rig := newReaderRig(t)
	index, _, err := store.ReadAll(context.Background(), rig.main)
	if err != nil || len(index) == 0 {
		t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
	}
	session, _ := loginTestUserWithCSRF(t, rig.h)
	damageTable(t, rig, "dashboards")
	for _, path := range []string{"/api/config", "/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID} {
		code, body, _ := getJSON(t, rig.h, path, session)
		if code != http.StatusInternalServerError || body["error"] != damaged {
			t.Errorf("the admin's GET %s: %d %v\nwant %s", path, code, body["error"], damaged)
		}
		w := viewerGet(t, rig.h, path, 3*time.Second)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), publicLoadErrText) || strings.Contains(w.Body.String(), "damaged") {
			t.Errorf("a visitor's GET %s: %d %s", path, w.Code, w.Body.String())
		}
	}

	ctx := context.Background()
	for what, c := range map[string]struct {
		err  error
		want string
	}{
		"busy": {errors.New("database is locked (5) (SQLITE_BUSY)"), "HOPS couldn't read your saved dashboards: HOPS's database was busy. " + plainerr.TryAgain},
		"busy, as the store says it": {&store.Failure{What: "couldn't read the dashboard. Reload the page", Err: errors.New("database is locked")},
			"HOPS couldn't read your saved dashboards: HOPS's database was busy. " + plainerr.TryAgain},
		"no known cause": {&store.Failure{What: "couldn't read the dashboard. Reload the page; if it keeps happening, restart HOPS", Err: errors.New("no such column")},
			"HOPS couldn't read your saved dashboards. " + plainerr.TryAgain},
		"one dashboard stored incomplete": {&store.Failure{What: "couldn't show the dashboard \"Home\": restore a backup"},
			"Couldn't show the dashboard \"Home\": restore a backup."},
		"one whose name reads like damage": {&store.Failure{What: "couldn't show the dashboard \"Malformed\": restore a backup"},
			"Couldn't show the dashboard \"Malformed\": restore a backup."},
		"no words of its own": {errors.New("no such column"), "HOPS couldn't read your saved dashboards. " + plainerr.TryAgain},
	} {
		if got := tablesReadErr(ctx, c.err, true).body["error"]; got != c.want {
			t.Errorf("%s:\n got %v\nwant %s", what, got, c.want)
		}
	}
}

// Task 9.59, R2: a visitor is sent no reason at all, whatever it is, nor sent to Settings.
func TestAVisitorIsSentNoReasonWhenTheDashboardsCantBeRead(t *testing.T) {
	for _, err := range []error{errors.New("database or disk is full"), &readerUnopened{fs.ErrPermission}, errors.New("database is locked"), errors.New("no such column")} {
		if got := tablesReadErr(context.Background(), err, false).body["error"]; got != publicLoadErrText {
			t.Errorf("%v:\n got %v\nwant %s", err, got, publicLoadErrText)
		}
	}
}

// damageTable overwrites the first page of a table in the rig's database file, as a failing disk would, and opens the reader
// again, so that nothing is read from before.
func damageTable(t *testing.T, rig *readerRig, table string) {
	t.Helper()
	var page, size int64
	if err := rig.main.QueryRow(`SELECT rootpage FROM sqlite_schema WHERE name = ?`, table).Scan(&page); err != nil {
		t.Fatal(err)
	}
	if err := rig.main.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
		t.Fatal(err)
	}
	_ = rig.reader.Close()
	if _, err := rig.main.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(rig.path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(bytes.Repeat([]byte{0xff}, int(size)), (page-1)*size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if rig.reader, err = sqlitefile.OpenReader(rig.path); err != nil {
		t.Fatal(err)
	}
	reader := rig.reader
	t.Cleanup(func() { _ = reader.Close() })
	rig.r.UseReader(reader, nil)
}

// Task 5.B2 (found on a Pi Zero 2 W with 3,449 tiles: 5 pages opened at once, and one waited 6.7 s for its small
// read behind the others' whole ones): reads of the whole setup never use every connection of the reader, so what
// draws a dashboard is answered while they run; they wait for each other instead, and a page that goes stops waiting.
func TestAPagesTilesNeverWaitBehindReadsOfTheWholeSetup(t *testing.T) {
	rig := newReaderRig(t)
	index, _, err := store.ReadAll(context.Background(), rig.main)
	if err != nil || len(index) == 0 {
		t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
	}
	conns, places := rig.reader.Stats().MaxOpenConnections, cap(rig.r.wholeReads)
	if places < 1 || places != conns-1 {
		t.Fatalf("%d reads of the whole setup may run at once on %d connections, want one fewer", places, conns)
	}
	// Every place taken, each with the connection it reads on, as that many long reads hold them.
	var held []*sql.Conn
	for range places {
		rig.r.wholeReads <- struct{}{}
		c, err := rig.reader.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	whole := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		rig.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config", nil))
		whole <- w.Code
	}()
	for _, path := range []string{"/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID,
		"/api/status?id=nothing-here", "/pictures/" + strings.Repeat("a", 64) + ".png"} {
		w := viewerGet(t, rig.h, path, 3*time.Second)
		if w.Code != http.StatusOK && w.Code != http.StatusNotFound {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	select {
	case code := <-whole:
		t.Fatalf("a read of the whole setup was answered (%d) with no place free", code)
	default:
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := readAll(ctx, rig.r); !errors.Is(err, context.Canceled) {
		t.Fatalf("a page that went while it waited: %v, want it to stop waiting", err)
	}
	_ = held[0].Close()
	<-rig.r.wholeReads
	select {
	case code := <-whole:
		if code != http.StatusOK {
			t.Fatalf("the read that waited: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the read of the whole setup is still waiting with a place free")
	}
	for range places - 1 {
		<-rig.r.wholeReads
	}
	for _, c := range held[1:] {
		_ = c.Close()
	}
	if len(rig.r.wholeReads) != 0 {
		t.Fatalf("%d places still taken after every read ended", len(rig.r.wholeReads))
	}
}

// Task 5.B2: a page that is closed or reloaded before HOPS has answered is not a fault of HOPS's, so Settings › Logs
// has no error for it (it had one, saying to restart HOPS). A save it cut short is noted as not saved.
func TestAPageThatWentIsNotAnErrorInTheLog(t *testing.T) {
	rig := newReaderRig(t)
	index, _, err := store.ReadAll(context.Background(), rig.main)
	if err != nil || len(index) == 0 {
		t.Fatalf("the fresh install's dashboards: %d, %v", len(index), err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	buf := captureLog(t)
	for _, path := range []string{"/api/config", "/api/config?dashboard=" + index[0].Path, "/api/config/dashboard/" + index[0].ID} {
		w := httptest.NewRecorder()
		rig.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil).WithContext(gone))
		if w.Code == http.StatusOK {
			t.Fatalf("GET %s for a page that went: %d", path, w.Code)
		}
	}
	_, _, err = store.ReadAll(gone, rig.main) // as the store words it
	if err == nil {
		t.Fatal("a read whose page went succeeded")
	}
	tablesReadErr(gone, err, true)
	if ae := tablesRefusal(err, index[0].ID, "gone"); ae.status != http.StatusServiceUnavailable {
		t.Fatalf("a save whose page went: %d", ae.status)
	}
	resp := map[string]interface{}{}
	rig.r.answerAfterTablesWrite(httptest.NewRequest(http.MethodPut, "/", nil).WithContext(gone), resp, nil)
	got := buf.String()
	if strings.Contains(got, "level=ERROR") || strings.Contains(got, "restart HOPS") {
		t.Fatalf("a page that went is logged as an error:\n%s", got)
	}
	for _, want := range []string{"a page closed before HOPS had read its dashboards", "wasn't saved: the page was closed",
		"was saved; the page was closed before HOPS answered it"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the log doesn't say %q:\n%s", want, got)
		}
	}
	// A read that really fails is still an error.
	_ = rig.reader.Close()
	_, _, err = readAll(context.Background(), rig.r)
	tablesReadErr(context.Background(), err, true)
	if !strings.Contains(buf.String(), "level=ERROR") {
		t.Fatalf("a failed read isn't logged as an error:\n%s", buf.String())
	}
}
