//go:build dev

package api

import (
	"net/http"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// The look-only preview (owner, 2026-11-30: "Look-only preview (Recommended)"; dev builds only; REMOVED AT
// PHASE 3.12 with the batch-3 switch). While HOPS's areas move over to the new storage one phase at a time,
// a dev build whose old code runs on the switch's copy of the old database (previews) refuses every change
// with ONE refusal, here, for every area: a change written to the copy would be where the switched reads no
// longer look, and the next copy would throw it away. Reads go on; the admin sees a banner saying so. Each
// later phase lifts the refusal for its own area only, by adding its routes to lookOnlyOpen.

// previews are the start-up settings marked as the look-only preview's. Since phase 3.12 b4b removed the batch-3 switch
// (and its copy of the old database), HOPS itself marks none: only this package's tests do (lookonly_dev_test.go's
// switchCopy), until phase 3.12 b4c removes the preview.
var previews sync.Map // *config.Config → struct{}

// LookOnly: cfg is the batch-3 preview's (the old code on the switch's copy), so every change is refused
// and old code's own writes at start-up (the 3.2 Sample add, the one-time copy of outside pictures) don't
// run (tenet 10: the store's upgrade made the one try).
func LookOnly(cfg *config.Config) bool { return isPreview(cfg) }

// tablesHoldData: the new tables hold the data, and the old code runs on the switch's copy, so its own start-up passes
// and stored notices are not this HOPS's (review S17 a: said apart from LookOnly, which a later phase lifts while the
// tables still hold the data).
func tablesHoldData(cfg *config.Config) bool { return isPreview(cfg) }

func isPreview(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	_, ok := previews.Load(cfg)
	return ok
}

// lookOnlyOpen are the changes the preview allows, by route (a route ending in / covers the routes under it):
// signing in and out, changing the password, Restart HOPS (it changes no data; owner, 2026-11-30) and
// Dismiss on a notice (owner, 2026-11-30). Each later phase adds its own area's routes here, and only those
// (their changes are on lookOnlyAreas, which the banner names).
//
// What HOPS does by itself while running goes on: a HOPS helper's last-seen moment is recorded when it calls in.
// That is HOPS running, not the admin changing things (owner, 2026-11-30). The status checks don't run: the copy
// holds the owner's sites, and the preview contacts none of them (status.Checker.LookOnly; the badge says so,
// lookOnlyStatus), nor does the tile dialog's lookup or Inside HOPS check (both refused here), nor Icons or Backgrounds › From
// address's fetch (lookOnlyFetchRefusal). Since phase 3.6a HOPS backs up the new storage as it always has: when it starts, before each
// change, and it cleans up the older ones (backups_tables.go).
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
	{"saving dashboards", dashboardsChange},                    // phase 3.2
	{"moving or copying to another dashboard", transferChange}, // phase 3.3
	{"pictures", picturesChange},                               // phase 3.4
	{"settings", lookOnlyOpenSettings},                         // phase 3.5
	{"backups", lookOnlyOpenBackups},                           // phase 3.6a (restoring one: 3.6b)
	{"Settings › Database", lookOnlyOpenDatabase},              // phase 3.6d
	{"Discovery", discoveryChange},                             // phase 3.7b (every change: start, file check, Cancel, Clear, a result, Add, detectors, categories)
	{"HOPS helpers", lookOnlyOpenHelpers},                      // phase 3.8 a2 (pairing, reports, unpair, codes, Rename, Remove from HOPS); a3 (runs)
	{"importing dashboards", importChange},                     // phase 3.9 b7 (its pictures at other websites aren't fetched: lookOnlyFetchRefusal)
	{"factory reset", resetChange},                             // phase 3.9 b10 (it changes only this preview's own data)
}

// lookOnlyOpenHelpers: the HOPS helpers' changes phase 3.8 a2 moved to the tables (store/helpers.go), and only those:
// a computer's pairing, its reports (its hello, scripts list and run output) and its own unpair; Add a computer's
// pairing code; Rename (PATCH /api/helpers/{id}) and Remove from HOPS (DELETE /api/helpers/{id}). The HOPS address
// for helpers is a setting (lookOnlyOpenSettings). Since phase 3.8 a3 a script tile's run (POST /api/runs) and its Stop
// (POST /api/runs/{id}/stop) go ahead too: they change no data, and read their tile from the tables.
func lookOnlyOpenHelpers(method, path string) bool {
	if method == http.MethodPost && path == "/api/runs" {
		return true
	}
	if run, ok := strings.CutPrefix(path, "/api/runs/"); ok {
		id, rest, _ := strings.Cut(run, "/")
		return method == http.MethodPost && id != "" && rest == "stop"
	}
	switch path {
	case "/api/helpers/pair", "/api/helpers/report", "/api/helpers/unpair", "/api/helpers/codes":
		return method == http.MethodPost
	}
	id, ok := strings.CutPrefix(path, "/api/helpers/")
	// A computer's id is letters and digits: a name with a dot is an install or uninstall script, never one.
	if !ok || id == "" || strings.ContainsAny(id, "/.") || id == "address" || id == "install-info" || id == "link" {
		return false
	}
	return method == http.MethodPatch || method == http.MethodDelete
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
		return "Look-only preview: while HOPS moves to its new storage, changes are switched off."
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
		"; everything else is switched off."
}

// lookOnlyOpenBackups: method and path are one of the backups' changes phases 3.6a and 3.6b moved to the backups
// table (backups_tables.go), and only those: Create backup, pin and unpin, Delete, Add a backup from a file, Clean
// up now, Delete of a leftover file; restoring a backup (POST /api/backups/{name}), cancelling a waiting restore,
// and a damaged copy's Delete.
func lookOnlyOpenBackups(method, path string) bool { return backupsChange(method, path) }

// resetChange: the request is the factory reset (reset_tables.go; phase 3.9 b10). It changes only this preview's own
// data, and makes its own safety backup.
func resetChange(method, path string) bool {
	return method == http.MethodPost && path == "/api/config/reset"
}

// lookOnlyOpenDatabase: Settings › Database's changes phase 3.6d moved to the new tables, and only those: Check
// database (POST /api/backups/check; it marks a damaged backup in the list) and Delete of a record on Removed
// pictures.
func lookOnlyOpenDatabase(method, path string) bool {
	if path == "/api/backups/check" {
		return method == http.MethodPost
	}
	id, ok := strings.CutPrefix(path, "/api/pictures/removed/")
	return ok && id != "" && !strings.Contains(id, "/") && method == http.MethodDelete
}

// lookOnlyOpenSettings: method and path are one of the settings' changes phase 3.5 moved to the one settings row
// (settings_handlers.go), and only those: saving one setting (PUT) and its Reset (DELETE). Also syslog's Send a
// test line: it changes nothing, and goes to the server those settings name. Discovery's remembered domain is
// saved by starting a scan (discoveryChange, phase 3.7b). And the HOPS address for helpers (Settings › HOPS
// helpers), on the settings row since phase 3.8 a1.
func lookOnlyOpenSettings(method, path string) bool {
	if path == "/api/syslog/test" {
		return method == http.MethodPost
	}
	if path == "/api/helpers/address" {
		return method == http.MethodPut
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

// The preview's words (plain words, R4).
const (
	lookOnlyText = "This preview is look-only: nothing was changed."
	// lookOnlyActionsOff ends a notice whose actions the preview refuses (review 2, N5).
	lookOnlyActionsOff = "Changes are switched off in this look-only preview."
	// lookOnlyStatusText is a status-checked tile's badge in the preview: its status checks don't run there.
	lookOnlyStatusText = status.ShownLookOnly
	// lookOnlyDeadLinksText is Settings › Dashboards › Dead links in the preview: its status checks don't run there.
	lookOnlyDeadLinksText = "This preview is look-only, so status checks are switched off and no tile is watched for dead links."
)

// lookOnlyRefusal is the refusal for req in the look-only preview, or nil when it may go ahead.
func (r *Router) lookOnlyRefusal(req *http.Request) *apiError {
	if !LookOnly(r.config) {
		return nil
	}
	path := req.URL.Path
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		// Every read goes ahead, an export too: it is made from the tables, the dashboards shown (phase 3.9 b2).
		return nil
	}
	if lookOnlyOpenPath(path) || lookOnlyAreaOpen(req.Method, path) {
		return nil
	}
	return lookOnlyAnswer(lookOnlyText)
}

// lookOnlyFetchRefusal refuses, in the preview, a change that would fetch from a site (Icons › From address and
// Backgrounds › From address, their Preview): the copy holds the owner's sites, and the preview contacts none of them,
// as the tile dialog's lookup and Inside HOPS check (refused above, with the same words). nil outside the preview.
func (r *Router) lookOnlyFetchRefusal() *apiError {
	if !LookOnly(r.config) {
		return nil
	}
	return lookOnlyAnswer(lookOnlyText)
}

// oldDocWriteText refuses a write of the old code's copy of the dashboards while the new tables hold them.
const oldDocWriteText = lookOnlyText

// checksRunInPreview: the e2e's test server (--status-loopback-only) is look-only too, yet its status checks run
// (status.Checker.LookOnly lets them, on this computer only); a test sets it to stand for that server.
var checksRunInPreview = status.ChecksRunInLookOnly

// lookOnlyStatus is a status-checked tile's badge words in the look-only preview ("" outside it, and on the e2e's
// test server, whose checks run): its checks don't run, so the copy's stored result is never shown as today's.
func lookOnlyStatus(cfg *config.Config) string {
	if LookOnly(cfg) && !checksRunInPreview() {
		return lookOnlyStatusText
	}
	return ""
}

// lookOnlyDeadLinks is the Dead links report's words in the look-only preview ("" outside it, and on the e2e's test
// server, whose checks run): its checks don't run, so the copy's kept failures are never listed as today's.
func lookOnlyDeadLinks(cfg *config.Config) string {
	if lookOnlyStatus(cfg) != "" {
		return lookOnlyDeadLinksText
	}
	return ""
}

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
