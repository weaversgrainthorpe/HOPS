package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Task 195: the list of pictures HOPS removed (Settings › Database › Removed pictures), the admin notice
// that points at it, and Check database's outside-pictures part with its Remove them.
//
//   - GET /api/pictures/removed: every record, newest first (admin).
//   - DELETE /api/pictures/removed/{id}: delete one record (the admin's own choice; never by itself).
//   - POST /api/pictures/outside/remove {"keys": […]}: Remove them, for the pictures Check database
//     listed (by their keys, never their addresses); refused while a dashboard is being edited.

// removedListPage is where the list is, for the notice's link and the words.
const (
	removedListHref  = "/settings/database/removed-pictures"
	removedListPlace = "Settings › Database › Removed pictures"
)

// noticeRemovedPrefix + a record's id is that record's notice (one each: a dismissed one never hides a
// newer one).
const noticeRemovedPrefix = "removed-pictures-"

// noticeOutsideFailed is the sticky notice when the pass at start couldn't finish (nothing changed).
const noticeOutsideFailed = "outside-pictures-failed"

// loadRemovedRecords reads the records, newest first. withRows false leaves the rows out (the notice).
func loadRemovedRecords(db *sql.DB, withRows bool) ([]removedRecord, error) {
	rows, err := db.Query(`SELECT id, at, event, file, copied_icons, copied_backgrounds, removed, rows FROM removed_pictures ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []removedRecord{}
	for rows.Next() {
		var rec removedRecord
		var raw string
		if err := rows.Scan(&rec.ID, &rec.At, &rec.Event, &rec.File, &rec.CopiedIcons, &rec.CopiedBackgrounds, &rec.Removed, &raw); err != nil {
			return nil, err
		}
		rec.Rows = []removedPicture{}
		if withRows {
			if err := json.Unmarshal([]byte(raw), &rec.Rows); err != nil {
				return nil, fmt.Errorf("the list from %s is damaged: %w", rec.At, err)
			}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// handleRemovedPictures: GET /api/pictures/removed.
func (r *Router) handleRemovedPictures(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	recs, err := loadRemovedRecords(r.db, true)
	if err != nil {
		slog.Error("removed pictures: couldn't read the list", "component", "pictures", "error", err)
		writeJSONError(w, plainFailure("Couldn't read the list of pictures HOPS removed", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"records": recs, "fetchedAt": hopstime.Stamp(time.Now())})
}

// handleRemovedPicturesItem: DELETE /api/pictures/removed/{id}.
func (r *Router) handleRemovedPicturesItem(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(req.URL.Path, "/api/pictures/removed/"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, "That list isn't on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	res, err := r.db.Exec(`DELETE FROM removed_pictures WHERE id = ?`, id)
	if err != nil {
		slog.Error("removed pictures: couldn't delete a list", "component", "pictures", "id", id, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't delete the list", err, "Try again; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeJSONError(w, "That list is no longer on HOPS: it was deleted already. Reload the page.", http.StatusNotFound)
		return
	}
	writeJSONSuccess(w)
}

// eventWords is how a record's notice and the list name what brought the pass.
func eventWords(rec removedRecord) string {
	switch rec.Event {
	case eventRestore:
		return "When a backup was restored"
	case eventImport:
		if rec.File != "" {
			return fmt.Sprintf("When %q was imported", rec.File)
		}
		return "When a file was imported"
	case eventCheck:
		return "With Remove them in Check database"
	}
	return "When HOPS was updated"
}

// removedNotices is one admin notice per record not yet dismissed (Check database's own Remove them
// isn't one: the admin did it and saw it). Each says what was copied in and where it went, how many
// were removed, and links straight to the list. A list that can't be read is said, never left out.
func (r *Router) removedNotices() []notice {
	var out []notice
	if r.outsideProblem != "" {
		out = append(out, notice{ID: noticeOutsideFailed, Level: "warning", Sticky: true, Text: r.outsideProblem,
			Link: &noticeLink{Href: "/settings/logs", Label: "Settings › Logs"}})
	}
	recs, err := loadRemovedRecords(r.db, false)
	if err != nil {
		slog.Error("removed pictures: couldn't read the list for the notice", "component", "pictures", "error", err)
		l := noticeLink{Href: removedListHref, Label: removedListPlace}
		return append(out, notice{ID: noticeRemovedPrefix + "unreadable", Level: "warning", Sticky: true,
			Text: plainFailure("HOPS couldn't read its list of pictures it removed because it couldn't copy them in", err) + ". Open " + removedListPlace + " to try again; see Settings › Logs.",
			Link: &l, Links: []noticeLink{l}})
	}
	for i := len(recs) - 1; i >= 0; i-- { // oldest first, as they happened
		rec := recs[i]
		if rec.Event == eventCheck {
			continue
		}
		at, _ := hopstime.Parse(rec.At)
		words := hopstime.Words(at)
		lead := eventWords(rec) + " (" + words + ")"
		var parts []string
		if n := rec.CopiedIcons + rec.CopiedBackgrounds; n > 0 {
			var where []string
			if rec.CopiedIcons > 0 {
				where = append(where, "Your icons › Uploads")
			}
			if rec.CopiedBackgrounds > 0 {
				where = append(where, "Your backgrounds › Uploads")
			}
			parts = append(parts, fmt.Sprintf("HOPS copied %s from other sites into HOPS (they are in %s)", countOf(n, "picture", "pictures"), strings.Join(where, " and ")))
		}
		if rec.Removed > 0 {
			parts = append(parts, fmt.Sprintf("removed %s it couldn't copy in: an icon now shows HOPS's generic icon, and a background what's behind it", countOf(rec.Removed, "picture", "pictures")))
		}
		text := lead + " " + strings.Join(parts, ", and ") + "."
		if strings.HasPrefix(parts[0], "removed") {
			text = lead + " HOPS " + strings.Join(parts, ", and ") + "."
		}
		n := notice{ID: noticeRemovedPrefix + strconv.FormatInt(rec.ID, 10)}
		// The link to the list follows the words (the notice's own link, shown after its text).
		if rec.Removed > 0 {
			n.Level = "warning"
			text += " See which, where they were used and why:"
		} else {
			text += " The list:"
		}
		n.Text = text
		l := noticeLink{Href: removedListHref, Label: removedListPlace}
		n.Link, n.Links = &l, []noticeLink{l}
		out = append(out, n.withMoment(at, words))
	}
	return out
}

// isRemovedNotice reports whether id is a record's notice that can be dismissed (its record is there).
func (r *Router) isRemovedNotice(id string) bool {
	rest, ok := strings.CutPrefix(id, noticeRemovedPrefix)
	if !ok {
		return false
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return false
	}
	var one int
	return r.db.QueryRow(`SELECT 1 FROM removed_pictures WHERE id = ?`, n).Scan(&one) == nil
}

// outsideFoundRows is Check database's list: each outside picture found, with its key and places.
func outsideFoundRows(f outsideFound) []removedPicture {
	var rows []removedPicture
	for _, a := range sortedAddrs(f.Backgrounds) {
		rows = append(rows, removedPicture{Address: shownAddr(a), Picture: "background", Bgs: f.Backgrounds[a], Key: outsideKey("background", a)})
	}
	for _, a := range sortedAddrs(f.Icons) {
		rows = append(rows, removedPicture{Address: shownAddr(a), Picture: "icon", Icons: f.Icons[a], Key: outsideKey("icon", a)})
	}
	return rows
}

// checkOutsideForDatabase is the database check's outside-pictures part (database.OutsideChecker).
func (r *Router) checkOutsideForDatabase(ctx context.Context) ([]any, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	f, err := r.findStoredOutside()
	if err != nil {
		return nil, 0, err
	}
	rows := outsideFoundRows(f)
	listed := make([]any, len(rows))
	for i, row := range rows {
		listed[i] = row
	}
	return listed, len(rows), nil
}

// handleRemoveOutside: POST /api/pictures/outside/remove {"keys": […]}: Remove them. Only the pictures
// the admin saw listed are removed (by key); one no longer there is counted, never a surprise. A
// Dashboard Icon HOPS ships uses HOPS's own copy instead (no fetch). Nothing is fetched.
func (r *Router) handleRemoveOutside(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Keys []string `json:"keys"`
	}
	if ae := decodeBody(w, req, maxSmallBodyBytes*4, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	if len(body.Keys) == 0 || len(body.Keys) > 10000 {
		writeDevRefusal(w, `The request needs {"keys": [...]}: the keys Check database listed`, http.StatusBadRequest)
		return
	}
	if le := r.anyEditLeaseRefusal("Nothing was removed: ", leaseTokenOf(req)); le != nil {
		writeAPIError(w, le)
		return
	}
	only := map[string]bool{}
	for _, k := range body.Keys {
		only[k] = true
	}
	res, err := r.runStoredPass(eventCheck, false, only)
	if err != nil {
		slog.Error("remove outside pictures: couldn't finish; nothing was changed", "component", "pictures", "error", err)
		writeJSONError(w, plainFailure("Couldn't remove the pictures, so nothing was changed", err)+". Try again; if it keeps happening, see Settings › Logs.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"removed":  len(res.Copy.rows),
		"builtIn":  res.Copy.builtIn,
		"gone":     max(0, len(only)-res.Found),
		"recordId": res.RecordID,
	})
}
