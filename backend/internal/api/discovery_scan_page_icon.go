package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A result's page icon, from HOPS itself (GET /api/discovery/scan/results/{id}/page-icon, phase 3.7b step b15b).
// The scan keeps the picture of each row's page icon in memory only (owner, 1.7; at most maxHeldIconBytes, all
// together), and the tables keep its address. The browser never draws that address: it is a site's, outside HOPS
// (R1), so the picture HOPS holds is sent from here, admin only, with every picture's headers (the sandbox CSP,
// nosniff), as the kind its bytes ARE (never the type the site claimed). Each row says whether HOPS holds its
// picture (ShownResult.pageIconHeld), so the browser asks only then. One HOPS no longer holds (after a restart, past
// what it holds, or the scan was replaced) is a 404 in plain words: the page shows its placeholder and says so, and
// Add fetches the picture from the site again. It changes nothing.

// pageIconSuffix ends the page icon's address under /api/discovery/scan/results/{id}.
const pageIconSuffix = "/page-icon"

// The words of the page icon's answer (plain words, R4; what happens next, R5).
const (
	// pageIconNotHeldText: HOPS holds no picture for that row (restarted, past what it holds, or a newer scan).
	pageIconNotHeldText = "HOPS no longer has this site's icon to show. It keeps a site's icon only from the latest " +
		"scan, until HOPS restarts, and only up to a limit. Adding the site to a dashboard fetches its icon from the " +
		"site again."
	// pageIconUnusableText: the picture held isn't one an icon can be.
	pageIconUnusableText = "This site's icon isn't a picture HOPS can show (HOPS shows PNG, JPEG, GIF, WebP, SVG " +
		"and ICO). After you add the site, choose an icon for its tile in its Edit…."
)

// heldPicture is the picture HOPS holds of the latest scan's result id's page icon, while it holds one (the engine's
// memory, or the api tests' heldPageIcon).
func (r *Router) heldPicture(id int64) (discovery.FoundIcon, bool) {
	held := heldPageIcon
	if held == nil {
		if r.discoveryOrch == nil {
			return discovery.FoundIcon{}, false
		}
		held = r.discoveryOrch.FoundIcon
	}
	f, ok := held(id)
	return f, ok && len(f.Body) > 0
}

// markHeldPageIcons says on each row whether HOPS holds its page icon's picture (ShownResult.PageIconHeld).
func (r *Router) markHeldPageIcons(rows []store.ShownResult) {
	for i := range rows {
		_, rows[i].PageIconHeld = r.heldPicture(rows[i].ID)
	}
}

// markHeldInScan is markHeldPageIcons over a latest scan's results (none for no scan).
func (r *Router) markHeldInScan(scan *store.LatestScan) {
	if scan != nil {
		r.markHeldPageIcons(scan.Results)
	}
}

// pageIconID: path is a page icon's address ("<id>/page-icon" under the results' prefix); id is its result's id, 0
// when that isn't a result id (no result has it: answered as not held).
func pageIconID(path string) (id int64, isPageIcon bool) {
	rest, ok := strings.CutPrefix(path, "/api/discovery/scan/results/")
	if !ok {
		return 0, false
	}
	idText, ok := strings.CutSuffix(rest, pageIconSuffix)
	if !ok {
		return 0, false
	}
	if n, err := strconv.ParseInt(idText, 10, 64); err == nil && n > 0 {
		id = n
	}
	return id, true
}

// handleScanPageIcon: GET /api/discovery/scan/results/{id}/page-icon (the route's wrapper is the results' own:
// Router.protected, admin only).
func (r *Router) handleScanPageIcon(w http.ResponseWriter, req *http.Request, id int64) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	f, ok := r.heldPicture(id)
	if id == 0 || !ok {
		writeJSONError(w, pageIconNotHeldText, http.StatusNotFound)
		return
	}
	// The held picture is a whole one of at most the scan's favicon cap (32 KB), well under the smallest icon upload
	// limit (1 MB). One that Create detector's Save would refuse is never offered (usablePageIcon).
	kind := iconBytesKind(f.Body)
	if _, ok := r.usablePageIcon(f.Body); !ok {
		writeJSONError(w, pageIconUnusableText, http.StatusNotFound)
		return
	}
	setAssetCSP(w)
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Body)))
	// Held in memory for the latest scan only, and for the admin only: never kept by a cache.
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodGet {
		if _, err := w.Write(f.Body); err != nil {
			slog.Warn("discovery: a page icon's answer stopped", "component", "discovery", "result", id, "error", err)
		}
	}
}
