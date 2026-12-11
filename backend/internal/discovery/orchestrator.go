package discovery

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Orchestrator runs scans in background goroutines. One goroutine per
// active scan; cancellation is via context.Context. A semaphore caps the
// total concurrent probes across all scans (the limit comes from the
// settings service and updates live).
//
// Phase 1 enqueues scans synchronously: Submit() spawns the worker right
// away. There's no central run-loop because there's no scheduling work to
// do — every scan is admin-initiated, runs to completion, and exits.
// Later phases (background recurring scans) might grow a scheduler here.
type Orchestrator struct {
	store *Store
	// sink takes what each scan finds, into the latest-scan tables (scan_run.go).
	sink     scanfacts.Sink
	settings settings.Reader
	registry *Registry

	mu sync.Mutex
	// running: each scan with a live worker, from Submit until its worker
	// ends (Task 119: so Cancel also works on a scan still pending).
	running map[string]runEntry
	busy    bool // the single scan slot is taken (Reserve/Release)
	// runs: each running scan's run in the sink, by its old scan id (until phase 3.7b).
	runs map[string]scanfacts.Run
	// startProblem: Start couldn't mark the scans a restart interrupted (StartProblem).
	startProblem string

	// gatewayLookup, when set, replaces findGateway (LookUpGatewayWith).
	gatewayLookup func() (string, error)

	// minute is the unit of discovery.max_scan_minutes; tests shrink it.
	minute time.Duration
	// hostBudget, when set, replaces each machine's time budget (15 × the
	// per-request timeout, at least 10 s); tests shrink it.
	hostBudget time.Duration
	// requestTimeout, when set, replaces the per-request timeout setting
	// (whole seconds); tests shrink it.
	requestTimeout time.Duration

	// recent tracks the most recent in-flight hosts per running scan so
	// the UI can show live activity. Bounded ring (newest first), in
	// memory only — frequent updates on every probe would thrash SQLite
	// for no benefit beyond the scan's lifetime.
	recentMu sync.RWMutex
	recent   map[string][]string

	// phase tracks which discovery phase each running scan is in so the
	// UI can show "Passive discovery…" / "Probing X / Y" /
	// "Finalising…" instead of a progress bar that
	// stalls and jumps. In-memory only; cleared in clearRecent.
	phaseMu sync.RWMutex
	phase   map[string]string
	// progressOf says what a running scan's progress counts, when it isn't
	// addresses: a file check counts "names" while it looks names up, then
	// "addresses" (each phase counts from 0), so the page says the true count.
	progressOf map[string]string

	// warnings tracks per-scan non-fatal degradations — passive sources
	// that errored out, partial-result emissions skipped, etc. Surfaces
	// on the GetScan response so the UI can show "scan completed but
	// these enrichment sources failed" instead of a silent success.
	warningsMu sync.RWMutex
	warnings   map[string][]string
	// warningKinds: the kinds of a scan's warnings held here (addWarningKind).
	warningKinds map[string]map[string]bool
	// readFailLogged: scans whose saved warnings couldn't be read, logged once.
	readFailLogged sync.Map

	// filePlans: what a file check looks at (SubmitFileCheck), by scan id.
	// In memory only: a file's addresses are never kept between checks.
	filePlansMu sync.Mutex
	filePlans   map[string]*FilePlan

	// domainCheckers: each running network scan's checks of Your domain
	// (domainlinks.go), by scan id; none when no domain is set.
	domainMu       sync.Mutex
	domainCheckers map[string]*domainChecker

	// shutdownCtx is cancelled in Stop() so in-flight scans abort cleanly
	// on server shutdown.
	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc

	// Wait group for in-flight scans, so Stop() can block until the last
	// worker exits and we don't leave orphaned goroutines after main returns.
	wg sync.WaitGroup
}

// recentHostsToTrack caps how many recent in-flight addresses the
// orchestrator remembers per scan. Big enough to show parallel activity,
// small enough that the UI doesn't get cluttered.
const recentHostsToTrack = 8

// NewOrchestrator constructs the orchestrator. Doesn't start any work —
// call Start() to spawn the recovery pass that cleans up orphaned
// "running" scans from a previous process.
func NewOrchestrator(store *Store, sink scanfacts.Sink, settingsSvc settings.Reader) *Orchestrator {
	ctx, cancel := context.WithCancel(context.Background())
	return &Orchestrator{
		store:          store,
		sink:           sink,
		runs:           make(map[string]scanfacts.Run),
		settings:       settingsSvc,
		registry:       NewRegistry(store),
		running:        make(map[string]runEntry),
		minute:         time.Minute,
		recent:         make(map[string][]string),
		phase:          make(map[string]string),
		progressOf:     make(map[string]string),
		warnings:       make(map[string][]string),
		shutdownCtx:    ctx,
		shutdownCancel: cancel,
	}
}

// pushRecent prepends a host to the recent-list for scanID and trims to
// recentHostsToTrack entries. Called from probeHost as soon as a host
// starts being probed (before TCP-connect) so the UI sees activity even
// for hosts that turn out to be dead.
func (o *Orchestrator) pushRecent(scanID, host string) {
	o.recentMu.Lock()
	defer o.recentMu.Unlock()
	list := o.recent[scanID]
	list = append([]string{host}, list...)
	if len(list) > recentHostsToTrack {
		list = list[:recentHostsToTrack]
	}
	o.recent[scanID] = list
}

// clearRecent drops the in-memory recent list when a scan finishes.
// Warnings are deliberately RETAINED — admins need to see them after
// the scan completes; they're cleared when the scan is deleted via
// the API.
func (o *Orchestrator) clearRecent(scanID string) {
	o.recentMu.Lock()
	delete(o.recent, scanID)
	o.recentMu.Unlock()
	o.phaseMu.Lock()
	delete(o.phase, scanID)
	delete(o.progressOf, scanID)
	o.phaseMu.Unlock()
}

// addWarning records a non-fatal degradation for a scan. Idempotent
// per-message — the same warning is recorded only once even if the
// underlying source fails repeatedly.
func (o *Orchestrator) addWarning(scanID, msg string) {
	o.addWarningKind(scanID, "", msg)
}

// addWarningKind is addWarning with a kind the page reads as a flag
// (WarningKindNamesMissing), never by matching its words.
func (o *Orchestrator) addWarningKind(scanID, kind, msg string) {
	if scanID == "" || msg == "" {
		return
	}
	o.warningsMu.Lock()
	if kind != "" {
		if o.warningKinds == nil {
			o.warningKinds = map[string]map[string]bool{}
		}
		if o.warningKinds[scanID] == nil {
			o.warningKinds[scanID] = map[string]bool{}
		}
		o.warningKinds[scanID][kind] = true
	}
	for _, existing := range o.warnings[scanID] {
		if existing == msg {
			o.warningsMu.Unlock()
			return
		}
	}
	o.warnings[scanID] = append(o.warnings[scanID], msg)
	o.warningsMu.Unlock()
	if o.store == nil {
		return // a test's orchestrator with no store
	}
	// Task 161: saved with the scan, so its page still says it after a
	// restart. If it can't be, that is said now, and the scan is marked so
	// that after a restart its page says some may be missing (M-a).
	if err := o.store.AddScanWarning(scanID, kind, msg); err != nil {
		slog.Error("discovery: couldn't save a scan's warning", "component", "discovery", "scan_id", scanID, "error", err)
		if merr := o.store.MarkWarningsLost(scanID); merr != nil {
			slog.Error("discovery: couldn't mark a scan's warnings as not all saved", "component", "discovery", "scan_id", scanID, "error", merr)
		}
		o.warningsMu.Lock()
		if !slices.Contains(o.warnings[scanID], WarningsNotSaved) {
			o.warnings[scanID] = append(o.warnings[scanID], WarningsNotSaved)
		}
		o.warningsMu.Unlock()
	}
}

// progressNotSaved says, once per scan, that its state or progress couldn't
// be saved (Task 161, M6): the list and the bar may not have shown it moving.
// noun: "scan", or "check" for a file check.
func (o *Orchestrator) progressNotSaved(scanID, noun string, err error) {
	msg := strings.ReplaceAll(WarnProgressNotSaved, "this scan's", "this "+noun+"'s")
	if slices.Contains(o.Warnings(scanID), msg) {
		return // said, and logged, once
	}
	slog.Error("discovery: couldn't save a scan's progress", "component", "discovery", "scan_id", scanID, "error", err)
	o.addWarning(scanID, msg)
}

// WarnProgressNotSaved: a scan's state or progress couldn't be saved.
const WarnProgressNotSaved = "HOPS couldn't save this scan's progress while it ran, so the list and the progress bar may not have shown it moving. Its results are here as it found them. " + plainerr.LogsHaveReason + "."

// WarningsNotSaved: a scan's warning couldn't be saved with it, so it lasts
// only until HOPS restarts.
const WarningsNotSaved = "HOPS couldn't save this scan's warnings with it, so they will be gone if HOPS restarts. " + plainerr.LogsHaveReason + "."

// ScanWarnings is what a scan's results page says about its warnings.
type ScanWarnings struct {
	// Warnings: those saved with it, then any held only here (one that
	// couldn't be saved); a failed read is said, never read as "none".
	Warnings []string
	// NamesMissing: names couldn't be looked up (WarningKindNamesMissing).
	NamesMissing bool
	// NotKept (fix round, I4): "older" for a finished scan made before
	// warnings were kept, "some-lost" for one where a warning couldn't be
	// saved; "" otherwise. Said as an information note, not a warning.
	NotKept string
}

// SavedWarnings is a scan's warnings for its results page.
func (o *Orchestrator) SavedWarnings(sc *Scan) ScanWarnings {
	out := ScanWarnings{Warnings: []string{}}
	saved, err := o.store.ScanWarnings(sc.ID)
	kinds, kerr := map[string]bool{}, error(nil)
	if err == nil {
		kinds, kerr = o.store.ScanWarningKinds(sc.ID)
	}
	if err == nil {
		err = kerr
	}
	if err != nil {
		// Logged once per scan: the page asks about once a second (N6).
		if _, logged := o.readFailLogged.LoadOrStore(sc.ID, true); !logged {
			slog.Error("discovery: couldn't read a scan's warnings", "component", "discovery", "scan_id", sc.ID, "error", err)
		}
		out.Warnings = append(out.Warnings, "HOPS couldn't read the warnings saved with this scan, so some may be missing here. Reload the page; "+plainerr.IfItKeepsHappening+".")
	}
	out.Warnings = append(out.Warnings, saved...)
	for _, w := range o.Warnings(sc.ID) {
		if !slices.Contains(out.Warnings, w) {
			out.Warnings = append(out.Warnings, w)
		}
	}
	o.warningsMu.RLock()
	out.NamesMissing = kinds[WarningKindNamesMissing] || o.warningKinds[sc.ID][WarningKindNamesMissing]
	o.warningsMu.RUnlock()
	switch {
	case sc.State == StatePending || sc.State == StateRunning:
	case sc.WarningsKept == WarningsKeptOlder:
		out.NotKept = "older"
	case sc.WarningsKept == WarningsKeptSomeLost && !slices.Contains(out.Warnings, WarningsNotSaved):
		// (Before a restart, WarningsNotSaved already says it.)
		out.NotKept = "some-lost"
	}
	return out
}

// leaveOut records an address the scan found answering but didn't list
// (LeftOut), for Diagnostics. If it can't be saved, the scan says so.
func (o *Orchestrator) leaveOut(scanID string, l *LeftOut) {
	if err := o.store.InsertLeftOut(l); err != nil {
		slog.Error("discovery: failed to save an address left out", "component", "discovery",
			"scan_id", scanID, "host", l.Host, "port", l.Port, "error", err)
		o.addWarning(scanID, "HOPS couldn't save some of the addresses it left out (they answered, but not with a web page), so Settings › Discovery › Diagnostics may not show them all. "+plainerr.LogsHaveReason+".")
	}
}

// saveResult saves one result row. If it can't be saved, the scan says so
// on its results page (never only in the log): the row would otherwise be
// missing with no word about it.
func (o *Orchestrator) saveResult(scanID string, r *Result) {
	if err := o.store.InsertResult(r); err != nil {
		slog.Error("discovery: failed to persist result", "component", "discovery",
			"scan_id", scanID, "host", r.Host, "port", r.Port, "error", err)
		o.addWarning(scanID, warnResultNotSaved)
	}
}

// warnResultNotSaved: a result HOPS found but couldn't save (the file
// check says the same).
const warnResultNotSaved = "HOPS couldn't save some of the sites it found. " + plainerr.LogsHaveReason + "."

// Warnings returns a snapshot of the per-scan warning list. Caller-
// owned; safe to mutate.
func (o *Orchestrator) Warnings(scanID string) []string {
	o.warningsMu.RLock()
	defer o.warningsMu.RUnlock()
	out := make([]string, len(o.warnings[scanID]))
	copy(out, o.warnings[scanID])
	return out
}

// ClearWarnings drops the per-scan warning list — called by the
// DeleteScan handler so we don't leak memory for old scans.
func (o *Orchestrator) ClearWarnings(scanID string) {
	o.warningsMu.Lock()
	delete(o.warnings, scanID)
	delete(o.warningKinds, scanID)
	o.warningsMu.Unlock()
	o.readFailLogged.Delete(scanID)
}

// Replaced is the scan's replaced results, by old id (nil when none or
// they couldn't be read: the caller then words its message without names).
// Only scans from before Task 110 have any: a scan with a home domain used to
// replace a row found by address with the same app found by its name there.
// Nothing replaces rows any more; the record is kept so those old scans still
// name what was replaced.
func (o *Orchestrator) Replaced(scanID string) map[string]Replacement {
	m, err := o.store.ReplacedResults(scanID)
	if err != nil {
		slog.Error("discovery: failed to read replaced results", "component", "discovery", "scan_id", scanID, "error", err)
		return nil
	}
	return m
}

// setPhase records the current discovery phase for a running scan.
// Visible to the UI via the GetScan response so the progress bar's
// non-linear behaviour (passive does nothing visible, then dead hosts
// flash through, then the live-host tail crawls) has a human-readable explanation.
func (o *Orchestrator) setPhase(scanID, phase string) {
	o.phaseMu.Lock()
	o.phase[scanID] = phase
	o.phaseMu.Unlock()
}

// setProgressOf records what a running scan's progress counts ("names" or "addresses").
func (o *Orchestrator) setProgressOf(scanID, what string) {
	o.phaseMu.Lock()
	o.progressOf[scanID] = what
	o.phaseMu.Unlock()
}

// ProgressOf is what a running scan's progress counts: "names", "addresses",
// or "" (a network scan: addresses).
func (o *Orchestrator) ProgressOf(scanID string) string {
	o.phaseMu.RLock()
	defer o.phaseMu.RUnlock()
	return o.progressOf[scanID]
}

// Phase returns the current phase string for a running scan, or "" if
// the scan isn't running or hasn't reached a labelled phase yet.
func (o *Orchestrator) Phase(scanID string) string {
	o.phaseMu.RLock()
	defer o.phaseMu.RUnlock()
	return o.phase[scanID]
}

// RecentHosts returns a snapshot of the recent in-flight host addresses
// for a running scan, newest first. Returns nil when the scan isn't
// running. Caller-owned slice; safe to mutate.
func (o *Orchestrator) RecentHosts(scanID string) []string {
	o.recentMu.RLock()
	defer o.recentMu.RUnlock()
	list := o.recent[scanID]
	out := make([]string, len(list))
	copy(out, list)
	return out
}

// Start performs the one-time startup recovery pass: any scan left
// running or pending by a previous process is marked failed, with a reason
// the scan list shows (Store.MarkOrphanedScans). If that can't be done,
// StartProblem says so and the scan list shows it.
// Should be called once on app boot, before any HTTP traffic.
// (Pre-v1.8 also reopened legacy 'promoted' scans here; that migration
// was retired in v1.8 once all installs had upgraded.)
func (o *Orchestrator) Start() {
	n, err := o.store.MarkOrphanedScans()
	if err != nil {
		slog.Error("discovery: failed to mark the scans a restart interrupted",
			"component", "discovery", "error", err)
		o.mu.Lock()
		o.startProblem = restartNotMarkedText
		o.mu.Unlock()
	} else if n > 0 {
		slog.Warn("discovery: scans interrupted by a restart marked failed", "component", "discovery", "scans", n)
	}
	if o.sink != nil {
		if _, err := o.sink.FailUnfinished(sinkCtx(), scanfacts.FailRestarted, hopstime.NowMillis()); err != nil {
			slog.Error("discovery: failed to mark the scan a restart interrupted", "component", "discovery", "error", err)
			o.mu.Lock()
			o.startProblem = restartNotMarkedText
			o.mu.Unlock()
		}
	}
	slog.Info("discovery orchestrator started", "component", "discovery")
}

// restartNotMarkedText: Start couldn't mark the scans a restart interrupted.
const restartNotMarkedText = "HOPS couldn't check for scans that a restart interrupted, so a scan below may show as running or pending although it has stopped. Click its Cancel, then delete it and start a new one. " + plainerr.LogsHaveReason + "."

// StartProblem is why Start couldn't clean up after a restart, or "".
func (o *Orchestrator) StartProblem() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.startProblem
}

// Registry returns the underlying detector registry. The API layer
// uses this for read-only introspection (the GET /detectors handler
// needs to surface bundled detectors alongside user ones).
func (o *Orchestrator) Registry() *Registry { return o.registry }

// Stop signals every in-flight scan to abort and blocks until they exit.
// Idempotent — calling twice is harmless.
func (o *Orchestrator) Stop() {
	o.shutdownCancel()
	o.wg.Wait()
	slog.Info("discovery orchestrator stopped", "component", "discovery")
}

// Reserve claims the single scan slot: HOPS runs one discovery scan at a
// time. It returns false while another scan holds the slot. A successful
// Reserve must be followed by Submit (which frees the slot when the scan
// ends) or Release.
func (o *Orchestrator) Reserve() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.busy {
		return false
	}
	o.busy = true
	return true
}

// Release frees the scan slot without running a scan.
func (o *Orchestrator) Release() {
	o.mu.Lock()
	o.busy = false
	o.mu.Unlock()
}

// runEntry is a scan's live worker: the context its work runs under (from
// Submit) and its cancel.
type runEntry struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// Submit kicks off the worker goroutine for an already-persisted scan
// (one created by the API handler, after Reserve). Returns immediately; the
// worker runs until completion, cancellation, shutdown or the maximum scan
// duration, then frees the scan slot. The scan can be cancelled from the
// moment Submit returns, while it is still pending (Task 119).
func (o *Orchestrator) Submit(scanID string) {
	ctx, cancel := context.WithCancel(o.shutdownCtx)
	o.mu.Lock()
	o.running[scanID] = runEntry{ctx: ctx, cancel: cancel}
	o.mu.Unlock()
	o.wg.Add(1)
	go func() {
		defer o.wg.Done()
		defer o.Release()
		defer func() {
			o.mu.Lock()
			delete(o.running, scanID)
			o.mu.Unlock()
			cancel()
		}()
		o.runScan(scanID)
	}()
}

// Cancel signals a scan's worker to stop, and reports whether it had one.
// false: the scan has no live worker (finished, never submitted, or left
// pending or running by a failed write or a restart); see SettleStuck.
func (o *Orchestrator) Cancel(scanID string) bool {
	o.mu.Lock()
	e, ok := o.running[scanID]
	o.mu.Unlock()
	if ok {
		e.cancel()
	}
	return ok
}

// Live reports whether a scan may have a live worker: it has one, or the
// scan slot is reserved and no worker has started yet (the API handler is
// between creating the scan and Submit).
func (o *Orchestrator) Live(scanID string) bool {
	if devHeldScan != nil && devHeldScan(scanID) {
		return true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.running[scanID]; ok {
		return true
	}
	return o.busy && len(o.running) == 0
}

// devHeldScan is set only by a dev build (heldscans_dev.go, the e2e's
// --test-held-scans): scans it names count as having a live worker. nil in
// a release binary.
var devHeldScan func(scanID string) bool

// StuckScanReason is why a scan left pending or running with no worker was
// marked failed (Task 119).
const StuckScanReason = "HOPS stopped working on this scan before it finished, so it is marked as failed. Start it again if you need it."

// SettleStuck marks sc failed, with StuckScanReason, when it is pending or
// running but has no live worker (a write that failed at its end, or a
// restart Start couldn't clean up), so it never stays "running" for ever
// and can be deleted. It reports whether it did. sc may have been read a
// moment ago: the write happens only if the scan is still unfinished, and
// if it finished meanwhile sc is refreshed to what it is now.
func (o *Orchestrator) SettleStuck(sc *Scan) (bool, error) {
	if sc == nil || (sc.State != StatePending && sc.State != StateRunning) || o.Live(sc.ID) {
		return false, nil
	}
	if o.idle() && o.sink != nil {
		// Nothing works on any scan: the one in the tables, if still running, has stopped too.
		if _, err := o.sink.FailUnfinished(sinkCtx(), scanfacts.FailStopped, hopstime.NowMillis()); err != nil {
			return false, err
		}
	}
	changed, err := o.store.FailIfUnfinished(sc.ID, StuckScanReason)
	if err != nil {
		return false, err
	}
	if !changed {
		// It finished (or went) between the read and now: never overwritten.
		now, err := o.store.GetScan(sc.ID)
		if err != nil {
			return false, err
		}
		*sc = *now
		return false, nil
	}
	slog.Warn("discovery: a scan with no worker was marked failed", "component", "discovery", "scan_id", sc.ID, "was", sc.State)
	sc.State, sc.ErrorMessage = StateFailed, StuckScanReason
	return true, nil
}

// scanDomain is the Your domain a network scan tries links on: the one the
// scan was started with (scans.domain_links), never the remembered value in
// the settings. "" when it has none. A recorded value HOPS can't use (only
// possible if the database was changed by hand) is said as a scan warning,
// never quietly dropped.
func (o *Orchestrator) scanDomain(scanID string, scan *Scan) string {
	domain := scan.DomainLinks
	if domain == "" {
		return ""
	}
	if err := settings.CheckDomain(domain); err != nil {
		slog.Error("discovery: the scan's domain isn't a domain", "component", "discovery", "scan_id", scanID, "error", err)
		o.addWarning(scanID, "HOPS didn't try links on your domain: this scan's domain isn't one HOPS can use. Start a new scan and type it again in Your domain. "+plainerr.LogsHaveReason+".")
		return ""
	}
	return domain
}

// runScan is the worker body. Drives one scan from StatePending through
// to a terminal state. All errors are logged + persisted as the scan's
// error_message; nothing here returns errors to the caller because the
// caller is a fire-and-forget goroutine.
func (o *Orchestrator) runScan(scanID string) {
	scan, err := o.store.GetScan(scanID)
	if err != nil {
		slog.Error("discovery: scan disappeared before worker started",
			"component", "discovery", "scan_id", scanID, "error", err)
		o.takeFilePlan(scanID) // a file check's addresses don't outlive it
		if !errors.Is(err, sql.ErrNoRows) {
			// Still there but unreadable: its page says why it never ran (L7),
			// beside the "stopped" words SettleStuck gives it.
			o.addWarning(scanID, "HOPS couldn't read this scan when it was about to start, so it didn't run. To run it again, click Edit & re-scan above (for a check of a file, click Check a file); "+plainerr.IfItKeepsHappening+".")
		}
		return
	}
	var plan *FilePlan
	if scan.Intensity == IntensityFile {
		plan = o.peekFilePlan(scanID)
	}
	if !o.startRun(scan, plan) {
		o.takeFilePlan(scanID) // a file check's addresses don't outlive it
		return
	}
	defer o.endRun(scanID)

	if scan.Intensity == IntensityFile {
		// A "From your file" check: the addresses of one file, never a range.
		ctx, maxMinutes, done := o.scanContext(scanID)
		defer done()
		o.runFileCheck(ctx, scan)
		o.finishScan(scanID, ctx, maxMinutes)
		return
	}

	hosts, err := expandTargets(scan.CIDR)
	if err != nil {
		o.finishRun(scanID, scanfacts.ScanEnd{State: StateFailed, Failure: scanfacts.FailInvalidTargets})
		if serr := o.store.SetScanState(scanID, StateFailed, "invalid targets: "+err.Error()); serr != nil {
			// The reason isn't saved as its error: said as a warning (L7).
			slog.Error("discovery: couldn't mark a scan failed", "component", "discovery", "scan_id", scanID, "error", serr)
			o.addWarning(scanID, "HOPS couldn't start this scan: its addresses aren't ones HOPS can scan ("+plainerr.Reason(err)+"). Click New scan in Settings › Discovery and type the addresses again.")
		}
		return
	}
	// This computer's gateway (usually the router) is checked first in a Light
	// or Thorough scan, even outside the range, and never twice; not in a
	// Listen only scan or one of this computer only (Task 116). Finding it
	// never fails the scan: the record says why.
	gw, hosts := o.planGateway(scanID, scan.CIDR, scan.Intensity, hosts)
	gwToCheck := gw.State == GatewayNotChecked && gw.Address != ""
	checkGateway := func(ctx context.Context, ports []int, hints *PassiveHints, dets []Detector) bool {
		gp := &gatewayProbe{}
		// Inside the range: the router ports and the scan's own; outside it,
		// the router ports only.
		hit, open := o.probeHostAs(ctx, scanID, gw.Address, gatewayPortsFor(gw.InRange, ports), hints, dets, gp)
		state := GatewayChecked
		if ctx.Err() != nil {
			if len(open) == 0 {
				return hit // stopped before it was checked: the record says so
			}
			state = GatewayStopped // stopped partway: said, with what answered so far
		} else if gp.outOfTime {
			state = GatewayOutOfTime // its own time ran out: said, with what answered
		}
		gw.State, gw.Name, gw.Answered = state, gp.name, open
		o.saveGateway(gw)
		return hit
	}

	// Build the in-scope host set for the passive prelude. mDNS / ARP
	// filtering use this as the "is this IP one we care about?" check.
	// A gateway outside the range is tried on the router's web ports only:
	// it is never in the passive prelude's list (no SNMP, no name or ARP
	// questions about it, no hints from it).
	allow := newHostAllowlist(passiveHosts(gw, hosts))

	ctx, maxMinutes, done := o.scanContext(scanID)
	defer done()

	total := len(hosts)
	o.progress(scanID, "scan", 0, total)
	if err := o.store.SetScanState(scanID, StateRunning, ""); err != nil {
		o.progressNotSaved(scanID, "scan", err)
	}
	slog.Info("discovery scan started",
		"component", "discovery", "scan_id", scanID,
		"cidr", scan.CIDR, "intensity", scan.Intensity, "hosts", total)

	// Load and compile the detector set ONCE for this scan. Load problems
	// (a skipped/broken user detector) become visible scan warnings.
	dets, detWarnings := o.registry.SpecificForScan()
	for _, w := range detWarnings {
		o.addWarning(scanID, w)
	}
	// Passive prelude — ARP + mDNS + DNS (PTR + AXFR), runs once per
	// scan regardless of intensity. Cheap and produces hostname hints
	// + (for hosts not in the active port list) standalone Results for
	// broadcast-only services. Errors are logged and ignored — passive
	// is enrichment, never a hard requirement.
	o.setPhase(scanID, "Listening for devices that announce themselves…")
	hints := o.runPassivePrelude(ctx, scanID, allow)

	// Your domain (Task 138): each named machine's link on it is tried, and
	// used only when the same app answers there. It is the scan's own,
	// typed on the New scan page (Task 140), so its results always match
	// what was typed for it. A Listen only scan has it too: its named rows
	// say they weren't tried.
	var domainLinks *domainChecker
	if domain := o.scanDomain(scanID, scan); domain != "" {
		domainLinks = newDomainChecker(domain, dets, hints.hostnames())
		o.setDomainChecker(scanID, domainLinks)
		defer o.setDomainChecker(scanID, nil)
	}

	// Track which hosts the active loop produced any result for, so we
	// can emit mDNS-derived results only for the hosts no active
	// detector noticed (HomeKit / AirPlay / Chromecast devices that
	// don't speak HTTP on a well-known port).
	activeHits := struct {
		sync.Mutex
		hosts map[string]bool
	}{hosts: make(map[string]bool)}

	// Skip the active host probe entirely for passive-only scans.
	if scan.Intensity != IntensityPassive {
		o.setPhase(scanID, "Checking "+counted.Words(total, "address", "addresses")+"…")
		// Worker pool — semaphore-bounded by the live setting.
		maxParallel := o.settings.Int(settings.KeyDiscoveryMaxParallelProbes)
		if maxParallel <= 0 {
			maxParallel = 64
		}
		sem := make(chan struct{}, maxParallel)

		// Compute the effective port set ONCE per scan:
		//   intensity-set ∪ every port from every Specific detector
		// This means user detectors (Phase 4) automatically extend the
		// scan to their declared ports — you can create a detector for
		// "my app on 8003" and the next scan probes 8003 too without
		// editing the bundled allowlist.
		ports := effectivePortsForScan(scan.Intensity, dets)

		var (
			doneMu sync.Mutex
			done   int
		)

		var wg sync.WaitGroup
		for _, host := range hosts {
			// Cooperative cancellation — bail out of the loop quickly when
			// shutdown or user-cancel fires.
			if ctx.Err() != nil {
				break
			}

			wg.Add(1)
			sem <- struct{}{}
			go func(h string) {
				defer wg.Done()
				defer func() { <-sem }()

				var gotHit bool
				if gwToCheck && h == gw.Address {
					gotHit = checkGateway(ctx, ports, hints, dets)
				} else {
					gotHit = o.probeHost(ctx, scanID, h, ports, hints, dets)
				}
				if gotHit {
					activeHits.Lock()
					activeHits.hosts[h] = true
					activeHits.Unlock()
				}

				doneMu.Lock()
				done++
				persist := done
				doneMu.Unlock()
				o.progress(scanID, "scan", persist, total)
			}(host)
		}
		wg.Wait()
	} else {
		// Passive-only: mark progress at 100 % so the UI doesn't sit
		// at 0 / N forever.
		o.progress(scanID, "scan", total, total)
	}

	// Emit mDNS-derived Results for hosts no active detector picked up.
	// For passive-only scans, activeHits is empty so every mDNS hint
	// gets emitted; for light/full, mDNS supplements without duping.
	if ctx.Err() == nil {
		for _, ip := range hints.AllIPs() {
			activeHits.Lock()
			already := activeHits.hosts[ip]
			activeHits.Unlock()
			if already {
				continue
			}
			o.emitPassiveResults(scanID, ip, hints)
		}
	}

	o.setPhase(scanID, "Finishing…")

	// Before the scan is marked finished (its page then reads every row
	// again): rows whose name turned out shared go back to their address.
	if domainLinks != nil {
		failed, added := domainLinks.revise(o.store, scanID)
		if failed > 0 {
			o.addWarning(scanID, NameLinkNotReverted(failed))
		}
		if added > 0 {
			o.addWarning(scanID, NameLinkAdded(added))
		}
		for _, msg := range unmarkedWarnings(domainLinks.unmarked) {
			o.addWarning(scanID, msg)
		}
		domainLinks.logSummary(scanID)
	}

	o.finishScan(scanID, ctx, maxMinutes)
}

// unmarkedWarnings is the scan warning for each tile's row revise couldn't
// mark as sharing its name, by the tile's name (M7).
func unmarkedWarnings(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, fmt.Sprintf("HOPS couldn't mark the tile %q as having a name another machine also has. Open that tile on your dashboard and check its link. "+plainerr.LogsHaveReason+".", n))
	}
	return out
}

// scanContext is a running scan's context: it derives from shutdownCtx so a
// server stop cancels everything in flight, has its own cancel fn the API can
// hit via Cancel(), and ends at the hard ceiling on the whole scan (GUI
// setting discovery.max_scan_minutes). done releases it.
func (o *Orchestrator) scanContext(scanID string) (ctx context.Context, maxMinutes int, done func()) {
	// Under Submit's context, so a Cancel while the scan was pending holds.
	parent := o.shutdownCtx
	o.mu.Lock()
	e, submitted := o.running[scanID]
	o.mu.Unlock()
	if submitted {
		parent = e.ctx
	}
	ctx, cancel := context.WithCancel(parent)
	maxMinutes = o.settings.Int(settings.KeyDiscoveryMaxScanMinutes)
	if maxMinutes <= 0 {
		maxMinutes = 30
	}
	ctx, cancelLimit := context.WithTimeoutCause(ctx, time.Duration(maxMinutes)*o.minute, errScanTimeLimit)

	if !submitted {
		// Run without Submit (tests): Cancel still reaches it.
		o.mu.Lock()
		o.running[scanID] = runEntry{ctx: ctx, cancel: cancel}
		o.mu.Unlock()
	}
	return ctx, maxMinutes, func() {
		if !submitted {
			o.mu.Lock()
			delete(o.running, scanID)
			o.mu.Unlock()
		}
		cancelLimit()
		cancel()
	}
}

// scanEnd is how a scan whose context is ctx ended: complete, or failed or
// cancelled, as the tables hold it (end) and as the old scan row says it
// (errMsg, until phase 3.7b).
func (o *Orchestrator) scanEnd(ctx context.Context, maxMinutes int) (end scanfacts.ScanEnd, errMsg string) {
	switch {
	case errors.Is(o.shutdownCtx.Err(), context.Canceled):
		// shutdownCtx was cancelled — the server is going down.
		return scanfacts.ScanEnd{State: StateFailed, Failure: scanfacts.FailShutdown}, "scan was interrupted by a server shutdown"
	case errors.Is(context.Cause(ctx), errScanTimeLimit):
		// Hit the maximum scan duration: stop, keep what was found, and
		// say so — a truncated scan must not read as complete.
		return scanfacts.ScanEnd{State: StateFailed, Failure: scanfacts.FailTimeLimit, TimeLimitMinutes: maxMinutes},
			fmt.Sprintf("scan stopped after reaching the %d-minute limit (Settings → Discovery); results found so far are kept but the scan is incomplete", maxMinutes)
	case errors.Is(ctx.Err(), context.Canceled):
		// per-scan ctx cancelled — admin pressed Cancel.
		return scanfacts.ScanEnd{State: StateCancelled}, ""
	}
	return scanfacts.ScanEnd{State: StateComplete}, ""
}

// finishScan writes the scan's terminal state (scanEnd).
func (o *Orchestrator) finishScan(scanID string, ctx context.Context, maxMinutes int) {
	end, errMsg := o.scanEnd(ctx, maxMinutes)
	state := end.State
	// Tried twice (a busy database). If both fail, the scan is left pending
	// or running with no worker: the API marks it failed with why the next
	// time it is read (SettleStuck), so it is never "running" for ever.
	err := o.store.SetScanState(scanID, state, errMsg)
	if err != nil {
		err = o.store.SetScanState(scanID, state, errMsg)
	}
	if err != nil {
		slog.Error("discovery: failed to set terminal scan state",
			"component", "discovery", "scan_id", scanID, "state", state, "error", err)
	}
	o.finishRun(scanID, end)
	o.clearRecent(scanID)
	slog.Info("discovery scan finished",
		"component", "discovery", "scan_id", scanID, "state", state)
}

func schemeForPort(tlsOn bool) string {
	if tlsOn {
		return "https"
	}
	return "http"
}

// effectivePortsForScan returns the union of the intensity port set
// and every port declared by every Specific detector. User detectors
// can therefore extend the scan to ports the bundled allowlist
// doesn't cover, without code changes — a Phase 4 detector for
// "my-app on 8003" automatically gets 8003 probed on every host.
func effectivePortsForScan(intensity string, detectors []Detector) []int {
	base := portsForIntensity(intensity)
	if intensity == IntensityPassive {
		return nil
	}
	seen := make(map[int]bool, len(base))
	out := make([]int, 0, len(base))
	for _, p := range base {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, d := range detectors {
		hp, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		for _, p := range hp.ports {
			if p < 1 || p > 65535 {
				continue
			}
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// newHostProbe is an empty probe of host whose HTTP fetches go through the
// SSRF-safe probe client with the per-request timeout. One fetch per (port,
// scheme, path) for this host probe: detectors sharing a path (Emby/Jellyfin
// /web/index.html, the *arr /login, …) and the icon rule reuse the first
// response, and a request in flight is shared, never asked twice.
func newHostProbe(host string, timeout time.Duration) *Probe {
	probe := &Probe{
		Host:          host,
		HTTPResponses: make(map[int]*HTTPSnapshot),
		plainHTTP:     make(map[int]bool),
		rootErr:       make(map[int]error),
		byName:        make(map[int]string),
		timeouts:      make(map[int]int),
		stopped:       make(map[int]bool),
	}
	cache := newProbeCache(func(c context.Context, port int, path string, tlsOn bool) (*HTTPSnapshot, error) {
		snap, err := httpGetProbeAs(c, host, port, path, tlsOn, probe.byName[port], timeout)
		// Counted once per request (a shared request is one), and only when
		// the request itself got no answer in time: not when the machine's
		// or the scan's time ended it. A body the deadline cut short (the
		// headers came, the rest kept trickling) counts too (Task 122): the
		// port is slow to finish its answers. A body that went quiet with no
		// length (errBodyStalled) is a finished answer, not counted. One
		// path shared by an app check (body not read for a 4xx/5xx) and the
		// fallback (body read) counts a trickling 4xx/5xx body only when the
		// fallback asked first; which asks first can depend on timing. The
		// verdict is the same either way (the status decides it).
		if c.Err() == nil && (timedOut(err) || (err == nil && snap != nil && timedOut(snap.BodyErr))) {
			probe.noteTimeout(port)
		}
		return snap, err
	}, probe.tlsFor)
	// Only ports the probe found open are ever asked (Task 118): a firewall
	// that stays silent on a closed port would otherwise hold each request
	// for the whole timeout and use up the machine's time.
	probe.HTTP = func(c context.Context, port int, path string) (*HTTPSnapshot, error) {
		if !slices.Contains(probe.OpenPorts, port) {
			return nil, fmt.Errorf("%w (port %d)", errPortNotOpen, port)
		}
		return cache.get(c, port, path, true)
	}
	// A port that stopped answering gets no new extra-path requests
	// (Task 119): what was already asked for is still shared.
	probe.extraHTTP = func(c context.Context, port int, path string) (*HTTPSnapshot, error) {
		if !slices.Contains(probe.OpenPorts, port) {
			return nil, fmt.Errorf("%w (port %d)", errPortNotOpen, port)
		}
		snap, err := cache.get(c, port, path, !probe.portStopped(port))
		if errors.Is(err, errNotAsked) {
			return nil, fmt.Errorf("%w (port %d)", errPortStopped, port)
		}
		return snap, err
	}
	return probe
}

// timedOut: err is a request's own deadline running out.
func timedOut(err error) bool {
	return err != nil && (errors.Is(err, context.DeadlineExceeded) || isTimeout(err))
}

// detectorConcurrency: how many app checks run at once on one machine
// (Task 119). Kept small for the Pi Zero tenet: with the scan's own
// parallel machines it multiplies, and each check holds at most one
// request open at a time.
const detectorConcurrency = 4

// errPortNotOpen: a request to a port the probe didn't find open, refused
// without a network call.
var errPortNotOpen = errors.New("discovery: the port isn't open, so HOPS didn't ask it")

// errPortStopped: an extra-path request to a port that stopped answering,
// refused without a network call.
var errPortStopped = errors.New("discovery: the port stopped answering, so HOPS stopped asking it")

// stopAskingAfter: after this many requests on one port get no answer at all
// in time (a 404 is an answer), the port gets no more extra-path requests in
// this probe (Task 119). A NAS that never answers paths it doesn't have
// would otherwise spend the machine's whole time on them.
const stopAskingAfter = 2

// noteTimeout counts a request on port that got no answer in time, and stops
// asking the port after stopAskingAfter of them.
func (p *Probe) noteTimeout(port int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timeouts == nil {
		p.timeouts = make(map[int]int)
	}
	p.timeouts[port]++
	if p.timeouts[port] >= stopAskingAfter {
		if p.stopped == nil {
			p.stopped = make(map[int]bool)
		}
		p.stopped[port] = true
	}
}

// portStopped: port stopped answering in this probe.
func (p *Probe) portStopped(port int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopped[port]
}

// stoppedPorts are the ports that stopped answering, in order.
func (p *Probe) stoppedPorts() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]int, 0, len(p.stopped))
	for port := range p.stopped {
		out = append(out, port)
	}
	sort.Ints(out)
	return out
}

// pathHTTP is the request for a detector's extra path or a page's icon
// (extraHTTP; HTTP on a probe without it).
func (p *Probe) pathHTTP(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
	if p.extraHTTP != nil {
		return p.extraHTTP(ctx, port, path)
	}
	return p.HTTP(ctx, port, path)
}

// addressByName is rawURL with the host's address swapped for the name its
// port answered by (byName), so the row opens the page that answered; rawURL
// unchanged otherwise.
func (p *Probe) addressByName(rawURL string, port int) string {
	name := p.byName[port]
	if name == "" || rawURL == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() != p.Host {
		return rawURL
	}
	if u.Port() == "" {
		u.Host = name
	} else {
		u.Host = net.JoinHostPort(name, u.Port())
	}
	return u.String()
}

// gatewayProbe: what probeHostAs does differently for this computer's
// gateway (Task 116).
type gatewayProbe struct {
	// name is the gateway's reverse-DNS name, asked for first over https;
	// "" asks by address only.
	name string
	// outOfTime: the gateway's own time ran out (not a whole-scan stop), so
	// not every port may have been tried or judged (Task 118).
	outOfTime bool
}

// probeHost runs the Phase 1 probe pipeline against one host: TCP-connect
// each allowlisted port, GET / on each port that answered, then run every
// detector against the resulting Probe. Returns true if any detector
// matched (used by the orchestrator to skip mDNS emission for that host).
func (o *Orchestrator) probeHost(ctx context.Context, scanID, host string, ports []int, hints *PassiveHints, dets []Detector) bool {
	hit, _ := o.probeHostAs(ctx, scanID, host, ports, hints, dets, nil)
	return hit
}

// probeHostAs is probeHost that also returns the ports that answered (open),
// in the order given; gw is non-nil for this computer's gateway, whose https
// ports are asked for by name first.
func (o *Orchestrator) probeHostAs(ctx context.Context, scanID, host string, ports []int, hints *PassiveHints, dets []Detector, gw *gatewayProbe) (bool, []int) {
	if ctx.Err() != nil {
		return false, nil
	}
	o.pushRecent(scanID, host)
	timeout := time.Duration(o.settings.Int(settings.KeyDiscoveryPerHostTimeoutSecs)) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if o.requestTimeout > 0 {
		timeout = o.requestTimeout
	}

	// Per-host total budget. The per-request timeout above bounds each
	// individual call, but a single host with many open ports + detector
	// path probes + favicon fetches can serialise into 30-60s of work.
	// Cap the whole probe pipeline at 15 × the per-request budget so a
	// slow tail (NPM, NAS) doesn't keep the active loop sitting at
	// 250/254 for two minutes.
	hostBudget := 15 * timeout
	if hostBudget < 10*time.Second {
		hostBudget = 10 * time.Second
	}
	if o.hostBudget > 0 {
		hostBudget = o.hostBudget
	}
	scanCtx := ctx // the whole scan's: only the user's Stop or its time limit ends it
	hctx, hcancel := context.WithTimeout(ctx, hostBudget)
	defer hcancel()
	ctx = hctx

	probe := newHostProbe(host, timeout)

	// Hostname enrichment: prefer mDNS-derived names (already
	// human-friendly), fall back to ARP-derived, then reverse DNS as
	// last resort because LookupAddr can be slow.
	if hints != nil {
		probe.Hostname = hints.Hostname(host)
	}
	if gw != nil && !gatewayNameUsable(probe.Hostname) {
		probe.Hostname = "" // a made-up name (systemd-resolved's "_gateway") is never shown
	}
	if gw != nil {
		// The gateway's own reverse-DNS name, asked for over https first: a
		// reverse proxy on the router may answer only by name (Task 116).
		gw.name = gatewayName(ctx, host)
		if probe.Hostname == "" {
			probe.Hostname = gw.name
		}
	}
	// The gateway's name comes only from gatewayName (never a made-up one
	// such as systemd-resolved's "_gateway").
	if probe.Hostname == "" && gw == nil {
		rctx, rcancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer rcancel()
		if names, err := reverseLookup(rctx, host); err == nil && len(names) > 0 {
			probe.Hostname = sanitiseHostname(names[0])
		}
	}

	if len(ports) == 0 {
		return false, nil
	}

	// Probe the port allowlist in parallel rather than serially: a
	// /24 of mostly-closed hosts used to be N × timeout per host
	// (worst case = ports × timeout). With this small per-host
	// semaphore that drops to ceil(ports / sem) × timeout. The
	// per-host concurrency stays modest so a /24 doesn't multiply
	// up into thousands of in-flight sockets.
	//
	// A TCP-open port is recorded regardless of HTTP outcome. Binary-
	// protocol services (Postgres, SSH, …) live on tcpOnlyPorts and
	// skip the HTTP fetch entirely; on every other port HTTP failure
	// still records the open port so detectors that match on port
	// alone can run (the HTTPResponses map just won't have an entry
	// for that port).
	type portHit struct {
		port   int
		snap   *HTTPSnapshot
		plain  bool   // TLS-expected port that only answered plain HTTP
		byName string // the gateway's name, when the page answered only by it
		err    error
	}
	const perHostPortConcurrency = 8
	portSem := make(chan struct{}, perHostPortConcurrency)
	hitsCh := make(chan portHit, len(ports))
	var pwg sync.WaitGroup
	for _, port := range ports {
		if ctx.Err() != nil {
			break
		}
		pwg.Add(1)
		portSem <- struct{}{}
		go func(p int) {
			defer pwg.Done()
			defer func() { <-portSem }()
			if !tcpConnectProbe(ctx, host, p, timeout) {
				return
			}
			// Standard TLS ports get https://; everything else is
			// http://. Apps that self-sign on non-standard ports
			// (Sonarr v4 etc.) are out of scope until Phase 4 lets
			// detectors declare a per-port protocol.
			get := func(tlsOn bool) (*HTTPSnapshot, error) {
				return httpGetProbe(ctx, host, p, "/", tlsOn, timeout)
			}
			if gw != nil && gw.name != "" && isTLSExpectedPort(p) {
				// The gateway's https: by name first, then by address. The
				// named answer is kept when it is a web page, or when the
				// address gives no answer at all.
				named, nerr := httpGetProbeAs(ctx, host, p, "/", true, gw.name, timeout)
				if nerr == nil && WebPageProblem(named) == "" {
					hitsCh <- portHit{port: p, snap: named, byName: gw.name}
					return
				}
				snap, plain, err := fetchRoot(true, get)
				switch {
				case err == nil:
					hitsCh <- portHit{port: p, snap: snap, plain: plain}
				case nerr == nil:
					hitsCh <- portHit{port: p, snap: named, byName: gw.name}
				default:
					hitsCh <- portHit{port: p, err: err}
				}
				return
			}
			snap, plain, err := fetchRoot(isTLSExpectedPort(p), get)
			if err != nil {
				// TCP open but HTTP failed — still record as open
				// so TCP-only or port-based detectors can match.
				hitsCh <- portHit{port: p, snap: nil, err: err}
				return
			}
			hitsCh <- portHit{port: p, snap: snap, plain: plain}
		}(port)
	}
	pwg.Wait()
	close(hitsCh)
	// The machine's time ran out before every port had been tried.
	portsCut := ctx.Err() != nil

	for h := range hitsCh {
		probe.OpenPorts = append(probe.OpenPorts, h.port)
		if h.snap != nil {
			probe.HTTPResponses[h.port] = h.snap
		} else if h.err != nil {
			probe.rootErr[h.port] = h.err
		}
		if h.plain {
			probe.plainHTTP[h.port] = true
		}
		if h.byName != "" {
			probe.byName[h.port] = h.byName
		}
	}
	// The open ports in the order they were given (they answer in any order).
	order := make(map[int]int, len(ports))
	for i, p := range ports {
		order[p] = i
	}
	sort.Slice(probe.OpenPorts, func(i, j int) bool { return order[probe.OpenPorts[i]] < order[probe.OpenPorts[j]] })
	open := append([]int(nil), probe.OpenPorts...)

	// noteHost: a machine that ran out of its time (not a whole-scan stop),
	// or whose ports stopped answering, is saved for the scan's warning and
	// Diagnostics (Tasks 118, 119).
	noteHost := func() {
		outOfTime := ctx.Err() != nil && scanCtx.Err() == nil
		if outOfTime {
			if gw != nil {
				gw.outOfTime = true
			}
			slog.Info("discovery: a machine ran out of time", "component", "discovery",
				"scan_id", scanID, "host", host, "budget", hostBudget.String())
		}
		o.noteSlowHost(scanID, &SlowHost{Host: host, Hostname: probe.Hostname, OutOfTime: outOfTime,
			BeforePorts: outOfTime && portsCut, StoppedPorts: probe.stoppedPorts()})
	}
	if len(probe.OpenPorts) == 0 {
		noteHost()
		return false, open
	}

	// Run the specific detectors, detectorConcurrency at a time (Task 119):
	// one after another, a machine that answers slowly, or never answers
	// paths it doesn't have, used up its whole time on them. Each one's hits
	// are kept by its place in the list, then handled in that order, so the
	// ports claimed and the order rows are saved in never depend on timing.
	hitsOf := make([][]EmittedHit, len(dets))
	detSem := make(chan struct{}, detectorConcurrency)
	var dwg sync.WaitGroup
	for i, det := range dets {
		if ctx.Err() != nil {
			break // out of time: the fallback below still judges what was fetched
		}
		detSem <- struct{}{}
		if ctx.Err() != nil {
			<-detSem
			break
		}
		dwg.Add(1)
		go func(i int, det Detector) {
			defer dwg.Done()
			defer func() { <-detSem }()
			hitsOf[i] = det.Run(ctx, probe)
		}(i, det)
	}
	dwg.Wait()

	// Track which ports a specific detector claimed, so the fallback HTTP
	// detector is suppressed on those.
	claimedPorts := make(map[int]bool)
	covered := make(map[int]bool, len(open)) // ports with a result or a Not listed line
	type specificHit struct {
		det Detector
		hit EmittedHit
	}
	var found []specificHit
	for i, hits := range hitsOf {
		for _, hit := range hits {
			claimedPorts[hit.Port] = true
			covered[hit.Port] = true
			for _, also := range hit.AlsoPorts {
				claimedPorts[also] = true
				covered[also] = true
			}
			found = append(found, specificHit{det: dets[i], hit: hit})
		}
	}

	persistHit := func(ctx context.Context, det Detector, hit EmittedHit) {
		// The page's own icon by the one favicon rule (Probe.pageIcon),
		// stashed as a data: address for the results list (and the tile Add
		// makes). Requests are shared through the probe's cache, so a port's
		// icons are fetched once however many results it gives.
		fp := hit.RawFingerprint
		if fp == nil {
			fp = map[string]interface{}{}
		}
		if icon := probe.pageIcon(ctx, hit.Port); icon != "" {
			fp["favicon_data_url"] = icon
		}

		cat := hit.Category
		if cat == "" {
			cat = CategoryOther
		}
		r := &Result{
			ID:             newID(),
			ScanID:         scanID,
			Host:           host,
			Hostname:       probe.Hostname,
			Port:           hit.Port,
			DetectorID:     det.ID(),
			Confidence:     hit.Confidence,
			Category:       cat,
			SuggestedName:  hit.SuggestedName,
			SuggestedIcon:  hit.SuggestedIcon,
			SuggestedURL:   probe.addressByName(hit.SuggestedURL, hit.Port),
			SuggestedDesc:  hit.SuggestedDesc,
			RawFingerprint: fp,
			CurateState:    CuratePending,
		}
		// Its link on Your domain, tried within the scan's own time limit
		// (scanCtx), not the machine's: a machine that used up its time
		// still has its row's link tried.
		if dc := o.domainCheckerFor(scanID); dc != nil {
			dc.apply(scanCtx, det, probe.Hostname, r)
		}
		o.saveResult(scanID, r)
	}

	// The machine ran out of its time (Task 118): never dropped silently.
	// The fallback judges only what was already fetched, so it always runs;
	// its few extra requests (a same-host redirect, the page's icon) get one
	// short deadline of their own (fctx), and each row's icon one more (saveHit).
	fctx := ctx
	if ctx.Err() != nil && scanCtx.Err() == nil {
		var fcancel context.CancelFunc
		fctx, fcancel = context.WithTimeout(scanCtx, timeout)
		defer fcancel()
	}

	// Each row's icon gets its own short deadline when the machine's time
	// has gone, so the first rows' icons can't use up the later rows' time.
	saveHit := func(det Detector, hit EmittedHit) {
		if ctx.Err() == nil || scanCtx.Err() != nil {
			persistHit(ctx, det, hit)
			return
		}
		ictx, icancel := context.WithTimeout(scanCtx, timeout)
		defer icancel()
		persistHit(ictx, det, hit)
	}
	anyEmit := len(found) > 0
	for _, f := range found {
		saveHit(f.det, f.hit)
	}

	// A whole-scan stop (the user's Stop, or the scan's time limit) ends
	// here: the scan says so itself (scanEnd).
	if scanCtx.Err() != nil {
		noteHost()
		return anyEmit, open
	}
	defer noteHost()
	leave := func(port int, rawURL, reason string) {
		covered[port] = true
		o.leaveOut(scanID, &LeftOut{ScanID: scanID, Host: host, Hostname: probe.Hostname, Port: port, URL: probe.addressByName(rawURL, port), Reason: reason})
	}

	for _, det := range o.registry.Fallback() {
		for _, hit := range det.Run(fctx, probe) {
			if claimedPorts[hit.Port] {
				continue // a specific detector already covered this port
			}
			if hit.LeftOut != "" {
				reason := hit.LeftOut
				if ctx.Err() != nil && tookTooLong(reason) {
					reason = leftOutHostOutOfTime
				}
				leave(hit.Port, hit.SuggestedURL, reason)
				continue
			}
			covered[hit.Port] = true
			saveHit(det, hit)
			anyEmit = true
		}
	}
	// Every open port ends with a result or a Not listed line.
	for _, port := range open {
		if !covered[port] {
			why := leftOutUnjudged
			if ctx.Err() != nil {
				why = leftOutHostOutOfTime
			}
			leave(port, constructURL(schemeForPort(probe.tlsFor(port)), host, port), why)
		}
	}
	return anyEmit, open
}

// The two passive sources that multicast onto the LAN, as variables so the tests (and a dev
// build's --no-lan-multicast) can keep a test run off the real network.
var (
	browseMDNS = browseMDNSForHosts
	browseSSDP = browseSSDPForHosts
)

// snmpSweep is the prelude's SNMP sweep; a variable so a test can see which
// addresses it is given.
var snmpSweep = snmpProbeHosts

// runPassivePrelude collects passive-discovery hints scoped to the
// scan's target set. Each source is best-effort — a failure becomes a
// scan warning (shown on the Discovery page) and the other sources continue. Returns a non-nil PassiveHints even
// on total failure (so callers can iterate without nil checks).
func (o *Orchestrator) runPassivePrelude(ctx context.Context, scanID string, allow hostAllowlist) *PassiveHints {
	hints := newPassiveHints()

	// ARP — cheap, no network I/O, no goroutine needed.
	o.collectARP(scanID, allow, hints)

	// mDNS — UDP multicast, ~3 sec listen window. Runs in its own
	// short-context to bound the prelude even if the parent context is
	// huge.
	mctx, mcancel := context.WithTimeout(ctx, mdnsListenWindow+500*time.Millisecond)
	defer mcancel()
	entries, err := browseMDNS(mctx, allow)
	if err != nil {
		slog.Warn("discovery: mDNS browse failed",
			"component", "discovery", "error", err)
		msg := "Devices that announce themselves (Apple TV, AirPlay, printers) may be missing: HOPS couldn't listen for them here (" + plainerr.Reason(err) + ")."
		// Only some questions couldn't be sent (Task 161, L5): said as that.
		var partial *partialSendError
		if errors.As(err, &partial) {
			msg = "Some devices that announce themselves (Apple TV, AirPlay, printers) may be missing: HOPS couldn't send " +
				counted.Text(partial.unsent) + " of its " + counted.Words(partial.total, "question", "questions") + " for them (" + plainerr.Reason(partial.err) + ")."
		}
		o.addWarning(scanID, msg)
	}
	// Whatever arrived before a failure is still real.
	for _, e := range entries {
		if e.Host != "" && e.Instance != "" {
			hints.putHostname(e.Host, e.Instance)
		}
		if e.Host != "" {
			hints.putMDNS(e.Host, e)
		}
	}

	// DNS — PTR sweep + opportunistic AXFR. Both enrichment-only;
	// never emit Results. Bounded by a 4s child ctx so a stalled DNS
	// server can't drag out the prelude.
	dctx, dcancel := context.WithTimeout(ctx, 4*time.Second)
	namesWarning, dnsWarnings := enrichDNSForHosts(dctx, allow, hints)
	if namesWarning != "" {
		o.addWarningKind(scanID, WarningKindNamesMissing, namesWarning)
	}
	for _, w := range dnsWarnings {
		o.addWarning(scanID, w)
	}
	dcancel()

	// SSDP / UPnP — multicast M-SEARCH plus a follow-up XML fetch
	// per responder. Catches smart TVs, Roku, Sonos, IGD routers,
	// UPnP media servers — devices that don't speak HTTP on a well-
	// known port and would otherwise be invisible to the active loop.
	// Bounded by a 6s child ctx (listen window + fetch round-trips).
	sctx, scancel := context.WithTimeout(ctx, ssdpListenWindow+3*time.Second)
	devs, err := browseSSDP(sctx, allow)
	var capped *ssdpCapError
	if errors.As(err, &capped) {
		// More answered than HOPS asks about (Task 161, L5), said with any other failure (N1).
		o.addWarning(scanID, fmt.Sprintf("Some smart TVs and media players may be missing: more than %d devices answered, and HOPS asks only the first %d what they are.", ssdpMaxFetches, ssdpMaxFetches))
		err = capped.err
	}
	if err != nil {
		slog.Warn("discovery: SSDP browse failed",
			"component", "discovery", "error", err)
		o.addWarning(scanID, "Smart TVs and media players may be missing: HOPS couldn't ask for them here ("+plainerr.Reason(err)+").")
	}
	for _, d := range devs {
		hints.putSSDP(d.Host, d)
	}
	scancel()

	// SNMP v2c with "public" — best-effort sweep of every target IP.
	// Catches printers, managed switches, UPS units, server BMCs that
	// don't speak HTTP. Hosts with SNMP off or a non-default community
	// return nothing (a real answer); hosts the sweep never reached and
	// local send errors are reported as a warning. Bounded by snmpPerHostTimeout per host,
	// capped by an outer 8s budget across the whole sweep.
	snctx, sncancel := context.WithTimeout(ctx, 8*time.Second)
	allowedIPs := make([]string, 0, len(allow))
	for ip := range allow {
		allowedIPs = append(allowedIPs, ip)
	}
	snmpResults, err := snmpSweep(snctx, allowedIPs)
	if err != nil {
		slog.Warn("discovery: SNMP sweep incomplete", "component", "discovery", "error", err)
		o.addWarning(scanID, "Printers, switches and UPSes may be missing: HOPS couldn't ask all of them ("+plainerr.Reason(err)+").")
	}
	for _, r := range snmpResults {
		hints.putSNMP(r.Host, r)
	}
	sncancel()

	slog.Info("discovery passive prelude complete",
		"component", "discovery",
		"target_hosts", len(allow),
		"discovered_hosts", len(hints.AllIPs()))
	return hints
}

// collectARP reads the ARP table into hints. A system without one, or a
// table that can't be read, becomes a scan notice: the scan still runs, but
// the admin is told devices that answer only to ARP may be missed.
func (o *Orchestrator) collectARP(scanID string, allow hostAllowlist, hints *PassiveHints) {
	entries, err := readARPTableForHosts(allow)
	switch {
	case errors.Is(err, errARPUnavailable):
		o.addWarning(scanID, "Some devices may be missing: this system doesn't let HOPS see which devices this computer has talked to recently.")
		return
	case err != nil:
		slog.Warn("discovery: ARP table read failed", "component", "discovery", "error", err)
		o.addWarning(scanID, "Some devices may be missing: HOPS couldn't read which devices this computer has talked to recently ("+plainerr.Reason(err)+").")
		return
	}
	for _, e := range entries {
		if e.MAC != "" {
			hints.putHostname(e.IP, "")
		}
	}
}

// hostAllowlist is the set of IPs (dotted-quad strings) that belong to
// a scan's target set. Built from expandTargets output and used by
// passive-discovery sources that need an "is this IP in scope?" check.
type hostAllowlist map[string]struct{}

func (a hostAllowlist) contains(ip string) bool {
	_, ok := a[ip]
	return ok
}

func newHostAllowlist(hosts []string) hostAllowlist {
	m := make(hostAllowlist, len(hosts))
	for _, h := range hosts {
		m[h] = struct{}{}
	}
	return m
}

// emitPassiveResults turns the mDNS + SSDP instances for one host into
// ScanResult rows. Called only for hosts the active probe didn't pick
// up, so this is purely additive. Each service instance becomes one
// result; if multiple instances share a host, multiple results emit
// (admin curates).
func (o *Orchestrator) emitPassiveResults(scanID, host string, hints *PassiveHints) {
	hostname := hints.Hostname(host)

	for _, inst := range hints.MDNSFor(host) {
		name, icon, desc, url := mdnsSuggest(host, hostname, inst)
		r := &Result{
			ID:            NewID(),
			ScanID:        scanID,
			Host:          host,
			Hostname:      hostname,
			Port:          inst.Port,
			DetectorID:    "passive/mdns",
			Confidence:    ConfidenceMedium,
			Category:      categoryForMDNSService(inst.Service),
			SuggestedName: name,
			SuggestedIcon: icon,
			SuggestedURL:  url,
			SuggestedDesc: desc,
			RawFingerprint: map[string]interface{}{
				"source":   "mdns",
				"service":  inst.Service,
				"target":   inst.Target,
				"instance": inst.Instance,
			},
			CurateState: CuratePending,
		}
		if dc := o.domainCheckerFor(scanID); dc != nil {
			dc.notTried(hostname, r) // no detector named it: said, never silent
		}
		o.saveResult(scanID, r)
	}

	if snmp, ok := hints.SNMPFor(host); ok {
		name, icon, cat, desc := snmpSuggest(snmp)
		r := &Result{
			ID:            NewID(),
			ScanID:        scanID,
			Host:          host,
			Hostname:      hostname,
			Port:          0,
			DetectorID:    "passive/snmp",
			Confidence:    ConfidenceMedium,
			Category:      cat,
			SuggestedName: name,
			SuggestedIcon: icon,
			SuggestedURL:  "http://" + host,
			SuggestedDesc: desc,
			RawFingerprint: map[string]interface{}{
				"source":      "snmp",
				"sysDescr":    snmp.SysDescr,
				"sysName":     snmp.SysName,
				"sysLocation": snmp.SysLocation,
			},
			CurateState: CuratePending,
		}
		if dc := o.domainCheckerFor(scanID); dc != nil {
			dc.notTried(hostname, r) // no detector named it: said, never silent
		}
		o.saveResult(scanID, r)
	}

	for _, dev := range hints.SSDPFor(host) {
		name, icon, cat, desc := ssdpSuggest(dev)
		// SSDP devices rarely have a browser-clickable URL — the
		// LOCATION points at the description XML, not the user UI.
		// Fall back to http://<ip>/ so the admin can edit it.
		url := "http://" + host
		r := &Result{
			ID:            NewID(),
			ScanID:        scanID,
			Host:          host,
			Hostname:      hostname,
			Port:          0,
			DetectorID:    "passive/ssdp",
			Confidence:    ConfidenceMedium,
			Category:      cat,
			SuggestedName: name,
			SuggestedIcon: icon,
			SuggestedURL:  url,
			SuggestedDesc: desc,
			RawFingerprint: map[string]interface{}{
				"source":       "ssdp",
				"deviceType":   dev.DeviceType,
				"manufacturer": dev.Manufacturer,
				"modelName":    dev.ModelName,
				"location":     dev.Location,
				"server":       dev.Server,
			},
			CurateState: CuratePending,
		}
		if dc := o.domainCheckerFor(scanID); dc != nil {
			dc.notTried(hostname, r) // no detector named it: said, never silent
		}
		o.saveResult(scanID, r)
	}
}

// mdnsSuggest picks a sensible tile name / icon / URL from one mDNS
// service instance. Falls back to generic strings when we don't have a
// specific mapping; the curate UI lets the admin edit either.
func mdnsSuggest(host, hostname string, inst mdnsInstance) (name, icon, desc, url string) {
	name = inst.Instance
	if name == "" {
		if hostname != "" {
			name = hostname
		} else {
			name = host
		}
	}
	desc = "mDNS: " + inst.Service
	switch inst.Service {
	case "_http._tcp.local.", "_https._tcp.local.":
		scheme := "http"
		if strings.HasPrefix(inst.Service, "_https") {
			scheme = "https"
		}
		port := inst.Port
		if port == 0 {
			port = 80
		}
		url = constructURL(scheme, host, port)
		icon = "mdi:web"
	case "_googlecast._tcp.local.":
		icon = "mdi:cast"
		url = constructURL("http", host, inst.Port)
	case "_airplay._tcp.local.", "_raop._tcp.local.":
		icon = "mdi:cast-variant"
		url = constructURL("http", host, inst.Port)
	case "_homeassistant._tcp.local.":
		icon = "home-assistant"
		url = constructURL("http", host, inst.Port)
	case "_plex._tcp.local.":
		icon = "plex"
		url = constructURL("http", host, 32400)
	case "_smb._tcp.local.":
		icon = "mdi:nas"
		url = "smb://" + host + "/"
	case "_ssh._tcp.local.":
		icon = "mdi:ssh"
		url = "ssh://" + host
	case "_printer._tcp.local.", "_ipp._tcp.local.":
		icon = "mdi:printer"
		url = constructURL("http", host, inst.Port)
	case "_hap._tcp.local.":
		icon = "mdi:home-automation"
		// HomeKit accessories don't have a web UI; URL is nominal.
		url = "http://" + host
	default:
		icon = "mdi:lan-pending"
		url = constructURL("http", host, inst.Port)
	}
	return
}

func constructURL(scheme, host string, port int) string {
	if port <= 0 || (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		return scheme + "://" + host
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

// errScanTimeLimit is the cancellation cause when a scan runs past
// discovery.max_scan_minutes.
var errScanTimeLimit = errors.New("discovery: maximum scan duration reached")

// maxScanHosts caps the total number of distinct hosts a single scan
// can expand to. /16 = 65,536; bigger than that and the scan runs for
// hours, the UI feels stuck, and the admin probably typed something
// wrong.
const maxScanHosts = 65536

// expandTargets parses the targets field of a scan and returns the
// deduplicated, capped list of IPv4 host addresses to probe. The input
// is a comma-separated string where each target is one of:
//
//	CIDR      192.168.1.0/24
//	range     192.168.1.10-192.168.1.50    (full IP pairs)
//	range     192.168.1.10-50               (short form: end is an octet)
//	single    192.168.1.5
//
// Any piece may be prefixed with `!` or `NOT ` (case-insensitive) to
// EXCLUDE it from the include set. All pieces are AND-combined:
//
//	172.16.0.0/24, !172.16.0.8-12, 172.16.25.25
//	    ↓
//	(every host in /24) ∪ {172.16.25.25} ∖ (172.16.0.8 .. 172.16.0.12)
//
// At least one include is required — a list of only excludes is an
// error. Whitespace around commas and within targets is trimmed.
// Overlapping targets are deduplicated. Network/broadcast addresses
// of /30+ CIDRs are excluded in line with usual scan-tool behaviour.
// Twin of the New scan page's count (frontend/src/lib/settings/discoveryTargets.ts);
// shared cases: backend/internal/discovery/testdata/target_count_cases.json.
func expandTargets(input string) ([]string, error) {
	includes := make(map[string]struct{})
	excludes := make(map[string]struct{})
	var ordered []string // preserves include insertion order for deterministic scans

	for _, raw := range strings.Split(input, ",") {
		piece := strings.TrimSpace(raw)
		if piece == "" {
			continue
		}
		exclude, rest := stripExcludePrefix(piece)
		if rest == "" {
			return nil, fmt.Errorf("target %q is empty after stripping exclusion prefix", piece)
		}
		hosts, err := expandOneTarget(rest)
		if err != nil {
			return nil, fmt.Errorf("target %q: %w", piece, err)
		}
		dest := includes
		if exclude {
			dest = excludes
		}
		for _, h := range hosts {
			if _, dup := dest[h]; dup {
				continue
			}
			dest[h] = struct{}{}
			if !exclude {
				ordered = append(ordered, h)
				if len(ordered) > maxScanHosts {
					return nil, fmt.Errorf("targets expand to more than %d hosts (raise the cap or narrow the input)", maxScanHosts)
				}
			}
		}
	}
	if len(includes) == 0 {
		return nil, fmt.Errorf("no include targets supplied (at least one target without a ! / NOT prefix is required)")
	}

	// Subtract excludes from includes, preserving order.
	out := make([]string, 0, len(ordered))
	for _, h := range ordered {
		if _, dropped := excludes[h]; dropped {
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("after applying exclusions, no hosts remain to scan")
	}
	// SSRF policy (internal/netguard): a scan never probes link-local /
	// cloud-metadata, multicast, broadcast, reserved or unspecified
	// addresses. Refuse rather than silently drop, naming the address so
	// the admin can narrow the range or exclude it with "!".
	for _, h := range out {
		if a, ok := netguard.ParseIP(h); !ok || netguard.Blocked(a) {
			return nil, fmt.Errorf("targets include %s, which is never scanned (link-local, cloud metadata, multicast, broadcast, reserved or unspecified) — narrow the range or exclude it with !%s", h, h)
		}
	}
	return out, nil
}

// ValidateTargets reports whether a scan's targets string would expand to
// a legal host list. It runs the same expansion the worker does, so the
// API refuses (400) exactly what a scan would refuse.
func ValidateTargets(input string) error {
	_, err := expandTargets(input)
	return err
}

// stripExcludePrefix peels a leading `!`, `NOT `, or `not ` off a
// target piece and returns (true, restOfString) for excludes, or
// (false, piece) for plain include pieces. The `NOT` form requires a
// space separator so it isn't confused with a hostname literally
// starting with "not" (unlikely for IPv4 targets but defensive).
func stripExcludePrefix(s string) (exclude bool, rest string) {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "!") {
		return true, strings.TrimSpace(strings.TrimPrefix(trimmed, "!"))
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "not ") {
		return true, strings.TrimSpace(trimmed[len("not "):])
	}
	return false, trimmed
}

func expandOneTarget(s string) ([]string, error) {
	switch {
	case strings.Contains(s, "/"):
		return expandCIDR(s)
	case strings.Contains(s, "-"):
		return expandRange(s)
	default:
		return expandSingleIP(s)
	}
}

// expandCIDR returns the list of usable IPv4 host addresses in the given
// CIDR. Network and broadcast addresses are excluded for prefixes /30 and
// larger; for /31 and /32 every address is included.
func expandCIDR(cidr string) ([]string, error) {
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, err
	}
	if ipnet.IP.To4() == nil {
		return nil, fmt.Errorf("only IPv4 CIDRs are supported in this release")
	}

	ones, bits := ipnet.Mask.Size()
	hostBits := bits - ones
	if hostBits > 16 {
		return nil, fmt.Errorf("CIDR too large (max /16, got /%d)", ones)
	}

	start := ipToUint32(ipnet.IP)
	count := uint32(1) << hostBits

	includeAll := ones >= 31
	first := uint32(0)
	last := count
	if !includeAll {
		first = 1
		last = count - 1
	}

	out := make([]string, 0, last-first)
	for i := first; i < last; i++ {
		out = append(out, uint32ToIP(start+i).String())
	}
	return out, nil
}

// expandRange parses "start-end" where end is either a full IP or just
// the last octet (shorthand: "172.16.0.1-50" = "172.16.0.1-172.16.0.50").
// Caps the range at maxScanHosts addresses to refuse pathological input
// before the orchestrator wastes work on it.
func expandRange(s string) ([]string, error) {
	parts := strings.SplitN(s, "-", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("range needs start-end format")
	}
	start := net.ParseIP(strings.TrimSpace(parts[0]))
	if start == nil || start.To4() == nil {
		return nil, fmt.Errorf("invalid start IP")
	}
	startV4 := start.To4()

	endStr := strings.TrimSpace(parts[1])
	var endV4 net.IP
	if strings.Contains(endStr, ".") {
		end := net.ParseIP(endStr)
		if end == nil || end.To4() == nil {
			return nil, fmt.Errorf("invalid end IP")
		}
		endV4 = end.To4()
	} else {
		n, err := strconv.Atoi(endStr)
		if err != nil || n < 0 || n > 255 {
			return nil, fmt.Errorf("invalid end octet %q (must be 0-255)", endStr)
		}
		endV4 = net.IPv4(startV4[0], startV4[1], startV4[2], byte(n)).To4()
	}

	startU := ipToUint32(startV4)
	endU := ipToUint32(endV4)
	if endU < startU {
		return nil, fmt.Errorf("range end is before start")
	}
	if endU-startU+1 > maxScanHosts {
		return nil, fmt.Errorf("range covers more than %d addresses", maxScanHosts)
	}
	out := make([]string, 0, endU-startU+1)
	for u := startU; u <= endU; u++ {
		out = append(out, uint32ToIP(u).String())
	}
	return out, nil
}

// expandSingleIP returns a single-host list for a bare IPv4 input. Used
// for "scan exactly this address" entries in the target list.
func expandSingleIP(s string) ([]string, error) {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil || ip.To4() == nil {
		return nil, fmt.Errorf("invalid IPv4 address")
	}
	return []string{ip.To4().String()}, nil
}

func ipToUint32(ip net.IP) uint32 {
	ip = ip.To4()
	return uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
}

func uint32ToIP(n uint32) net.IP {
	return net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n)) // #nosec G115 -- value bounded by construction or masked/shifted to one byte (parsing/encoding), no overflow possible
}

// newID returns a 16-hex-character random identifier. Not a UUID — just
// enough entropy that collisions are astronomically unlikely for our
// per-server scale.
func newID() string {
	return NewID()
}

// NewID is the exported variant of newID — the API package calls it to
// generate scan IDs before persisting them so the response includes the
// new ID without a round-trip.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NameLinkNotReverted is the warning for n results whose link by name HOPS couldn't change back to the address: the one
// wording, here and in the store's stored warning (review 3.6c list r5, R5-5a: right at 1 too).
func NameLinkNotReverted(n int) string {
	if n == 1 {
		return "1 result still uses its link by name, although another machine has the same name: HOPS couldn't change it " +
			"back to the address. Change it in the Tile address box. " + plainerr.LogsHaveReason + "."
	}
	return counted.Text(n) + " results still use their link by name, although another machine has the same name: HOPS " +
		"couldn't change them back to the address. Change them in the Tile address box. " + plainerr.LogsHaveReason + "."
}

// NameLinkAdded is the warning for n results already added as a tile with a link by name another machine also has.
func NameLinkAdded(n int) string {
	if n == 1 {
		return "1 result was already added as a tile with a link by name that another machine also has. Check that tile's " +
			"link on your dashboard."
	}
	return counted.Text(n) + " results were already added as tiles with a link by name that another machine also has. " +
		"Check the link of those tiles on your dashboard."
}
