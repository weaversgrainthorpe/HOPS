package status

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A batch keeps each result as its fact (factOf), never words, and an ok clears the failing-since clock.
func TestSaveBatch_StoresTheFact_AndUpClearsTheClock(t *testing.T) {
	c, db, _ := newTestChecker(t, oneTileConfig("http://192.0.2.1"))
	e, err := c.entriesToCheck()
	if err != nil || len(e) != 1 {
		t.Fatalf("entries %+v, %v", e, err)
	}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	if err := c.saveBatch([]probed{{entry: e[0], at: now,
		res: statusCheckResult{entryID: "on", status: "down", httpCode: 503, shown: "the service is unavailable (503)"}}}); err != nil {
		t.Fatal(err)
	}
	var failing sql.NullInt64
	if o, code := outcomeOf(t, db, "on"); o != store.OutcomeCode || code != 503 {
		t.Fatalf("down row: %q %d", o, code)
	}
	if err := db.QueryRow(`SELECT failing_since_at FROM tile_status WHERE item_id = 'on'`).Scan(&failing); err != nil ||
		failing.Int64 != now.UnixMilli() {
		t.Fatalf("failing since %v (%v), want %d", failing, err, now.UnixMilli())
	}
	if err := c.saveBatch([]probed{{entry: e[0], at: now.Add(time.Minute),
		res: statusCheckResult{entryID: "on", status: "up", httpCode: 200}}}); err != nil {
		t.Fatal(err)
	}
	if o, code := outcomeOf(t, db, "on"); o != store.OutcomeOK || code != 200 {
		t.Fatalf("up row: %q %d", o, code)
	}
	if err := db.QueryRow(`SELECT failing_since_at FROM tile_status WHERE item_id = 'on'`).Scan(&failing); err != nil ||
		failing.Valid {
		t.Fatalf("an ok kept the failing-since clock: %v %v", failing, err)
	}
}

func TestRuleChangeRechecksImmediately(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One probe is a HEAD (plus a GET when the HEAD isn't up): count probes by their HEAD.
		if r.Method == http.MethodHead {
			atomic.AddInt32(&hits, 1)
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	docFor := func(sc string) string {
		return `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"id":"t1","groups":[{"id":"g1","entries":[
			{"id":"r1","url":"` + srv.URL + `","statusCheck":{"enabled":true,"interval":60` + sc + `}}]}]}]}]}`
	}
	mk := func(sc string) string {
		var v2 configdoc.Obj
		if err := json.Unmarshal([]byte(docFor(sc)), &v2); err != nil {
			t.Fatal(err)
		}
		doc, err := migrateV2(v2)
		if err != nil {
			t.Fatal(err)
		}
		// MigrateV2 keeps statusCheck extras only if known; set upCodes directly.
		configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			if n["id"] == "r1" {
				s, _ := n["statusCheck"].(configdoc.Obj)
				if sc != "" {
					s["upCodes"] = "404"
				}
			}
			return true
		})
		b, _ := json.Marshal(doc)
		return string(b)
	}
	c, db, _ := newTestCheckerRaw(t, mk(""))
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cur := base
	c.now = func() time.Time { return cur }

	c.checkAllEntries()
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("first pass hits = %d", hits)
	}
	// Second failure puts it 10 minutes into backoff.
	cur = base.Add(5 * time.Minute)
	c.checkAllEntries()
	if atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("second pass hits = %d", hits)
	}
	// Due again by interval (5 min) but still backing off: unchanged rules skip.
	cur = base.Add(10 * time.Minute)
	c.checkAllEntries()
	if atomic.LoadInt32(&hits) != 2 {
		t.Fatalf("unchanged rules should skip, hits = %d", hits)
	}
	// Change the rules: next tick probes at once.
	mustExec(t, db, `INSERT INTO link_tile_up_codes (item_id, from_code, to_code) VALUES ('r1', 404, 404)`)
	c.checkAllEntries()
	if atomic.LoadInt32(&hits) != 3 {
		t.Fatalf("changed rules should recheck, hits = %d", hits)
	}
	if o, code := outcomeOf(t, db, "r1"); o != store.OutcomeOK || code != 404 {
		t.Fatalf("after rule change outcome = %q %d, want ok 404", o, code)
	}
}
