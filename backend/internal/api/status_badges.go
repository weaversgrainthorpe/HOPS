package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	statuspkg "github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The tiles' status badges (phase 3.10 b4): GET /api/status/{id} and GET /api/status?id=…&id=…, read from the
// tables: each asked tile's gates and place (store.CheckedTilesOf: only those tiles, never every dashboard), and its
// last result (store.ReadResults: only those tiles). The words come from the result's fact (status.Fact), for the
// reader: a signed-in admin's, or a signed-out viewer's, which never carry an address or a tile's rule.

// handleGetStatus returns one tile's status (GET /api/status/{id}): the batch's answer for one id.
func (r *Router) handleGetStatus(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// The detail differs signed in and out: never cached or shared.
	sessionDependent(w)
	entryID := req.URL.Path[len("/api/status/"):]
	if entryID == "" {
		writeDevRefusal(w, "Entry ID required", http.StatusBadRequest)
		return
	}
	out, ok := r.statusesOrFail(w, req, []string{entryID})
	if ok {
		writeJSON(w, out[entryID])
	}
}

// MaxStatusBatch bounds one batch read (GET /api/status?id=…&id=…); the client
// splits a longer list.
const MaxStatusBatch = 200

// statusBatchesPerMinute: batch status reads one client may make per minute
// (final review M7). The route is public, so an anonymous loop is held back. A
// dashboard page polls every 30 s, one request per ~80 tiles, plus one read when
// a tab's tiles are shown: a few a minute. 300 leaves room for many open pages
// behind one address (a proxy HOPS doesn't trust, a household behind one router)
// and fast tab switching.
const statusBatchesPerMinute = 300

// statusBatchRefused is what a client over statusBatchesPerMinute is told; the
// page shows it on each status dot it couldn't update.
const statusBatchRefused = "Too many status checks from here in the last minute, so the status dots aren't up to date. They update again within a minute."

// handleGetStatusBatch returns many tiles' status in one request (GET /api/status?id=a&id=b), each id's answer
// exactly what GET /api/status/{id} gives, under "statuses". A failure fails the request (never a partial answer
// posing as complete).
func (r *Router) handleGetStatusBatch(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sessionDependent(w)
	if !r.statusLimiter.Allow(r.clientIP(req)) {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, statusBatchRefused, http.StatusTooManyRequests)
		return
	}
	var ids []string
	seen := map[string]bool{}
	for _, id := range req.URL.Query()["id"] {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeDevRefusal(w, "Entry IDs required (id=a&id=b)", http.StatusBadRequest)
		return
	}
	if len(ids) > MaxStatusBatch {
		writeDevRefusal(w, fmt.Sprintf("Too many entry IDs: at most %d a request", MaxStatusBatch), http.StatusBadRequest)
		return
	}
	out, ok := r.statusesOrFail(w, req, ids)
	if ok {
		writeJSON(w, map[string]any{"statuses": out})
	}
}

// statusTilesUnreadable and statusResultsUnreadable are the badges' failures: the page shows them on the status dots.
const (
	statusTilesUnreadable   = "HOPS can't read its dashboards right now"
	statusResultsUnreadable = "HOPS couldn't read the last status check"
)

// statusesOrFail answers the ids' statuses, or writes the failure and returns false.
func (r *Router) statusesOrFail(w http.ResponseWriter, req *http.Request, ids []string) (map[string]map[string]any, bool) {
	admin, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return nil, false
	}
	out, err := r.statusesOf(req.Context(), ids, admin)
	var results *resultsUnreadable
	switch {
	case err != nil && pageClosed(req.Context(), err, "its tiles' status"):
		writeJSONError(w, pageClosedText, http.StatusServiceUnavailable)
		return nil, false
	case errors.As(err, &results):
		writePlainErrorNext(w, http.StatusInternalServerError, statusResultsUnreadable, plainerr.ReloadAgain, results.err)
		return nil, false
	case err != nil:
		slog.Error("status lookup: cannot read the dashboards", "component", "api", "error", err)
		words := plainFailureNext(statusTilesUnreadable, err, plainerr.ReloadAgain)
		// The reader couldn't be opened at the start: reloading won't help, so the admin is told what will (Task
		// 5.A7c); a visitor keeps the dots' own words.
		var unopened *readerUnopened
		if admin && errors.As(err, &unopened) {
			words = unopened.Plain()
		}
		writeJSONError(w, words, http.StatusServiceUnavailable)
		return nil, false
	}
	return out, true
}

// resultsUnreadable: the tiles were read, their results weren't.
type resultsUnreadable struct{ err error }

func (e *resultsUnreadable) Error() string { return e.err.Error() }
func (e *resultsUnreadable) Unwrap() error { return e.err }

// statusesOf is each id's status answer, for the caller (admin: signed in):
//   - an id that isn't a link tile, or one on an Admin only dashboard for a caller not signed in, gets the answer of
//     a tile not checked yet: no result is read for it, so an Admin only tile's status never reaches a viewer, and
//     its answer is the same as a made-up id's;
//   - a tile whose check is off: "disabled", with the level that decided (source, sourceId);
//   - a tile with no result yet: "unknown" ("Not checked yet"), never up;
//   - else its last result: up, down or error, when it was checked (UTC, with a Z), how long the answer took, and
//     the reader's words.
func (r *Router) statusesOf(ctx context.Context, ids []string, admin bool) (map[string]map[string]any, error) {
	db, err := r.readDB()
	if err != nil {
		return nil, err
	}
	tiles, err := store.CheckedTilesOf(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.CheckedTile, len(tiles))
	var checked []string
	for _, t := range tiles {
		if t.AdminOnly && !admin {
			continue
		}
		byID[t.ID] = t
		if t.On {
			checked = append(checked, t.ID)
		}
	}
	results := map[string]store.TileStatus{}
	if len(checked) > 0 {
		rows, err := store.ReadResults(ctx, db, checked)
		if err != nil {
			return nil, &resultsUnreadable{err}
		}
		for _, row := range rows {
			results[row.ItemID] = row
		}
	}
	globalInterval := r.settings.Int(settings.KeyStatusCheckIntervalMinutes)
	out := make(map[string]map[string]any, len(ids))
	for _, id := range ids {
		t, found := byID[id]
		if !found {
			out[id] = map[string]any{"status": "unknown", "intervalMinutes": globalInterval,
				"source": string(store.SourceGlobal), "sourceId": ""}
			continue
		}
		if !t.On {
			out[id] = map[string]any{"status": "disabled", "source": string(t.Source), "sourceId": t.SourceID}
			continue
		}
		res := map[string]any{"status": "unknown", "intervalMinutes": t.IntervalMinutes,
			"source": string(t.Source), "sourceId": t.SourceID}
		if row, ok := results[id]; ok {
			fact := statuspkg.Fact{Outcome: row.Outcome, HTTPCode: row.HTTPCode, SentTo: row.SentTo}
			res["status"] = fact.Status()
			res["lastChecked"] = hopstime.MillisText(row.CheckedAt.UnixMilli())
			if row.ResponseMS != nil {
				res["responseTime"] = *row.ResponseMS
			}
			words := fact.ViewerWords(t)
			if admin {
				words = fact.AdminWords(t)
			}
			if words != "" {
				res["detail"] = words
			}
		}
		out[id] = res
	}
	return out, nil
}
