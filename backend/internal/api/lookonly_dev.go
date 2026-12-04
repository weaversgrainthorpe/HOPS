//go:build dev

package api

import (
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The look-only preview (owner, 2026-11-30: "Look-only preview (Recommended)"; dev builds only; REMOVED AT
// PHASE 3.12 with the batch-3 switch). While HOPS's areas move over to the new storage one phase at a time,
// a dev build whose old code runs on the switch's copy of the old database (cfg.DBName) refuses every change
// with ONE refusal, here, for every area: a change written to the copy would be where the switched reads no
// longer look, and the next copy would throw it away. Reads go on; the admin sees a banner saying so. Each
// later phase lifts the refusal for its own area only, by adding its routes to lookOnlyOpen.

// LookOnly: cfg is the batch-3 preview's (the old code on the switch's copy), so every change is refused
// and old code's own writes at start-up (the 3.2 Sample add, the one-time copy of outside pictures) don't
// run (tenet 10: the store's upgrade made the one try).
func LookOnly(cfg *config.Config) bool { return cfg != nil && cfg.DBName == store.SwitchCopy }

// lookOnlyOpen are the changes the preview allows, by route (a route ending in / covers the routes under it):
// signing in and out, changing the password, Restart HOPS (it changes no data; owner, 2026-11-30) and
// Dismiss on a notice (owner, 2026-11-30). Each later phase adds its own area's routes here, and only those
// (their changes are on lookOnlyAreas, which the banner names).
//
// What HOPS does by itself while running goes on: the status checks record their results, and a HOPS helper's
// last-seen moment is recorded when it calls in. Those are HOPS running, not the admin changing things (owner,
// 2026-11-30). The routine start-up backup and its clean-ups are skipped in the preview (main.go, NewRouter):
// nothing changes to back up, and a clean-up would delete older backups; the safety backup before the upgrade
// is still taken.
var lookOnlyOpen = map[string]bool{
	"/api/auth/login":           true,
	"/api/auth/logout":          true,
	"/api/auth/change-password": true,
	"/api/restart":              true,
	"/api/notices/":             true,
}

// lookOnlyAreas are the areas the later phases switched over to the new storage, in the order they came: each
// with its words for the admin's banner and its routes. THE one list: the refusal lets an area's routes through
// and the banner names exactly these, so the two can't drift.
var lookOnlyAreas = []struct {
	words string
	open  func(method, path string) bool
}{
	{"saving dashboards", lookOnlyOpenDashboards},                    // phase 3.2
	{"moving or copying to another dashboard", lookOnlyOpenTransfer}, // phase 3.3
	{"pictures", lookOnlyOpenPictures},                               // phase 3.4
	{"settings", lookOnlyOpenSettings},                               // phase 3.5
}

// lookOnlyAreaOpen: method and path belong to an area on lookOnlyAreas.
func lookOnlyAreaOpen(method, path string) bool {
	for _, a := range lookOnlyAreas {
		if a.open(method, path) {
			return true
		}
	}
	return false
}

// lookOnlyBanner is the admin's banner, naming what works (lookOnlyAreas) and what doesn't.
func lookOnlyBanner() string {
	words := make([]string, len(lookOnlyAreas))
	for i, a := range lookOnlyAreas {
		words[i] = a.words
	}
	if len(words) == 0 {
		return "Look-only preview: while HOPS moves to its new storage, changes are switched off, and HOPS takes no routine backups."
	}
	verb := "works"
	if len(words) > 1 {
		verb = "work"
	}
	list := words[0]
	if n := len(words); n > 1 {
		list = strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return "Look-only preview: while HOPS moves to its new storage, only " + list + " " + verb +
		"; everything else is switched off, and HOPS takes no routine backups."
}

// lookOnlyOpenDashboards: method and path are one of the dashboards' changes phase 3.2 moved to the new tables
// (dashboards_tables.go), and only those: Save, create, duplicate, delete (one or several), reorder, and the
// edit lease Edit takes and gives back. Move to, Copy to and their Undo are phase 3.3's (lookOnlyOpenTransfer), and
// removing unrecognised fields has nothing to remove in the new tables.
func lookOnlyOpenDashboards(method, path string) bool {
	if path == "/api/dashboards" {
		return method == http.MethodPost // create
	}
	rest, ok := strings.CutPrefix(path, "/api/dashboards/")
	if !ok || rest == "" {
		return false
	}
	id, sub, _ := strings.Cut(rest, "/")
	switch {
	case id == "order" && sub == "":
		return method == http.MethodPut
	case id == "delete" && sub == "":
		return method == http.MethodPost
	case id == "transfer":
		return false // phase 3.3's own area: lookOnlyOpenTransfer
	case sub == "":
		return method == http.MethodPut || method == http.MethodDelete
	case sub == "duplicate":
		return method == http.MethodPost
	case sub == "edit-lease":
		return method == http.MethodPost || method == http.MethodDelete
	}
	return false
}

// lookOnlyOpenTransfer: method and path are Move to / Copy to another dashboard or its Undo, which phase 3.3 moved
// to the new tables (transfer_tables.go), and only those. Discovery's Add, which also writes tiles, stays refused
// with the rest of Discovery until phase 3.7.
func lookOnlyOpenTransfer(method, path string) bool {
	return method == http.MethodPost && (path == "/api/dashboards/transfer" || path == "/api/dashboards/transfer/undo")
}

// lookOnlyOpenPictures: method and path are one of the pictures' changes phase 3.4 moved to the new tables
// (pictures_tables.go), and only those: an upload, a found icon and From address's Add; Edit… and Delete of an
// icon or background; and Add, Edit… and Delete of an icon or background category. Also the tile dialog's lookup
// (/api/lookup): it writes nothing, and the page's own icon it finds is saved as a found icon.
func lookOnlyOpenPictures(method, path string) bool {
	switch path {
	case "/api/lookup", "/api/icons/upload", "/api/icons/found", "/api/icons/from-address", "/api/icon-categories",
		"/api/backgrounds", "/api/backgrounds/from-address", "/api/backgrounds/categories":
		return method == http.MethodPost
	}
	if method != http.MethodPut && method != http.MethodDelete {
		return false
	}
	for _, prefix := range []string{"/api/icons/", "/api/backgrounds/", "/api/icon-categories/", "/api/backgrounds/categories/"} {
		ref, ok := strings.CutPrefix(path, prefix)
		if !ok || ref == "" || strings.Contains(ref, "/") {
			continue
		}
		switch ref {
		case "upload", "found", "from-address", "usage", "packaged", "categories":
			return false // a route of its own, not an entry
		}
		return true
	}
	return false
}

// lookOnlyOpenSettings: method and path are one of the settings' changes phase 3.5 moved to the one settings row
// (settings_handlers.go), and only those: saving one setting (PUT) and its Reset (DELETE). Also syslog's Send a
// test line: it changes nothing, and goes to the server those settings name. Discovery's remembered domain is
// saved by starting a scan, which stays refused with the rest of Discovery until phase 3.7.
func lookOnlyOpenSettings(method, path string) bool {
	if path == "/api/syslog/test" {
		return method == http.MethodPost
	}
	key, ok := strings.CutPrefix(path, "/api/settings/")
	return ok && key != "" && !strings.Contains(key, "/") && (method == http.MethodPut || method == http.MethodDelete)
}

// lookOnlyOpenPath: the route at path is on lookOnlyOpen.
func lookOnlyOpenPath(path string) bool {
	if lookOnlyOpen[path] {
		return true
	}
	for p := range lookOnlyOpen {
		if strings.HasSuffix(p, "/") && strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// lookOnlyReadsRefused are the reads the preview refuses too, each with its words: an export leaves HOPS as
// a file and would hold the old data, not the dashboards shown (review 1, finding 17).
var lookOnlyReadsRefused = map[string]string{
	"/api/config/export": lookOnlyExportText,
}

// The preview's words (plain words, R4).
const (
	lookOnlyText       = "This preview is look-only: nothing was changed."
	lookOnlyExportText = "This preview is look-only, so exports are switched off: an export would hold your data from " +
		"before the move to the new storage, not the dashboards shown."
	// lookOnlyActionsOff ends a notice whose actions the preview refuses (review 2, N5).
	lookOnlyActionsOff = "Changes are switched off in this look-only preview."
)

// lookOnlyRefusal is the refusal for req in the look-only preview, or nil when it may go ahead.
func (r *Router) lookOnlyRefusal(req *http.Request) *apiError {
	if !LookOnly(r.config) {
		return nil
	}
	path := req.URL.Path
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		if words, refused := lookOnlyReadsRefused[path]; refused {
			return lookOnlyAnswer(words)
		}
		return nil
	}
	if lookOnlyOpenPath(path) || lookOnlyAreaOpen(req.Method, path) {
		return nil
	}
	return lookOnlyAnswer(lookOnlyText)
}

// noBackupBeforeTablesWrite says, on every change to the new tables, that HOPS took no backup first (tenet 9:
// an automatic backup skipped is said each time). The preview's backups are the old code's, of its copy of
// the old data, which doesn't hold the dashboards; backups of the new storage are phase 3.6's.
func noBackupBeforeTablesWrite() string {
	return "HOPS made no backup before this change: this preview doesn't back up the new storage yet."
}

// oldDocWriteText refuses a write of the old code's copy of the dashboards while the new tables hold them.
const oldDocWriteText = lookOnlyText

// lookOnlyLine is the line a notice naming actions adds in the look-only preview ("" outside it).
func lookOnlyLine(cfg *config.Config) string {
	if LookOnly(cfg) {
		return lookOnlyActionsOff
	}
	return ""
}

// lookOnlyNotice is the admin's banner while the preview is look-only.
func (r *Router) lookOnlyNotice() (notice, bool) {
	if !LookOnly(r.config) {
		return notice{}, false
	}
	return notice{ID: "look-only-preview", Text: lookOnlyBanner(), Sticky: true}, true
}
