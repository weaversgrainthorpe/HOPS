package status

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A tile whose address answers 500 until told otherwise.
func flakyServer(t *testing.T) (*httptest.Server, *atomic.Bool) {
	t.Helper()
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if up.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv, &up
}

func oneTileConfig(base string) string {
	return `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"groups":[{"entries":[
		{"id":"on","url":"` + base + `/on","statusCheck":{"type":"http","enabled":true,"interval":60}}
	]}]}]}]}`
}

// failingRow is tile id's failing-since moment and stored outcome; ok is false when it has no failing clock.
func failingRow(t *testing.T, db *sql.DB, id string) (since time.Time, outcome string, ok bool) {
	t.Helper()
	var at sql.NullInt64
	err := db.QueryRow("SELECT failing_since_at, outcome FROM tile_status WHERE item_id = ?", id).Scan(&at, &outcome)
	if err == sql.ErrNoRows {
		return time.Time{}, "", false
	}
	if err != nil {
		t.Fatalf("query tile_status: %v", err)
	}
	if !at.Valid {
		return time.Time{}, outcome, false
	}
	return time.UnixMilli(at.Int64).UTC(), outcome, true
}

// The "failing since" clock lives in the DB: a new checker (a restart) keeps
// the original start time instead of silently starting over.
func TestFailingSince_PersistsAcrossCheckerRestart(t *testing.T) {
	srv, _ := flakyServer(t)
	c, db, svc := newTestChecker(t, oneTileConfig(srv.URL))
	t0 := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return t0 }
	c.checkAllEntries()

	since, outcome, ok := failingRow(t, db, "on")
	if !ok {
		t.Fatal("a failing tile has no failing-since moment")
	}
	if !since.Equal(t0) {
		t.Fatalf("since = %v, want %v", since, t0)
	}
	if outcome != store.OutcomeCode { // the fact; the words are made from it (fact.go)
		t.Fatalf("outcome = %q, want %q", outcome, store.OutcomeCode)
	}

	// Restart: a fresh checker over the same DB, two days later.
	c2 := NewChecker(db, svc)
	t1 := t0.Add(48 * time.Hour)
	c2.now = func() time.Time { return t1 }
	c2.checkAllEntries()
	since2, _, ok := failingRow(t, db, "on")
	if !ok || !since2.Equal(since) {
		t.Fatalf("after restart since = %v (present %v), want the original %v", since2, ok, since)
	}
}

func TestFailingSince_ClearsOnFirstSuccess(t *testing.T) {
	srv, up := flakyServer(t)
	c, db, _ := newTestChecker(t, oneTileConfig(srv.URL))
	clock := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return clock }
	c.checkAllEntries()
	if _, _, ok := failingRow(t, db, "on"); !ok {
		t.Fatal("expected a failing clock")
	}
	up.Store(true)
	clock = clock.Add(24 * time.Hour) // past interval and backoff
	c.checkAllEntries()
	if _, _, ok := failingRow(t, db, "on"); ok {
		t.Fatal("a success left the failing-since clock in place")
	}
}

// Tiles no longer checked (checks off, deleted) lose their row.
func TestFailingSince_DroppedWhenTileNoLongerChecked(t *testing.T) {
	c, db, _ := newTestChecker(t, oneTileConfig("http://127.0.0.1:1"))
	t0 := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return t0 }
	c.checkAllEntries()
	if _, _, ok := failingRow(t, db, "on"); !ok {
		t.Fatal("expected a failing clock")
	}
	mustExec(t, db, `UPDATE link_tiles SET status_check = 0 WHERE item_id = 'on'`)
	c.checkAllEntries()
	if _, o, _ := failingRow(t, db, "on"); o != "" {
		t.Fatalf("an unchecked tile kept its result (%q)", o)
	}
}
