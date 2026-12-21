package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
