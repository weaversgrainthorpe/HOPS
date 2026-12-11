package api

import (
	"context"
	"errors"
	"strings"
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

// review 3.7a R1: with no scan pending or running, a read of the scans writes nothing to settle, so a write
// that would fail never makes the list (or a scan's page) claim a stuck scan. When the tables' latest scan
// really is left running and can't be marked, that is said in its own words, never as a listed scan stuck.
func TestAFailedTablesSettleNeverClaimsAStuckScan(t *testing.T) {
	r, router, _ := setupTestRouterInDir(t, t.TempDir())
	sink := settleFailsSink{testScanSink(t, r.settings)}
	o := discovery.NewOrchestrator(r.discoveryStore, sink, r.settings)
	o.LookUpGatewayWith(discovery.NoGateway)
	r.discoveryOrch = o
	if _, err := r.discoveryStore.CreateScan("done", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := r.discoveryStore.SetScanState("done", discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, router)

	code, resp := c.do("GET", "/api/discovery/scans", nil)
	if code != 200 {
		t.Fatalf("list: %d %v", code, resp)
	}
	if p, ok := resp["startProblem"]; ok {
		t.Fatalf("no scan is pending or running, but the list says: %v", p)
	}
	code, resp = c.do("GET", "/api/discovery/scans/done", nil)
	if code != 200 {
		t.Fatalf("scan: %d %v", code, resp)
	}
	for _, w := range asStrings(resp["warnings"]) {
		if strings.Contains(w, "stopped") {
			t.Fatalf("a finished scan's page says: %q", w)
		}
	}

	// The tables' latest scan left running with nothing working on it, and its settle fails: said as that.
	if _, err := sink.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork,
		Ranges: "192.0.2.0/24", Intensity: discovery.IntensityLight, At: 1}); err != nil {
		t.Fatal(err)
	}
	code, resp = c.do("GET", "/api/discovery/scans", nil)
	if code != 200 {
		t.Fatalf("list: %d %v", code, resp)
	}
	p, _ := resp["startProblem"].(string)
	if p != tablesNotStoppedWords || strings.Contains(p, stuckWordsFailed) {
		t.Fatalf("startProblem = %q, want only %q", p, tablesNotStoppedWords)
	}
	code, resp = c.do("GET", "/api/discovery/scans/done", nil)
	if code != 200 {
		t.Fatalf("scan: %d %v", code, resp)
	}
	if ws := asStrings(resp["warnings"]); len(ws) != 1 || ws[0] != tablesNotStoppedWords {
		t.Fatalf("scan warnings = %q, want only %q", ws, tablesNotStoppedWords)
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
