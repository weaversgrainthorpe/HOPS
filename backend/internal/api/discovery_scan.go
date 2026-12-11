package api

import (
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
