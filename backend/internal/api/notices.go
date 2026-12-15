package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// notice is a one-time message for the admin (store.Notice, the wire form generated to the browser: review B13),
// shown while it applies until dismissed. GET /api/config carries the current ones as `notices` (never stored in
// the document: a write drops the key, transientDashboardKeys).
type notice = store.Notice

// noticeLink is a labelled in-app link (the page renders it as text + <a>, never from markup in the notice text).
type noticeLink = store.NoticeLink

// noticeLine is one line of a notice's list.
type noticeLine = store.NoticeLine

// withMoment gives n the moment its text names where it says store.MomentMark: the page puts the moment there in
// the Date and time style. HOPS never writes the time in the words itself (review R1, round 3).
func withMoment(n notice, at time.Time) notice {
	n.At = hopstime.Stamp(at)
	n.AtText = store.MomentMark
	return n
}

// noticeGoneText is the refusal for a notice that is already gone (or never
// was): it never names the notice's id.
const noticeGoneText = "That notice is already gone. Reload the page."

// noticeIDPattern bounds a notice id taken from a URL.
var noticeIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// currentNotices is the notices for GET /api/config read from the old code's document (stored, the document the
// handler just loaded): the ones worked out at this start, and a dashboard's setting HOPS can't use. None can be
// dismissed (each goes when its cause does); the tables' own notices are notices_tables.go's.
func (r *Router) currentNotices(stored configdoc.Obj) []notice {
	var out []notice
	for _, f := range []func() (notice, bool){r.sampleNotice, r.sampleAddNotice, r.iconSetsNotice,
		r.iconSetCategoriesNotice, r.listenFallbackNotice} {
		if n, ok := f(); ok {
			out = append(out, n)
		}
	}
	return append(out, r.dashboardOverrideNotices(stored)...)
}

// handleNotices serves POST /api/notices/{id}/dismiss (protected: auth +
// CSRF). The dismissal is stored, so the notice stays gone after a restart.
func (r *Router) handleNotices(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, "/api/notices/")
	id, action, ok := strings.Cut(rest, "/")
	if ok && action == "report" && req.Method == http.MethodGet && noticeIDPattern.MatchString(id) {
		r.serveReport(w, req, id) // a report's Download (round 29)
		return
	}
	if !ok || action != "dismiss" {
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !noticeIDPattern.MatchString(id) {
		writeJSONError(w, noticeGoneText, http.StatusBadRequest)
		return
	}
	if r.storeDB == nil {
		// The old code's backups (phase 3.12 b5d removes them): their reports of what happened are dismissed in
		// the old manager; nothing else of the old code's can be dismissed any more.
		if kind, ok := dismissibleBackupNotice(id); ok && r.backupManager != nil && r.backupManager.DismissProblem(kind) {
			writeJSONSuccess(w)
			return
		}
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
		return
	}
	// A stored notice's row is deleted (the tables, phase 3.6c); the rest are facts, sticky, with no Dismiss.
	if !r.dismissStored(w, req, id) {
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
	}
}

// dashboardsLink is Settings › Dashboards, where each dashboard's Edit dashboard dialog opens.
var dashboardsLink = &noticeLink{Href: "/settings/dashboards", Label: "Settings › Dashboards"}

// dashboardOverrideNotices: one sticky notice per dashboard with a stored
// setting HOPS can't use (configdoc.InvalidOverrides), so the global value
// applying instead is said, never only logged (Task 162, M4). It goes once a
// valid value is saved.
func (r *Router) dashboardOverrideNotices(stored configdoc.Obj) []notice {
	if r.settings == nil {
		return nil
	}
	var out []notice
	list, _ := stored["dashboards"].([]any)
	for _, raw := range list {
		d, ok := raw.(configdoc.Obj)
		if !ok {
			continue
		}
		bad := configdoc.InvalidOverrides(r.settings, d)
		if len(bad) == 0 {
			continue
		}
		id, _ := d["id"].(string)
		name, _ := d["name"].(string)
		var parts []string
		for _, b := range bad {
			if b.Key == "" {
				parts = append(parts, "its settings can't be read, so HOPS uses the global settings for it")
				continue
			}
			parts = append(parts, fmt.Sprintf("its \"%s\" setting (%s) isn't allowed any more, so HOPS uses the global value (%s)", b.Label, b.Stored, b.Global))
		}
		out = append(out, notice{
			ID: "dashboard-settings-invalid-" + id,
			Text: fmt.Sprintf("Dashboard \"%s\": %s. To fix it: in Settings › Dashboards, click the pencil (Edit dashboard) on its row, "+
				"open its Settings tab and save a new value.", name, strings.Join(parts, "; ")),
			Level:  "warning",
			Sticky: true,
			Link:   dashboardsLink,
		})
	}
	return out
}
