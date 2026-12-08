package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
//   - {"dataUrl": "data:image/…", "name": "…", "category": "…"}: Add. The
//     previewed picture is saved as one of Your backgrounds in that category
//     (Uploads when none). The same picture twice is one background (named by
//     a hash of its bytes); {"id", "url", "name", "category", "created"} is
//     returned.
//
// Every refusal says what happened and what to do next.

// addressBackgroundPrefix starts the id (and file name) of a background added
// From address; the rest is a hash of its bytes.
const addressBackgroundPrefix = "addr-"

// backgroundTypes are the pictures a background can be, with their file extensions.
var backgroundTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// backgroundUnreadable is the words for a file that isn't a picture a
// background can be (the decoder's own text is logged by checkImageHeader).
const backgroundSubject = "the background"

const backgroundUnreadable = "it is damaged or isn't a picture a background can be (JPEG, PNG, GIF or WebP)"

// checkBackgroundPicture runs a background upload's checks on a fetched
// picture: its type and its header. The error is words that follow "That
// picture can't be used: " (what is wrong with it, not what to do).
func checkBackgroundPicture(ct string, data []byte) (string, error) {
	ext, ok := backgroundTypes[ct]
	if !ok {
		return "", fmt.Errorf("it is of a type a background can't be (%s); a background can be a JPEG, PNG, GIF or WebP picture", ct)
	}
	format, err := checkImageHeader(data)
	if err != nil {
		if err.Error() == unreadablePicture {
			return "", errors.New(backgroundUnreadable)
		}
		return "", err // its size, already in words
	}
	if !formatMatchesContentType(format, ct) {
		// The upload's own sentence: the bytes say one type, the picture claims another.
		return "", fmt.Errorf("it's really a %s but says it is a %s", strings.ToUpper(format), contentTypeWord(ct))
	}
	return ext, nil
}

func (r *Router) handleBackgroundFromAddress(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := int64(r.settings.Int(uploadBackground.key))
	var body struct {
		URL      string `json:"url"`
		DataURL  string `json:"dataUrl"`
		Name     string `json:"name"`
		Category string `json:"category"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, limit*4/3+multipartOverhead)).Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, uploadTooLargeMessage(uploadBackground, 0, limit), http.StatusRequestEntityTooLarge)
			return
		}
		writeDevRefusal(w, "The request needs a JSON body: {\"url\": \"https://…\"} to fetch a background, or {\"dataUrl\": \"data:image/…\", \"name\": \"…\", \"category\": \"…\"} to add it", http.StatusBadRequest)
		return
	}

	if body.DataURL != "" {
		r.addBackgroundFromAddress(w, body.DataURL, body.Name, body.Category, limit)
		return
	}

	u, err := discovery.ParseLookupURL(body.URL)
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

// addBackgroundFromAddress saves a previewed picture (a data: address) as one
// of Your backgrounds, unless the same picture is already one.
func (r *Router) addBackgroundFromAddress(w http.ResponseWriter, dataURL, name, category string, limit int64) {
	ct, data, err := decodeImageDataURL(dataURL)
	if err != nil {
		writeJSONError(w, "The background couldn't be added: "+strings.Replace(err.Error(), pageIconSubject, backgroundSubject, 1)+". Click Preview again.", http.StatusBadRequest)
		return
	}
	if int64(len(data)) > limit {
		writeJSONError(w, uploadTooLargeMessage(uploadBackground, int64(len(data)), limit), http.StatusRequestEntityTooLarge)
		return
	}
	ext, err := checkBackgroundPicture(ct, data)
	if err != nil {
		writeJSONError(w, "The background couldn't be added: "+err.Error()+". Choose another background.", http.StatusBadRequest)
		return
	}
	name = strings.TrimSpace(name)
	if name == "" {
		writeJSONError(w, "Give the background a name.", http.StatusBadRequest)
		return
	}
	if len([]rune(name)) > maxIconNameLen {
		writeJSONError(w, fmt.Sprintf("The name is too long: at most %d characters.", maxIconNameLen), http.StatusBadRequest)
		return
	}
	if category == "" {
		category = uploadedBackgroundCategoryID // no category given: Uploads
	}
	saved, created, status, words, err := r.saveAddressBackground(data, ext, name, category)
	if status != 0 {
		if err != nil {
			writePlainErrorNext(w, status, words, plainerr.TryAgain, err)
		} else {
			writeJSONError(w, words, status)
		}
		return
	}
	writeJSON(w, map[string]interface{}{"id": saved.ID, "url": saved.URL, "name": saved.Name, "category": saved.Category, "created": created})
}

// saveAddressBackground stores a checked picture (ext from checkBackgroundPicture) as one of Your
// backgrounds named name in category, unless the same picture already is one (then that one, created
// false). The one store step of From address and of the copy HOPS makes by itself
// (backgrounds_web_copy.go). A refusal is a status, its words and (for a server fault) the error.
func (r *Router) saveAddressBackground(data []byte, ext, name, category string) (BackgroundImage, bool, int, string, error) {
	id := addressBackgroundPrefix + pictureHash(data)

	dir := filepath.Join(r.config.DataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		return BackgroundImage{}, false, http.StatusInternalServerError, "Couldn't save the background", err
	}

	// One step under bgMu: "already one of Your backgrounds" and the store, so two identical Adds
	// (a double click, two tabs) give one record and one file, and a refused Add never removes a
	// file another Add recorded.
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	existing, lerr := r.loadBackgroundData()
	if lerr != nil {
		slog.Error("background from address: could not read the backgrounds list", "component", "backgrounds", "error", lerr)
		return BackgroundImage{}, false, http.StatusInternalServerError, plainFailure("Couldn't read Settings › Backgrounds", lerr), nil
	}
	for _, im := range existing.Images {
		if im.ID == id {
			return im, false, 0, "", nil // the same picture: that one, not a copy
		}
	}
	saved, status, words, err := r.storeBackgroundLocked(dir, id, id+ext, data, name, category)
	if status != 0 {
		return BackgroundImage{}, false, status, words, err
	}
	return saved, true, 0, "", nil
}
