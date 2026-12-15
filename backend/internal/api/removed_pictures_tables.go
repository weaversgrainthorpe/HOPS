package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Database › Removed pictures on the new tables (phase 3.6d): the lists of pictures an upgrade, a restore
// or an import couldn't keep (store.RemovalsNow), each picture with why and where it was used. A place still there is
// sent as today's place (now), so the page offers Locate and Edit… as the usage screens do (owner, 2026-12-10); one
// since deleted is named as it was then.

// removedUse is where a removed picture was used, as it was named then, and today's place while it is there.
type removedUse struct {
	Dashboard string          `json:"dashboard,omitempty"`
	Place     string          `json:"place"`
	Now       *store.UsePlace `json:"now,omitempty"`
}

// removedPictureTables is one removed picture as the page reads it.
type removedPictureTables struct {
	Address string       `json:"address"`
	Why     string       `json:"why"`
	Reason  string       `json:"reason"`
	Picture string       `json:"picture"` // icon or background
	Uses    []removedUse `json:"uses"`
}

// removedRecordTables is one list as the page reads it.
type removedRecordTables struct {
	ID                int64                  `json:"id"`
	At                string                 `json:"at"` // UTC with a Z
	Event             string                 `json:"event"`
	File              string                 `json:"file,omitempty"`
	CopiedIcons       int                    `json:"copiedIcons"`
	CopiedBackgrounds int                    `json:"copiedBackgrounds"`
	Removed           int                    `json:"removed"`
	Rows              []removedPictureTables `json:"rows"`
}

// removalEventWire is a list's event as the page names it (the old lists' "check" for the old Check database's Remove
// them, which HOPS no longer has: such a list is still shown as it was).
func removalEventWire(event string) string {
	if event == "check-database" {
		return "check"
	}
	return event
}

// handleRemovedPicturesTables: GET /api/pictures/removed, every list, newest first.
func (r *Router) handleRemovedPicturesTables(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := store.RemovalsNow(req.Context(), r.storeDB)
	if err != nil {
		logRaw("removed pictures: couldn't read the lists", err)
		writeJSONError(w, storePlain(err), http.StatusInternalServerError)
		return
	}
	recs := make([]removedRecordTables, 0, len(list))
	for _, l := range list {
		rec := removedRecordTables{ID: l.ID, At: hopstime.Stamp(time.UnixMilli(l.At)), Event: removalEventWire(l.Event), File: l.FileName,
			CopiedIcons: l.CopiedIcons, CopiedBackgrounds: l.CopiedBackgrounds, Removed: len(l.Pictures),
			Rows: make([]removedPictureTables, 0, len(l.Pictures))}
		for _, p := range l.Pictures {
			row := removedPictureTables{Address: p.Address, Why: store.RemovalWhy(p.Reason), Reason: p.Reason, Picture: p.Kind,
				Uses: make([]removedUse, 0, len(p.Uses))}
			for _, u := range p.Uses {
				row.Uses = append(row.Uses, removedUse{Dashboard: u.Dashboard, Place: u.Place, Now: u.Now})
			}
			rec.Rows = append(rec.Rows, row)
		}
		recs = append(recs, rec)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"records": recs, "fetchedAt": hopstime.Stamp(time.Now())})
}

// handleRemovedPicturesItemTables: DELETE /api/pictures/removed/{id}, the admin's choice.
func (r *Router) handleRemovedPicturesItemTables(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(req.URL.Path, "/api/pictures/removed/"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, "That list isn't on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	switch err := store.DeleteRemoval(req.Context(), r.storeDB, id); {
	case errors.Is(err, store.ErrNoRemoval):
		writeJSONError(w, "That list is no longer on HOPS: it was deleted already. Reload the page.", http.StatusNotFound)
	case err != nil:
		logRaw("removed pictures: couldn't delete a list", err, "id", id)
		writeJSONError(w, storePlain(err), http.StatusInternalServerError)
	default:
		writeJSONSuccess(w)
	}
}
