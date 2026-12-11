package discovery

import (
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// runLoopbackScan runs a scan over the given loopback targets and waits for it
// to reach a terminal state. Loopback only: nothing goes onto the LAN.
func runLoopbackScan(t *testing.T, o *Orchestrator, store *Store, id, targets, intensity string) {
	t.Helper()
	if _, err := store.CreateScan(id, targets, intensity, "", 0); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	o.Submit(id)
	waitScanDone(t, store, id)
}

// waitScanDone waits (at most 30 s) for a scan to reach a terminal state.
func waitScanDone(t *testing.T, store *Store, id string) *Scan {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		sc, _ := store.GetScan(id)
		if sc != nil && sc.State != StatePending && sc.State != StateRunning {
			return sc
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
	return nil
}

func TestSpecificForScanCompilesOnce(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	// A loopback web server with a real favicon, on a port a user detector
	// declares: the scan probes it and reaches the per-port favicon pass,
	// which used to reload the detector set for every unclaimed port.
	var favicons atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			favicons.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(make([]byte, 64))
			return
		}
		_, _ = w.Write([]byte("<html><title>nothing known</title></html>"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	ud := &UserDetector{ID: "user/loopback", Name: "Loopback", Ports: []int{port}, BodyContains: []string{"never-present-text"}}
	det, err := ud.ToDetector()
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	o.registry.loadUser = func() ([]Detector, []scanfacts.Warning) {
		calls.Add(1)
		return []Detector{det}, []scanfacts.Warning{{Kind: scanfacts.WarnDetectorBadPattern, Subject: "x"}}
	}
	runLoopbackScan(t, o, store, "once", "127.0.0.1,127.0.0.2,127.0.0.3", IntensityLight)
	if favicons.Load() == 0 {
		t.Fatal("scan never reached the favicon pass; the test no longer covers the per-port path")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("detector loader called %d times for a 3-host scan, want 1", n)
	}
	calls.Store(0)
	dets, warns := o.registry.SpecificForScan()
	bundled := len(o.registry.BundledSpecific())
	if bundled == 0 || len(dets) != bundled+1 || len(warns) != 1 {
		t.Fatalf("merged set: %d detectors (%d bundled), warnings %+v", len(dets), bundled, warns)
	}
}

func TestScanSurfacesBrokenDetectorWarning(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	d := baseUD()
	d.ID = "user/x"
	d.Enabled = true
	d.BodyContains = []string{"hello world"}
	if err := store.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE user_detectors SET body_patterns = '["("]' WHERE id = 'user/x'`); err != nil {
		t.Fatal(err)
	}
	// Even a passive-only scan reports it: the set is loaded at scan start.
	runLoopbackScan(t, o, store, "broken", "127.0.0.1", IntensityPassive)
	ws := savedWarnings(t, o)
	want := scanfacts.Warning{Kind: scanfacts.WarnDetectorBadPattern, Subject: "X"}
	if !slices.Contains(ws, want) {
		t.Fatalf("warnings = %+v, want the skipped-detector warning %+v", ws, want)
	}
	if countKind(ws, scanfacts.WarnDetectorBadPattern) != 1 {
		t.Errorf("warning repeated: %+v", ws)
	}
}
