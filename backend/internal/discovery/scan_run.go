package discovery

import (
	"context"
	"errors"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The scan in the tables (plan phase 3.7a). Each scan is started in the Sink first: that removes the previous
// scan's results before this one looks at a single address (R3), so a scan that fails or is stopped never
// leaves an older one's results looking current. A start that fails after the removal leaves the tables
// holding this scan as failed to start; one whose removal failed leaves the previous scan as it was, and
// only this scan's old row (below) says it didn't run (phase 3.7b starts the scan in the route itself, so
// the route refuses then). What the scan finds goes to the Sink as kinds and values.
//
// Until the routes move to the tables (phase 3.7b) a scan also keeps its old scan row (its id, state and
// progress), which the old routes answer from: start, the progress bar and Cancel. Nothing is copied between
// the two: the old row is written from the old code's own values, the tables from the facts.

// sinkCtx is the context of a write to the Sink: never the scan's own, so a stopped or timed-out scan can
// still write how it ended.
func sinkCtx() context.Context { return context.Background() }

// startRun starts scan in the Sink. When it can't, the scan doesn't run: its old row says why, and it answers
// false. plan is a file check's (nil for a network scan).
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
	if scan.Intensity != IntensityFile {
		return scanfacts.NewScan{Source: scanfacts.SourceNetwork, Ranges: scan.CIDR, Intensity: scan.Intensity,
			DomainTried: scan.DomainLinks, At: at}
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

// progress writes how far the scan has got. If it can't be saved, the scan says so once (progressNotSaved).
// noun: "scan", or "check" for a file check.
func (o *Orchestrator) progress(scanID, noun string, done, total int) {
	if err := o.store.UpdateScanProgress(scanID, done, total); err != nil {
		o.progressNotSaved(scanID, noun, err)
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
// stays running there with no worker until the next settle (SettleStuck, when the scans are read) marks it
// failed ("stopped") on its own (settleTables).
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
