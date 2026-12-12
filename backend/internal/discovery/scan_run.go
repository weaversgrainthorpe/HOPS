package discovery

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The scan in the tables (plan phase 3.7a). Each scan is started in the Sink first: that removes the previous
// scan's results before this one looks at a single address (R3), so a scan that fails or is stopped never
// leaves an older one's results looking current. A start that fails after the removal leaves the tables
// holding this scan as failed to start; one whose removal failed leaves the previous scan as it was. A scan
// is started (StartScan, StartFileCheck) before the caller gets its answer, so a start that fails is the
// caller's refusal (StartError). What the scan finds goes to the Sink as kinds and values.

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
// orchestrator's maps (its run's, runKey).
type scanJob struct {
	key    string
	params ScanParams // a file check's Intensity is IntensityFile
	plan   *FilePlan  // a file check's addresses (nil for a network scan)
}

// runKeyPrefix starts the key of a scan (StartScan, StartFileCheck).
const runKeyPrefix = "run:"

// runKey is the key of the scan whose run has token.
func runKey(token int64) string { return runKeyPrefix + strconv.FormatInt(token, 10) }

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

// Words says what happened, for the admin: the answer to Start scan, Re-scan or Check file, read on the page whose
// button was just clicked, with the form or the chosen file still there, so its next step is "Try again" (R3.7c c9).
func (e *StartError) Words() string {
	switch {
	case e.File && e.NothingChanged:
		return StartFileNothingChangedText
	case e.File:
		return StartFileFailedAnswerText
	case e.NothingChanged:
		return StartNothingChangedText
	}
	return StartFailedAnswerText
}

// StartScan starts a network scan, synchronously: it takes the one scan slot, clears the previous scan and
// starts this one in the tables, and answers before a single address is looked at. Its run is the scan from
// then on. An error is ErrScanBusy or a *StartError; then nothing runs and the slot is free again.
func (o *Orchestrator) StartScan(p ScanParams) (scanfacts.Run, error) {
	return o.start(scanJob{params: p})
}

// StartFileCheck starts a "From your file" check of plan, as StartScan starts a scan. The plan's addresses
// are kept in memory for this check only. It first reads this computer's own networks (ownNetworks, all home for
// the check); if it can't, the error is ErrOwnNetworks and nothing is started.
func (o *Orchestrator) StartFileCheck(plan *FilePlan) (scanfacts.Run, error) {
	own, err := ownNetworks()
	if err != nil {
		// Nothing is started: the latest scan stays as it was (OwnNetworksText).
		slog.Error("discovery: a file check wasn't started: couldn't read this computer's network addresses", "component", "discovery", "error", err)
		return scanfacts.Run{}, err
	}
	plan.own = own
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
// page-icon pictures, and what HOPS held in memory for it, go with its results, before the new scan's first probe
// (R3; owner, 1.7), and from then on the scan is known by its run's key (job.key). A start that changed nothing
// keeps them, as the previous scan is still there. An error is a *StartError.
func (o *Orchestrator) begin(job *scanJob) (scanfacts.Run, error) {
	run, err := o.sink.Start(sinkCtx(), NewScanOf(job.params, job.plan, hopstime.NowMillis()))
	if err != nil {
		nothing := errors.Is(err, scanfacts.ErrNothingChanged)
		if !nothing {
			// the previous scan is gone, so what HOPS held for it goes too
			o.forgetRunMemory()
			o.forgetIcons(0)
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

// NewScanOf is the scan to start in the tables for p (a file check's with its plan), at HOPS's clock at.
func NewScanOf(p ScanParams, plan *FilePlan, at int64) scanfacts.NewScan {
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

// StartFailedText: the words of a scan the tables hold as failed to start (store, FailNotStarted), read on
// Settings › Discovery and Diagnostics, so they say where a scan is started again (R3.7c c9).
const StartFailedText = "HOPS couldn't start this scan, so it didn't run. To scan again, " + NewScanHow + "; " +
	plainerr.IfItKeepsHappening + "."

// StartFailedAnswerText: the answer when a scan couldn't be started (its cause is in HOPS's log), read where Start
// scan or Re-scan was clicked.
const StartFailedAnswerText = "HOPS couldn't start this scan, so it didn't run. " + plainerr.TryAgain

// StartNothingChangedText: the answer when a scan couldn't be started because the latest scan or check couldn't be
// removed first, so it is still the latest, as it was.
const StartNothingChangedText = "HOPS couldn't start the new scan, so it didn't run, and your latest scan or check is " +
	"still there, as it was. " + plainerr.TryAgain

// StartFileFailedText: the words of a file check the tables hold as failed to start (store, FailNotStarted), read
// on Settings › Discovery and Diagnostics, so they say where a file is given again (R3.7c c9).
const StartFileFailedText = "HOPS couldn't start checking the addresses in your file, so none of them were checked. " +
	"To check them, give HOPS the file again on Settings › Discovery › Sites from a file; " + plainerr.IfItKeepsHappening + "."

// StartFileFailedAnswerText: the answer when a file check couldn't be started (its cause is in HOPS's log), read on
// Sites from a file, where the file is still chosen.
const StartFileFailedAnswerText = "HOPS couldn't start checking the addresses in your file, so none of them were " +
	"checked. " + plainerr.TryAgain

// StartFileNothingChangedText: the answer when a file check couldn't be started because the latest scan or check
// couldn't be removed first, so it is still the latest, as it was.
const StartFileNothingChangedText = "HOPS couldn't start checking the addresses in your file, so none of them were checked, " +
	"and your latest scan or check is still there, as it was. " + plainerr.TryAgain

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

// forgetRunMemory drops what this HOPS holds in memory for the scans (their warnings, those the tables couldn't
// take, the addresses being looked at, the step): called when the latest scan is replaced or cleared, with the
// scan slot held or under o.mu, so no scan is being worked on.
func (o *Orchestrator) forgetRunMemory() {
	o.warningsMu.Lock()
	clear(o.warnings)
	clear(o.unsaved)
	o.warningsMu.Unlock()
	o.recentMu.Lock()
	clear(o.recent)
	o.recentMu.Unlock()
	o.phaseMu.Lock()
	clear(o.phase)
	clear(o.progressOf)
	o.phaseMu.Unlock()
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
