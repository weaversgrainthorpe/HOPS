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
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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

// loadRemovedRecords reads the records, newest first. withRows false leaves the rows out (the notice);
// listedOnly leaves out a pass that removed nothing (it has only its notice). A record whose rows can't
// be read is returned as damaged (F8): the others are still read.
func loadRemovedRecords(db *sql.DB, withRows, listedOnly bool) ([]removedRecord, error) {
	q := `SELECT id, at, event, file, copied_icons, copied_backgrounds, removed, rows, notes FROM removed_pictures`
	if listedOnly {
		q += ` WHERE removed > 0`
	}
	rows, err := db.Query(q + ` ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []removedRecord{}
	for rows.Next() {
		var rec removedRecord
		var raw, notes string
		if err := rows.Scan(&rec.ID, &rec.At, &rec.Event, &rec.File, &rec.CopiedIcons, &rec.CopiedBackgrounds, &rec.Removed, &raw, &notes); err != nil {
			return nil, err
		}
		rec.Rows = []removedPicture{}
		if withRows {
			if err := json.Unmarshal([]byte(raw), &rec.Rows); err != nil {
				slog.Error("removed pictures: a list's rows can't be read", "component", "pictures", "id", rec.ID, "error", err)
				rec.Rows, rec.Damaged = []removedPicture{}, true
			}
			if notes != "" && notes != "[]" && json.Unmarshal([]byte(notes), &rec.Notes) != nil {
				rec.Notes = []string{"HOPS couldn't read this list's notes."}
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
	recs, err := loadRemovedRecords(r.db, true, true)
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
		writeJSONError(w, plainFailureNext("Couldn't delete the list", err, plainerr.TryAgain), http.StatusInternalServerError)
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
// isn't one: the admin did it and saw it), plus the pass's problems and leftovers. A pass that removed
// pictures says what was copied (and where it went) and how many were removed, with a link straight
// to the list; one that only copied says so, with links to where the copies are (it isn't listed).
// A list that can't be read is said, never left out.
func (r *Router) removedNotices() []notice {
	var out []notice
	if r.outsideProblem != "" {
		l := noticeLink{Href: "/settings/database", Label: "Settings › Database"}
		out = append(out, notice{ID: noticeOutsideFailed, Level: "warning", Sticky: true, Text: r.outsideProblem,
			Link: &l, Links: []noticeLink{{Href: "/settings/logs", Label: "Settings › Logs"}, l}})
	}
	out = append(out, r.picNotes.all()...)
	recs, err := loadRemovedRecords(r.db, false, false)
	if err != nil {
		slog.Error("removed pictures: couldn't read the list for the notice", "component", "pictures", "error", err)
		l := noticeLink{Href: removedListHref, Label: removedListPlace}
		return append(out, notice{ID: noticeRemovedPrefix + "unreadable", Level: "warning", Sticky: true,
			Text: plainFailureNext("HOPS couldn't read its list of pictures it removed because it couldn't copy them in", err, "Open "+removedListPlace+" to try again; "+plainerr.IfItKeepsHappening+"."),
			Link: &l, Links: []noticeLink{l}})
	}
	for i := len(recs) - 1; i >= 0; i-- { // oldest first, as they happened
		rec := recs[i]
		if rec.Event == eventCheck {
			continue
		}
		at, _ := hopstime.Parse(rec.At)
		words := store.MomentMark // the page puts the moment there
		var parts []string
		var links []noticeLink
		if n := rec.CopiedIcons + rec.CopiedBackgrounds; n > 0 {
			var where []string
			if rec.CopiedIcons > 0 {
				where = append(where, "Your icons › Uploads")
			}
			if rec.CopiedBackgrounds > 0 {
				where = append(where, "Your backgrounds › Uploads")
			}
			parts = append(parts, fmt.Sprintf("HOPS copied %s from other sites into HOPS (they are in %s)", counted.Words(n, "picture", "pictures"), strings.Join(where, " and ")))
		}
		n := notice{ID: noticeRemovedPrefix + strconv.FormatInt(rec.ID, 10)}
		if rec.Removed > 0 {
			removed := fmt.Sprintf("removed %s it couldn't copy in: an icon now shows HOPS's plain icon, and a background what's behind it", counted.Words(rec.Removed, "picture", "pictures"))
			if len(parts) == 0 {
				removed = "HOPS " + removed
			}
			parts = append(parts, removed)
			n.Level = "warning"
			links = []noticeLink{{Href: removedListHref, Label: removedListPlace}}
			n.Text = eventWords(rec) + " (" + words + "), " + strings.Join(parts, ", and ") + ". See which, where they were used and why:"
		} else {
			if rec.CopiedIcons > 0 {
				links = append(links, noticeLink{Href: "/settings/icons", Label: "Settings › Icons"})
			}
			if rec.CopiedBackgrounds > 0 {
				links = append(links, noticeLink{Href: "/settings/backgrounds", Label: "Settings › Backgrounds"})
			}
			n.Text = eventWords(rec) + " (" + words + "), " + strings.Join(parts, ", and ") + ", and now shows them with no internet:"
		}
		// The links follow the words (the notice's own links, shown after its text).
		n.Link, n.Links = &links[0], links
		out = append(out, withMoment(n, at))
	}
	return out
}

// noticeDismissed tidies after a dismissal: a pass that only copied has nothing left to show, so its
// record goes with its notice (it was never listed).
func (r *Router) noticeDismissed(id string) {
	rest, ok := strings.CutPrefix(id, noticeRemovedPrefix)
	if ok {
		if n, err := strconv.ParseInt(rest, 10, 64); err == nil {
			if _, err := r.db.Exec(`DELETE FROM removed_pictures WHERE id = ? AND removed = 0`, n); err != nil {
				slog.Error("removed pictures: couldn't tidy a dismissed notice's record", "component", "pictures", "id", n, "error", err)
			}
		}
	}
	r.picNotes.drop(id)
}

// pictureNotes are the pass's notices kept in memory (F3, F4: what couldn't be undone or changed),
// each dismissible, each with its own id.
type pictureNotes struct {
	mu    sync.Mutex
	seq   int
	items []notice
}

func (p *pictureNotes) add(prefix, text string, links ...noticeLink) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	n := notice{ID: fmt.Sprintf("%s%d-%d", prefix, time.Now().Unix(), p.seq), Level: "warning", Text: text}
	if len(links) > 0 {
		n.Link, n.Links = &links[0], links
	}
	p.items = append(p.items, n)
}

func (p *pictureNotes) all() []notice {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]notice(nil), p.items...)
}

func (p *pictureNotes) has(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.items {
		if n.ID == id {
			return true
		}
	}
	return false
}

func (p *pictureNotes) drop(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.items[:0]
	for _, n := range p.items {
		if n.ID != id {
			kept = append(kept, n)
		}
	}
	p.items = kept
}

// addPictureNote adds one of the pass's notices, linking to Settings › Database.
func (r *Router) addPictureNote(prefix, text string) {
	r.picNotes.add(prefix, text, noticeLink{Href: "/settings/database", Label: "Settings › Database"})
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

// isPictureNote reports whether id is one of the pass's notices kept in memory.
func (r *Router) isPictureNote(id string) bool { return r.picNotes.has(id) }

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

// outsideNoneOnTables is Remove them's refusal on the tables: they hold only HOPS's own pictures (store
// check_database.go: Check database never lists one from another site), so there is nothing to remove.
const outsideNoneOnTables = "Nothing was removed: HOPS holds no pictures from other sites (every icon and background " +
	"is its own copy). Nothing to do."

// removeOutsideTables answers POST /api/pictures/outside/remove on the tables: refused (outsideNoneOnTables), and
// the old copy of the data is never touched (phase 3.12 b3c).
func (r *Router) removeOutsideTables(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSONError(w, outsideNoneOnTables, http.StatusConflict)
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
	res, err := r.runStoredPass(eventCheck, false, only, 0)
	if err != nil {
		slog.Error("remove outside pictures: couldn't finish; nothing was changed", "component", "pictures", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't remove the pictures, so nothing was changed", err, plainerr.TryAgain), http.StatusInternalServerError)
		return
	}
	// After a start's pass gave up (F1), the admin's Remove them finishes the job: done, and the notice goes.
	// A mark that can't be written is said on screen (the start's notice; W2): the next start finds none
	// left and notes it then.
	if state, serr := outsidePassState(r.db); serr == nil && strings.HasPrefix(state, "tried-") && res.Found > 0 {
		if _, after, ferr := r.findOutsideCount(); ferr == nil && after == 0 {
			if err := markOutsideDone(r.db); err != nil {
				slog.Error("remove outside pictures: couldn't mark the one-time copy done", "component", "pictures", "error", err)
				r.outsideProblem = plainFailureNext("The pictures from other sites were removed, but HOPS couldn't note that its one-time copy is finished", err,
					"It notes it when HOPS next starts; "+plainerr.IfItKeepsHappening+".")
			} else {
				r.outsideProblem = ""
			}
		}
	}
	writeJSON(w, map[string]any{
		"removed":  len(res.Copy.rows),
		"builtIn":  res.Copy.builtIn,
		"gone":     max(0, len(only)-res.Found),
		"recordId": res.RecordID,
	})
}

// findOutsideCount is how many outside pictures are stored now.
func (r *Router) findOutsideCount() (outsideFound, int, error) {
	f, err := r.findStoredOutside()
	return f, f.count(), err
}
