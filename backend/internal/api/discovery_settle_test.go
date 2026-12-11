package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// settleFailsSink is the tables' sink whose "mark the latest scan stopped" write always fails (a backup holding
// the database, say).
type settleFailsSink struct{ store.ScanSink }

func (settleFailsSink) FailUnfinished(context.Context, string, int64) (bool, error) {
	return false, errors.New("database is locked")
}

// review 3.7a R1, ported onto the latest scan's routes (phase 3.7b b18): with the latest scan finished, a read
// writes nothing to settle, so a write that would fail never makes the page or Diagnostics claim a stuck scan.
// (When the latest scan really is left running and can't be marked, TestTheReadSettlesAScanLeftRunningOncePerRead
// and TestTheDiagnosticsReadSettlesAScanLeftRunning check it is said in its own words.)
func TestAFailedTablesSettleNeverClaimsAStuckScan(t *testing.T) {
	_, c, sink := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return settleFailsSink{s} })
	run := startedInTables(t, sink)
	if _, err := sink.Finish(context.Background(), run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/discovery/scan", "/api/discovery/scan/diagnostics"} {
		code, resp := c.do("GET", path, nil)
		scan, _ := resp["scan"].(map[string]any)
		if code != http.StatusOK || scan["state"] != discovery.StateComplete {
			t.Fatalf("%s: %d %v", path, code, resp)
		}
		if p, ok := resp["problems"]; ok {
			t.Fatalf("%s: the latest scan finished, but problems = %v", path, p)
		}
	}
}

// asStrings is a JSON list of strings (nil for none).
func asStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
