package status

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// savedDashboard saves one dashboard through store.SaveDashboard, as the editor's Save does: a tab with a link tile
// per address, each with its status check On.
func savedDashboard(t *testing.T, db *sql.DB, urls map[string]string) {
	t.Helper()
	tab := &store.Tab{ID: "tab", Name: "Main"}
	x := 0
	for _, id := range []string{"web", "missing", "second"} {
		u, ok := urls[id]
		if !ok {
			continue
		}
		tab.Items = append(tab.Items, &store.Item{ID: id, Kind: store.KindLink, Name: "Tile " + id,
			Placement: &store.Placement{X: x, Y: 0}, Link: &store.Link{URL: u, StatusCheck: true}})
		x += 4
	}
	if _, err := store.SaveDashboard(context.Background(), db, &store.Dashboard{ID: "home", Name: "Home", Path: "/home",
		Tabs: []*store.Tab{tab}}, 0); err != nil {
		t.Fatalf("SaveDashboard: %v", err)
	}
}

// A pass over a dashboard saved by store.SaveDashboard writes each tile's row in tile_status, as its fact, at the
// checker's clock, in ms UTC.
func TestPass_WritesTheFactOfASavedDashboardsTiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c, db, _ := newTestCheckerRaw(t, `{"dashboards":[]}`)
	savedDashboard(t, db, map[string]string{"web": srv.URL + "/web", "missing": srv.URL + "/missing"})
	at := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	c.now = func() time.Time { return at }

	c.checkAllEntries()

	if o, code := outcomeOf(t, db, "web"); o != store.OutcomeOK || code != 200 {
		t.Errorf("web: %q %d, want ok 200", o, code)
	}
	if o, code := outcomeOf(t, db, "missing"); o != store.OutcomeCode || code != 404 {
		t.Errorf("missing: %q %d, want code 404", o, code)
	}
	var checked int64
	var failing sql.NullInt64
	if err := db.QueryRow(`SELECT checked_at, failing_since_at FROM tile_status WHERE item_id = 'missing'`).
		Scan(&checked, &failing); err != nil || checked != at.UnixMilli() || failing.Int64 != at.UnixMilli() {
		t.Errorf("missing: checked %d, failing since %v (%v); want both %d", checked, failing, err, at.UnixMilli())
	}
	if h := c.Health(); h.SaveError != "" || h.LoadError != "" {
		t.Errorf("health %+v, want no error", h)
	}
}

// A tile deleted, or given another address, while its probe runs: its result is skipped (old data never stands for
// the tile as it is now, R3), and it is no failure, so no "couldn't save status results" notice.
func TestPass_ATileDeletedOrChangedMidPassIsNoError(t *testing.T) {
	var db *sql.DB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		switch r.URL.Path {
		case "/web":
			_, err = db.Exec(`DELETE FROM items WHERE id = 'web'`)
		case "/second":
			_, err = db.Exec(`UPDATE link_tiles SET url = 'http://other.example.lan/' WHERE item_id = 'second'`)
		}
		if err != nil {
			t.Errorf("changing %s mid-probe: %v", r.URL.Path, err)
		}
	}))
	t.Cleanup(srv.Close)
	c, d, _ := newTestCheckerRaw(t, `{"dashboards":[]}`)
	db = d
	savedDashboard(t, db, map[string]string{"web": srv.URL + "/web", "second": srv.URL + "/second"})

	c.checkAllEntries()

	if ids := cachedIDs(t, db); len(ids) != 0 {
		t.Errorf("stored results %v, want none: each tile changed during its probe", ids)
	}
	if h := c.Health(); h.SaveError != "" {
		t.Errorf("SaveError %q, want none for results skipped", h.SaveError)
	}
}

// An ssh:// tile saved by store.SaveDashboard: a pass connects to its port and writes its fact, up while it listens
// (b5: ssh-tile.spec.ts's status dot stayed "unknown" on the tables).
func TestPass_WritesTheFactOfASavedSSHTile(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	c, db, _ := newTestCheckerRaw(t, `{"dashboards":[]}`)
	savedDashboard(t, db, map[string]string{"web": "ssh://admin@" + ln.Addr().String()})

	c.checkAllEntries()

	if o, _ := outcomeOf(t, db, "web"); o != store.OutcomeOK {
		t.Errorf("ssh tile: outcome %q, want %q", o, store.OutcomeOK)
	}
	if h := c.Health(); h.SaveError != "" || h.LoadError != "" {
		t.Errorf("health %+v, want no error", h)
	}
}
