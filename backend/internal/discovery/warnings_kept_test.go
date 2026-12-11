package discovery

import (
	"errors"
	"slices"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"testing"
)

// A scan's warnings go into the tables with it, once each (the same warning again is not added).
func TestScanWarningsGoIntoTheTablesOnce(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	w3 := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	mdns := scanfacts.Warning{Kind: scanfacts.WarnMDNSFailed, Detail: "it timed out"}
	names := scanfacts.Warning{Kind: scanfacts.WarnNamesMissing, Count: 2, Total: 9}
	o.addWarning(w3, mdns)
	o.addWarning(w3, mdns) // once
	o.addWarning(w3, names)
	if got := s.snapshot().warnings; !slices.Equal(got, []scanfacts.Warning{mdns, names}) {
		t.Errorf("tables hold %+v, want each warning once", got)
	}
	if got := o.UnsavedWarnings(w3); len(got) != 0 {
		t.Errorf("held %+v, want none (all saved)", got)
	}
}

// A warning the tables can't take marks the scan as having lost one (its page then says some may be missing),
// and is held for the page until HOPS restarts: never dropped quietly.
func TestAWarningTheTablesCantTakeIsHeldAndMarked(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	w4 := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	s.failWarnings = errors.New("disk full")
	w := scanfacts.Warning{Kind: scanfacts.WarnSSDPFailed, Detail: "it timed out"}
	o.addWarning(w4, w)
	if got := s.snapshot(); !got.lost || len(got.warnings) != 0 {
		t.Errorf("tables: lost %v, warnings %+v, want marked lost with none saved", got.lost, got.warnings)
	}
	if got := o.UnsavedWarnings(w4); len(got) != 1 || got[0] != w {
		t.Errorf("held warnings = %+v, want %+v", got, w)
	}
}

// Task 161 (M6): a check whose progress can't be saved says so on its
// page, once, and still finishes.
func TestProgressNotSavedSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}})
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	s.mu.Lock()
	s.failProgress = errors.New("disk full")
	s.mu.Unlock()
	_, key, d, _ := runFileCheckOn(t, o, []FileAddress{{Scheme: "https", Host: "public.example.com"}}, nil)
	if n := countKind(o.Warnings(key), scanfacts.WarnProgressNotSaved); n != 1 {
		t.Errorf("progress warning said %d times: %+v", n, o.Warnings(key))
	}
	if n := countCalls(s, "progress"); n < 2 {
		t.Errorf("progress written %d times, want each try (at least 2) refused and said once", n)
	}
	if d.state != StateComplete {
		t.Errorf("state %s", d.state)
	}
}
