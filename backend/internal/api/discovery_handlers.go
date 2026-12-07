package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"database/sql"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Discovery API handlers (Phase 1).
//
// Routes registered in setupRoutes:
//
//   POST   /api/discovery/scans                              start new scan
//   GET    /api/discovery/scans                              list drafts
//   GET    /api/discovery/scans/{id}                         get one draft + results
//   POST   /api/discovery/scans/{id}/cancel                  cancel running scan
//   DELETE /api/discovery/scans/{id}                         delete draft
//   POST   /api/discovery/scans/{id}/promote                 promote selected results
//   PATCH  /api/discovery/scans/{id}/results/{rid}           update curate state
//   GET    /api/discovery/suggest-cidr                       default CIDR for the host
//
// All endpoints require auth + CSRF (mutations) via r.protected.

// handleDiscoveryScansCollection routes /api/discovery/scans (no trailing ID).
func (r *Router) handleDiscoveryScansCollection(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListScans(w, req)
	case http.MethodPost:
		r.handleCreateScan(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleDiscoveryScansItem dispatches /api/discovery/scans/{id} and its
// sub-paths: /cancel, /promote, /results/{rid}. We hand-roll path parsing
// rather than reach for a router library because the rest of HOPS does so
// and consistency wins.
func (r *Router) handleDiscoveryScansItem(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, "/api/discovery/scans/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeDevRefusal(w, "Scan ID required", http.StatusBadRequest)
		return
	}
	scanID := parts[0]

	// /api/discovery/scans/{id}
	if len(parts) == 1 {
		switch req.Method {
		case http.MethodGet:
			r.handleGetScan(w, req, scanID)
		case http.MethodDelete:
			r.handleDeleteScan(w, req, scanID)
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	// /api/discovery/scans/{id}/{action}
	switch parts[1] {
	case "cancel":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleCancelScan(w, req, scanID)
	case "diff":
		if req.Method != http.MethodGet || len(parts) != 2 {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleScanDiff(w, scanID)
	case "promote":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handlePromoteScan(w, req, scanID)
	case "results":
		if len(parts) != 3 || parts[2] == "" {
			writeDevRefusal(w, "Result ID required", http.StatusBadRequest)
			return
		}
		if req.Method != http.MethodPatch {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handlePatchResult(w, req, scanID, parts[2])
	default:
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	}
}

// createScanBody is what a new scan takes. It has no home domain (Task 110).
// Domain is the scan's Your domain (Task 140): "" for no links by name.
type createScanBody struct {
	CIDR      string `json:"cidr"`
	Intensity string `json:"intensity"`
	Label     string `json:"label"`
	Domain    string `json:"domain"`
}

// createScanAnswer is the new scan, and, when the domain it was started with
// couldn't be remembered for the next New scan form, why (the scan runs).
type createScanAnswer struct {
	*discovery.Scan
	DomainNotRemembered string `json:"domainNotRemembered,omitempty"`
}

// writeFieldError is a 400 refusal of one field of a form: the page shows
// the words under that field (field names the box, e.g. "domain").
func writeFieldError(w http.ResponseWriter, field, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	if err := json.NewEncoder(w).Encode(map[string]any{"error": message, "status": http.StatusBadRequest, "field": field}); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// handleCreateScan: POST /api/discovery/scans
// Body: { cidr, intensity?, label?, domain? }. intensity defaults to "light".
//
// domain is the scan's Your domain (Task 140): checked with the setting's
// rules (a refusal names the field, and no scan starts), kept by the scan,
// and remembered (discovery.domain) so the next New scan form starts with
// it; an empty one clears that memory.
//
// A home domain (internalDomain) is no longer taken (Task 110): scans don't
// guess names under it any more. Like any field this API doesn't know, it is
// ignored, so a page from before the change still starts its scan, without
// the domain; the new scan's header then shows no home domain.
func (r *Router) handleCreateScan(w http.ResponseWriter, req *http.Request) {
	var body createScanBody
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	body.CIDR = strings.TrimSpace(body.CIDR)
	if body.CIDR == "" {
		writeJSONError(w, "Add at least one address to scan.", http.StatusBadRequest)
		return
	}
	if err := validateTargets(body.CIDR); err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	intensity := body.Intensity
	if intensity == "" {
		intensity = discovery.IntensityLight
	}
	switch intensity {
	case discovery.IntensityPassive, discovery.IntensityLight, discovery.IntensityFull:
		// Phase 1 only actually scans at "light" intensity, but we accept
		// the field so the API contract is stable across phases.
	default:
		writeJSONError(w, "Choose how thorough the scan is: Listen only, Light or Thorough.", http.StatusBadRequest)
		return
	}

	domain := settings.NormaliseDomain(body.Domain)
	if err := settings.CheckDomain(domain); err != nil {
		writeFieldError(w, "domain", err.Error())
		return
	}

	// Best-effort user-ID lookup for the audit trail. We've already passed
	// the auth middleware so a valid session exists.
	createdBy := 0
	if sid := extractSessionID(req); sid != "" {
		if uid, err := r.authService.ValidateSession(sid); err == nil {
			createdBy = uid
		}
	}

	// One scan at a time: a second scan while one runs is refused (409),
	// not queued behind it or run in parallel.
	if !r.discoveryOrch.Reserve() {
		writeJSONError(w, "A discovery scan is already running. Wait for it to finish or cancel it first.", http.StatusConflict)
		return
	}
	id := newScanID()
	scan, err := r.discoveryStore.CreateScanWithDomain(id, body.CIDR, intensity, body.Label, domain, createdBy)
	if err != nil {
		r.discoveryOrch.Release()
		slog.Error("discovery: failed to create scan", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't start the scan", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}

	r.discoveryOrch.Submit(scan.ID)

	// Remember the domain for the next New scan form (cleared when empty).
	// Only a memory: the scan runs with its own either way, and the page
	// says when it couldn't be kept.
	answer := createScanAnswer{Scan: scan}
	if _, err := r.settings.Set(req.Context(), settings.KeyDiscoveryDomain, domain); err != nil {
		slog.Error("discovery: couldn't remember the scan's domain", "component", "discovery", "scan_id", scan.ID, "error", err)
		answer.DomainNotRemembered = "The scan started, but HOPS couldn't remember its domain for your next scan, so type it again next time. Details are in Settings › Logs."
	}

	// Set Content-Type BEFORE WriteHeader — once status line is sent,
	// late header sets in writeJSON are silently dropped, leaving the
	// client to guess at a text/plain default.
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		slog.Error("discovery: failed to encode scan response", "error", err)
	}
}

// handleDiscoveryDiagnostics: GET /api/discovery/diagnostics
//
// Returns the deduplicated set of HTTP fallback rows across all scans —
// services that responded to a probe but no specific detector
// recognized them. Each row carries the favicon data URL (when one
// was captured), the extracted HTML title, and the response server
// header, so the diagnostics UI can render a meaningful row and the
// admin can bootstrap a new detector from it in two clicks. It also returns
// the addresses scans left out (leftOut: answered, but not with a web page),
// each with its reason.
func (r *Router) handleDiscoveryDiagnostics(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rows, err := r.discoveryStore.ListUnidentifiedResults()
	if err != nil {
		slog.Error("discovery: failed to list unidentified results",
			"component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the diagnostics", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	out := map[string]interface{}{"unidentified": rows}
	// The summary and the addresses left out are each said as missing, with
	// why, when they can't be read: never shown as "none".
	summary, err := r.discoveryStore.DetectionSummary()
	if err != nil {
		slog.Error("discovery: failed to compute detection summary",
			"component", "discovery", "error", err)
		out["summaryError"] = plainFailureNext("Couldn't count the detections", err, "Reload the page; if it keeps happening, see Settings › Logs.")
	} else {
		out["summary"] = summary
	}
	// Task 114: one scan's addresses that answered without a web page, so
	// weren't listed, each with why: ?scan=<id>, else the newest scan.
	r.diagnosticsLeftOut(req.URL.Query().Get("scan"), out)
	writeJSON(w, out)
}

// gatewayMissingText says why a network scan has no gateway record (Task
// 161, M4): every scan since 3.2 saves one as it starts, so on a newer scan a
// missing one is a save that failed, never blamed on an older version.
func gatewayMissingText(scan *discovery.Scan) string {
	switch {
	// Every scan since 3.2 saves its gateway record as it starts (Listen only
	// too, gateway.go planGateway), and every one since 3.2 also keeps its
	// warnings, so WarningsKeptOlder means "made before 3.2" (N5).
	case scan.WarningsKept == discovery.WarningsKeptOlder:
		return "This scan didn't check this computer's gateway: scans made with older versions of HOPS didn't."
	case scan.State == discovery.StatePending || scan.State == discovery.StateRunning:
		return "This scan hasn't checked this computer's gateway yet. Reload the page in a moment."
	case scan.State == discovery.StateFailed || scan.State == discovery.StateCancelled:
		return "This scan stopped before HOPS saved what it found on this computer's gateway."
	}
	return "HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again; if it keeps happening, see Settings › Logs."
}

// diagnosticsLeftOut adds leftOutScan and leftOut (or leftOutError, never an
// empty list in its place) for scanID, or for the newest scan when it is "".
// No scan at all gives neither: the page says there is none yet.
func (r *Router) diagnosticsLeftOut(scanID string, out map[string]interface{}) {
	const next = "Reload the page; if it keeps happening, see Settings › Logs."
	var scan *discovery.Scan
	if scanID == "" {
		scans, err := r.discoveryStore.ListScans()
		if err != nil {
			slog.Error("discovery: failed to list scans for diagnostics", "component", "discovery", "error", err)
			out["leftOutError"] = plainFailureNext("Couldn't load the addresses that weren't listed", err, next)
			return
		}
		if len(scans) == 0 {
			return
		}
		scan = scans[0]
	} else {
		sc, err := r.discoveryStore.GetScan(scanID)
		if errors.Is(err, sql.ErrNoRows) {
			out["leftOutError"] = "That scan is no longer there, so its addresses that weren't listed can't be shown. Open another scan from Settings › Discovery."
			return
		}
		if err != nil {
			slog.Error("discovery: failed to get scan for diagnostics", "component", "discovery", "scan_id", scanID, "error", err)
			out["leftOutError"] = plainFailureNext("Couldn't load the addresses that weren't listed", err, next)
			return
		}
		scan = sc
	}
	out["leftOutScan"] = scan
	// Task 116: what the scan did with this computer's gateway (none for a
	// file check or a scan from before 3.2), and the note on its rows. Read
	// first, so it is said even when the list below can't be read.
	gw, err := r.discoveryStore.GetScanGateway(scan.ID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		gw = nil
		if scan.Intensity != discovery.IntensityFile {
			out["gatewayMissing"] = gatewayMissingText(scan)
		}
	case err != nil:
		slog.Error("discovery: failed to read the scan's gateway", "component", "discovery", "scan_id", scan.ID, "error", err)
		out["gatewayError"] = plainFailureNext("Couldn't load what HOPS found on this computer's gateway", err, next)
		gw = nil
	default:
		out["gateway"] = gw
	}
	// Task 119: the machines it ran out of time on, or whose ports stopped
	// answering, each with what was checked.
	if slow, err := r.discoveryStore.ListSlowHosts(scan.ID); err != nil {
		slog.Error("discovery: failed to read the scan's slow machines", "component", "discovery", "scan_id", scan.ID, "error", err)
		out["slowHostsError"] = plainFailureNext("Couldn't load the machines HOPS ran out of time on", err, next)
	} else {
		out["slowHosts"] = slow
	}
	left, err := r.discoveryStore.ListLeftOut(scan.ID)
	if err != nil {
		slog.Error("discovery: failed to list the addresses left out",
			"component", "discovery", "scan_id", scan.ID, "error", err)
		out["leftOutError"] = plainFailureNext("Couldn't load the addresses that weren't listed", err, next)
		return
	}
	if gw != nil && gw.Note != "" {
		for _, l := range left {
			if l.Host == gw.Address {
				l.GatewayNote = gw.Note
			}
		}
	}
	out["leftOut"] = left
}

// stuckWordsFailed: a scan with no worker couldn't be marked failed.
const stuckWordsFailed = "A scan below shows as running or pending, but HOPS isn't working on it, and HOPS couldn't mark it as stopped. Reload the page; if it keeps happening, see Settings › Logs."

// settleStuck marks each listed scan left pending or running with no worker
// as failed (Orchestrator.SettleStuck); the words for any it couldn't, or "".
func (r *Router) settleStuck(scans []*discovery.Scan) string {
	if r.discoveryOrch == nil {
		return ""
	}
	problem := ""
	for _, sc := range scans {
		if _, err := r.discoveryOrch.SettleStuck(sc); err != nil {
			slog.Error("discovery: failed to mark a scan with no worker as failed", "component", "discovery", "scan_id", sc.ID, "error", err)
			problem = stuckWordsFailed
		}
	}
	return problem
}

// handleListScans: GET /api/discovery/scans
func (r *Router) handleListScans(w http.ResponseWriter, _ *http.Request) {
	scans, err := r.discoveryStore.ListScans()
	if err != nil {
		slog.Error("discovery: failed to list scans", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the scans", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// Per-scan "+N / -M since the previous scan". A scan whose comparison
	// cannot be computed is listed in changesErrors so the UI says so rather
	// than showing a blank that reads as "nothing changed".
	// Task 119: a scan left pending or running with no worker is marked
	// failed with why, so it never shows as running for ever (and the list
	// stops re-reading itself). One that can't be marked is said.
	stuckProblem := r.settleStuck(scans)
	changes := map[string]interface{}{}
	changesErrors := map[string]string{}
	for _, sc := range scans {
		if sc.State != discovery.StateComplete && sc.State != discovery.StatePromoted {
			continue
		}
		d, err := r.discoveryStore.DiffFor(sc.ID)
		if err != nil {
			slog.Error("discovery: failed to diff scan", "component", "discovery", "scan_id", sc.ID, "error", err)
			changesErrors[sc.ID] = diffFailureReason(err)
			continue
		}
		if d.Comparable {
			changes[sc.ID] = map[string]interface{}{
				"new": d.Counts.New, "changed": d.Counts.Changed, "gone": d.Counts.Gone, "baselineId": d.Baseline.ID,
			}
		}
	}
	out := map[string]interface{}{"scans": scans, "changes": changes, "changesErrors": changesErrors}
	// Start couldn't mark the scans a restart interrupted: say so above the list.
	if r.discoveryOrch != nil {
		if p := strings.TrimSpace(r.discoveryOrch.StartProblem() + " " + stuckProblem); p != "" {
			out["startProblem"] = p
		}
	}
	writeJSON(w, out)
}

// diffFailureReason is why a comparison with the previous results failed, in
// plain words and without a lead: the page puts its own in front, naming a
// scan or a check (one word for one kind of job, never both). The raw error
// is logged by the caller.
func diffFailureReason(err error) string {
	why := plainCause(err)
	if why == "" {
		why = "HOPS couldn't read one of the two results"
	}
	return why + ". Reload the page; if it keeps happening, see Settings › Logs."
}

// handleScanDiff: GET /api/discovery/scans/{id}/diff — what is new, changed
// and gone compared with the previous completed scan of the same range.
func (r *Router) handleScanDiff(w http.ResponseWriter, scanID string) {
	d, err := r.discoveryStore.DiffFor(scanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "These results are no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		slog.Error("discovery: failed to diff scan", "component", "discovery", "scan_id", scanID, "error", err)
		writeJSONError(w, diffFailureReason(err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, d)
}

// handleGetScan: GET /api/discovery/scans/{id} — returns scan header + results.
// Supports `?resultsSince=<rfc3339>` for cursor-based delta polling.
func (r *Router) handleGetScan(w http.ResponseWriter, req *http.Request, scanID string) {
	scan, err := r.discoveryStore.GetScan(scanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That scan is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		slog.Error("discovery: failed to get scan", "component", "discovery", "scan_id", scanID, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the scan", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// Task 119: pending or running with no worker is marked failed, with
	// why, as the list does, so its page never shows it running for ever.
	stuckWarning := ""
	if r.settleStuck([]*discovery.Scan{scan}) != "" {
		stuckWarning = "HOPS isn't working on this " + jobWord(scan) + " any more, but couldn't mark it as stopped. Reload the page; if it keeps happening, see Settings › Logs."
	}
	// Cursor-based delta polling: the curate UI polls every 1s during
	// a running scan. Without the cursor, each poll re-fetches every
	// row (including base64 favicon data URLs) — 100s of KB/s for
	// large scans. With `?resultsSince=<rfc3339>` the server returns
	// only rows whose created_at is at or after it (inclusive: the
	// timestamp has one-second resolution). The client merges them into
	// its existing list by ID.
	since := req.URL.Query().Get("resultsSince")
	results, err := r.discoveryStore.ListResultsSince(scanID, since)
	if err != nil {
		slog.Error("discovery: failed to list scan results", "component", "discovery", "scan_id", scanID, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the scan's results", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// Each row's icon is the one its tile gets: the rule of the tile dialog's
	// lookup and of Add to HOPS (discovery.SettleResultIcon).
	for _, res := range results {
		res.TileIcon, res.TileIconURL = discovery.SettleResultIcon(res, hasPackagedIcon)
	}
	if ae := r.noteResultCategories(results); ae != nil {
		writeAPIError(w, ae)
		return
	}
	// Task 116: rows from this computer's gateway say so. If that can't be
	// read, the scan's warnings say why the rows don't.
	// Task 161: saved with the scan, so said after a restart too.
	sw := r.discoveryOrch.SavedWarnings(scan)
	warnings := sw.Warnings
	if stuckWarning != "" {
		warnings = append(warnings, stuckWarning)
	}
	if gwHost, note, err := r.discoveryStore.ScanGatewayNote(scanID); err != nil {
		slog.Error("discovery: failed to read the scan's gateway", "component", "discovery", "scan_id", scanID, "error", err)
		warnings = append(warnings, "HOPS couldn't read which of these addresses is this computer's gateway, so its rows don't say so. Reload the page; if it keeps happening, see Settings › Logs.")
	} else if note != "" {
		for _, res := range results {
			if res.Host == gwHost {
				res.GatewayNote = note
			}
		}
	}
	// Task 119: the machines the scan ran out of time on, named (saved per
	// scan, so the words match Diagnostics). If they can't be read, the
	// warnings say so.
	// It is its own field: the page shows it with a link to this scan's
	// Diagnostics (Settings › Discovery › Diagnostics alone shows the newest).
	outOfTime := ""
	if slow, err := r.discoveryStore.ListSlowHosts(scanID); err != nil {
		slog.Error("discovery: failed to read the scan's slow machines", "component", "discovery", "scan_id", scanID, "error", err)
		warnings = append(warnings, discovery.WarnSlowHostsUnread)
	} else {
		outOfTime = discovery.ScanOutOfTimeWarning(slow)
	}
	resp := map[string]interface{}{
		"scan":    scan,
		"results": results,
		// Old scans only (before 3.2): rows the scan removed because the same
		// service found by its name on the home domain took their place (old
		// id → its replacement). Scans no longer do this (Task 110); the
		// record is kept so those scans still say what happened.
		"replaced":    r.discoveryOrch.Replaced(scanID),
		"recentHosts": r.discoveryOrch.RecentHosts(scanID),
		"phase":       r.discoveryOrch.Phase(scanID),
		"progressOf":  r.discoveryOrch.ProgressOf(scanID),
		"warnings":    warnings,
		// Task 161 fix round: names couldn't be looked up (typed, for Your
		// domain's line), and why warnings may be missing ("older",
		// "some-lost", or "" when they are all here).
		"namesMissing":    sw.NamesMissing,
		"warningsNotKept": sw.NotKept,
		// Task 119: the machines it ran out of time on, named; "" for none.
		"outOfTime": outOfTime,
	}
	// Task 126 / 142: a file check's own counts (what the file held, and
	// where every address went), said on its results page; each group's
	// addresses on a full read (no ?resultsSince). Unreadable is said.
	if scan.Intensity == discovery.IntensityFile {
		if notes, err := r.discoveryStore.FileCheckNotes(scanID, since == ""); err != nil {
			slog.Error("discovery: failed to read a file check's counts", "component", "discovery", "scan_id", scanID, "error", err)
			resp["fileNotesError"] = plainFailureNext("Couldn't load how many addresses this check found and skipped", err, "Reload the page; if it keeps happening, see Settings › Logs.")
		} else {
			resp["fileNotes"] = notes
		}
	}
	// Task 114: how many answers weren't web pages, so the page says so and
	// links to Diagnostics. A count that can't be read is said, never 0.
	if n, err := r.discoveryStore.CountLeftOut(scanID); err != nil {
		slog.Error("discovery: failed to count the addresses left out", "component", "discovery", "scan_id", scanID, "error", err)
		resp["leftOutError"] = plainFailureNext("Couldn't count the answers that weren't web pages", err, "Reload the page; if it keeps happening, see Settings › Logs.")
	} else {
		resp["leftOutCount"] = n
	}
	writeJSON(w, resp)
}

// handleCancelScan: POST /api/discovery/scans/{id}/cancel
// Idempotent on already-terminal scans (no-op).
func (r *Router) handleCancelScan(w http.ResponseWriter, _ *http.Request, scanID string) {
	scan, err := r.discoveryStore.GetScan(scanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That scan is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the scan", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	// Task 119: the answer says what really happened, so the page never says
	// "Cancelled" when nothing was.
	job := jobWord(scan)
	if isTerminalState(scan.State) {
		writeJSON(w, map[string]string{"result": "finished", "message": "This " + job + " had already finished, so there was nothing to cancel."})
		return
	}
	if r.discoveryOrch.Cancel(scanID) {
		writeJSON(w, map[string]string{"result": "cancelling"})
		return
	}
	// No worker: it was left pending or running (a failed write, or a
	// restart HOPS couldn't clean up). Marked failed, so it can be deleted.
	settled, err := r.discoveryOrch.SettleStuck(scan)
	if err != nil {
		slog.Error("discovery: failed to mark a scan with no worker as failed", "component", "discovery", "scan_id", scanID, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't mark the "+job+" as stopped", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if !settled {
		if isTerminalState(scan.State) {
			// It finished just now (SettleStuck re-read it): left as it is.
			writeJSON(w, map[string]string{"result": "finished", "message": "This " + job + " had already finished, so there was nothing to cancel."})
			return
		}
		// The slot is taken and the worker hasn't started yet.
		writeJSONError(w, "This "+job+" is just starting. Click Cancel again in a moment.", http.StatusConflict)
		return
	}
	writeJSON(w, map[string]string{"result": "stopped", "message": "HOPS had already stopped working on this " + job + ", so it is marked as failed. You can delete it now."})
}

// jobWord is a scan's noun: "check" for a file check, else "scan".
func jobWord(sc *discovery.Scan) string {
	if sc.Intensity == discovery.IntensityFile {
		return "check"
	}
	return "scan"
}

// handleDeleteScan: DELETE /api/discovery/scans/{id}
// Only a finished scan is deleted (Task 119): one still pending or running
// is refused with 409, since its worker is still writing rows (cancelling
// it here and deleting at once raced that). Deletion cascades to
// scan_results.
func (r *Router) handleDeleteScan(w http.ResponseWriter, _ *http.Request, scanID string) {
	scan, err := r.discoveryStore.GetScan(scanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That scan is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the scan", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	if !isTerminalState(scan.State) {
		// One left pending or running with no worker isn't running: it is
		// marked failed (with why) and deleted.
		// One that finished meanwhile is deleted as it is (SettleStuck re-read it).
		if settled, err := r.discoveryOrch.SettleStuck(scan); err != nil || (!settled && !isTerminalState(scan.State)) {
			if err != nil {
				slog.Error("discovery: failed to mark a scan with no worker as failed", "component", "discovery", "scan_id", scanID, "error", err)
			}
			writeJSONError(w, fmt.Sprintf("This %s is still running. Cancel it first, then delete it.", jobWord(scan)), http.StatusConflict)
			return
		}
	}
	if err := r.discoveryStore.DeleteScan(scanID); err != nil {
		slog.Error("discovery: failed to delete scan", "component", "discovery", "scan_id", scanID, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't delete the scan", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// Drop the in-memory warnings list — keeping it leaks memory for
	// no benefit once the scan rows are gone.
	r.discoveryOrch.ClearWarnings(scanID)
	writeJSONSuccess(w)
}

// handlePatchResult: PATCH /api/discovery/scans/{id}/results/{rid}
// Body: { curateState?, overrides?, category? }
//
// Each field is independently optional — pass only what you want to
// change. Category is validated against the catalogue; promoted rows
// reject any change (their tile is already on a dashboard).
func (r *Router) handlePatchResult(w http.ResponseWriter, req *http.Request, scanID, resultID string) {
	var body struct {
		CurateState string                 `json:"curateState"`
		Overrides   map[string]interface{} `json:"overrides"`
		Category    *string                `json:"category"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	existing, err := r.discoveryStore.GetResult(scanID, resultID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeResultsGone(w, r.goneResultsText(scanID, []string{resultID}), http.StatusNotFound)
			return
		}
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load that result", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}

	runPatchLoadedHook() // a dev-build test seam; nothing in a release build

	newState := existing.CurateState
	if body.CurateState != "" {
		switch body.CurateState {
		case discovery.CuratePending, discovery.CurateSelected, discovery.CurateIgnored:
			newState = body.CurateState
		default:
			writeDevRefusal(w, "curateState must be one of: pending, selected, ignored", http.StatusBadRequest)
			return
		}
	}
	overrides := existing.CurateOverrides
	if body.Overrides != nil {
		// The row's tile as it would be added, checked now (Save), so a
		// refusal shows in the dialog, at the row, not later at Add.
		probe := *existing
		probe.CurateOverrides = body.Overrides
		probe.TileIcon, probe.TileIconURL = discovery.SettleResultIcon(&probe, hasPackagedIcon)
		if _, ae := resultToTile(&probe, "medium"); ae != nil {
			// The dialog's hint only where Add's was: a problem the admin can change (review 3.6c list r18, R18-2).
			if m, ok := ae.body["error"].(string); ok && strings.HasSuffix(m, rowAddHint) {
				ae.body["error"] = strings.TrimSuffix(m, rowAddHint) + rowSaveHint
			}
			writeAPIError(w, ae)
			return
		}
		overrides = body.Overrides
	}

	if err := r.discoveryStore.UpdateResultCurate(scanID, resultID, newState, overrides); err != nil {
		if errors.Is(err, discovery.ErrResultGone) {
			// Replaced by the scan, or added, since it was read above: said, never a quiet 200.
			if cur, gerr := r.discoveryStore.GetResult(scanID, resultID); gerr == nil && cur.CurateState == discovery.CuratePromoted {
				writeJSONError(w, fmt.Sprintf("%q at %s has already been added (it is a tile on a dashboard), so it can't be changed here.", displayResultName(cur), displayResultURL(cur)), http.StatusConflict)
				return
			}
			writeResultsGone(w, r.goneResultsText(scanID, []string{resultID}), http.StatusNotFound)
			return
		}
		writePlainError(w, http.StatusInternalServerError, "Couldn't save the change to that result", err)
		return
	}

	if body.Category != nil {
		cat := strings.TrimSpace(*body.Category)
		if err := r.discoveryStore.UpdateResultCategory(scanID, resultID, cat); err != nil {
			var ve *discovery.ValidationError
			if errors.As(err, &ve) {
				writeJSONError(w, "The category wasn't saved: "+ve.Reason, http.StatusBadRequest)
				return
			}
			if errors.Is(err, discovery.ErrResultGone) {
				writeResultsGone(w, r.goneResultsText(scanID, []string{resultID}), http.StatusNotFound)
				return
			}
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the category", "See Settings › Logs.", err)
			return
		}
	}

	writeJSONSuccess(w)
}

// promoteTarget is the destination spec for a promote operation. The
// dashboard and tab are admin-picked (either the id of an existing one or a
// "new" block with a name; a new dashboard implies a new tab). FolderID
// optionally picks an existing folder (any depth) of an existing tab: every
// promoted tile goes there. Without it, the tiles are distributed by their
// `category`: one folder per category at the tab's root, reusing a root
// folder with that category's name or creating it.
type promoteTarget struct {
	DashboardID  string             `json:"dashboardId"`
	NewDashboard *newDashboardInput `json:"newDashboard"`
	TabID        string             `json:"tabId"`
	NewTab       *newNamedInput     `json:"newTab"`
	FolderID     string             `json:"folderId"`
}

type newDashboardInput struct {
	Name string `json:"name"`
	Path string `json:"path"` // optional; auto-slugified from Name when blank
}

type newNamedInput struct {
	Name string `json:"name"`
}

// handlePromoteScan: POST /api/discovery/scans/{id}/promote
// Body: { target: promoteTarget, resultIds: [...] }
// All-or-nothing inside a single transaction that mutates the config JSON.
func (r *Router) handlePromoteScan(w http.ResponseWriter, req *http.Request, scanID string) {
	if !r.migrationGuard(w, req) {
		return
	}
	var body struct {
		Target    promoteTarget `json:"target"`
		ResultIDs []string      `json:"resultIds"`
	}
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	if err := validatePromoteTarget(&body.Target); err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(body.ResultIDs) == 0 {
		writeDevRefusal(w, "At least one resultId is required", http.StatusBadRequest)
		return
	}
	if len(body.ResultIDs) > configdoc.MaxDashboardNodes {
		writeJSONError(w, fmt.Sprintf("That's more than %s tiles. Untick some and add them in two goes.", groupThousands(configdoc.MaxDashboardNodes)), http.StatusBadRequest)
		return
	}

	scan, err := r.discoveryStore.GetScan(scanID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That scan is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the scan", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	if scan.State != discovery.StateComplete && scan.State != discovery.StateCancelled {
		writeJSONError(w, "Wait for the scan to finish (or cancel it), then add its results.", http.StatusBadRequest)
		return
	}

	// Load the requested results and apply per-result overrides. Per-row
	// re-promotion is rejected here — a result already turned into a
	// tile shouldn't quietly produce a second tile on the next click.
	// Every ticked result that is no longer in the scan is named in one
	// refusal (never one per row, never by id).
	resultsByID := make(map[string]*discovery.Result, len(body.ResultIDs))
	var gone []string
	for _, rid := range body.ResultIDs {
		res, err := r.discoveryStore.GetResult(scanID, rid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				gone = append(gone, rid)
				continue
			}
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load that result", "Reload the page; if it keeps happening, see Settings › Logs.", err)
			return
		}
		// The old copy's mark (until phase 3.7); on the tables "added" is worked out live (promoteInTables).
		if r.storeDB == nil && res.CurateState == discovery.CuratePromoted {
			writeJSONError(w, fmt.Sprintf("%q at %s has already been added (it is a tile on a dashboard). Untick it and try again.", res.SuggestedName, res.SuggestedURL), http.StatusConflict)
			return
		}
		// The icon the results list shows (SettleResultIcon) is the icon the tile gets.
		res.TileIcon, res.TileIconURL = discovery.SettleResultIcon(res, hasPackagedIcon)
		resultsByID[rid] = res
	}
	if len(gone) > 0 {
		writeResultsGone(w, r.goneResultsText(scanID, gone)+" Nothing was added.", http.StatusConflict)
		return
	}
	runPromoteLoadedHook() // a dev-build test seam; nothing in a release build

	ordered := make([]*discovery.Result, 0, len(body.ResultIDs))
	for _, rid := range body.ResultIDs {
		ordered = append(ordered, resultsByID[rid])
	}
	// The v3 document is written directly, through the same plumbing as every
	// other dashboard write: checks first (a dry run), the pre-update backup
	// only once they pass, then the write, with the results marked promoted
	// in the same transaction. The target's revision is bumped, so an open
	// edit session on it gets the conflict banner on Save.
	// The merged category list: each folder made is named and iconned from it.
	cats, err := r.discoveryCategoryList()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't read the discovery categories, so nothing was added", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	if r.storeDB != nil { // the tables hold the dashboards (phase 3.3): one save there, no mark
		r.promoteInTables(w, req, &body.Target, ordered, cats)
		return
	}
	// The old document's Add, from here to the end of this function:
	// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
	leaseToken := leaseTokenOf(req)
	update := func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		// Into a dashboard being edited elsewhere: refused (a new one never is).
		if body.Target.NewDashboard == nil {
			if d, ok := storedDashboards(stored)[body.Target.DashboardID]; ok {
				if le := r.editLeaseRefusal(body.Target.DashboardID, d, leaseToken); le != nil {
					return nil, nil, le
				}
			}
		}
		return promoteInto(stored, &body.Target, ordered, cats)
	}
	// Checked first with the icons as found; only then is a page's own icon
	// (a data: address) saved to the icon library and the tile given the
	// library's address, so an Add refused by its checks leaves nothing
	// behind. An icon saved for an Add that then fails is kept: another tile
	// (even one only in an unsaved edit) may already use the same picture,
	// and an unused found icon is harmless (the same picture is reused).
	if err := r.dryRunDoc(update); err != nil {
		writeAPIError(w, err)
		return
	}
	if ae := r.saveFoundIcons(ordered); ae != nil {
		writeAPIError(w, ae)
		return
	}
	r.updateDocWithBackupAfter(w, update, func(tx *sql.Tx) error {
		// The scan itself stays in StateComplete so the admin can come back
		// and promote additional rows from the same draft later.
		if err := r.discoveryStore.MarkResultsPromoted(tx, scanID, body.ResultIDs); err != nil {
			if errors.Is(err, discovery.ErrResultGone) {
				// A row was replaced by the scan, or added by another Add, while
				// this one ran: refused, and the tiles are not made (this
				// transaction holds the dashboard write too).
				return r.goneInTx(tx, scanID, body.ResultIDs)
			}
			return plainAPIError(http.StatusInternalServerError, "The tiles were not added: HOPS couldn't note which results were added", err)
		}
		return nil
	})
}

// addTilesFaultText is Add's refusal when the dashboard with the new tiles fails HOPS's own check: a fault in HOPS
// (review 3.6c list r18, R18-6).
const addTilesFaultText = "Adding the tiles stopped, nothing was added: HOPS's own check found something in the dashboard with these tiles that HOPS can't put right. This is a fault in HOPS, not something you did: please report it in " + plainerr.ReportWhere + ". The details are in Settings › Logs."

// promoteInto adds one tile per result to the target in stored (in place) and
// returns the response body. It is repeatable (no side effects beyond stored).
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func promoteInto(stored configdoc.Obj, t *promoteTarget, results []*discovery.Result, cats []discovery.CategoryInfo) (configdoc.Obj, interface{}, error) {
	bad := func(format string, a ...any) error {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf(format, a...))
	}
	var dash configdoc.Obj
	isNew := t.NewDashboard != nil
	if isNew {
		name := strings.TrimSpace(t.NewDashboard.Name)
		path := strings.TrimSpace(t.NewDashboard.Path)
		if path == "" {
			path = slugifyDashboardPath(name)
		}
		list, _ := stored["dashboards"].([]any)
		path = ensureUniqueDashboardPath(list, path)
		id, ae := newNodeID("dashboard")
		if ae != nil {
			return nil, nil, ae
		}
		settings := configdoc.Obj{}
		for _, k := range settingJSONKeys() {
			settings[k] = nil
		}
		dash = configdoc.Obj{
			"id": id, "name": name, "path": path, "revision": 0, "order": nextOrder(stored),
			"settings": settings, "tabs": []any{},
		}
		stored["dashboards"] = append(list, dash)
	} else {
		dash = storedDashboards(stored)[t.DashboardID]
		if dash == nil {
			return nil, nil, bad("The dashboard you chose is no longer on HOPS. Reload the page and choose again.")
		}
	}
	// Taken before any tile is added: a stored address v3 refuses (a v2 rdp: tile) is kept.
	keep := configdoc.StoredTileURLs(dash)
	keepDesc := storedLongDescriptions(configdoc.Obj{"dashboards": []any{dash}})
	keepIcons := storedIconURLs(configdoc.Obj{"dashboards": []any{dash}})
	keepIconNames := storedIconNames(configdoc.Obj{"dashboards": []any{dash}})
	newSize := configdoc.NewItemSize(dash)
	tabID := t.TabID
	if t.NewTab != nil {
		id, ae := newNodeID("tab")
		if ae != nil {
			return nil, nil, ae
		}
		tabs, _ := dash["tabs"].([]any)
		dash["tabs"] = append(tabs, newTab(id, strings.TrimSpace(t.NewTab.Name)))
		tabID = id
	}
	tab := findTab(dash, tabID)
	if tab == nil {
		return nil, nil, bad("The tab you chose is no longer on the dashboard %q. Reload the page and choose again.", dashboardLabel(dash))
	}
	if t.FolderID != "" {
		// Into the picked folder: appended to its ordered list. Folders page
		// their contents; only when the new tiles raise its minimum (an
		// own-size folder shows them at their size) does its tab box grow, as a
		// transfer's does, but never refused for room: the neighbours it now
		// overlaps are pushed directly below it (configdoc.GrowFolderHolding).
		container, tabLevel, ae := resolveTarget(dash, tabID, t.FolderID)
		if ae != nil || tabLevel {
			return nil, nil, bad("The folder you chose is no longer on that tab. Reload the page and choose again.")
		}
		if ae := addTiles(container, results, newSize); ae != nil {
			return nil, nil, ae
		}
		root, _ := tab["root"].(configdoc.Obj)
		configdoc.GrowFolderHolding(root, t.FolderID) // pushes neighbours below: never refused for room
	} else {
		root, _, ae := resolveTarget(dash, tabID, "")
		if ae != nil {
			return nil, nil, ae
		}
		// Group by category, in the order each category first appears. A
		// category that no longer exists files under Other (each such row's
		// note says so on the results and in the preview, before Add).
		var order []string
		byCat := map[string][]*discovery.Result{}
		infos := map[string]discovery.CategoryInfo{}
		for _, res := range results {
			info, _ := discovery.ResolveCategory(res.Category, cats)
			if _, seen := byCat[info.Slug]; !seen {
				order = append(order, info.Slug)
				infos[info.Slug] = info
			}
			byCat[info.Slug] = append(byCat[info.Slug], res)
		}
		for _, cat := range order {
			info := infos[cat]
			if f := rootFolderNamed(root, info.DisplayName); f != nil {
				content, _ := f["content"].(configdoc.Obj)
				if ae := addTiles(content, byCat[cat], newSize); ae != nil {
					return nil, nil, ae
				}
				// As into a picked folder: its box grows when its minimum went up.
				id, _ := f["id"].(string)
				configdoc.GrowFolderHolding(root, id)
				continue
			}
			f, ae := newCategoryFolder(info, byCat[cat], newSize)
			if ae != nil {
				return nil, nil, ae
			}
			p, _ := f["placement"].(configdoc.Obj)
			w, _ := toFloat(p["w"])
			h, _ := toFloat(p["h"])
			f["placement"] = newFreeSpace(root, freeCellBudget).place(w, h, p)
			kids, _ := root["children"].([]any)
			root["children"] = append(kids, f)
		}
	}
	// Bump the target's revision (a new dashboard starts at 1).
	cur := 0
	if !isNew {
		id, _ := dash["id"].(string)
		n, rerr := storedRevision(id, dash)
		if rerr != nil {
			return nil, nil, rerr
		}
		cur = n
	}
	dash["revision"] = cur + 1
	if de := descriptionBoundsError(dash, keepDesc); de != nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "Adding the tiles stopped, the dashboard would be invalid: "+de.Error())
	}
	if we := outsidePictureError(dash); we != nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "Adding the tiles stopped: "+we.Error())
	}
	if ie := iconURLBoundsError(dash, keepIcons); ie != nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "Adding the tiles stopped, the dashboard would be invalid: "+ie.Error())
	}
	if ne := iconNameBoundsError(dash, keepIconNames); ne != nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "Adding the tiles stopped: "+ne.Error())
	}
	if err := configdoc.VerifyDashboardKeeping(dash, keep); err != nil {
		return nil, nil, checkRefusal(err, "Adding the tiles stopped, nothing was added: ", addTilesFaultText)
	}
	path, _ := dash["path"].(string)
	resp := map[string]interface{}{"promoted": len(results), "dashboardPath": path, "dashboardId": dash["id"]}
	return stored, resp, nil
}

// rootFolderNamed finds a folder among the root's direct children whose name
// matches (case-insensitive, trimmed), or nil.
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func rootFolderNamed(root configdoc.Obj, name string) configdoc.Obj {
	want := strings.ToLower(strings.TrimSpace(name))
	kids, _ := root["children"].([]any)
	for _, k := range kids {
		km, ok := k.(configdoc.Obj)
		if !ok || km["kind"] != "folder" || !renderableNode(km) {
			continue
		}
		if n, _ := km["name"].(string); strings.ToLower(strings.TrimSpace(n)) == want {
			return km
		}
	}
	return nil
}

// addTiles appends one tile per result to a folder's content, in result
// order. Folder contents are an ordered list with no placements.
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func addTiles(content configdoc.Obj, results []*discovery.Result, newSize string) *apiError {
	for _, res := range results {
		tile, ae := resultToTile(res, newSize)
		if ae != nil {
			return ae
		}
		delete(tile, "placement")
		kids, _ := content["children"].([]any)
		content["children"] = append(kids, tile)
	}
	return nil
}

// promoteTilesPerRow is how many Medium tiles wide the box of a folder that
// promote creates is.
const promoteTilesPerRow = 4

// newCategoryFolder builds the folder for one category holding its tiles: a
// Medium folder with Medium contents whose open box holds promoteTilesPerRow
// Medium tiles a row and all its tiles on page 1 (configdoc.FolderBoxFor). Its
// placement carries only the size (the caller places it).
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func newCategoryFolder(info discovery.CategoryInfo, results []*discovery.Result, newSize string) (configdoc.Obj, *apiError) {
	id, ae := newNodeID("folder")
	if ae != nil {
		return nil, ae
	}
	content := configdoc.Obj{"children": []any{}}
	if ae := addTiles(content, results, newSize); ae != nil {
		return nil, ae
	}
	icon, iconURL := categoryIconFields(info.Icon)
	f := configdoc.Obj{
		"id": id, "kind": "folder", "name": info.DisplayName,
		"size": newSize, "contentSize": "medium", "itemSizing": "own", // made in HOPS: each item at its own size; closed at New item size
		"display": "expanded", "shape": configdoc.ShapeCreated, "showTitle": true, // made in HOPS: Flat
		"content": content,
	}
	if icon != "" {
		f["icon"] = icon
	}
	if iconURL != "" {
		f["iconUrl"] = iconURL // an image (an uploaded or packaged icon)
	}
	// Its open box holds promoteTilesPerRow Medium tiles a row and every
	// tile on page 1, never below the open-folder minimum (which counts
	// its largest tile: it is an own-size folder).
	bw, bh := configdoc.FolderBoxFor(f, len(results), configdoc.FolderWidthFor("medium", promoteTilesPerRow))
	f["placement"] = configdoc.Obj{"x": 0, "y": 0, "w": float64(bw), "h": float64(bh)}
	return f, nil
}

// validatePromoteTarget enforces the "exactly one of ID-or-new" rule for
// dashboard and tab, plus the cascading rule (new dashboard ⇒ new tab), and
// bounds new names like POST /api/dashboards. Folders come from result
// categories (or the picked folder) at promote time.
func validatePromoteTarget(t *promoteTarget) error {
	dashNew := t.NewDashboard != nil
	tabNew := t.NewTab != nil

	if dashNew && strings.TrimSpace(t.NewDashboard.Name) == "" {
		return errors.New("newDashboard.name is required")
	}
	if dashNew && t.NewDashboard.Path != "" {
		if why := dashboardPathProblem(t.NewDashboard.Path); why != "" {
			return fmt.Errorf("the address for the new dashboard %q can't be used. %s", strings.TrimSpace(t.NewDashboard.Name), why)
		}
	}
	if tabNew && strings.TrimSpace(t.NewTab.Name) == "" {
		return errors.New("newTab.name is required")
	}
	if dashNew && utf8.RuneCountInString(strings.TrimSpace(t.NewDashboard.Name)) > MaxDashboardNameRunes {
		return fmt.Errorf("dashboard name is longer than %d characters", MaxDashboardNameRunes)
	}
	if tabNew && utf8.RuneCountInString(strings.TrimSpace(t.NewTab.Name)) > MaxDashboardNameRunes {
		return fmt.Errorf("tab name is longer than %d characters", MaxDashboardNameRunes)
	}

	if !dashNew && t.DashboardID == "" {
		return errors.New("either target.dashboardId or target.newDashboard is required")
	}
	if dashNew && !tabNew {
		return errors.New("creating a new dashboard requires creating a new tab inside it")
	}
	if !tabNew && t.TabID == "" {
		return errors.New("either target.tabId or target.newTab is required")
	}
	if tabNew && t.FolderID != "" {
		return errors.New("a folder can only be picked in an existing tab")
	}
	return nil
}

// slugifyDashboardPath converts a free-text dashboard name into a clean
// URL path. Examples:
//
//	"Home"          → "/home"
//	"Network Tools" → "/network-tools"
//	"Pi-hole + DNS" → "/pi-hole-dns"
func slugifyDashboardPath(name string) string {
	var b strings.Builder
	prevDash := true // suppress leading '-'
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "dashboard"
	}
	return "/" + s
}

// ensureUniqueDashboardPath appends -2, -3, … if the candidate clashes
// with an existing dashboard.
func ensureUniqueDashboardPath(dashboards []interface{}, candidate string) string {
	taken := make(map[string]bool)
	for _, d := range dashboards {
		if dm, ok := d.(map[string]interface{}); ok {
			if p, ok := dm["path"].(string); ok {
				taken[normPath(p)] = true
			}
		}
	}
	// A reserved first segment (HOPS's own pages and routes) counts as taken, so "Settings" → "/settings-2".
	free := func(c string) bool { return !taken[normPath(c)] && dashboardPathProblem(c) == "" }
	if free(candidate) {
		return candidate
	}
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s-%d", candidate, i)
		if reservedPath(candidate) {
			// The suffix goes on the first segment ("/admin/x" → "/admin-2/x"); on the end it would stay reserved.
			lead := len(candidate) - len(strings.TrimLeft(candidate, "/"))
			seg, rest, more := strings.Cut(candidate[lead:], "/")
			c = candidate[:lead] + fmt.Sprintf("%s-%d", seg, i)
			if more {
				c += "/" + rest
			}
		}
		if free(c) {
			return c
		}
	}
}

// handleSuggestCIDR: GET /api/discovery/suggest-cidr — also gives the
// gateway a scan adds (gateway), when there is one. It picks a sensible
// default for the scan form by walking the host's interfaces and
// returning the first RFC1918 IPv4 network that's bigger than /32.
// Never auto-submits; just a helpful default.
func (r *Router) handleSuggestCIDR(w http.ResponseWriter, _ *http.Request) {
	// Task 161 (H4): no guess is "" with why, never a made-up range.
	cidr, problem := suggestLocalCIDR()
	out := map[string]interface{}{"cidr": cidr}
	if problem != "" {
		out["cidrProblem"] = problem
	}
	// Task 116: the gateway every scan also checks (unless it covers only
	// this computer or is Listen only), so the page's count can include it.
	if r.discoveryOrch != nil {
		gw, kind, unknown := r.discoveryOrch.GatewayToCheck()
		if gw != "" {
			out["gateway"], out["gatewayKind"] = gw, kind
		}
		if unknown {
			// The routes couldn't be read: the page says its count may be
			// one short, never quietly.
			out["gatewayUnknown"] = true
		}
	}
	writeJSON(w, out)
}

// interfaceAddrs is this computer's addresses; a variable for tests.
var interfaceAddrs = net.InterfaceAddrs

// Why New scan's Addresses box starts empty (Task 161): the interfaces
// couldn't be read, or none has a home-network address.
const (
	cidrProblemUnreadable = "HOPS couldn't read this computer's network addresses. Type yours in, e.g. 192.168.1.0/24. Details are in Settings › Logs."
	cidrProblemNone       = "This computer has no address on a home network (like 192.168.x.x or 10.x.x.x), so HOPS can't suggest one. Type the addresses to scan, e.g. 192.168.1.0/24."
)

// suggestLocalCIDR returns the first RFC1918 IPv4 network found on a
// non-loopback interface, sized to /24 if the interface advertises a
// larger network (a /16 default would surprise people). With none, it
// returns "" and why (never a made-up range, Task 161).
func suggestLocalCIDR() (string, string) {
	addrs, err := interfaceAddrs()
	if err != nil {
		slog.Error("discovery: couldn't read this computer's network addresses", "component", "discovery", "error", err)
		return "", cidrProblemUnreadable
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() {
			continue
		}
		ip4 := ipnet.IP.To4()
		if ip4 == nil {
			continue
		}
		if !isPrivateIPv4(ip4) {
			continue
		}
		// Clamp to /24 minimum prefix length so we don't suggest a /16
		// or /8 by accident.
		ones, _ := ipnet.Mask.Size()
		if ones < 24 {
			ones = 24
		}
		mask := net.CIDRMask(ones, 32)
		network := ip4.Mask(mask)
		return fmt.Sprintf("%s/%d", network.String(), ones), ""
	}
	return "", cidrProblemNone
}

func isPrivateIPv4(ip net.IP) bool {
	switch {
	case ip[0] == 10:
		return true
	case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
		return true
	case ip[0] == 192 && ip[1] == 168:
		return true
	}
	return false
}

// validateTargets accepts the scan-targets input — a comma-separated
// list of CIDRs, ranges ("10.0.0.1-50" or "10.0.0.1-10.0.1.50"), and
// single IPs — and rejects malformed or forbidden entries before the
// orchestrator picks the scan up. Link-local / multicast / unspecified
// addresses are blocked at the API edge so the orchestrator never has
// to wonder why the SSRF dial guard refused one of its own hosts.
func validateTargets(input string) error {
	input = strings.TrimSpace(input)
	if input == "" {
		return errors.New("Add at least one address to scan.")
	}
	pieces := strings.Split(input, ",")
	sawInclude := false
	sawAny := false
	for _, raw := range pieces {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		sawAny = true
		// Strip a leading `!` or `NOT ` exclusion marker before validating
		// the underlying CIDR / range / single-IP form. The orchestrator
		// re-parses the prefix when expanding; we just need to validate
		// the address part here.
		isExclude := false
		body := p
		if strings.HasPrefix(body, "!") {
			isExclude = true
			body = strings.TrimSpace(strings.TrimPrefix(body, "!"))
		} else if low := strings.ToLower(body); strings.HasPrefix(low, "not ") {
			isExclude = true
			body = strings.TrimSpace(body[len("not "):])
		}
		if body == "" {
			return fmt.Errorf("%q: \"!\" needs an address after it", p)
		}
		if err := validateOneTarget(body); err != nil {
			return fmt.Errorf("%q: %v", p, err)
		}
		if !isExclude {
			sawInclude = true
		}
	}
	if !sawAny {
		return errors.New("Add at least one address to scan.")
	}
	if !sawInclude {
		return errors.New("Everything listed is set to skip. Add at least one address to scan (without !).")
	}
	// The authoritative check: the exact expansion the scan worker runs
	// (size cap, blocked addresses after exclusions).
	return discovery.ValidateTargets(input)
}

func validateOneTarget(t string) error {
	switch {
	case strings.Contains(t, "/"):
		_, ipnet, err := net.ParseCIDR(t)
		if err != nil {
			return errors.New("write a network like 192.168.1.0/24")
		}
		if ipnet.IP.To4() == nil {
			return errors.New("only IPv4 networks like 192.168.1.0/24 can be scanned")
		}
		ones, _ := ipnet.Mask.Size()
		if ones < 16 {
			return fmt.Errorf("that network is too big: the number after / must be 16 to 32 (it is %d)", ones)
		}
		if ipnet.IP.IsLinkLocalUnicast() || ipnet.IP.IsMulticast() || ipnet.IP.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		return nil
	case strings.Contains(t, "-"):
		// Range form. The orchestrator's expandRange does the real
		// parsing; we sanity-check the format AND that end ≥ start
		// here so the API can reject obvious mistakes before scan
		// creation. Both forms ("A.B.C.D-X" octet shorthand and
		// "A.B.C.D-W.X.Y.Z" full IP) are validated.
		parts := strings.SplitN(t, "-", 2)
		if len(parts) != 2 {
			return errors.New("write a range like 192.168.1.10-50")
		}
		start := net.ParseIP(strings.TrimSpace(parts[0]))
		if start == nil || start.To4() == nil {
			return errors.New("the start of the range isn't an address HOPS can scan (e.g. 192.168.1.10)")
		}
		if start.IsLinkLocalUnicast() || start.IsMulticast() || start.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		endStr := strings.TrimSpace(parts[1])
		startV4 := start.To4()
		var endV4 net.IP
		if strings.Contains(endStr, ".") {
			endIP := net.ParseIP(endStr)
			if endIP == nil || endIP.To4() == nil {
				return errors.New("the end of the range isn't an address HOPS can scan (e.g. 192.168.1.50)")
			}
			endV4 = endIP.To4()
		} else {
			// Octet shorthand: "10.0.0.1-50" → end = 10.0.0.50
			n, err := strconv.Atoi(endStr)
			if err != nil || n < 0 || n > 255 {
				return fmt.Errorf("the last number of a range must be 0 to 255 (it is %q)", endStr)
			}
			endV4 = net.IPv4(startV4[0], startV4[1], startV4[2], byte(n)).To4()
		}
		// Compare as uint32 so ordering is unambiguous across octet
		// boundaries.
		startNum := uint32(startV4[0])<<24 | uint32(startV4[1])<<16 | uint32(startV4[2])<<8 | uint32(startV4[3])
		endNum := uint32(endV4[0])<<24 | uint32(endV4[1])<<16 | uint32(endV4[2])<<8 | uint32(endV4[3])
		if endNum < startNum {
			return fmt.Errorf("the range ends (%s) before it starts (%s)", endV4, startV4)
		}
		return nil
	default:
		ip := net.ParseIP(t)
		if ip == nil || ip.To4() == nil {
			return errors.New("that isn't an address HOPS can scan (e.g. 192.168.1.5)")
		}
		if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		return nil
	}
}

func isTerminalState(state string) bool {
	switch state {
	case discovery.StateComplete, discovery.StateCancelled, discovery.StateFailed, discovery.StatePromoted:
		return true
	}
	return false
}

// resultToTile builds a v3 tile from one scan result + any admin overrides
// (the caller sets its placement).
//
// Icon: the result's settled icon (TileIcon / TileIconURL, set by the caller
// with discovery.SettleResultIcon: the rule the tile dialog's lookup and Add
// to HOPS use), which is also the icon the results list shows. An override
// that names "icon" or "iconUrl" replaces both fields: the results page sends
// the icon it shows, or the one picked in the tile dialog (Edit…).
//
// The other overrides are the tile dialog's fields (resultOverrideKeys). They
// are type-checked here; their values are then checked by the same checks a
// normal tile save runs, on the whole dashboard (promoteInto).
func resultToTile(r *discovery.Result, newSize string) (configdoc.Obj, *apiError) {
	ov := r.CurateOverrides
	name := r.SuggestedName
	if v, ok := ov["name"].(string); ok && v != "" {
		name = v
	}
	url := r.SuggestedURL
	if v, ok := ov["url"].(string); ok && v != "" {
		url = v
	}
	if ae := checkResultOverrides(name, url, ov); ae != nil {
		return nil, ae
	}
	desc := r.SuggestedDesc
	if v, ok := ov["description"].(string); ok {
		desc = v
	}
	openMode := "newtab"
	if v, ok := ov["openMode"].(string); ok && v != "" {
		openMode = v
	}
	size := newSize // the dashboard's New item size unless the scan result was curated to a size
	if v, ok := ov["size"].(string); ok && v != "" {
		size = v
	}
	id, ae := newNodeID("tile")
	if ae != nil {
		return nil, ae
	}
	tile := configdoc.Obj{
		"id":          id,
		"kind":        "tile",
		"type":        "link",
		"name":        name,
		"url":         url,
		"description": desc,
		"openMode":    openMode,
		"size":        size,
		"order":       0,
	}
	iconName, iconURL := r.TileIcon, r.TileIconURL
	_, hasIcon := ov["icon"]
	_, hasIconURL := ov["iconUrl"]
	if hasIcon || hasIconURL {
		iconName, iconURL = "", ""
		if v, _ := ov["icon"].(string); v != "" {
			iconName, iconURL = discovery.RouteTileIcon(v)
		}
		if v, _ := ov["iconUrl"].(string); v != "" {
			iconName, iconURL = "", v
			if n, _ := ov["icon"].(string); strings.Contains(n, ":") {
				iconName = n // both given: kept as the tile dialog sent them (the image shows)
			}
		}
	}
	if iconName != "" {
		tile["icon"] = iconName
	}
	if iconURL != "" {
		tile["iconUrl"] = iconURL
	}
	// The tile dialog's other fields, as given (absent = the tile's default).
	for _, k := range resultTileKeys {
		if v, ok := ov[k]; ok && v != nil {
			tile[k] = v
		}
	}
	// The tile on its own, by a normal tile save's checks, named by the row
	// and the dialog's labels (never an id or a JSON key).
	if p := rowTileProblem(tile); p != "" {
		return nil, rowTileRefusal(name, url, p)
	}
	return tile, nil
}

// resultTileKeys are the tile fields an override may set as they are (the
// tile dialog's away address, status check, colours and no-icon choice).
var resultTileKeys = []string{
	configdoc.AwayURLKey, "statusCheck", "color", "opacity", "textOpacity", "iconOpacity", "textColor", "iconBgColor", "noIcon",
}

// resultOverrideKeys is every key an override may hold, with the type it
// must have and the tile dialog's label for it: name, url and the fields
// above, plus "edited" (the results page's mark that the row was edited in
// the tile dialog; not a tile field).
var resultOverrideKeys = map[string]struct{ want, label string }{
	"name": {"text", "Name"}, "url": {"text", "Address"}, "description": {"text", "Description"},
	"icon": {"text", "Icon"}, "iconUrl": {"text", "Icon"}, "openMode": {"text", "Open mode"},
	"size": {"text", "Size"}, configdoc.AwayURLKey: {"text", "Away address"}, "color": {"text", "Colour"},
	"iconBgColor": {"text", "Icon background"}, "textColor": {"text", "Text colour"},
	"opacity": {"a number", "Background opacity"}, "textOpacity": {"a number", "Text opacity"},
	"iconOpacity": {"a number", "Icon opacity"}, "noIcon": {"on or off", "No icon"},
	"edited": {"on or off", "Edited"}, "statusCheck": {"a set of status check settings", "Status check"},
}

// checkResultOverrides refuses an override HOPS doesn't know or of the wrong
// type, naming the row by its name and address and the field by the tile
// dialog's label. A null value is the field left out.
func checkResultOverrides(name, address string, ov map[string]interface{}) *apiError {
	keys := make([]string, 0, len(ov))
	for k := range ov {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		spec, known := resultOverrideKeys[k]
		if !known {
			return rowTileRefusal(name, address, fmt.Sprintf("HOPS doesn't recognise the setting %q", k))
		}
		v := ov[k]
		if v == nil {
			continue
		}
		ok := false
		switch spec.want {
		case "text":
			_, ok = v.(string)
		case "a number":
			_, ok = v.(float64)
		case "on or off":
			_, ok = v.(bool)
		default:
			_, ok = v.(map[string]interface{})
		}
		if !ok {
			return rowTileRefusal(name, address, fmt.Sprintf("%s must be %s", spec.label, spec.want))
		}
	}
	return nil
}

// goneInTx is the refusal for an Add whose rows changed while it ran, read
// in its own transaction: the rows no longer in the scan (named from the
// replacement records) and the rows another Add added.
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func (r *Router) goneInTx(tx *sql.Tx, scanID string, ids []string) *apiError {
	var gone, added []string
	for _, id := range ids {
		res, err := r.discoveryStore.GetResultTx(tx, scanID, id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			gone = append(gone, id)
		case err != nil:
			return newAPIError(http.StatusInternalServerError, "The ticked results couldn't be checked, so nothing was added. Try again.")
		case res.CurateState == discovery.CuratePromoted:
			added = append(added, fmt.Sprintf("%q at %s", displayResultName(res), displayResultURL(res)))
		}
	}
	var parts []string
	if len(gone) > 0 {
		known, _ := r.discoveryStore.ReplacedResultsTx(tx, scanID)
		parts = append(parts, strings.TrimSuffix(goneText(known, gone), " Reload the results, check the ticks and try again."))
	}
	if len(added) > 0 {
		verb := " was"
		if len(added) > 1 {
			verb = " were"
		}
		parts = append(parts, strings.Join(added, ", ")+verb+" added by another Add while this one ran.")
	}
	msg := strings.Join(parts, " ") + " Nothing was added. Reload the results, check the ticks and try again."
	return &apiError{status: http.StatusConflict, body: map[string]interface{}{"error": msg, "status": http.StatusConflict, "code": "results_gone"}}
}

func displayResultName(res *discovery.Result) string {
	if v, ok := res.CurateOverrides["name"].(string); ok && v != "" {
		return v
	}
	return res.SuggestedName
}

func displayResultURL(res *discovery.Result) string {
	if v, ok := res.CurateOverrides["url"].(string); ok && v != "" {
		return v
	}
	return res.SuggestedURL
}

// writeResultsGone is a refusal because results are no longer in the scan,
// marked (code "results_gone") so the page refreshes its list and says so
// once, and never hides a different refusal behind that.
func writeResultsGone(w http.ResponseWriter, msg string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeJSON(w, map[string]interface{}{"error": msg, "status": status, "code": "results_gone"})
}

// saveFoundIcons saves each row's page icon (a data: address, settled or
// chosen in Edit…) into the icon library and points the row's tile at it.
// A refusal names the row.
//
// Removed in rework phase 3.7 (R3.3 ruling, 2026-12-03): the running app uses promoteInTables.
func (r *Router) saveFoundIcons(results []*discovery.Result) *apiError {
	for _, res := range results {
		tile, ae := resultToTile(res, "medium")
		if ae != nil {
			return ae
		}
		u, _ := tile["iconUrl"].(string)
		if !strings.HasPrefix(strings.ToLower(u), "data:") {
			continue
		}
		name, _ := tile["name"].(string)
		lib, _, err := r.ensureFoundIcon(u, name)
		if err != nil {
			addr, _ := tile["url"].(string)
			return rowTileRefusal(name, addr, err.Error())
		}
		if v, ok := res.CurateOverrides["iconUrl"].(string); ok && v == u {
			ov := make(map[string]interface{}, len(res.CurateOverrides))
			for k, x := range res.CurateOverrides {
				ov[k] = x
			}
			ov["iconUrl"] = lib
			res.CurateOverrides = ov
		} else {
			res.TileIconURL = lib
		}
	}
	return nil
}

// goneResultsText says, in words, that results are no longer in the scan,
// naming each by its name and address (and what replaced it) when HOPS
// knows, never by id.
func (r *Router) goneResultsText(scanID string, ids []string) string {
	var known map[string]discovery.Replacement
	if r.discoveryOrch != nil {
		known = r.discoveryOrch.Replaced(scanID)
	}
	return goneText(known, ids)
}

// goneText is goneResultsText's words, given the scan's replacement records.
func goneText(known map[string]discovery.Replacement, ids []string) string {
	var named []string
	unknown := 0
	for _, id := range ids {
		if rep, ok := known[id]; ok {
			named = append(named, fmt.Sprintf("%q at %s (now %q at %s)", rep.Name, rep.URL, rep.ByName, rep.ByURL))
		} else {
			unknown++
		}
	}
	var b strings.Builder
	if len(ids) == 1 {
		b.WriteString("1 of the results is no longer there")
	} else {
		b.WriteString(counted.Text(len(ids)) + " of the results are no longer there")
	}
	// Only a network scan from before 3.2 replaced rows (a name found on its home domain; scans no
	// longer do, Task 110), so only for those does it say "the scan"; otherwise the words name
	// neither a scan nor a check (Task 106 fix round 1, I1).
	if len(named) > 0 {
		b.WriteString(": the scan replaced ")
		b.WriteString(strings.Join(named, ", "))
		b.WriteString(" when it found the same service by its name on your domain")
		if unknown == 1 {
			b.WriteString(", and 1 more was removed")
		} else if unknown > 1 {
			b.WriteString(", and " + counted.Text(unknown) + " more were removed")
		}
	} else {
		b.WriteString(" (replaced or removed after the page listed them)")
	}
	b.WriteString(". Reload the results, check the ticks and try again.")
	return b.String()
}

// newScanID is a thin wrapper so the API and the orchestrator both go
// through the same routine. The actual implementation lives in the
// discovery package.
func newScanID() string {
	return discovery.NewID()
}

// noteResultCategories gives each result whose category no longer exists its
// note (it shows, and is added, as Other); the stored category is kept.
func (r *Router) noteResultCategories(results []*discovery.Result) *apiError {
	cats, err := r.discoveryCategoryList()
	if err != nil {
		return plainAPIError(http.StatusInternalServerError, "Couldn't read the discovery categories", err)
	}
	for _, res := range results {
		_, res.CategoryNote = discovery.ResolveCategory(res.Category, cats)
	}
	return nil
}

// groupThousands writes n with a comma between each group of three digits
// (5000 → "5,000"), as the pages write counts.
func groupThousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
