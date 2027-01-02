package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The browser's run API. A run is asked for by tile, never by action: HOPS
// reads the tile's computer, action, time limit and "Only people signed in to HOPS"
// from the dashboard, so nothing can run that no tile names.
//
//	POST /api/runs                {dashboardId, tileId} → {runId, existing}
//	GET  /api/runs?dashboardId=   → RunInfo[]
//	GET  /api/runs/{id}/events    server-sent events (id: seq; out|err|end|trimmed)
//	POST /api/runs/{id}/stop
//	GET  /api/runs/tile?dashboardId=&tileId=  → {computer, computerName}, or the refusal a start would get
//	GET  /api/runs/computers?dashboardId=     → {tiles: {tileId: {state, computerName?}}} (the tiles' dots)
//
// Anyone who can see a dashboard may use these, except for a signed-in-only
// tile's runs, which a signed-out caller can neither start, stop, follow nor
// see listed. A signed-in caller's POSTs need the CSRF token like any
// admin write; every POST must be JSON (a cross-site form can't send that).

const (
	// runsPerMinute: new runs one client may start per minute (Review
	// Focus 4). Reopening a tile's running run doesn't count.
	runsPerMinute = 30
	// streamsPerClientMax: run event streams one client may hold open at
	// once, so one client can't take every viewer place of a run.
	streamsPerClientMax = 8
	// tileChecksPerMinute: GET /api/runs/tile per client per minute. Anyone
	// may ask and each check reads the tile from the database, so a loop is
	// held back.
	tileChecksPerMinute = 60
	// bootHeader names this start of HOPS on every /api/runs answer, so a
	// page can tell "HOPS restarted" from "the run ended long ago" when
	// HOPS no longer has a run it was following.
	bootHeader = "X-HOPS-Boot-Id"
)

// sseHeartbeat: a comment line this often keeps proxies and the browser's idle check from dropping a
// quiet stream. A viewer's stream also checks then that its dashboard is still one they may see (a
// variable so a test can shorten it).
var sseHeartbeat = 15 * time.Second

// takeStream counts a client's open event stream; false: it has too many.
func (r *Router) takeStream(ip string) bool {
	ip = clientBucket(ip)
	r.streamsMu.Lock()
	defer r.streamsMu.Unlock()
	if r.streamsPerClient[ip] >= streamsPerClientMax {
		return false
	}
	r.streamsPerClient[ip]++
	return true
}

func (r *Router) dropStream(ip string) {
	ip = clientBucket(ip)
	r.streamsMu.Lock()
	defer r.streamsMu.Unlock()
	if r.streamsPerClient[ip]--; r.streamsPerClient[ip] <= 0 {
		delete(r.streamsPerClient, ip)
	}
}

// uninstalledNext is what to do for a tile whose computer's helper was uninstalled (added again, it is a new computer
// to HOPS, so the tile chooses it again).
const uninstalledNext = "To use this tile again, add the computer again (Settings › HOPS helpers › Add a computer), then choose it " +
	"in the tile (in edit mode: the tile's Edit… › Computer)."

// visitorCantRun is what someone who isn't signed in reads when the tile's computer has to be set up first: they can't
// do that, so it says who can (Task 6.1, R5-8; the page's own is runs.ts visitorCantRun).
const visitorCantRun = "This tile can't run: the computer it runs on isn't set up for it now. Tell whoever runs this HOPS."

// runErrorText is the wording for each run refusal, for the admin.
func runErrorText(code, computer string) string {
	switch code {
	case helpers.CodeOffline:
		return fmt.Sprintf("\"%s\" isn't connected to HOPS right now. Check it is switched on and the HOPS helper is running.", computer)
	case helpers.CodeUninstalled:
		return fmt.Sprintf("The HOPS helper was uninstalled from \"%s\", so its scripts can't run. %s", computer, uninstalledNext)
	case helpers.CodeUnknown:
		return "This tile's computer isn't set up on this HOPS."
	case helpers.CodeSignIn:
		return "Sign in to run this."
	case helpers.CodeBusy:
		return "HOPS is holding as much script output as it can (8 MB). Try again when a run ends."
	case helpers.CodeRateLimited:
		return "Too many runs started from here in the last minute. Wait a moment."
	case helpers.CodeOutdated:
		return fmt.Sprintf("The helper on \"%s\" is too old for this HOPS. Update it (Settings › HOPS helpers).", computer)
	case helpers.CodeNoRun:
		return "HOPS doesn't have this run any more: it ended over 10 minutes ago, or HOPS restarted."
	case helpers.CodeTooMany:
		return "Too many pages are following this run's output at once. Close some and try again."
	}
	return "The run couldn't be started."
}

func runErrorStatus(code string) int {
	switch code {
	case helpers.CodeSignIn:
		return http.StatusUnauthorized
	case helpers.CodeRateLimited:
		return http.StatusTooManyRequests
	case helpers.CodeBusy, helpers.CodeTooMany:
		return http.StatusServiceUnavailable
	case helpers.CodeNoRun:
		return http.StatusNotFound
	}
	return http.StatusConflict // offline, unknown, outdated
}

// visitorNotNow is what someone who isn't signed in reads when HOPS itself couldn't do it: the why is the admin's
// only, and in the log.
const visitorNotNow = "HOPS can't do that right now. Try again in a minute."

// writeRunError answers a refusal from helpers.Runs (or a failure). When
// the refusal is about a known computer its name comes too ("computer"), so
// the page can word it with the tile's own action. A failure's own text is
// in the log only.
func writeRunError(w http.ResponseWriter, err error, signedIn bool) {
	var e *helpers.Error
	if errors.As(err, &e) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(runErrorStatus(e.Code))
		text := runErrorText(e.Code, e.Computer)
		if !signedIn && (e.Code == helpers.CodeUninstalled || e.Code == helpers.CodeOutdated || e.Code == helpers.CodeUnknown) {
			text = visitorCantRun
		}
		body := map[string]string{"error": e.Code, "message": text}
		if e.Computer != "" {
			body["computer"] = e.Computer
		}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.Error("failed to encode error response", "error", err)
		}
		return
	}
	slog.Error("script run request failed", "component", "helpers", "error", storeDetail(err))
	text := visitorNotNow
	if signedIn {
		text = "HOPS hit a problem running this. " + plainerr.TryAgain
	}
	writeCode(w, http.StatusInternalServerError, "server-error", text)
}

// runCaller says who asks. A request with a valid session that owes no
// password change is signed in (the same bar as the protected routes), and
// its POSTs must carry the CSRF token; every POST must be JSON. On a
// refusal it has answered.
func (r *Router) runCaller(w http.ResponseWriter, req *http.Request) (helpers.Caller, bool) {
	signedIn, err := r.adminState(req)
	if err != nil {
		slog.Error("couldn't check a sign-in: the database didn't answer", "component", "auth", "error", err)
		writeCode(w, http.StatusServiceUnavailable, "sign-in-unreadable", sessionStoreText())
		return helpers.Caller{}, false
	}
	if req.Method == http.MethodPost {
		if mt, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type")); mt != "application/json" {
			writeCode(w, http.StatusUnsupportedMediaType, "json-only", "Send this as application/json.")
			return helpers.Caller{}, false
		}
		if signedIn && !r.checkCSRF(w, req) {
			return helpers.Caller{}, false
		}
	}
	ip := r.clientIP(req)
	return helpers.Caller{SignedIn: signedIn, Admit: func() bool { return r.runLimiter.Allow(ip) }}, true
}

// handleRuns: POST starts the tile's run; GET lists a dashboard's runs.
func (r *Router) handleRuns(w http.ResponseWriter, req *http.Request) {
	w.Header().Set(bootHeader, r.bootID)
	switch req.Method {
	case http.MethodPost:
		r.handleRunStart(w, req)
	case http.MethodGet:
		by, ok := r.runCaller(w, req)
		if !ok {
			return
		}
		dash := req.URL.Query().Get("dashboardId")
		if dash == "" {
			writeCode(w, http.StatusBadRequest, "bad-request", "Say which dashboard: ?dashboardId=…")
			return
		}
		sessionDependent(w)
		// An admin-only dashboard's runs: to a viewer, the empty list a made-up id gets (admin_only.go).
		hidden, ok := r.dashboardHiddenFromViewer(w, dash, by.SignedIn)
		if !ok {
			return
		}
		if hidden {
			writeJSON(w, []helpers.RunInfo{})
			return
		}
		runs, err := r.helperRuns.Visible(dash, by)
		if err != nil {
			writeRunError(w, err, by.SignedIn)
			return
		}
		writeJSON(w, runs)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) handleRunStart(w http.ResponseWriter, req *http.Request) {
	by, ok := r.runCaller(w, req)
	if !ok {
		return
	}
	// Only these two: an action (or anything else) in the body is ignored.
	var body struct {
		DashboardID string `json:"dashboardId"`
		TileID      string `json:"tileId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&body); err != nil || body.DashboardID == "" || body.TileID == "" {
		writeCode(w, http.StatusBadRequest, "bad-request", `Send {"dashboardId": "…", "tileId": "…"}.`)
		return
	}
	tile, ok := r.scriptTile(w, body.DashboardID, body.TileID, by.SignedIn)
	if !ok {
		return
	}
	id, existing, err := r.helperRuns.Start(tile, by)
	if err != nil {
		writeRunError(w, err, by.SignedIn)
		return
	}
	writeJSON(w, map[string]any{"runId": id, "existing": existing})
}

// scriptTile reads a remote script tile from its dashboard in the tables (store.ScriptTileOn). An Admin only
// dashboard's tile is unknown to a viewer: the answer a made-up dashboard gets (admin_only.go). On a refusal it
// has answered.
func (r *Router) scriptTile(w http.ResponseWriter, dashboardID, tileID string, signedIn bool) (helpers.TileRef, bool) {
	at, err := store.ScriptTileOn(context.Background(), r.storeDB, dashboardID, tileID)
	if err != nil {
		slog.Error("script run: can't read the dashboards", "component", "helpers", "error", storeDetail(err))
		writeCode(w, http.StatusServiceUnavailable, "config-unreadable", runTablesUnreadable(signedIn))
		return helpers.TileRef{}, false
	}
	if !at.DashboardFound || at.Kind == "" || (at.AdminOnly && !signedIn) {
		writeCode(w, http.StatusNotFound, "tile-unknown", "This tile isn't on that dashboard any more. Reload the page.")
		return helpers.TileRef{}, false
	}
	if at.Script == nil {
		writeCode(w, http.StatusBadRequest, "not-a-script-tile", "This tile doesn't run a script any more. Reload the page.")
		return helpers.TileRef{}, false
	}
	sc := at.Script
	ref := helpers.TileRef{DashboardID: dashboardID, TileID: tileID, Computer: sc.Computer, Action: sc.Action,
		SignedInOnly: sc.SignedInOnly, ShowOutput: sc.ShowOutput}
	if sc.StopAfterMinutes != nil {
		ref.StopAfterMinutes = int64(*sc.StopAfterMinutes)
	}
	return ref, true
}

// scriptTilesNow is a dashboard's remote script tiles as they are set now, for what a viewer may see of their runs
// (helpers.TilesNow): one small read a request, and one for each open stream of a viewer when the dashboards change.
func (r *Router) scriptTilesNow(dashboardID string) (map[string]helpers.TileRef, error) {
	found, err := store.ScriptTilesOf(context.Background(), r.storeDB, dashboardID)
	if err != nil || found.AdminOnly {
		return nil, err
	}
	tiles := make(map[string]helpers.TileRef, len(found.Tiles))
	for _, t := range found.Tiles {
		tiles[t.ID] = helpers.TileRef{DashboardID: dashboardID, TileID: t.ID, SignedInOnly: t.Script.SignedInOnly, ShowOutput: t.Script.ShowOutput}
	}
	return tiles, nil
}

// runTablesUnreadable: the tables couldn't be read for a run's start or check.
func runTablesUnreadable(signedIn bool) string {
	if !signedIn {
		return "HOPS can't run this right now. Try again in a minute."
	}
	return "HOPS can't read its dashboards right now, so it can't run this. " + plainerr.ReloadAgain
}

// dashboardsUnreadable: the same for the dots, a run list or a run's stop.
func dashboardsUnreadable(signedIn bool) string {
	if !signedIn {
		return visitorNotNow
	}
	return "HOPS can't read its dashboards right now. " + plainerr.ReloadAgain
}

// handleRunItem: GET /api/runs/{id}/events, POST /api/runs/{id}/stop.
func (r *Router) handleRunItem(w http.ResponseWriter, req *http.Request) {
	w.Header().Set(bootHeader, r.bootID)
	if req.URL.Path == "/api/runs/tile" {
		r.handleRunTile(w, req)
		return
	}
	if req.URL.Path == "/api/runs/computers" {
		r.handleRunComputers(w, req)
		return
	}
	id, sub, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/api/runs/"), "/")
	switch {
	case id == "" || (sub != "events" && sub != "stop"):
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	case sub == "events" && req.Method == http.MethodGet:
		r.handleRunEvents(w, req, id)
	case sub == "stop" && req.Method == http.MethodPost:
		by, ok := r.runCaller(w, req)
		if !ok || !r.runReachable(w, id, by) {
			return
		}
		if err := r.helperRuns.Stop(id, by); err != nil {
			writeRunError(w, err, by.SignedIn)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleRunTile: GET /api/runs/tile?dashboardId=&tileId= says whether the
// tile could run now and on which computer (its name), without starting
// it; a refusal is the one a start would get. Run ids are hex, so "tile"
// is never one.
func (r *Router) handleRunTile(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	by, ok := r.runCaller(w, req)
	if !ok {
		return
	}
	if !r.tileCheckLimiter.Allow(r.clientIP(req)) {
		writeCode(w, http.StatusTooManyRequests, helpers.CodeRateLimited,
			"Too many tile checks from here in the last minute. Wait a moment.")
		return
	}
	q := req.URL.Query()
	if q.Get("dashboardId") == "" || q.Get("tileId") == "" {
		writeCode(w, http.StatusBadRequest, "bad-request", "Say which tile: ?dashboardId=…&tileId=…")
		return
	}
	tile, ok := r.scriptTile(w, q.Get("dashboardId"), q.Get("tileId"), by.SignedIn)
	if !ok {
		return
	}
	sessionDependent(w)
	name, err := r.helperRuns.Check(tile, by)
	if err != nil {
		writeRunError(w, err, by.SignedIn)
		return
	}
	writeJSON(w, map[string]string{"computer": tile.Computer, "computerName": name})
}

// handleRunComputers: GET /api/runs/computers?dashboardId= says, for every
// remote script tile on the dashboard the caller could run, whether its
// computer is connected now (online | offline | unknown | outdated), so the
// tiles show it before anyone clicks. One request per dashboard, however many
// tiles: one read of the stored dashboards and one of the helpers table. A
// signed-in-only tile is absent for a signed-out caller. A failure is an
// error answer, never an empty list posing as "no tiles".
func (r *Router) handleRunComputers(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	by, ok := r.runCaller(w, req)
	if !ok {
		return
	}
	sessionDependent(w)
	dashboardID := req.URL.Query().Get("dashboardId")
	if dashboardID == "" {
		writeCode(w, http.StatusBadRequest, "bad-request", "Say which dashboard: ?dashboardId=…")
		return
	}
	found, err := store.ScriptTilesOf(req.Context(), r.storeDB, dashboardID)
	if err != nil && pageClosed(req.Context(), err, "its remote script tiles") {
		writeCode(w, http.StatusServiceUnavailable, "config-unreadable", pageClosedText)
		return
	}
	if err != nil {
		slog.Error("remote script tile dots: can't read the dashboards", "component", "helpers", "error", storeDetail(err))
		writeCode(w, http.StatusServiceUnavailable, "config-unreadable", dashboardsUnreadable(by.SignedIn))
		return
	}
	// An Admin only dashboard is unknown to a viewer (admin_only.go).
	if !found.Found || (found.AdminOnly && !by.SignedIn) {
		writeCode(w, http.StatusNotFound, "dashboard-unknown", "This dashboard isn't on HOPS any more. Reload the page.")
		return
	}
	tiles := make([]helpers.TileRef, 0, len(found.Tiles))
	for _, t := range found.Tiles {
		tiles = append(tiles, helpers.TileRef{DashboardID: dashboardID, TileID: t.ID, Computer: t.Script.Computer,
			SignedInOnly: t.Script.SignedInOnly})
	}
	states, err := r.helperRuns.ComputerStates(tiles, by)
	if err != nil {
		slog.Error("remote script tile dots: can't read the helpers", "component", "helpers", "error", storeDetail(err))
		text := visitorNotNow
		if by.SignedIn {
			text = "HOPS couldn't read its list of computers. " + plainerr.ReloadAgain
		}
		writeCode(w, http.StatusInternalServerError, "server-error", text)
		return
	}
	writeJSON(w, map[string]any{"tiles": states})
}

// runReachable: a run on an admin-only dashboard is, to a viewer, a run HOPS doesn't have (the
// answer a made-up run id gets; admin_only.go). On a refusal it has answered.
func (r *Router) runReachable(w http.ResponseWriter, runID string, by helpers.Caller) bool {
	if by.SignedIn {
		return true
	}
	dash, held := r.helperRuns.DashboardOf(runID)
	if !held {
		return true // helpers.Runs answers "no such run" itself
	}
	hidden, ok := r.dashboardHiddenFromViewer(w, dash, false)
	if !ok {
		return false
	}
	if hidden {
		writeRunError(w, &helpers.Error{Code: helpers.CodeNoRun}, false)
		return false
	}
	return true
}

// sessionDependent marks an answer that differs signed in and out (a
// signed-in-only tile is in one and not the other): never cached or shared.
func sessionDependent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
}

// handleRunEvents streams a run as server-sent events: what HOPS holds
// after Last-Event-ID (a trimmed event first if lines were dropped that the
// caller hasn't had), then live events, then the end, which closes the
// stream. A viewer that falls behind is picked up again from its last
// event, so it never holds the broker up. A stream opened signed in is
// checked again at each heartbeat.
func (r *Router) handleRunEvents(w http.ResponseWriter, req *http.Request, id string) {
	by, ok := r.runCaller(w, req)
	if !ok || !r.runReachable(w, id, by) {
		return
	}
	var last uint64
	if v := req.Header.Get("Last-Event-ID"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeCode(w, http.StatusBadRequest, "bad-request", "Last-Event-ID must be a number.")
			return
		}
		last = n
	}
	ip := r.clientIP(req)
	if !r.takeStream(ip) {
		writeCode(w, http.StatusTooManyRequests, "too-many-streams",
			"Too many run outputs are open from here at once. Close some and try again.")
		return
	}
	defer r.dropStream(ip)
	rc := http.NewResponseController(w)
	started := false
	heartbeat := time.NewTicker(sseHeartbeat)
	defer heartbeat.Stop()
	send := func(e helpers.Event) error {
		_ = rc.SetWriteDeadline(time.Now().Add(linkWriteWait))
		if err := writeSSE(w, e); err != nil {
			return err
		}
		if e.Kind != "end" {
			last = max(last, e.Seq)
		}
		return nil
	}
	for {
		replay, live, cancel, err := r.helperRuns.Subscribe(id, by, last)
		if err != nil {
			var refused *helpers.Error
			switch {
			case !started:
				writeRunError(w, err, by.SignedIn)
			case !errors.As(err, &refused):
				slog.Error("script run stream: can't read the run's tile; a viewer's stream ends", "component", "helpers", "error", storeDetail(err))
			}
			return // gone or closed to them while followed: the stream just ends, and the browser asks again
		}
		if !started {
			h := w.Header()
			h.Set("Content-Type", "text/event-stream")
			h.Set("Cache-Control", "no-store")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			started = true
		}
		for _, e := range replay {
			if err := send(e); err != nil || e.Kind == "end" {
				_ = rc.Flush()
				cancel()
				return
			}
		}
		_ = rc.Flush()
	live:
		for {
			select {
			case e, open := <-live:
				if !open {
					break live // cut off for falling behind, or the dashboards changed (or ended): subscribe again
				}
				if err := send(e); err != nil || e.Kind == "end" {
					_ = rc.Flush()
					cancel()
					return
				}
				if len(live) == 0 {
					_ = rc.Flush()
				}
			case <-heartbeat.C:
				// The sign-in this stream was opened with, asked about again as for a new stream (R17): when it has
				// ended, the stream goes on only as a visitor's would, so a signed-in-only tile's ends here and asking
				// again gets "sign-in-needed". HOPS can't read its sign-ins: it ends (fails closed; asking again says why).
				if by.SignedIn {
					signedIn, err := r.adminState(req)
					if err != nil {
						slog.Error("script run stream: can't check the sign-in; the stream ends", "component", "helpers", "error", err)
						cancel()
						return
					}
					if !signedIn {
						by.SignedIn = false
						break live
					}
				}
				// The dashboard became Admin only (or went) while a viewer follows its run: the stream
				// ends, and asking again gets the made-up run's answer (Task 93).
				if !by.SignedIn && !r.runStillVisible(id) {
					cancel()
					return
				}
				_ = rc.SetWriteDeadline(time.Now().Add(linkWriteWait))
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					cancel()
					return
				}
				_ = rc.Flush()
			case <-req.Context().Done():
				cancel()
				return
			case <-r.streamsClosing: // HOPS is shutting down; the browser reconnects
				cancel()
				return
			}
		}
		cancel()
		if !by.SignedIn && !r.runStillVisible(id) {
			return // subscribing again: only while a viewer may still see the run's dashboard
		}
	}
}

// runStillVisible: a stream already open to a viewer keeps going only while the run's dashboard is
// one they may see. The dashboards can't be read: it ends (fails closed; asking again says why).
func (r *Router) runStillVisible(runID string) bool {
	dash, held := r.helperRuns.DashboardOf(runID)
	if !held {
		return true // the run itself has gone: Subscribe ends the stream
	}
	hidden, err := r.hiddenFromViewer(dash)
	if err != nil {
		slog.Error("script run stream: can't read the dashboards; a viewer's stream ends", "component", "helpers", "error", err)
		return false
	}
	return !hidden
}

// writeSSE writes one event: id is its seq, data its JSON (an end's EndInfo;
// a line's {"line"}; a trimmed marker's {"line", "droppedBytes"}).
func writeSSE(w io.Writer, e helpers.Event) error {
	var data any
	switch e.Kind {
	case "end":
		data = e.End
	case "trimmed":
		data = map[string]any{"line": e.Line, "droppedBytes": e.DroppedBytes}
	default:
		data = map[string]string{"line": e.Line}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.Seq, e.Kind, b)
	return err
}
