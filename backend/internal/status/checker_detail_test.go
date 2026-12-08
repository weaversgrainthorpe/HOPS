package status

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func TestSaveBatch_StoresDetail_AndUpClearsIt(t *testing.T) {
	c, db, _ := newTestCheckerRaw(t, `{}`)
	now := time.Now()
	if err := c.saveBatch([]statusCheckResult{{entryID: "x", status: "down", detail: "unexpected answer 302", shown: "it answered 302"}}, now); err != nil {
		t.Fatal(err)
	}
	// The badge gets the plain text, and so does the Dead links report, with its status word (review R27-1: never the raw one).
	var st, d, last string
	if err := db.QueryRow(`SELECT status, detail FROM status_cache WHERE entry_id='x'`).Scan(&st, &d); err != nil || st != "down" || d != "it answered 302" {
		t.Fatalf("down row: %q %q %v", st, d, err)
	}
	if err := db.QueryRow(`SELECT last_error FROM status_failing WHERE entry_id='x'`).Scan(&last); err != nil || last != "Offline: it answered 302" {
		t.Fatalf("failing row: %q %v", last, err)
	}
	if err := c.saveBatch([]statusCheckResult{{entryID: "x", status: "up"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status, detail FROM status_cache WHERE entry_id='x'`).Scan(&st, &d); err != nil || st != "up" || d != "" {
		t.Fatalf("up row kept a stale reason: %q %q %v", st, d, err)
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
		doc, err := configdoc.MigrateV2(v2)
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
	if _, err := db.Exec(`UPDATE config SET data = ? WHERE id = 1`, mk(`,"upCodes":"404"`)); err != nil {
		t.Fatal(err)
	}
	c.checkAllEntries()
	if atomic.LoadInt32(&hits) != 3 {
		t.Fatalf("changed rules should recheck, hits = %d", hits)
	}
	var st string
	if err := db.QueryRow(`SELECT status FROM status_cache WHERE entry_id='r1'`).Scan(&st); err != nil || st != "up" {
		t.Fatalf("after rule change status = %q %v", st, err)
	}
}
