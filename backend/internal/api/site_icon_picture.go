package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Stored site icon pictures (Task 89 fix round 1, the Pi Zero tenet): the
// fingerprint and detector lists say only which site icons have a picture;
// the page then asks for each picture it shows, lazily, here. Admin-only
// (both routes are under r.protected).
//
//	GET /api/discovery/fingerprints/{hash}/site-icon
//	GET /api/discovery/detectors/{id}/site-icons/{hash}

// writeSiteIconPicture serves a stored picture (a data: address) as an image:
// its own type, an ETag (a hash of the picture) checked every time (no-cache), and
// never run as a page (nosniff, a sandboxing CSP: an SVG opened on its own runs
// no script).
func writeSiteIconPicture(w http.ResponseWriter, req *http.Request, dataURL string) {
	ct, data, ok := discovery.DecodeSiteIcon(dataURL)
	if !ok {
		slog.Warn("site icon: a stored picture couldn't be read", "component", "discovery")
		writeJSONError(w, "This site icon's picture couldn't be read.", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256([]byte(dataURL))
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache") // always checked: the same address can get another picture (delete, add again); the ETag makes it a 304
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	if match := req.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", ct)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	if _, err := w.Write(data); err != nil {
		slog.Debug("site icon: write failed", "component", "discovery", "error", err)
	}
}

func (r *Router) handleFingerprintSiteIcon(w http.ResponseWriter, req *http.Request, h int32) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	pic, ok, err := r.discoveryStore.FingerprintSiteIcon(h)
	if err != nil {
		slog.Error("discovery: fingerprint site icon read failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't read the site icon's picture", err), http.StatusInternalServerError)
		return
	}
	if !ok {
		writeJSONError(w, "That fingerprint has no picture of its site icon.", http.StatusNotFound)
		return
	}
	writeSiteIconPicture(w, req, pic)
}

func (r *Router) handleDetectorSiteIcon(w http.ResponseWriter, req *http.Request, id, hashPart string) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	n, err := strconv.ParseInt(hashPart, 10, 32)
	if err != nil {
		writeJSONError(w, "That site icon isn't on HOPS. Reload the page.", http.StatusBadRequest)
		return
	}
	d, err := r.discoveryStore.GetDetector(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That detector has no picture of that site icon.", http.StatusNotFound)
			return
		}
		slog.Error("discovery: detector site icon read failed", "component", "discovery", "id", id, "error", err)
		writeJSONError(w, plainFailure("Couldn't read the site icon's picture", err), http.StatusInternalServerError)
		return
	}
	pic := d.FaviconIcons[int32(n)]
	if pic == "" {
		writeJSONError(w, "That detector has no picture of that site icon.", http.StatusNotFound)
		return
	}
	writeSiteIconPicture(w, req, pic)
}
