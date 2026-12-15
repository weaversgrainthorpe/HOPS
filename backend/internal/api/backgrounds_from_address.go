package api

import (
	"fmt"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// POST /api/backgrounds/from-address: "From address" for backgrounds, on
// Settings › Backgrounds and in the background picker (the icons' From
// address, for pictures). The picture is always copied into HOPS, so a
// dashboard's backdrop never depends on another site. Admin-only (protected).
//
//   - {"url": "https://…/photo.jpg"}: the server fetches the picture once
//     (the lookup's fetcher: the shared SSRF policy, bounded redirects, no
//     credentials), runs a background upload's checks on it (the background
//     size limit, JPEG/PNG/GIF/WebP, the header check), and returns it as a
//     preview {"dataUrl", "contentType", "bytes"}. Nothing is saved.
//   - {"dataUrl": "data:image/…", "name": "…", "category": "…"}: Add, through
//     the picture door (pictures_tables.go picturesFromAddress).
//
// Every refusal says what happened and what to do next.

// addressBackgroundPrefix starts the id (and file name) of a background added
// From address; the rest is a hash of its bytes.
const addressBackgroundPrefix = "addr-"

// checkBackgroundPicture runs a background upload's checks (store.CheckBackground, which an import runs too). The
// error is words that follow "That picture can't be used: " (what is wrong with it, not what to do).
var checkBackgroundPicture = store.CheckBackground

// previewBackgroundAddress is From address's Preview for a background: it fetches the picture at raw once and
// returns it as a preview after a background upload's checks. Nothing is saved.
func (r *Router) previewBackgroundAddress(w http.ResponseWriter, req *http.Request, raw string) {
	limit := int64(r.settings.Int(uploadBackground.key))
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		writeJSONError(w, "Paste the background's whole web address, starting with http:// or https:// (for example https://example.com/photo.jpg).", http.StatusBadRequest)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many background addresses were tried in the last minute. Wait a minute, then try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already getting several backgrounds. Try again in a moment.", http.StatusTooManyRequests)
		return
	}
	img, err := discovery.FetchImage(req.Context(), u, limit, nil)
	if err != nil {
		if fe, ok := discovery.IsImageFetchError(err); ok && fe.TooLarge {
			writeJSONError(w, fmt.Sprintf("The background at that address is larger than the largest %s (%s). Choose a smaller background, or raise the limit in Settings › Global settings › Uploads.", uploadBackground.largest, formatMB(limit)), http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The same checks Add runs, so a picture that can't be used is said now.
	if _, err := checkBackgroundPicture(img.ContentType, img.Data); err != nil {
		writeJSONError(w, "That background can't be used: "+err.Error()+". Choose another background.", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]interface{}{
		"dataUrl":     discovery.FaviconDataURL(img.ContentType, img.Data),
		"contentType": img.ContentType,
		"bytes":       len(img.Data),
	})
}
