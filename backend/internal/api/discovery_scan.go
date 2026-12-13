package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// /api/discovery/scan is the latest scan, from the tables (plan phase 3.7b): HOPS keeps one scan, so the route has
// no scan id. Its answers are the store's own types (the wire, generated into the browser's wire.ts).

// storeDetail is a store failure's technical detail, for HOPS's log (the words the admin sees say what to do).
func storeDetail(err error) string {
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return d.Detail()
	}
	return err.Error()
}

// handleDiscoveryScan dispatches /api/discovery/scan by method.
func (r *Router) handleDiscoveryScan(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleGetLatestScan(w, req)
	case http.MethodPost:
		r.handleStartScan(w, req)
	case http.MethodDelete:
		r.handleClearScan(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleScanFile: /api/discovery/scan/file, POST only (handleStartFileCheck).
func (r *Router) handleScanFile(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.handleStartFileCheck(w, req)
}

// fileCheckNotReadBackText: the check started, but reading it back for the answer failed.
const fileCheckNotReadBackText = "HOPS is checking the addresses in your file, but couldn't load the check to show it " +
	"here. Open Settings › Discovery to see it; " + plainerr.IfItKeepsHappening + "."

// handleStartFileCheck: POST /api/discovery/scan/file, the file's text (raw, at most the Largest import file setting), answers
// store.FileCheckAnswer. A file with addresses starts a check of them, and only them, by its run (StartFileCheck,
// synchronously: the previous scan is gone before the answer, 201). A file with none starts nothing (200, the words
// saying why). Refused while a scan or check runs (the one slot; 409, saying which); a start that fails is
// refused in the engine's words (500: the last scan still there, or the check didn't start). The file's text is
// never kept: only the addresses, in memory for the check.
func (r *Router) handleStartFileCheck(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: a file check was started on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't check the addresses in your file"), http.StatusInternalServerError)
		return
	}
	ex, done, ok := r.readUploadedFile(w, req)
	if !ok {
		return
	}
	defer done()
	answer := store.FileCheckAnswer{Upload: uploadFacts(ex)}
	// A favourites file whose favourites are none of them websites (only bookmarklets, say) has nothing to open,
	// but a check still lists each one with why (phase 3.7c d2); so does a proxy's file whose sites are all turned
	// off (d6).
	if len(ex.Addresses) == 0 && len(ex.Favourites) == 0 && len(ex.TurnedOff) == 0 {
		answer.Messages = append([]string{fileSitesNoneFoundText}, jsonUnreadWords(ex)...)
		writeJSON(w, answer)
		return
	}
	plan := discovery.PlanFromExtracted(ex)
	plan.Upload = answer.Upload
	if _, err := r.discoveryOrch.StartFileCheck(plan); err != nil {
		var startErr *discovery.StartError
		switch {
		case errors.Is(err, discovery.ErrScanBusy):
			// Nothing is kept: the file is checked only when given again.
			writeJSONError(w, r.fileCheckBusyWords(req), http.StatusConflict)
		case errors.Is(err, discovery.ErrOwnNetworks):
			writeJSONError(w, discovery.OwnNetworksText, http.StatusInternalServerError) // the engine logged its cause
		case errors.As(err, &startErr):
			writeJSONError(w, startErr.Words(), http.StatusInternalServerError) // the engine logged its cause
		default:
			slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
			writeJSONError(w, discovery.StartFileFailedAnswerText, http.StatusInternalServerError)
		}
		return
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil || scan == nil {
		slog.Error("discovery: a file check started but couldn't be read back", "component", "discovery", "error", err)
		answer.Messages = []string{fileCheckNotReadBackText}
	} else {
		r.markHeldInScan(scan)
		answer.Scan = scan
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}

// fileCheckBusyWords says what is running when a file can't be checked: another file's check, or a network scan,
// from the latest scan in the tables; nothing running there (busy for a moment); if HOPS can't tell, it says so
// without guessing.
func (r *Router) fileCheckBusyWords(req *http.Request) string {
	switch r.runningJob(req) {
	case jobCheck:
		return fileSitesBusyFileCheck
	case jobScan:
		return fileSitesBusyScan
	case jobNone:
		return discoveryBusyFileText
	}
	return fileSitesBusyUnknown
}

// The nouns of the latest scan: a network scan, or a file check; and what runningJob says when none is running in
// the tables (jobNone), or when it couldn't read them (jobUnknown).
const (
	jobScan    = "scan"
	jobCheck   = "check"
	jobNone    = ""
	jobUnknown = "unknown"
)

// discoveryBusyText, discoveryBusyFileText: the scan slot is held with nothing running in the tables: a scan just
// starting, Clear, or a Discovery category being deleted, each over in a moment.
const (
	discoveryBusyText     = "HOPS is busy with Discovery for a moment. Try again."
	discoveryBusyFileText = "HOPS is busy with Discovery for a moment. Click Check file again."
)

// jobOf is the latest scan's noun.
func jobOf(scan *store.LatestScan) string {
	if scan.Source == "file" {
		return jobCheck
	}
	return jobScan
}

// runningJob is the noun of the scan the tables say is running (jobScan, or jobCheck for a file check); jobNone
// when none is running there (the scan slot is held by a scan not in the tables yet, Clear or a category delete);
// jobUnknown when HOPS can't tell (the read failed).
func (r *Router) runningJob(req *http.Request) string {
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	switch {
	case err != nil:
		slog.Error("discovery: couldn't tell which scan is running", "component", "discovery", "detail", storeDetail(err))
		return jobUnknown
	case scan == nil || scan.State != discovery.StateRunning:
		return jobNone // the slot is held, but not by the latest scan
	}
	return jobOf(scan)
}

// startScanBody is what POST /api/discovery/scan takes: the New scan form. Ranges: the addresses and ranges to
// scan; Intensity: passive, light (the default) or full; Domain: Your domain, to try each named machine's link on
// ("" for none).
type startScanBody struct {
	Ranges    string `json:"ranges"`
	Intensity string `json:"intensity"`
	Domain    string `json:"domain"`
}

// The words of starting a scan (plain words, R4; what to do and where, R5).
const (
	scanBusyScan      = "A scan is already running. Wait for it to finish, or click Cancel scan on Settings › Discovery, then start yours."
	scanBusyFileCheck = "HOPS is checking the addresses in a file. Wait for that check to finish, or click Cancel check on " +
		"Settings › Discovery, then start your scan."
	scanBusyUnknown = "Another scan or check is running. Wait for it to finish, then start your scan."
	// scanNotReadBackText: the scan started, but reading it back for the answer failed.
	scanNotReadBackText = "HOPS is scanning, but couldn't load the scan to show it here. Open Settings › Discovery to see " +
		"it; " + plainerr.IfItKeepsHappening + "."
	// noRangesText, unknownIntensityText: the New scan form's range left empty, or a thoroughness HOPS doesn't have.
	noRangesText         = "Add at least one address to scan."
	unknownIntensityText = "Choose how thorough the scan is: Listen only, Light or Thorough."
	// domainNotRememberedText: the scan runs with its domain, which couldn't be kept for the next New scan form.
	domainNotRememberedText = "The scan started, but HOPS couldn't remember its domain for your next scan, so type it " +
		"again next time. " + plainerr.LogsHaveReason + "."
)

// scanNoTablesWords: a request for the latest scan (lead: what couldn't be done, "Couldn't start the scan") on a
// router without its tables or its scan engine, which no running HOPS is (a fault in HOPS).
func scanNoTablesWords(lead string) string {
	return lead + ": " + plainerr.FaultInHOPS + ": please report it in " + plainerr.ReportWhere + ". " +
		plainerr.LogsHaveReason + "."
}

// handleStartScan: POST /api/discovery/scan, startScanBody, answers store.ScanStartAnswer (201). The scan is
// started by its run (StartScan), synchronously: the previous scan is gone and this one is running in the tables
// before the answer (M1). Refused, with nothing changed: a field HOPS can't scan (400; a bad domain under its own
// field), while another scan or check runs (409, saying which). A start that fails is refused in the engine's
// words (500: the last scan still there, or the scan didn't start). The domain is remembered for the next New
// scan form (cleared when empty); if it can't be, the scan still runs and the answer says so. It makes no backup
// first (owner, 2026-12-11, D1 "a").
func (r *Router) handleStartScan(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: a scan was started on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't start the scan"), http.StatusInternalServerError)
		return
	}
	var body startScanBody
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	ranges := strings.TrimSpace(body.Ranges)
	if ranges == "" {
		writeJSONError(w, noRangesText, http.StatusBadRequest)
		return
	}
	if err := validateTargets(ranges); err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	intensity := body.Intensity
	if intensity == "" {
		intensity = discovery.IntensityLight
	}
	switch intensity {
	case discovery.IntensityPassive, discovery.IntensityLight, discovery.IntensityFull:
	default:
		writeJSONError(w, unknownIntensityText, http.StatusBadRequest)
		return
	}
	domain := settings.NormaliseDomain(body.Domain)
	if err := settings.CheckDomain(domain); err != nil {
		writeFieldError(w, "domain", err.Error())
		return
	}
	if _, err := r.discoveryOrch.StartScan(discovery.ScanParams{Ranges: ranges, Intensity: intensity, Domain: domain}); err != nil {
		var startErr *discovery.StartError
		switch {
		case errors.Is(err, discovery.ErrScanBusy):
			writeJSONError(w, r.scanBusyWords(req), http.StatusConflict)
		case errors.As(err, &startErr):
			writeJSONError(w, startErr.Words(), http.StatusInternalServerError) // the engine logged its cause
		default:
			slog.Error("discovery: couldn't start a scan", "component", "discovery", "error", err)
			writeJSONError(w, discovery.StartFailedAnswerText, http.StatusInternalServerError)
		}
		return
	}
	var answer store.ScanStartAnswer
	// Remembered for the next New scan form (cleared when empty): only a memory, the scan runs with its own.
	if _, err := r.settings.Set(req.Context(), settings.KeyDiscoveryDomain, domain); err != nil {
		slog.Error("discovery: couldn't remember the scan's domain", "component", "discovery", "error", err)
		answer.DomainNotRemembered = domainNotRememberedText
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil || scan == nil {
		slog.Error("discovery: a scan started but couldn't be read back", "component", "discovery", "error", err)
		answer.Messages = []string{scanNotReadBackText}
	} else {
		r.markHeldInScan(scan)
		answer.Scan = scan
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}

// scanBusyWords says what is running when a scan can't be started: a network scan, or a file check, from the
// latest scan in the tables; nothing running there (busy for a moment); if HOPS can't tell, it says so without
// guessing.
func (r *Router) scanBusyWords(req *http.Request) string {
	switch r.runningJob(req) {
	case jobScan:
		return scanBusyScan
	case jobCheck:
		return scanBusyFileCheck
	case jobNone:
		return discoveryBusyText
	}
	return scanBusyUnknown
}

// The words of Cancel (plain words, R4).
const (
	noScanToCancelText = "No scan is running, so there was nothing to cancel."
	// cancelUncheckedText: HOPS couldn't read the latest scan, so it doesn't know what to cancel.
	cancelUncheckedText = "HOPS couldn't check whether the scan is still running, so nothing was cancelled. Reload the " +
		"page; " + plainerr.IfItKeepsHappening + "."
)

// cancelFinishedWords: the scan (or check) had already ended.
func cancelFinishedWords(job string) string {
	return "This " + job + " had already finished, so there was nothing to cancel."
}

// cancelStoppedWords: nothing was working on the scan (or check), so it is now marked as failed.
func cancelStoppedWords(job string) string {
	next := "If you need it, " + discovery.NewScanHow + " to scan again."
	if job == jobCheck {
		next = "Give HOPS the file again on Settings › Discovery › Sites from a file if you need it checked."
	}
	return "HOPS had already stopped working on this " + job + ", so it is marked as failed. " + next
}

// cancelStartingWords: the scan (or check) holds the slot, but its work hasn't begun yet.
func cancelStartingWords(job string) string {
	return "This " + job + " is just starting. Click Cancel again in a moment."
}

// handleScanCancel: POST /api/discovery/scan/cancel, answers store.ScanCancelAnswer: what really happened, so the
// page never says "cancelled" when nothing was (Task 119). The latest scan, running: HOPS stops it ("cancelling":
// its worker writes how it ended); left running with nothing working on it, it is marked as failed ("stopped",
// SettleTables); already ended: "finished". No scan: 404. It makes no backup first (D1 "a").
func (r *Router) handleScanCancel(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: a scan was cancelled on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't cancel the scan"), http.StatusInternalServerError)
		return
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil {
		slog.Error("discovery: couldn't read the latest scan to cancel it", "component", "discovery", "detail", storeDetail(err))
		writeJSONError(w, cancelUncheckedText, http.StatusInternalServerError)
		return
	}
	if scan == nil {
		writeJSONError(w, noScanToCancelText, http.StatusNotFound)
		return
	}
	job := jobOf(scan)
	if scan.State != discovery.StateRunning {
		writeJSON(w, store.ScanCancelAnswer{Result: "finished", Message: cancelFinishedWords(job)})
		return
	}
	if r.discoveryOrch.CancelRun(scan.RunToken) {
		writeJSON(w, store.ScanCancelAnswer{Result: "cancelling"})
		return
	}
	// Nothing works on it: left running by a restart or a write that failed (marked failed here), or just starting.
	stuck, err := r.discoveryOrch.SettleTables()
	switch {
	case err != nil && stuck:
		slog.Error("discovery: failed to mark the latest scan, left running, as stopped", "component", "discovery", "error", err)
		writeJSONError(w, tablesNotStoppedWords, http.StatusInternalServerError)
		return
	case err != nil:
		slog.Error("discovery: failed to read whether the latest scan still runs", "component", "discovery", "error", err)
		writeJSONError(w, tablesUncheckedWords, http.StatusInternalServerError)
		return
	case stuck:
		writeJSON(w, store.ScanCancelAnswer{Result: "stopped", Message: cancelStoppedWords(job)})
		return
	}
	now, err := store.ReadScan(req.Context(), r.storeDB)
	switch {
	case err != nil:
		slog.Error("discovery: couldn't read the latest scan to cancel it", "component", "discovery", "detail", storeDetail(err))
		writeJSONError(w, cancelUncheckedText, http.StatusInternalServerError)
	case now == nil:
		writeJSONError(w, noScanToCancelText, http.StatusNotFound)
	case now.RunToken != scan.RunToken || now.State != discovery.StateRunning:
		// It ended (or a newer one took its place) between the reads: left as it is.
		writeJSON(w, store.ScanCancelAnswer{Result: "finished", Message: cancelFinishedWords(job)})
	default:
		// The slot is taken and its worker hasn't started yet.
		writeJSONError(w, cancelStartingWords(job), http.StatusConflict)
	}
}

// The words of Clear (plain words, R4).
const (
	// clearFailedText: the tables couldn't be cleared; it is one write, so nothing changed.
	clearFailedText = "Couldn't clear the latest scan, so it is still there, as it was. Try again; " +
		plainerr.IfItKeepsHappening + "."
	clearBusyUnknown = "A scan or check is still running. Cancel it first, then clear it."
)

// clearBusyWords: Clear refused while the scan (or check, job) runs, or while Discovery is busy for a moment.
func clearBusyWords(job string) string {
	switch job {
	case jobNone:
		return discoveryBusyText
	case jobUnknown:
		return clearBusyUnknown
	}
	// One wording with Clear's own reason for being off (R3.7c c5, c7's clearWhyNot).
	return "This " + job + " is still running. Cancel the " + job + " first, then clear it."
}

// handleClearScan: DELETE /api/discovery/scan (Clear, owner 2026-12-11: "Delete scan" becomes Clear), answers
// store.ScanCleared: the latest scan is gone, its results, a file check's addresses, its warnings; the pictures of
// its pages' own icons held in memory and its warnings the tables couldn't take are forgotten too. Afterwards a
// read answers no scan. Refused while a scan or check runs (409: cancel it first). A clear that fails changes
// nothing (500). It makes no backup first (D1 "a").
func (r *Router) handleClearScan(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: a scan was cleared on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't clear the scan"), http.StatusInternalServerError)
		return
	}
	if err := r.discoveryOrch.ClearScan(req.Context()); err != nil {
		if errors.Is(err, discovery.ErrScanBusy) {
			writeJSONError(w, clearBusyWords(r.runningJob(req)), http.StatusConflict)
			return
		}
		writeJSONError(w, clearFailedText, http.StatusInternalServerError) // the engine logged its cause
		return
	}
	writeJSON(w, store.ScanCleared{Cleared: true})
}

// handleGetLatestScan: GET /api/discovery/scan answers store.ScanAnswer. The read first settles a scan left
// running with nothing working on it (once per read, M2; a settle that fails is said in problems: Settings › Discovery
// shows them). The scan is
// read whole from the tables; what this HOPS is doing on it right now, and its warnings the tables couldn't take,
// come from memory, for its run only. A read that fails is the can't-load answer, never "no scan has been run".
func (r *Router) handleGetLatestScan(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: the latest scan was read on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't load the latest scan"), http.StatusInternalServerError)
		return
	}
	var problems []string
	if p := r.settleTables(); p != "" {
		problems = append(problems, p)
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil {
		detail := storeDetail(err)
		slog.Error("discovery: couldn't read the latest scan", "component", "discovery", "detail", detail)
		writeJSONError(w, plainFailureNext("Couldn't load the latest scan", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	r.markHeldInScan(scan)
	answer := store.ScanAnswer{Scan: scan, Problems: problems}
	if scan != nil {
		now := r.discoveryOrch.RunNow(scan.RunToken)
		if now.Working && scan.State == discovery.StateRunning {
			answer.Live = &store.ScanLive{Phase: now.Phase, ProgressOf: now.ProgressOf, RecentHosts: now.RecentHosts}
		}
		answer.UnsavedWarnings = scan.TakeUnsaved(now.Unsaved)
	}
	writeJSON(w, answer)
}

// handleScanDiagnostics: GET /api/discovery/scan/diagnostics answers store.DiagnosticsAnswer: Settings › Discovery
// › Diagnostics reads the latest scan, because no other is kept (owner, 2026-12-11). As GET /api/discovery/scan, the
// read first settles a scan left running with nothing working on it (a settle that fails is said in problems), and
// a read that fails is the can't-load answer, never "no scan has been run" or an empty list.
func (r *Router) handleScanDiagnostics(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: the diagnostics were read on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't load the diagnostics"), http.StatusInternalServerError)
		return
	}
	var problems []string
	if p := r.settleTables(); p != "" {
		problems = append(problems, p)
	}
	answer, err := store.ReadDiagnostics(req.Context(), r.storeDB)
	if err != nil {
		detail := storeDetail(err)
		slog.Error("discovery: couldn't read the diagnostics of the latest scan", "component", "discovery", "detail", detail)
		writeJSONError(w, plainFailureNext("Couldn't load the diagnostics", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	answer.Problems = problems
	r.markHeldInScan(answer.Scan)
	r.markHeldPageIcons(answer.Unidentified)
	writeJSON(w, answer)
}
