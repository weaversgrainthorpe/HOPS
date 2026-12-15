package api

import (
	"net/http"
	"strings"
)

// Which requests change the data in the tables (dashboards, moving or copying, pictures, Discovery's Add, detectors
// and categories, an import): HOPS takes its backup before each of them (tablesChange; backups_tables.go: tenet 9,
// "before each save"), except Discovery's scan changes (discoveryChange: owner, 2026-12-11, D1 "a"). These are in
// every build: the backup list is made from them, never from the look-only preview's list (dev builds,
// lookonly_dev.go), which uses them too. A factory reset and a restore make their own safety backup (store), as in
// 3.1.0; a setting, a HOPS helper or a backup's own change takes none, as in 3.1.0 (tables_writes_test.go).

// dashboardsChange: method and path are one of the dashboards' changes phase 3.2 moved to the new tables
// (dashboards_tables.go), and only those: Save, create, duplicate, delete (one or several), reorder, and the
// edit lease Edit takes and gives back. Move to, Copy to and their Undo are phase 3.3's (transferChange), and
// removing unrecognised fields has nothing to remove in the new tables.
func dashboardsChange(method, path string) bool {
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
		return false // phase 3.3's own area: transferChange
	case sub == "":
		return method == http.MethodPut || method == http.MethodDelete
	case sub == "duplicate":
		return method == http.MethodPost
	case sub == "edit-lease":
		return method == http.MethodPost || method == http.MethodDelete
	}
	return false
}

// transferChange: method and path are Move to / Copy to another dashboard or its Undo, which phase 3.3 moved
// to the new tables (transfer_tables.go), and only those. Discovery's Add, which also writes tiles, is Discovery's
// own (discoveryChange, discoveryAdd).
func transferChange(method, path string) bool {
	return method == http.MethodPost && (path == "/api/dashboards/transfer" || path == "/api/dashboards/transfer/undo")
}

// picturesChange: method and path are one of the pictures' changes phase 3.4 moved to the new tables
// (pictures_tables.go), and only those: an upload, a found icon and From address's Add; Edit… and Delete of an
// icon or background; and Add, Edit… and Delete of an icon or background category. Not the tile dialog's lookup
// (/api/lookup): it would ask a site in the copy of the owner's data, and the preview contacts none of them.
func picturesChange(method, path string) bool {
	switch path {
	case "/api/icons/upload", "/api/icons/found", "/api/icons/from-address", "/api/icon-categories",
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

// discoveryChange: method and path are one of Discovery's changes phase 3.7b moved to the latest-scan tables
// (discovery_scan.go, discovery_scan_result.go, discovery_scan_add.go) and the tables (discovery_detectors.go,
// discovery_categories.go), and only those: starting a scan (which also remembers its domain for the next New scan
// form), a check of the addresses in a file, Cancel, Clear, a change to one of its results (tick, ignore, category,
// Edit…), Add, and the detectors' and the categories' changes. Only Add and the detectors' and the
// categories' changes are on tablesChange (discoveryAdd, discoveryDetectors, discoveryCategories): the others make
// no backup first (owner, 2026-12-11, D1 "a": the scan's own working data is the latest scan only, made again by
// scanning, and a backup for each would push useful backups out of the number kept); Add writes tiles, and a
// detector or a category is yours, which you made.
func discoveryChange(method, path string) bool {
	if discoveryDetectors(method, path) || discoveryCategories(method, path) {
		return true
	}
	switch path {
	case "/api/discovery/scan":
		return method == http.MethodPost || method == http.MethodDelete
	case "/api/discovery/scan/file", "/api/discovery/scan/cancel", "/api/discovery/scan/add":
		return method == http.MethodPost
	}
	if id, ok := strings.CutPrefix(path, "/api/discovery/scan/results/"); ok && id != "" && !strings.Contains(id, "/") {
		return method == http.MethodPatch
	}
	return false
}

// discoveryAdd: method and path are Discovery's Add from the latest scan, which writes tiles on a dashboard, so
// HOPS backs up first (owner, 2026-12-11, D1 "a").
func discoveryAdd(method, path string) bool {
	return method == http.MethodPost && path == "/api/discovery/scan/add"
}

// discoveryDetectors: method and path are one of the detectors' changes (discovery_detectors.go): Add detector, a
// detector's Edit…, on or off, Delete or Reset to built-in, Keep mine, Reset all to built-in. They change what you
// made, so HOPS backs up first (owner, 2026-12-11, D1 "a").
func discoveryDetectors(method, path string) bool {
	if path == "/api/discovery/detectors" {
		return method == http.MethodPost
	}
	rest, ok := strings.CutPrefix(path, "/api/discovery/detectors/")
	if !ok || rest == "" {
		return false
	}
	// The path here is unescaped, so a built-in's key keeps its slash ("core/plex"); Keep mine ends in /keep.
	if rest == "reset-bundled" || strings.HasSuffix(rest, "/keep") {
		return method == http.MethodPost
	}
	return method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

// discoveryCategories: method and path are one of the Discovery categories' changes (discovery_categories.go): Add
// category, a category's Edit… and Delete. They change what you made, so HOPS backs up first (owner, 2026-12-11, D1
// "a"), as before a change to the Icons and Backgrounds categories.
func discoveryCategories(method, path string) bool {
	if path == "/api/discovery/categories" {
		return method == http.MethodPost
	}
	ref, ok := strings.CutPrefix(path, "/api/discovery/categories/")
	if !ok || ref == "" || strings.Contains(ref, "/") {
		return false
	}
	return method == http.MethodPatch || method == http.MethodDelete
}

// tablesChange: the request changes the data in the tables, so HOPS backs it up first. The edit lease (a
// memory-only mark) is open in the preview but changes no data. An import changes the dashboards (its preview,
// importPreviewOnly, changes nothing: withBackupBefore leaves it out).
func tablesChange(method, path string) bool {
	if strings.HasSuffix(path, "/edit-lease") {
		return false
	}
	return dashboardsChange(method, path) || transferChange(method, path) || picturesChange(method, path) ||
		discoveryAdd(method, path) || discoveryDetectors(method, path) || discoveryCategories(method, path) ||
		importChange(method, path)
}

// backupsSentinels are the names under /api/backups/ that are routes of their own, never a backup's name.
var backupsSentinels = map[string]bool{"pending-restore": true, "cleanup": true, "check": true, "damaged-copy": true,
	"attic-unknown": true, "upload": true, "leftover": true}

// backupsChange: the request is one of the backups' changes that work on the backups table (phase 3.6a): Create
// backup, Add a backup from a file, Clean up now, Delete of a leftover file, and pin, unpin and Delete of one
// backup; and since phase 3.6b restoring one (POST /api/backups/{name}), cancelling the restore waiting for a
// restart, and Delete of a copy of a damaged database kept aside. Check database is not among them: it only reads
// (a damaged backup's mark aside), so it takes no backup before it.
func backupsChange(method, path string) bool {
	switch path {
	case "/api/backups", "/api/backups/upload", "/api/backups/cleanup":
		return method == http.MethodPost
	case "/api/backups/leftover", "/api/backups/pending-restore", "/api/backups/damaged-copy":
		return method == http.MethodDelete
	}
	name, ok := strings.CutPrefix(path, "/api/backups/")
	if !ok || name == "" || strings.Contains(name, "/") || backupsSentinels[name] {
		return false
	}
	return method == http.MethodPatch || method == http.MethodDelete || method == http.MethodPost
}
