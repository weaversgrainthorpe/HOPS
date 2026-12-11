package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// /api/discovery/scan is the latest scan, from the tables (plan phase 3.7b): HOPS keeps one scan, so the route has
// no scan id. Its answers are the store's own types (the wire, generated into the browser's wire.ts). It lives
// beside the old /api/discovery/scans routes until the browser moves to it (b14–b16) and they go (b18).

// handleDiscoveryScan dispatches /api/discovery/scan by method.
func (r *Router) handleDiscoveryScan(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleGetLatestScan(w, req)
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

// handleStartFileCheck: POST /api/discovery/scan/file, the file's text (raw, at most FileSitesMaxBytes), answers
// store.FileCheckAnswer. A file with addresses starts a check of them, and only them, by its run (StartFileCheck,
// synchronously: the previous scan is gone before the answer, 201). A file with none starts nothing (200, the words
// saying why). Refused while a scan or check runs (the one slot; 409, saying which); a start that fails is
// refused in the engine's words (500: the last scan still there, or the check didn't start). The file's text is
// never kept: only the addresses, in memory for the check.
func (r *Router) handleStartFileCheck(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: a file check was started on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, fileCheckNoTablesText, http.StatusInternalServerError)
		return
	}
	ex, done, ok := r.readUploadedFile(w, req)
	if !ok {
		return
	}
	defer done()
	answer := store.FileCheckAnswer{Upload: uploadFacts(ex)}
	if len(ex.Addresses) == 0 {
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
		case errors.As(err, &startErr):
			writeJSONError(w, startErr.Words(), http.StatusInternalServerError) // the engine logged its cause
		default:
			slog.Error("discovery: couldn't start a file check", "component", "discovery", "error", err)
			writeJSONError(w, discovery.StartFailedText, http.StatusInternalServerError)
		}
		return
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil || scan == nil {
		slog.Error("discovery: a file check started but couldn't be read back", "component", "discovery", "error", err)
		answer.Messages = []string{fileCheckNotReadBackText}
	} else {
		answer.Scan = scan
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}

// fileCheckBusyWords says what is running when a file can't be checked: another file's check, or a network scan,
// from the latest scan in the tables. If HOPS can't tell, it says so without guessing.
func (r *Router) fileCheckBusyWords(req *http.Request) string {
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	switch {
	case err != nil:
		slog.Error("discovery: couldn't tell whether a file check is running", "component", "discovery", "error", err)
		return fileSitesBusyUnknown
	case scan == nil || scan.State != discovery.StateRunning:
		return fileSitesBusyUnknown // the slot is held, but not by the latest scan
	case scan.File != nil:
		return fileSitesBusyFileCheck
	default:
		return fileSitesBusyScan
	}
}

// fileCheckNoTablesText: a file check started on a router without its tables or its scan engine, which no running
// HOPS is (a fault in HOPS).
const fileCheckNoTablesText = "Couldn't check the addresses in your file: " + plainerr.FaultInHOPS + ": please report it in " +
	plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."

// latestScanNoTablesText: the latest scan read on a router without its tables or its scan engine, which no
// running HOPS is (a fault in HOPS).
const latestScanNoTablesText = "Couldn't load the latest scan: " + plainerr.FaultInHOPS + ": please report it in " +
	plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."

// handleGetLatestScan: GET /api/discovery/scan answers store.ScanAnswer. The read first settles a scan left
// running with nothing working on it (once per read, M2; a settle that fails is said in problems). The scan is
// read whole from the tables; what this HOPS is doing on it right now, and its warnings the tables couldn't take,
// come from memory, for its run only. A read that fails is the can't-load answer, never "no scan has been run".
func (r *Router) handleGetLatestScan(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: the latest scan was read on a router without its tables or scan engine", "component", "discovery")
		writeJSONError(w, latestScanNoTablesText, http.StatusInternalServerError)
		return
	}
	var problems []string
	if p := r.settleTables(); p != "" {
		problems = append(problems, p)
	}
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil {
		detail := err.Error()
		var d interface{ Detail() string }
		if errors.As(err, &d) {
			detail = d.Detail()
		}
		slog.Error("discovery: couldn't read the latest scan", "component", "discovery", "detail", detail)
		writeJSONError(w, plainFailureNext("Couldn't load the latest scan", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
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
		writeJSONError(w, diagnosticsNoTablesText, http.StatusInternalServerError)
		return
	}
	var problems []string
	if p := r.settleTables(); p != "" {
		problems = append(problems, p)
	}
	answer, err := store.ReadDiagnostics(req.Context(), r.storeDB)
	if err != nil {
		detail := err.Error()
		var d interface{ Detail() string }
		if errors.As(err, &d) {
			detail = d.Detail()
		}
		slog.Error("discovery: couldn't read the diagnostics of the latest scan", "component", "discovery", "detail", detail)
		writeJSONError(w, plainFailureNext("Couldn't load the diagnostics", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	answer.Problems = problems
	writeJSON(w, answer)
}

// diagnosticsNoTablesText: the diagnostics read on a router without its tables or its scan engine, which no
// running HOPS is (a fault in HOPS).
const diagnosticsNoTablesText = "Couldn't load the diagnostics: " + plainerr.FaultInHOPS + ": please report it in " +
	plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."
