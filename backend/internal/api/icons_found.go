package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	_ "golang.org/x/image/bmp" // BMP uploads

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A page's own icon (its favicon), found by the address lookup or a scan, is
// only a candidate until a tile is made with it: then it is saved into the
// icon library (Settings › Icons › "Discovered"), once per
// picture (by a hash of its bytes: the same picture twice is one icon), and
// the tile uses the library's address. HOPS never links a tile to the
// device's own icon address. The checks are an upload's: the icon size limit
// (Settings › Global settings), the image types, the header check and the
// 128×128 re-encode.

// What a found picture is called in a refusal.
const (
	pageIconSubject = "the page's icon"
	pictureSubject  = "the icon"
)

// prepareFoundPicture runs an upload's checks on a found picture (the size
// limit, the types, the header check) and returns the file to store: an SVG
// as it is, anything else re-encoded as a 128×128 PNG. subject names the
// picture in the words ("the page's icon", "the picture").
func (r *Router) prepareFoundPicture(ct string, data []byte, subject string) ([]byte, string, error) {
	limit := int64(r.settings.Int(uploadIcon.key))
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("%s is %s, larger than the largest %s (%s; Settings › Global settings › Uploads)", subject, formatMB(int64(len(data))), uploadIcon.largest, formatMB(limit))
	}
	// The upload's checks (store.IconAsUploaded, which an import runs too), worded for subject.
	out, err := store.IconAsUploaded(ct, data)
	switch {
	case errors.Is(err, store.ErrImageTooLarge):
		// Already in words ("its size (…) is too large: …"), which follow each caller's own lead ("This icon can't be
		// used: …"): never a second lead of its own (pen test C4).
		return nil, "", err
	case err != nil:
		return nil, "", foundErr(unreadable(subject), err)
	case ct == "image/svg+xml":
		return out, ".svg", nil
	}
	return out, ".png", nil
}

// unreadable is what an admin is told when the picture can't be read (the
// decoder's own text is logged, never shown).
func unreadable(subject string) string {
	return subject + " isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"
}

// foundErr logs the raw cause and returns the words.
func foundErr(words string, raw error) error {
	slog.Warn("found icon: "+words, "component", "icons", "error", raw)
	return errors.New(words)
}

// decodeImageDataURL splits a base64 data:image address into its type and bytes.
func decodeImageDataURL(s string) (string, []byte, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), "data:")
	if !ok {
		return "", nil, errors.New("the page's icon is not an image")
	}
	meta, b64, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(meta, ";base64") {
		return "", nil, errors.New("the page's icon is not a whole image")
	}
	ct := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(meta, ";base64")))
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	switch ct {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml", "image/x-icon", "image/vnd.microsoft.icon":
	default:
		return "", nil, fmt.Errorf("the page's icon is of a type HOPS can't use (%s); HOPS takes PNG, JPEG, GIF, WebP, SVG and ICO", ct)
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 {
		return "", nil, errors.New("the page's icon is not a whole image")
	}
	return ct, data, nil
}

// POST /api/icons/from-address: the icon picker's "From address" (tile,
// folder and tab dialogs, Add to HOPS). Admin-only (protected).
//
//   - {"url": "https://…/logo.png"}: the server fetches the picture once (the
//     lookup's fetcher: the shared SSRF policy, bounded redirects, no
//     credentials), runs an upload's checks on it, and returns it as a
//     preview {"dataUrl", "contentType", "bytes"}. Nothing is saved.
//   - {"dataUrl": "data:image/…", "name": "…"}: Add, through the picture door
//     (pictures_tables.go picturesFromAddress). The tile then uses the
//     library's address, never the web address.
//
// previewIconAddress is the Preview. Every refusal says what happened and what to do next.
func (r *Router) previewIconAddress(w http.ResponseWriter, req *http.Request, raw string) {
	limit := int64(r.settings.Int(uploadIcon.key))
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		writeJSONError(w, "Paste the icon's whole web address, starting with http:// or https:// (for example https://example.com/logo.png).", http.StatusBadRequest)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many icon addresses were tried in the last minute. Wait a minute, then try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already getting several icons. Try again in a moment.", http.StatusTooManyRequests)
		return
	}
	img, err := discovery.FetchImage(req.Context(), u, limit, nil)
	if err != nil {
		if fe, ok := discovery.IsImageFetchError(err); ok && fe.TooLarge {
			writeJSONError(w, fmt.Sprintf("The icon at that address is larger than the largest %s (%s). Choose a smaller icon, or raise the limit in Settings › Global settings › Uploads.", uploadIcon.largest, formatMB(limit)), http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The same checks Add runs, so a picture that can't be used is said now.
	if _, _, err := r.prepareFoundPicture(img.ContentType, img.Data, pictureSubject); err != nil {
		// One lead, said once, as the background's From address says it (tenet 12; pen test C4).
		writeJSONError(w, "That icon can't be used: "+strings.TrimSuffix(err.Error(), ".")+". Choose another icon.", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]interface{}{
		"dataUrl":     discovery.FaviconDataURL(img.ContentType, img.Data),
		"contentType": img.ContentType,
		"bytes":       len(img.Data),
	})
}
