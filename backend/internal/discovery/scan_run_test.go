package discovery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

func sinkOf(t *testing.T, o *Orchestrator) *recordSink {
	t.Helper()
	s, ok := o.sink.(*recordSink)
	if !ok {
		t.Fatal("this orchestrator's sink isn't a recordSink")
	}
	return s
}

// olderScan puts a finished scan with one result in the sink, as the latest scan before the test's.
func olderScan(t *testing.T, s *recordSink) {
	t.Helper()
	run, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: "192.0.2.0/24",
		Intensity: IntensityLight, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddResult(context.Background(), run, scanfacts.NewResult{Host: "192.0.2.9", URL: "http://192.0.2.9/",
		Detector: "core/plex", Confidence: ConfidenceHigh, Name: "Plex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(context.Background(), run, scanfacts.ScanEnd{State: StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
}

// R3: a new scan starts in the tables before it looks at anything, and starting removes the previous scan's
// results first, so even a scan that fails at once leaves nothing older looking current.
func TestAScanStartsInTheTablesFirstAndTheOldResultsGo(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	olderScan(t, s)
	_, got := scanToEnd(t, o, ScanParams{Ranges: "not-an-address", Intensity: IntensityLight})
	if want := []string{"start", "result", "finish", "start", "finish"}; strings.Join(got.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("sink calls = %v, want %v", got.calls, want)
	}
	if len(got.results) != 0 || got.scan.Ranges != "not-an-address" || got.scan.Source != scanfacts.SourceNetwork {
		t.Fatalf("latest scan = %+v with %d results, want only the new scan", got.scan, len(got.results))
	}
	if got.state != StateFailed || got.end.State != StateFailed || got.end.Failure != scanfacts.FailInvalidTargets || got.end.At <= 0 {
		t.Fatalf("end = %s %+v, want failed with invalid-targets", got.state, got.end)
	}
}

// A scan that can't be started in the tables doesn't run at all, and says why (never a scan that runs with
// nowhere to put what it finds).
func TestAScanThatCantStartDoesntRunAndSaysWhy(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	s.failStart = errors.New("couldn't save what the scan found. Try the scan again")
	_, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	var se *StartError
	if !errors.As(err, &se) || se.Words() != StartFailedAnswerText {
		t.Fatalf("start = %v, want refused saying it couldn't start", err)
	}
	o.wg.Wait() // no worker was started
	if got := s.snapshot().calls; len(got) != 1 || got[0] != "start" {
		t.Fatalf("sink calls = %v, want only the start that failed", got)
	}
}

// Stopped by the admin: written as cancelled, partway, never as complete.
func TestACancelledScanIsWrittenCancelled(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	old := browseMDNS
	listening := make(chan struct{})
	browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
		close(listening)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { browseMDNS = old })
	run, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-listening:
	case <-time.After(10 * time.Second):
		t.Fatal("the scan never started listening")
	}
	if !o.CancelRun(run.Token) {
		t.Fatal("Cancel found no worker for the running scan")
	}
	o.wg.Wait() // the worker has ended
	if got := sinkOf(t, o).snapshot().end; got.State != StateCancelled || got.Failure != "" {
		t.Fatalf("end = %+v, want cancelled", got)
	}
}

// A restart: the scan the tables still hold as running is marked failed, "restarted".
func TestARestartMarksTheUnfinishedScanRestarted(t *testing.T) {
	o, svc := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	if _, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: "192.0.2.0/24",
		Intensity: IntensityLight, At: 1}); err != nil {
		t.Fatal(err)
	}
	restarted := NewOrchestrator(s, svc)
	t.Cleanup(restarted.Stop)
	restarted.Start()
	if got := s.snapshot(); got.state != StateFailed || got.end.Failure != scanfacts.FailRestarted {
		t.Fatalf("after a restart: %s %+v, want failed, restarted", got.state, got.end)
	}
}

// A restart whose mark can't be written leaves the scan to the first read, which settles it (SettleTables: the
// scan's page then says HOPS stopped working on it, never quietly "running").
func TestARestartThatCantMarkTheScanLeavesItToTheFirstRead(t *testing.T) {
	o, svc := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	if _, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: "192.0.2.0/24",
		Intensity: IntensityLight, At: 1}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.failWrites = errors.New("disk I/O error")
	s.mu.Unlock()
	restarted := NewOrchestrator(s, svc)
	t.Cleanup(restarted.Stop)
	restarted.Start()
	if got := s.snapshot(); got.state != StateRunning {
		t.Fatalf("test set-up: the restart's mark was written: %s", got.state)
	}
	s.mu.Lock()
	s.failWrites = nil
	s.mu.Unlock()
	stuck, err := restarted.SettleTables()
	if err != nil || !stuck {
		t.Fatalf("settle: stuck %v, err %v; want the scan settled", stuck, err)
	}
	if got := s.snapshot(); got.state != StateFailed || got.end.Failure != scanfacts.FailStopped {
		t.Fatalf("after the first read: %s %+v, want failed, stopped", got.state, got.end)
	}
}

// A scan with no worker left is marked stopped in the tables when it is settled, but never one that runs.
func TestSettlingAStuckScanStopsItInTheTablesOnlyWhenNothingRuns(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	if _, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: "192.0.2.0/24",
		Intensity: IntensityLight, At: 1}); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() { // a scan is about to start: the tables' running scan is that one's
		t.Fatal("reserve")
	}
	if _, err := o.SettleTables(); err != nil {
		t.Fatal(err)
	}
	if s.snapshot().state != "running" {
		t.Fatal("a scan was stopped in the tables while one was starting")
	}
	o.Release()
	if stuck, err := o.SettleTables(); !stuck || err != nil {
		t.Fatalf("settle = %v %v, want stuck, no error", stuck, err)
	}
	if got := s.snapshot(); got.state != StateFailed || got.end.Failure != scanfacts.FailStopped {
		t.Fatalf("after settling: %s %+v, want failed, stopped", got.state, got.end)
	}
	// Nothing left to settle: a read, never a write (review 3.7a R1).
	if stuck, err := o.SettleTables(); stuck || err != nil {
		t.Fatalf("settle again = %v %v, want nothing", stuck, err)
	}
	if n := countCalls(s, "fail-unfinished"); n != 1 {
		t.Fatalf("the tables were written %d times, want once", n)
	}
}

// A scan whose end couldn't be written (both tries) is settled in the tables on its own once nothing runs,
// even when its old row did end: never "running" for ever (Task 119).
func TestAScanWhoseEndCouldntBeWrittenIsStoppedInTheTables(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	s.failFinish = errors.New("database is locked")
	if _, err := o.StartScan(ScanParams{Ranges: "not-an-address", Intensity: IntensityLight}); err != nil {
		t.Fatal(err)
	}
	o.wg.Wait() // its worker has ended, its end unwritten
	if n := countCalls(s, "finish"); n != 2 {
		t.Fatalf("the end was tried %d times, want 2", n)
	}
	if got := s.snapshot().state; got != StateRunning {
		t.Fatalf("the tables' scan is %q before the settle, want running (the test needs its end unwritten)", got)
	}
	if _, err := o.SettleTables(); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot(); got.state != StateFailed || got.end.Failure != scanfacts.FailStopped {
		t.Fatalf("after settling: %s %+v, want failed, stopped", got.state, got.end)
	}
}

// The time limit is written as its kind with its minutes, and the progress reached the tables.
func TestTheTimeLimitIsWrittenWithItsMinutes(t *testing.T) {
	o, svc := newLimitsOrchestrator(t)
	if err := svc.Set(settings.KeyDiscoveryMaxScanMinutes, "1"); err != nil {
		t.Fatal(err)
	}
	o.minute = 50 * time.Millisecond
	old := browseMDNS
	browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { browseMDNS = old })
	_, got := scanToEnd(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	if got.end.State != StateFailed || got.end.Failure != scanfacts.FailTimeLimit || got.end.TimeLimitMinutes != 1 {
		t.Fatalf("end = %+v, want failed, time-limit, 1 minute", got.end)
	}
	if got.progress != [2]int{1, 1} {
		t.Fatalf("progress = %v, want 1 of 1", got.progress)
	}
}

// An address left out that can't be saved is said on the scan (never missing quietly from Diagnostics).
func TestALeftOutAddressThatCantBeSavedIsSaid(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	o.leaveOut("norun", scanfacts.LeftOut{Host: "192.0.2.5", Port: 8080, Reason: scanfacts.LeftOutData})
	if w := o.Warnings("norun"); !hasWarning(w, scanfacts.WarnLeftOutNotSaved) {
		t.Fatalf("warnings = %+v, want the left-out-not-saved warning", w)
	}
}

// A gateway record the tables can't take is said on the scan (never missing quietly from Diagnostics); a
// replaced scan's is not.
func TestAGatewayThatCantBeSavedIsSaid(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	gw := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	sinkOf(t, o).failWrites = errors.New("disk I/O error")
	o.saveGateway(gw, &scanfacts.Gateway{State: GatewaySkipped, Kind: GatewayRouter, Problem: scanfacts.GatewayListenOnly})
	if w := o.Warnings(gw); !hasWarning(w, scanfacts.WarnGatewayNotSaved) {
		t.Fatalf("warnings = %+v, want the gateway-not-saved warning", w)
	}
	sinkOf(t, o).failWrites = nil
	old := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight}) // a newer scan replaces it
	o.saveGateway(old, &scanfacts.Gateway{State: GatewaySkipped, Kind: GatewayRouter, Problem: scanfacts.GatewayListenOnly})
	if w := o.Warnings(old); len(w) != 0 || sinkGateway(t, o) != nil {
		t.Fatalf("a replaced scan's gateway: warnings %+v, written %+v", w, sinkGateway(t, o))
	}
}

// A scan replaced by a newer one (or cleared) stops, and writes nothing more: not even a warning, which would
// land in the newer scan's page.
func TestAReplacedScanStopsAndWritesNothingMore(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	old := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	ctx, _, done := o.scanContext(old)
	defer done()
	startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight}) // a newer scan: old's run is replaced
	o.leaveOut(old, scanfacts.LeftOut{Host: "192.0.2.5", Port: 8080, Reason: scanfacts.LeftOutData})
	if ctx.Err() == nil {
		t.Fatal("the replaced scan wasn't stopped")
	}
	if got := sinkOf(t, o).snapshot(); len(got.leftOut) != 0 || len(got.warnings) != 0 {
		t.Fatalf("the newer scan got %+v and warnings %+v from the replaced one", got.leftOut, got.warnings)
	}
}

// Review 3.7a N8: a replaced scan's refused writes are logged once, not once per result.
func TestAReplacedScanIsLoggedOnce(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	o, _ := newLimitsOrchestrator(t)
	replaced := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	_, _, done := o.scanContext(replaced)
	defer done()
	startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	for _, port := range []int{8080, 8081, 8082} {
		o.leaveOut(replaced, scanfacts.LeftOut{Host: "192.0.2.5", Port: port, Reason: scanfacts.LeftOutData})
	}
	if n := strings.Count(buf.String(), "replaced or cleared while it ran"); n != 1 {
		t.Fatalf("logged %d times, want once:\n%s", n, buf.String())
	}
	o.endRun(replaced)
	if _, ok := o.replacedLogged.Load(replaced); ok {
		t.Error("the scan's flag outlived its work")
	}
}

// probesWatched replaces the passive prelude's first question (mDNS) for test t: it says on probed when a scan
// first asks it, and whether the scan was by then started in sink (sawStart), then holds until release is
// called (also at the test's end).
func probesWatched(t *testing.T, sink *recordSink) (probed <-chan struct{}, sawStart *bool, release func()) {
	t.Helper()
	ch, held := make(chan struct{}), make(chan struct{})
	saw := new(bool)
	var once sync.Once
	release = func() { once.Do(func() { close(held) }) }
	old := browseMDNS
	browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
		snap := sink.snapshot()
		*saw = snap.scan != nil && snap.state == "running"
		close(ch)
		<-held
		return nil, errors.New("held by the test")
	}
	t.Cleanup(func() { release(); browseMDNS = old })
	return ch, saw, release
}

// M1 (engine half): a scan started by its run is cleared and started in the tables before StartScan answers,
// and StartScan answers before a single question is asked: the probe below holds until the test releases it,
// after the answer, so a start that waited for any probe would never answer.
func TestAStartIsAnsweredBeforeAnyProbe(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	olderScan(t, s)
	probed, sawStart, release := probesWatched(t, s)
	type answer struct {
		run scanfacts.Run
		err error
	}
	answered := make(chan answer, 1)
	go func() {
		run, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
		answered <- answer{run, err}
	}()
	var a answer
	select {
	case a = <-answered:
	case <-time.After(10 * time.Second):
		t.Fatal("StartScan didn't answer: it waited for the scan's work")
	}
	if a.err != nil || a.run.Token == 0 {
		t.Fatalf("StartScan = %+v, %v; want a run", a.run, a.err)
	}
	got := s.snapshot()
	if got.scan == nil || got.scan.Ranges != "127.0.0.1" || got.scan.Intensity != IntensityPassive ||
		got.state != "running" || len(got.results) != 0 || got.token != a.run.Token {
		t.Fatalf("when StartScan answered, the latest scan = %+v (%s, %d results); want this one, running, the old results gone",
			got.scan, got.state, len(got.results))
	}
	if o.Reserve() {
		t.Fatal("the slot was free while the scan runs")
	}
	select {
	case <-probed:
	case <-time.After(10 * time.Second):
		t.Fatal("the scan never asked its first question")
	}
	if !*sawStart {
		t.Error("the scan asked a question before it was started in the tables")
	}
	if !o.Cancel(runKey(a.run.Token)) {
		t.Fatal("the run's worker isn't known by its run")
	}
	release()
	o.wg.Wait()
	if end := s.snapshot().end; end.State != StateCancelled {
		t.Fatalf("end = %+v, want cancelled", end)
	}
	if !o.Reserve() {
		t.Fatal("the slot wasn't freed when the scan ended")
	}
	o.Release()
}

// M1: a start whose clear fails is refused, said in words the caller can show, and nothing runs: no question
// is asked, the previous scan stays as it was, and the slot is free again. A start while one runs is refused
// before anything is touched.
func TestAStartWhoseClearFailsIsRefusedAndNothingRuns(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	s := sinkOf(t, o)
	olderScan(t, s)
	probed, _, _ := probesWatched(t, s)
	s.failStart = fmt.Errorf("removing the previous scan: database is locked (%w)", scanfacts.ErrNothingChanged)
	run, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	var se *StartError
	if !errors.As(err, &se) || !se.NothingChanged || se.Words() != StartNothingChangedText || run.Token != 0 {
		t.Fatalf("StartScan = %+v, %v; want refused, nothing changed", run, err)
	}
	o.wg.Wait() // no worker was started
	select {
	case <-probed:
		t.Fatal("a scan whose start was refused asked a question")
	default:
	}
	got := s.snapshot()
	if want := "start,result,finish,start"; strings.Join(got.calls, ",") != want {
		t.Fatalf("sink calls = %v, want %s", got.calls, want)
	}
	if len(got.results) != 1 || got.state != StateComplete {
		t.Fatalf("the previous scan changed: %s with %d results", got.state, len(got.results))
	}
	o.mu.Lock()
	runs, running := len(o.runs), len(o.running)
	o.mu.Unlock()
	if runs != 0 || running != 0 {
		t.Fatalf("%d runs and %d workers held after a refused start", runs, running)
	}
	if !o.Reserve() {
		t.Fatal("the slot wasn't freed after a refused start")
	}
	// The slot is taken: a second start is refused, and the tables aren't touched.
	if _, err := o.StartFileCheck(&FilePlan{}); !errors.Is(err, ErrScanBusy) {
		t.Fatalf("a start while one runs: %v, want ErrScanBusy", err)
	}
	if n := len(s.snapshot().calls); n != 4 {
		t.Fatalf("a refused start wrote to the tables (%d calls)", n)
	}
	o.Release()
	// A start that failed after the clear says the scan didn't run (the tables say so too: store test below).
	s.failStart = errors.New("writing the new scan: database is locked")
	if _, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive}); !errors.As(err, &se) ||
		se.NothingChanged || se.Words() != StartFailedAnswerText {
		t.Fatalf("a start that failed after the clear: %v, want refused, not started", err)
	}
}
