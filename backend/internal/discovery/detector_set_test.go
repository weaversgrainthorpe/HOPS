package discovery

import (
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
)

// runLoopbackScan runs a scan of the given loopback targets through StartScan to its end, and answers what o's
// record sink holds then (the scan, ended). Loopback only: nothing goes onto the LAN.
func runLoopbackScan(t *testing.T, o *Orchestrator, targets, intensity string) sinkData {
	t.Helper()
	_, d := scanToEnd(t, o, ScanParams{Ranges: targets, Intensity: intensity})
	return d
}

func TestSpecificForScanCompilesOnce(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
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
	probeOnly(t, port)
	sink := sinkOf(t, o)
	sink.defs = []scanfacts.Detector{
		defOf(1, "Loopback", []int{port}, scanfacts.RuleBodyContains, "never-present-text"),
		defOf(2, "x", nil, scanfacts.RuleBodyPattern, "("),
	}
	runLoopbackScan(t, o, "127.0.0.1,127.0.0.2,127.0.0.3", IntensityLight)
	if favicons.Load() == 0 {
		t.Fatal("scan never reached the favicon pass; the test no longer covers the per-port path")
	}
	if n := countCalls(sink, "detectors"); n != 1 {
		t.Fatalf("the tables' detectors read %d times for a 3-host scan, want 1", n)
	}
	dets, warns := o.registry.SpecificForScan()
	bundled := len(o.registry.BundledSpecific())
	if bundled == 0 || len(dets) != bundled+1 || len(warns) != 1 {
		t.Fatalf("merged set: %d detectors (%d bundled), warnings %+v", len(dets), bundled, warns)
	}
}

func TestScanSurfacesBrokenDetectorWarning(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	d := defOf(1, "X", nil, scanfacts.RuleBodyContains, "hello world")
	d.Rules[scanfacts.RuleBodyPattern] = []string{"("}
	sinkOf(t, o).defs = []scanfacts.Detector{d}
	// Even a passive-only scan reports it: the set is loaded at scan start.
	runLoopbackScan(t, o, "127.0.0.1", IntensityPassive)
	ws := savedWarnings(t, o)
	want := scanfacts.Warning{Kind: scanfacts.WarnDetectorBadPattern, Subject: "X"}
	if !slices.Contains(ws, want) {
		t.Fatalf("warnings = %+v, want the skipped-detector warning %+v", ws, want)
	}
	if countKind(ws, scanfacts.WarnDetectorBadPattern) != 1 {
		t.Errorf("warning repeated: %+v", ws)
	}
}

// The scan runs the tables' detectors: a changed built-in replaces the bundled one under its key, a built-in
// switched off isn't run at all (never HOPS's own definition in its place: owner 2026-12-12, "off really means
// off"), whether it is your copy switched off or a built-in you never changed switched off (its key alone, Off: review
// F1 (a)), yours (switched on) are added as "yours:<id>", and none read is said.
func TestTheScanRunsTheTablesDetectors(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	sonarr := defOf(1, "My Sonarr", []int{8989}, scanfacts.RuleTitleContains, "Mine")
	sonarr.BuiltinKey = "core/sonarr"
	radarr := defOf(2, "My Radarr", []int{7878}, scanfacts.RuleTitleContains, "Mine")
	radarr.BuiltinKey, radarr.Enabled = "core/radarr", false
	mine := defOf(5, "Mine", []int{9000}, scanfacts.RuleTitleContains, "Mine")
	off := defOf(6, "Off", []int{9001}, scanfacts.RuleTitleContains, "Off")
	off.Enabled = false
	thinOff := scanfacts.Detector{ID: 7, BuiltinKey: "core/lidarr"} // switched off, never changed: no definition
	sinkOf(t, o).defs = []scanfacts.Detector{sonarr, radarr, mine, off, thinOff}
	dets, warns := o.registry.SpecificForScan()
	if len(warns) != 0 {
		t.Fatalf("warnings %+v", warns)
	}
	names := map[string]string{}
	for _, d := range dets {
		names[d.ID()] = d.Name()
	}
	if len(dets) != len(o.registry.BundledSpecific())-1 || names["core/sonarr"] != "My Sonarr" ||
		names["core/radarr"] != "" || names["core/lidarr"] != "" || names["yours:5"] != "Mine" || names["yours:6"] != "" {
		t.Fatalf("%d detectors: %v", len(dets), names)
	}
	sinkOf(t, o).failDetectors = errors.New("database is locked")
	dets, warns = o.registry.SpecificForScan()
	if len(dets) != len(o.registry.BundledSpecific()) || len(warns) != 1 || warns[0].Kind != scanfacts.WarnDetectorsUnreadable ||
		warns[0].Detail == "" {
		t.Fatalf("unread: %d detectors, warnings %+v", len(dets), warns)
	}
}
