package api

import (
	"net/http"
	"strings"
)

// Which requests change the data in the tables (dashboards, moving or copying, pictures, Discovery's Add, detectors
// and categories, an import): HOPS takes its backup before each of them (tablesChange; backups_tables.go: tenet 9,
// "before each save"), except Discovery's scan changes (a scan, a file check, Cancel, Clear, a change to a result: owner, 2026-12-11). The backup list is
// made from them. A factory reset and a restore make their own safety backup (store), as in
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
// own (discoveryAdd).
func transferChange(method, path string) bool {
	return method == http.MethodPost && (path == "/api/dashboards/transfer" || path == "/api/dashboards/transfer/undo")
}

// picturesChange: method and path are one of the pictures' changes phase 3.4 moved to the new tables
// (pictures_tables.go), and only those: an upload, a found icon and From address's Add; Edit… and Delete of an
// icon or background; and Add, Edit… and Delete of an icon or background category. Not the tile dialog's lookup
// (/api/lookup): it changes no data.
func picturesChange(method, path string) bool {
	// Replace picture (Task 5.A8b): PUT /api/icons/replace-picture/{ref}, and a background's.
	for _, prefix := range []string{iconReplacePrefix, backgroundReplacePrefix} {
		if ref, ok := strings.CutPrefix(path, prefix); ok {
			return method == http.MethodPut && ref != "" && !strings.Contains(ref, "/")
		}
	}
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

// discoveryAdd: method and path are Discovery's Add from the latest scan, which writes tiles on a dashboard, so
// HOPS backs up first (owner, 2026-12-11).
func discoveryAdd(method, path string) bool {
	return method == http.MethodPost && path == "/api/discovery/scan/add"
}

// discoveryDetectors: method and path are one of the detectors' changes (discovery_detectors.go): Add detector, a
// detector's Edit…, on or off, Delete or Reset to built-in, Keep mine, Reset all to built-in. They change what you
// made, so HOPS backs up first (owner, 2026-12-11).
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
// category, a category's Edit… and Delete. They change what you made, so HOPS backs up first (owner, 2026-12-11),
// as before a change to the Icons and Backgrounds categories.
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
// importPreviewOnly, changes nothing, nor does From address's, addressPreviewOnly: withBackupBefore leaves both out).
func tablesChange(method, path string) bool {
	if strings.HasSuffix(path, "/edit-lease") {
		return false
	}
	return dashboardsChange(method, path) || transferChange(method, path) || picturesChange(method, path) ||
		discoveryAdd(method, path) || discoveryDetectors(method, path) || discoveryCategories(method, path) ||
		importChange(method, path)
}
