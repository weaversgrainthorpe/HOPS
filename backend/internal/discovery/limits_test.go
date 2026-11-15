package discovery

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	_ "modernc.org/sqlite"
)

func newLimitsOrchestrator(t *testing.T) (*Orchestrator, *Store, *settings.Service) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if err := database.RunMigrations(db); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	svc, err := settings.New(db)
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(db)
	o := NewOrchestrator(store, svc)
	t.Cleanup(o.Stop)
	return o, store, svc
}

// The limits are GUI settings (registered definitions with sane
// defaults and bounds), and they are enforced.
func TestScanLimitsAreSettingsWithSaneDefaults(t *testing.T) {
	want := map[string][3]int{ // default, min, max
		settings.KeyDiscoveryMaxParallelProbes:  {128, 1, 1024},
		settings.KeyDiscoveryPerHostTimeoutSecs: {1, 1, 60},
		settings.KeyDiscoveryMaxScanMinutes:     {30, 1, 240},
	}
	found := 0
	for _, d := range settings.Definitions {
		w, ok := want[d.Key]
		if !ok {
			continue
		}
		found++
		if d.Default != strconv.Itoa(w[0]) || d.Min != w[1] || d.Max != w[2] {
			t.Errorf("%s: default=%s min=%d max=%d, want %v", d.Key, d.Default, d.Min, d.Max, w)
		}
	}
	if found != len(want) {
		t.Fatalf("found %d of %d discovery limit settings", found, len(want))
	}
}

func TestOneScanAtATime(t *testing.T) {
	o, _, _ := newLimitsOrchestrator(t)
	if !o.Reserve() {
		t.Fatal("first Reserve refused")
	}
	if o.Reserve() {
		t.Fatal("second Reserve allowed while a scan holds the slot")
	}
	o.Release()
	if !o.Reserve() {
		t.Fatal("Reserve after Release refused")
	}
	o.Release()
}

func TestScanStopsAtMaxDurationAndSaysSo(t *testing.T) {
	o, store, svc := newLimitsOrchestrator(t)
	if err := svc.Set(settings.KeyDiscoveryMaxScanMinutes, "1"); err != nil {
		t.Fatal(err)
	}
	o.minute = 50 * time.Millisecond
	// A passive source that takes its whole listen window (as real mDNS does), with no network.
	old := browseMDNS
	browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { browseMDNS = old })
	if _, err := store.CreateScan("lim", "127.0.0.1", IntensityPassive, "", "", 0); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	start := time.Now()
	o.Submit("lim")
	var sc *Scan
	for time.Since(start) < 20*time.Second {
		sc, _ = store.GetScan("lim")
		if sc != nil && sc.State != StatePending && sc.State != StateRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sc == nil || sc.State != StateFailed || !strings.Contains(sc.ErrorMessage, "1-minute limit") {
		t.Fatalf("scan = %+v, want failed with the time-limit message", sc)
	}
	if el := time.Since(start); el > 10*time.Second {
		t.Errorf("scan ran %v past a 50ms limit", el)
	}
	// The slot is freed when the scan ends.
	deadline := time.Now().Add(2 * time.Second)
	for !o.Reserve() {
		if time.Now().After(deadline) {
			t.Fatal("slot not released after the scan ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
	o.Release()
}

// emitForwardEnumDeduped remembers each direct result it replaces, with the
// row that took its place, so the results page can carry a tick over and a
// refusal can name it.
func TestForwardEnumDedup_RecordsReplaced(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	scanID := "scan-fe-1"
	if _, err := store.CreateScan(scanID, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	direct := &Result{ID: "direct-1", ScanID: scanID, Host: "192.0.2.40", Port: 3000, DetectorID: "core/grafana",
		Confidence: "high", Category: CategoryOther, SuggestedName: "Grafana", SuggestedURL: "http://192.0.2.40:3000/", CurateState: CuratePending}
	if err := store.InsertResult(direct); err != nil {
		t.Fatal(err)
	}
	fe := &Result{ID: "fe-1", ScanID: scanID, Host: "192.0.2.10", Hostname: "grafana.example.lan", Port: 443, DetectorID: "dns/forward",
		Confidence: "high", Category: CategoryOther, SuggestedName: "Grafana", SuggestedURL: "https://grafana.example.lan/",
		RawFingerprint: map[string]interface{}{"matchedCore": "core/grafana"}, CurateState: CuratePending}
	if _, dropped := o.emitForwardEnumDeduped(scanID, []*Result{fe}); dropped != 1 {
		t.Fatalf("dropped %d, want 1", dropped)
	}
	got := o.Replaced(scanID)["direct-1"]
	if got.ByID != "fe-1" || got.Name != "Grafana" || got.URL != "http://192.0.2.40:3000/" || got.ByURL != "https://grafana.example.lan/" {
		t.Fatalf("replaced = %+v", got)
	}
	o.ClearWarnings(scanID)
	if len(o.Replaced(scanID)) != 0 {
		t.Fatal("not cleared with the scan")
	}
}
