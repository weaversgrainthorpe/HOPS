package discovery

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The scan in the tables (plan phase 3.7a). Each scan is started in the Sink first: that removes the previous
// scan's results before this one looks at a single address (R3), so a scan that fails or is stopped never
// leaves an older one's results looking current. A start that fails after the removal leaves the tables
// holding this scan as failed to start; one whose removal failed leaves the previous scan as it was, and
// only this scan's old row (below) says it didn't run. A scan started by its run (StartScan, StartFileCheck)
// is started before the caller gets its answer, so a start that fails is the caller's refusal (StartError).
// What the scan finds goes to the Sink as kinds and values.
//
// Until the routes move to the tables (phase 3.7b) a scan the old Submit started also keeps its old scan row (its id, state and
// progress), which the old routes answer from: start, the progress bar and Cancel. Nothing is copied between
// the two: the old row is written from the old code's own values, the tables from the facts.

// sinkCtx is the context of a write to the Sink: never the scan's own, so a stopped or timed-out scan can
// still write how it ended.
func sinkCtx() context.Context { return context.Background() }

// ScanParams is what a network scan looks at, as typed on the New scan page.
type ScanParams struct {
	Ranges    string // the addresses and ranges to scan
	Intensity string // IntensityPassive, IntensityLight or IntensityFull
	Domain    string // Your domain to try each named machine's link on ("" none)
}

// scanJob is one scan's work for its worker: what it looks at, and the key it is known by in the
// orchestrator's maps (its run's, runKey, or the old scan id of a scan the old Submit started, until phase
// 3.7b's step b20).
type scanJob struct {
	key    string
	params ScanParams // a file check's Intensity is IntensityFile
	plan   *FilePlan  // a file check's addresses (nil for a network scan)
}

// runKeyPrefix starts the key of a scan started by its run (StartScan, StartFileCheck); such a scan has no
// old scan row, and nothing is written to one for it.
const runKeyPrefix = "run:"

// runKey is the key of the scan whose run has token.
func runKey(token int64) string { return runKeyPrefix + strconv.FormatInt(token, 10) }

// hasOldRow reports whether the scan known by key has an old scan row to keep up to date (one the old Submit
// started; until phase 3.7b's step b20).
func hasOldRow(key string) bool { return !strings.HasPrefix(key, runKeyPrefix) }

// ErrScanBusy: a scan or file check is already running (HOPS runs one at a time), so another wasn't started.
var ErrScanBusy = errors.New("discovery: a scan or file check is already running")

// StartError is why a scan or file check didn't start. NothingChanged: the previous scan couldn't be removed,
// so the tables hold it as it was; otherwise they hold this scan, failed to start (FailNotStarted), and no
// results. Either way nothing runs. File: it was a file check, so its words are about checking the file. Words
// is what to show the admin.
type StartError struct {
	NothingChanged bool
	File           bool
	Err            error
}

func (e *StartError) Error() string { return "discovery: the scan didn't start: " + e.Err.Error() }
func (e *StartError) Unwrap() error { return e.Err }

// Words says what happened, for the admin.
func (e *StartError) Words() string {
	switch {
	case e.File && e.NothingChanged:
		return StartFileNothingChangedText
	case e.File:
		return StartFileFailedText
	case e.NothingChanged:
		return StartNothingChangedText
	}
	return StartFailedText
}

// StartScan starts a network scan, synchronously: it takes the one scan slot, clears the previous scan and
// starts this one in the tables, and answers before a single address is looked at. Its run is the scan from
// then on. An error is ErrScanBusy or a *StartError; then nothing runs and the slot is free again.
func (o *Orchestrator) StartScan(p ScanParams) (scanfacts.Run, error) {
	return o.start(scanJob{params: p})
}

// StartFileCheck starts a "From your file" check of plan, as StartScan starts a scan. The plan's addresses
// are kept in memory for this check only.
func (o *Orchestrator) StartFileCheck(plan *FilePlan) (scanfacts.Run, error) {
	return o.start(scanJob{params: ScanParams{Intensity: IntensityFile}, plan: plan})
}

// start takes the slot, starts job in the Sink and hands it to its worker, keyed by its run.
func (o *Orchestrator) start(job scanJob) (scanfacts.Run, error) {
	if !o.Reserve() {
		return scanfacts.Run{}, ErrScanBusy
	}
	run, err := o.begin(&job)
	if err != nil {
		o.Release()
		return scanfacts.Run{}, err
	}
	o.launch(job.key, func() {
		defer o.endRun(job.key)
		o.runJob(job)
	})
	return run, nil
}

// begin starts job in the Sink, before its worker runs (the caller holds the scan slot): the previous scan's
// page-icon pictures, and what HOPS held in memory for it, go first with its results (R3; owner, 1.7), and from
// then on the scan is known by its run's key (job.key). An error is a *StartError.
func (o *Orchestrator) begin(job *scanJob) (scanfacts.Run, error) {
	o.forgetIcons(0)
	run, err := o.sink.Start(sinkCtx(), newScanFor(job.params, job.plan, hopstime.NowMillis()))
	if err != nil {
		nothing := errors.Is(err, scanfacts.ErrNothingChanged)
		if !nothing {
			o.forgetRunMemory() // the previous scan is gone, so what HOPS held for it goes too
		}
		slog.Error("discovery: couldn't start a scan", "component", "discovery", "previous_scan_kept", nothing, "error", err)
		return scanfacts.Run{}, &StartError{NothingChanged: nothing, File: job.params.Intensity == IntensityFile, Err: err}
	}
	o.forgetRunMemory()
	o.forgetIcons(run.Token)
	job.key = runKey(run.Token)
	o.mu.Lock()
	o.runs[job.key] = run
	o.mu.Unlock()
	return run, nil
}

// startRun starts scan (one the old Submit started) in the Sink. When it can't, the scan doesn't run: its old
// row says why, and it answers false. plan is a file check's (nil for a network scan).
func (o *Orchestrator) startRun(scan *Scan, plan *FilePlan) bool {
	// The previous scan's page-icon pictures go first, with its results (R3; owner, 1.7).
	o.forgetIcons(0)
	run, err := o.sink.Start(sinkCtx(), NewScanOf(scan, plan, hopstime.NowMillis()))
	if err != nil {
		slog.Error("discovery: couldn't start a scan", "component", "discovery", "scan_id", scan.ID, "error", err)
		if serr := o.store.SetScanState(scan.ID, StateFailed, StartFailedText); serr != nil {
			// Left pending with no worker: it is marked failed ("stopped") the next time it is read (SettleStuck).
			slog.Error("discovery: couldn't mark a scan failed", "component", "discovery", "scan_id", scan.ID, "error", serr)
		}
		return false
	}
	o.forgetIcons(run.Token)
	o.mu.Lock()
	o.runs[scan.ID] = run
	o.mu.Unlock()
	return true
}

// NewScanOf is the scan to start in the tables for scan (a network scan, or a file check with its plan; a
// plan HOPS lost starts with no counts, and the check then says it had nothing to check), at HOPS's clock at.
func NewScanOf(scan *Scan, plan *FilePlan, at int64) scanfacts.NewScan {
	return newScanFor(ScanParams{Ranges: scan.CIDR, Intensity: scan.Intensity, Domain: scan.DomainLinks}, plan, at)
}

// newScanFor is the scan to start in the tables for p (a file check's with its plan), at HOPS's clock at.
func newScanFor(p ScanParams, plan *FilePlan, at int64) scanfacts.NewScan {
	if p.Intensity != IntensityFile {
		return scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: p.Ranges, Intensity: p.Intensity,
			DomainTried: p.Domain, At: at}
	}
	n := scanfacts.NewScan{Source: scanfacts.SourceFile, File: &FileUploadNotes{}, At: at}
	if plan != nil {
		upload := plan.Upload
		n.File = &upload
	}
	return n
}

// StartFailedText: the scan couldn't be started (its cause is in HOPS's log); also the words of a scan the
// tables hold as failed to start (store, FailNotStarted).
const StartFailedText = "HOPS couldn't start this scan, so it didn't run. Start it again; " + plainerr.IfItKeepsHappening + "."

// StartNothingChangedText: the scan couldn't be started because the previous scan couldn't be removed first, so
// the previous scan is still the latest, as it was.
const StartNothingChangedText = "HOPS couldn't start the new scan, so it didn't run and your last scan is still there, as it was. " +
	"Start it again; " + plainerr.IfItKeepsHappening + "."

// StartFileFailedText: a file check couldn't be started (its cause is in HOPS's log); also the words of a file
// check the tables hold as failed to start (store, FailNotStarted).
const StartFileFailedText = "HOPS couldn't start checking the addresses in your file, so none of them were checked. " +
	"Give HOPS the file again; " + plainerr.IfItKeepsHappening + "."

// StartFileNothingChangedText: a file check couldn't be started because the previous scan or check couldn't be
// removed first, so it is still the latest, as it was.
const StartFileNothingChangedText = "HOPS couldn't start checking the addresses in your file, so none of them were checked, " +
	"and your last scan or check is still there, as it was. Give HOPS the file again; " + plainerr.IfItKeepsHappening + "."

// CancelRun signals the worker of the scan whose run has token to stop, and reports whether it had one. false: no
// worker works on that scan (it ended, it is just starting, or a restart or a write that failed left it running
// in the tables: SettleTables).
func (o *Orchestrator) CancelRun(token int64) bool {
	if token == 0 {
		return false
	}
	key := ""
	o.mu.Lock()
	for k, r := range o.runs {
		if r.Token == token {
			key = k
			break
		}
	}
	o.mu.Unlock()
	return key != "" && o.Cancel(key)
}

// ClearScan empties the latest scan (Clear on Settings › Discovery): everything the tables hold for it (a file
// check's addresses too), the pictures of its pages' own icons held in memory, and what this HOPS holds in memory
// for it (its warnings the tables couldn't take). Refused with ErrScanBusy while a scan or check runs (cancel it
// first); a scan left running in the tables with nothing working on it is cleared. It holds the scan slot's lock
// throughout, so no scan starts while it clears. Any other error: the tables couldn't be cleared, and nothing
// changed.
func (o *Orchestrator) ClearScan(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.busy || len(o.running) > 0 {
		return ErrScanBusy
	}
	if err := o.sink.Clear(ctx); err != nil {
		detail := err.Error()
		var d interface{ Detail() string } // the tables' failure keeps its technical part apart from its words
		if errors.As(err, &d) {
			detail = d.Detail()
		}
		slog.Error("discovery: couldn't clear the latest scan", "component", "discovery", "detail", detail)
		return err
	}
	o.forgetIcons(0)
	o.forgetRunMemory()
	return nil
}

// forgetRunMemory drops what this HOPS holds in memory for the scans started by their run (their warnings, those
// the tables couldn't take, the addresses being looked at, the step): called when the latest scan is replaced or
// cleared, with the scan slot held or under o.mu, so no such scan is being worked on.
func (o *Orchestrator) forgetRunMemory() {
	o.warningsMu.Lock()
	for k := range o.warnings {
		if !hasOldRow(k) {
			delete(o.warnings, k)
		}
	}
	for k := range o.unsaved {
		if !hasOldRow(k) {
			delete(o.unsaved, k)
		}
	}
	o.warningsMu.Unlock()
	o.recentMu.Lock()
	for k := range o.recent {
		if !hasOldRow(k) {
			delete(o.recent, k)
		}
	}
	o.recentMu.Unlock()
	o.phaseMu.Lock()
	for k := range o.phase {
		if !hasOldRow(k) {
			delete(o.phase, k)
		}
	}
	for k := range o.progressOf {
		if !hasOldRow(k) {
			delete(o.progressOf, k)
		}
	}
	o.phaseMu.Unlock()
	o.readFailLogged.Range(func(k, _ any) bool {
		if key, _ := k.(string); !hasOldRow(key) {
			o.readFailLogged.Delete(k)
		}
		return true
	})
}

// RunNow is what this HOPS holds in memory for the scan whose run has a token (never stored): while its worker
// works on it (Working), the step it is on, what its progress counts and the addresses it is looking at; and,
// after it ends too, its warnings the tables couldn't take (Unsaved), held until HOPS restarts.
type RunNow struct {
	Working     bool
	Phase       string
	ProgressOf  string
	RecentHosts []string
	Unsaved     []scanfacts.Warning
}

// RunNow is what this HOPS holds in memory for the scan whose run has token (the tables' latest scan, as read):
// nothing for a scan this HOPS didn't start by its run (StartScan, StartFileCheck), so another run's values never
// show on it.
func (o *Orchestrator) RunNow(token int64) RunNow {
	if token == 0 {
		return RunNow{}
	}
	key := runKey(token)
	now := RunNow{Unsaved: o.UnsavedWarnings(key)}
	if _, now.Working = o.runOf(key); now.Working {
		now.Phase, now.ProgressOf, now.RecentHosts = o.Phase(key), o.ProgressOf(key), o.RecentHosts(key)
	}
	return now
}

// errNoRun: a scan's step wrote with no run in the Sink (a fault: a scan always starts there first).
var errNoRun = errors.New("discovery: the scan has no run in the latest-scan tables")

// runOf is the Sink's run of scanID (false: it has none, as in a test that calls a step on its own).
func (o *Orchestrator) runOf(scanID string) (scanfacts.Run, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	r, ok := o.runs[scanID]
	return r, ok
}

// endRun forgets scanID's run when its worker ends.
func (o *Orchestrator) endRun(scanID string) {
	o.mu.Lock()
	delete(o.runs, scanID)
	o.mu.Unlock()
	o.replacedLogged.Delete(scanID)
}

// replaced: the Sink refused a write because a newer scan started or the scan was cleared, so this scan
// belongs to nothing any more: it is stopped, and nothing more is written for it. It is logged and stopped
// once, however many of its writes are refused before its work ends.
func (o *Orchestrator) replaced(scanID string, err error) bool {
	if !errors.Is(err, scanfacts.ErrScanReplaced) {
		return false
	}
	if _, done := o.replacedLogged.LoadOrStore(scanID, true); !done {
		slog.Info("discovery: a scan was replaced or cleared while it ran, so it stops", "component", "discovery", "scan_id", scanID)
		o.Cancel(scanID)
	}
	return true
}

// workCount is a run's count of work done, added to by several workers at once. Each new count is worked out
// and written under one lock, so the writes land in order: a later write never carries a smaller count, and a
// finished run shows its full count (never "1 of 2" for a check of 2 that is done).
type workCount struct {
	mu   sync.Mutex
	done int
}

// add adds n to the count and writes the new count with write, both under the lock.
func (c *workCount) add(n int, write func(done int)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done += n
	write(c.done)
}

// set sets the count, with no worker running (a new pass starting from 0, or a pass ended at its total).
func (c *workCount) set(n int) {
	c.mu.Lock()
	c.done = n
	c.mu.Unlock()
}

// progress writes how far the scan has got. If it can't be saved, the scan says so once (progressNotSaved).
// noun: "scan", or "check" for a file check.
func (o *Orchestrator) progress(scanID, noun string, done, total int) {
	if hasOldRow(scanID) {
		if err := o.store.UpdateScanProgress(scanID, done, total); err != nil {
			o.progressNotSaved(scanID, noun, err)
		}
	}
	run, ok := o.runOf(scanID)
	if !ok {
		return
	}
	if err := o.sink.Progress(sinkCtx(), run, done, total); err != nil && !o.replaced(scanID, err) {
		o.progressNotSaved(scanID, noun, err)
	}
}

// finishRun writes how the scan ended into the Sink, tried twice (a busy database). If both fail, the scan
// stays running there with no worker until the next read of the scans settles the tables (SettleTables) and
// marks it failed ("stopped").
func (o *Orchestrator) finishRun(scanID string, e scanfacts.ScanEnd) {
	run, ok := o.runOf(scanID)
	if !ok {
		return
	}
	e.At = hopstime.NowMillis()
	_, err := o.sink.Finish(sinkCtx(), run, e)
	if err != nil && !errors.Is(err, scanfacts.ErrScanReplaced) {
		_, err = o.sink.Finish(sinkCtx(), run, e)
	}
	if err != nil && !o.replaced(scanID, err) {
		slog.Error("discovery: failed to write how a scan ended", "component", "discovery", "scan_id", scanID,
			"state", e.State, "error", err)
	}
}
