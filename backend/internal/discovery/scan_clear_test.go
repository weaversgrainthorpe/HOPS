package discovery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Cancel, Clear and what HOPS holds in memory for a scan started by its run (phase 3.7b step b7). Made-up
// addresses only; no test scan sends anything onto the LAN (lan_off_test.go).

// runWithUnsaved runs a passive scan to its end on o, whose sink can't take its warnings, so this HOPS holds them
// in memory; it answers the scan's run.
func runWithUnsaved(t *testing.T, o *Orchestrator) scanfacts.Run {
	t.Helper()
	s := sinkOf(t, o)
	s.mu.Lock()
	s.failWarnings = errors.New("database is locked")
	s.mu.Unlock()
	run, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/30", Intensity: IntensityPassive})
	if err != nil {
		t.Fatal(err)
	}
	o.wg.Wait()
	s.mu.Lock()
	s.failWarnings = nil
	s.mu.Unlock()
	if len(o.RunNow(run.Token).Unsaved) == 0 {
		t.Fatal("the scan held no warning the tables couldn't take; the test needs one")
	}
	return run
}

// runKeysHeld is how many in-memory entries o holds for scans.
func runKeysHeld(o *Orchestrator) int {
	o.warningsMu.RLock()
	n := len(o.warnings) + len(o.unsaved)
	o.warningsMu.RUnlock()
	o.phaseMu.RLock()
	n += len(o.phase) + len(o.progressOf)
	o.phaseMu.RUnlock()
	o.recentMu.RLock()
	n += len(o.recent)
	o.recentMu.RUnlock()
	return n
}

// Clear empties the latest scan in the tables and forgets the pictures of its pages' own icons and the warnings
// the tables couldn't take. While a scan holds the slot it is refused and nothing changes; a clear the tables
// refuse changes nothing either. A write of the cleared run is refused afterwards (its worker would stop).
func TestClearForgetsTheScanItsPicturesAndWhatHOPSHeldForIt(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	run := runWithUnsaved(t, o)
	o.holdIcon(run, s.snapshot().base+1, FoundIcon{URL: "http://192.0.2.1/favicon.ico", ContentType: "image/png", Body: []byte("png")})
	held := func() bool { _, ok := o.FoundIcon(s.snapshot().base + 1); return ok }
	if !held() {
		t.Fatal("the picture wasn't held; the test needs it")
	}
	kept := func(what string) {
		t.Helper()
		if s.snapshot().scan == nil || !held() || len(o.RunNow(run.Token).Unsaved) == 0 {
			t.Fatalf("%s: the scan, its picture or its unsaved warnings went", what)
		}
	}

	if !o.Reserve() {
		t.Fatal("reserve")
	}
	if err := o.ClearScan(context.Background()); !errors.Is(err, ErrScanBusy) {
		t.Fatalf("a clear while a scan holds the slot: %v, want ErrScanBusy", err)
	}
	if countCalls(s, "clear") != 0 {
		t.Fatal("a refused clear reached the tables")
	}
	kept("refused while busy")
	o.Release()

	s.mu.Lock()
	s.failClear = errors.New("database is locked")
	s.mu.Unlock()
	if err := o.ClearScan(context.Background()); err == nil || errors.Is(err, ErrScanBusy) {
		t.Fatalf("a clear the tables refused: %v", err)
	}
	kept("the tables' clear failed")
	s.mu.Lock()
	s.failClear = nil
	s.mu.Unlock()

	if err := o.ClearScan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot(); got.scan != nil || len(got.results) != 0 || len(got.warnings) != 0 {
		t.Fatalf("after Clear the tables hold %+v", got.scan)
	}
	if held() {
		t.Error("the picture of the cleared scan's page icon is still held")
	}
	if u := o.RunNow(run.Token).Unsaved; len(u) != 0 {
		t.Errorf("the cleared scan's unsaved warnings are still held: %v", u)
	}
	if n := runKeysHeld(o); n != 0 {
		t.Errorf("%d in-memory entries kept for the cleared scan", n)
	}
	if _, err := s.AddWarning(context.Background(), run, scanfacts.Warning{Kind: scanfacts.WarnProgressNotSaved}); !errors.Is(err, scanfacts.ErrScanReplaced) {
		t.Errorf("a write of the cleared run: %v, want ErrScanReplaced", err)
	}
	// Nothing to clear is no failure.
	if err := o.ClearScan(context.Background()); err != nil {
		t.Fatalf("a second clear: %v", err)
	}
}

// A new start forgets what this HOPS held for the previous run (its scan is gone with it); a start whose clear
// failed leaves the previous scan, and what HOPS holds for it (its page icons' pictures too), as they were.
func TestANewStartForgetsWhatHOPSHeldForThePreviousRun(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	first := runWithUnsaved(t, o)
	iconID := s.snapshot().base + 1
	o.holdIcon(first, iconID, FoundIcon{URL: "http://192.0.2.1/favicon.ico", ContentType: "image/png", Body: []byte("png")})
	held := func() bool { _, ok := o.FoundIcon(iconID); return ok }
	if !held() {
		t.Fatal("the picture wasn't held; the test needs it")
	}

	s.mu.Lock()
	s.failStart = fmt.Errorf("removing the previous scan: database is locked (%w)", scanfacts.ErrNothingChanged)
	s.mu.Unlock()
	if _, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/30", Intensity: IntensityPassive}); err == nil {
		t.Fatal("the start didn't fail")
	}
	if len(o.RunNow(first.Token).Unsaved) == 0 {
		t.Fatal("a start that changed nothing dropped the previous scan's unsaved warnings")
	}
	if !held() {
		t.Fatal("a start that changed nothing dropped the previous scan's page icon picture (its rows would say HOPS no longer has it)")
	}

	s.mu.Lock()
	s.failStart = errors.New("writing the new scan: database is locked")
	s.mu.Unlock()
	if _, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/30", Intensity: IntensityPassive}); err == nil {
		t.Fatal("the start didn't fail")
	}
	if u := o.RunNow(first.Token).Unsaved; len(u) != 0 {
		t.Fatalf("the previous scan is gone (the start failed after its clear), but its unsaved warnings are held: %v", u)
	}
	if held() {
		t.Fatal("the previous scan is gone (the start failed after its clear), but its page icon picture is held")
	}

	s.mu.Lock()
	s.failStart = nil
	s.mu.Unlock()
	second := runWithUnsaved(t, o)
	if _, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/30", Intensity: IntensityPassive}); err != nil {
		t.Fatal(err)
	}
	o.wg.Wait()
	if u := o.RunNow(second.Token).Unsaved; len(u) != 0 {
		t.Fatalf("a newer scan started, but the older one's unsaved warnings are held: %v", u)
	}
}

// b6's carried note: a file check that can't start says so in its own words, about checking the file, never
// "this scan"; a network scan keeps its own.
func TestAFileCheckThatCantStartSaysSoInItsOwnWords(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	for _, tc := range []struct {
		err        error
		file, scan string
	}{
		{fmt.Errorf("removing the previous scan: %w", scanfacts.ErrNothingChanged), StartFileNothingChangedText, StartNothingChangedText},
		{errors.New("writing the new scan: database is locked"), StartFileFailedAnswerText, StartFailedAnswerText},
	} {
		s.mu.Lock()
		s.failStart = tc.err
		s.mu.Unlock()
		var se *StartError
		if _, err := o.StartFileCheck(&FilePlan{}); !errors.As(err, &se) || !se.File || se.Words() != tc.file {
			t.Fatalf("%v: a file check's start: %v, want %q", tc.err, err, tc.file)
		}
		if w := strings.ReplaceAll(se.Words(), "latest scan or check", ""); strings.Contains(w, "scan") {
			t.Errorf("a file check's words say scan: %q", se.Words())
		}
		if _, err := o.StartScan(ScanParams{Ranges: "192.0.2.0/30", Intensity: IntensityPassive}); !errors.As(err, &se) ||
			se.File || se.Words() != tc.scan {
			t.Fatalf("%v: a scan's start: %v, want %q", tc.err, err, tc.scan)
		}
	}
}

// Cancel finds the worker by the scan's run, whichever key it runs under; a token no worker has is false.
func TestCancelRunStopsTheScanByItsRun(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	probed, _, release := probesWatched(t, s)
	run, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	if err != nil {
		t.Fatal(err)
	}
	<-probed
	if o.CancelRun(0) || o.CancelRun(run.Token+1) {
		t.Fatal("a token no worker has was cancelled")
	}
	if !o.CancelRun(run.Token) {
		t.Fatal("the running scan's worker wasn't found by its run")
	}
	release()
	o.wg.Wait()
	if end := s.snapshot().end; end.State != StateCancelled {
		t.Fatalf("end = %+v, want cancelled", end)
	}
	if o.CancelRun(run.Token) {
		t.Fatal("a scan that ended was cancelled")
	}
}
