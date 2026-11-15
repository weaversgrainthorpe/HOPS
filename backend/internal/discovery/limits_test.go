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

// emitForwardEnumDeduped records each direct result it replaces, with the
// row that took its place, in the database: it survives a restart (a new
// orchestrator on the same store) and goes with the scan.
func TestForwardEnumDedup_RecordsReplaced(t *testing.T) {
	o, store, svc := newLimitsOrchestrator(t)
	scanID := "scan-fe-1"
	if _, err := store.CreateScan(scanID, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	insertDirect(t, store, scanID, "direct-1", CuratePending, nil)
	if _, dropped := o.emitForwardEnumDeduped(scanID, []*Result{forwardHit(scanID, "fe-1")}); dropped != 1 {
		t.Fatalf("dropped %d, want 1", dropped)
	}
	restarted := NewOrchestrator(store, svc)
	t.Cleanup(restarted.Stop)
	got := restarted.Replaced(scanID)["direct-1"]
	if got.ByID != "fe-1" || got.Name != "Grafana" || got.URL != "http://192.0.2.40:3000/" || got.ByURL != "https://grafana.example.lan/" {
		t.Fatalf("replaced = %+v", got)
	}
	if err := store.DeleteScan(scanID); err != nil {
		t.Fatal(err)
	}
	if len(o.Replaced(scanID)) != 0 {
		t.Fatal("not deleted with the scan")
	}
}

func insertDirect(t *testing.T, store *Store, scanID, id, state string, ov map[string]interface{}) {
	t.Helper()
	if err := store.InsertResult(&Result{ID: id, ScanID: scanID, Host: "192.0.2.40", Port: 3000, DetectorID: "core/grafana",
		Confidence: "high", Category: CategoryOther, SuggestedName: "Grafana", SuggestedIcon: "grafana", SuggestedURL: "http://192.0.2.40:3000/",
		CurateState: state, CurateOverrides: ov}); err != nil {
		t.Fatal(err)
	}
}

func forwardHit(scanID, id string) *Result {
	return &Result{ID: id, ScanID: scanID, Host: "192.0.2.10", Hostname: "grafana.example.lan", Port: 443, DetectorID: "dns/forward",
		Confidence: "high", Category: CategoryOther, SuggestedName: "Grafana", SuggestedIcon: "grafana", SuggestedURL: "https://grafana.example.lan/",
		RawFingerprint: map[string]interface{}{"matchedCore": "core/grafana"}, CurateState: CuratePending}
}

// A ticked and edited row's state moves to its replacement on the server, so
// it survives the admin leaving the page: the tick, the Edit… values and a
// typed name; not the old address or the old icon unless chosen in Edit….
func TestForwardEnumDedup_MovesTickAndEdits(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	scanID := "scan-fe-2"
	if _, err := store.CreateScan(scanID, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	insertDirect(t, store, scanID, "direct-1", CurateSelected, map[string]interface{}{
		"edited": true, "name": "Dashboards", "url": "http://192.0.2.40:3000/", "description": "Graphs",
		"openMode": "iframe", "icon": "mdi:chart-line", "iconUrl": "",
	})
	o.emitForwardEnumDeduped(scanID, []*Result{forwardHit(scanID, "fe-1")})
	got, err := store.GetResult(scanID, "fe-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.CurateState != CurateSelected {
		t.Errorf("state = %q, want selected", got.CurateState)
	}
	ov := got.CurateOverrides
	if ov["edited"] != true || ov["name"] != "Dashboards" || ov["description"] != "Graphs" || ov["openMode"] != "iframe" || ov["icon"] != "mdi:chart-line" {
		t.Errorf("overrides = %v", ov)
	}
	if _, has := ov["url"]; has {
		t.Errorf("the old suggested address moved: %v (the new row's name on the domain wins)", ov["url"])
	}
	if _, err := store.GetResult(scanID, "direct-1"); err == nil {
		t.Error("the replaced row is still there")
	}

	// A tick only (no Edit…): the page's icon keys stay behind.
	scan3 := "scan-fe-3"
	if _, err := store.CreateScan(scan3, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	insertDirect(t, store, scan3, "direct-3", CurateSelected, map[string]interface{}{"name": "Grafana", "url": "http://192.0.2.40:3000/", "icon": "", "iconUrl": "/api/icons/dashboard/grafana.svg"})
	o.emitForwardEnumDeduped(scan3, []*Result{forwardHit(scan3, "fe-3")})
	got, _ = store.GetResult(scan3, "fe-3")
	if got.CurateState != CuratePending && got.CurateState != CurateSelected {
		t.Fatalf("state %q", got.CurateState)
	}
	if got.CurateState != CurateSelected || len(got.CurateOverrides) != 0 {
		t.Errorf("got %q %v, want selected with nothing carried", got.CurateState, got.CurateOverrides)
	}
}

// A row added while the scan ran stays added through its replacement: the
// new row is marked added, so the service can't become a second tile.
func TestForwardEnumDedup_AddedRowStaysAdded(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	scanID := "scan-fe-4"
	if _, err := store.CreateScan(scanID, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	insertDirect(t, store, scanID, "direct-1", CuratePromoted, nil)
	o.emitForwardEnumDeduped(scanID, []*Result{forwardHit(scanID, "fe-1")})
	got, err := store.GetResult(scanID, "fe-1")
	if err != nil || got.CurateState != CuratePromoted {
		t.Fatalf("replacement %v %v, want added", got, err)
	}
}
