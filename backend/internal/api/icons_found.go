package api

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"image/png"

	"golang.org/x/image/bmp"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// A page's own icon (its favicon), found by the address lookup or a scan, is
// only a candidate until a tile is made with it: then it is saved into the
// icon library (Settings › Icons › "Found on your network"), once per
// picture (by a hash of its bytes: the same picture twice is one icon), and
// the tile uses the library's address. HOPS never links a tile to the
// device's own icon address. The checks are an upload's: the icon size limit
// (Settings › Global settings), the image types, the header check and the
// 128×128 re-encode.

// addressIconPrefix starts the id (and file name) of a picture added From
// address in the icon picker; the rest is the same hash as a found icon's.
// Both live in "Found on your network"; the prefix is the icon's source tag
// ("From an address" / "Found on your network").
const addressIconPrefix = "addr-"

// foundIconPrefix starts the file name (and id) of a found icon; the rest is
// the hash of its bytes.
const foundIconPrefix = "found-"

// ensureFoundIcon saves a found icon (a data:image address) into the icon
// library unless the same picture is already there, and returns its library
// address and whether it was created now. The error is in words.
func (r *Router) ensureFoundIcon(dataURL, nameHint string) (string, bool, error) {
	ct, data, err := decodeImageDataURL(dataURL)
	if err != nil {
		return "", false, err
	}
	saved, err := r.saveFoundPicture(ct, data, nameHint, pageIconSubject, foundIconPrefix)
	if err != nil {
		return "", false, err
	}
	return saved.URL, saved.Created, nil
}

// What a found picture is called in a refusal.
const (
	pageIconSubject = "the page's icon"
	pictureSubject  = "the picture"
)

// savedFound is a found picture in the icon library.
type savedFound struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Name    string `json:"name"`
	Created bool   `json:"created"`
}

// pictureHash names a found picture by its bytes, so the same picture twice
// (a favicon, an address pasted in the picker) is one icon: its id is a
// source prefix (foundIconPrefix, addressIconPrefix) and this hash.
func pictureHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// prepareFoundPicture runs an upload's checks on a found picture (the size
// limit, the types, the header check) and returns the file to store: an SVG
// as it is, anything else re-encoded as a 128×128 PNG. subject names the
// picture in the words ("the page's icon", "the picture").
func (r *Router) prepareFoundPicture(ct string, data []byte, subject string) ([]byte, string, error) {
	limit := int64(r.settings.GetInt(uploadIcon.key))
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("%s is %s, larger than the largest %s (%s; Settings › Global settings › Uploads)", subject, formatMB(int64(len(data))), uploadIcon.largest, formatMB(limit))
	}
	switch ct {
	case "image/svg+xml":
		return data, ".svg", nil
	case "image/x-icon", "image/vnd.microsoft.icon":
		raster, ierr := icoImage(data)
		if ierr != nil {
			return nil, "", foundErr(unreadable(subject), ierr)
		}
		data = raster
	}
	if _, herr := checkIconHeader(data); herr != nil {
		if errors.Is(herr, errImageTooLarge) {
			return nil, "", fmt.Errorf("%s can't be used: %s", subject, herr.Error()) // already in words
		}
		return nil, "", foundErr(unreadable(subject), herr)
	}
	png, derr := decodeIconPNG(data)
	if derr != nil {
		return nil, "", foundErr(unreadable(subject), derr)
	}
	return png, ".png", nil
}

// saveFoundPicture saves a found picture into the icon library's "Found on
// your network" unless the same picture is already there. The error is in words.
//
// prefix is the picture's source (foundIconPrefix or addressIconPrefix). The
// same picture already saved by either source is that icon, reused with its
// own source: the first one saved wins.
func (r *Router) saveFoundPicture(ct string, data []byte, nameHint, subject, prefix string) (savedFound, error) {
	hash := pictureHash(data)
	id := prefix + hash

	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()

	for _, p := range []string{foundIconPrefix, addressIconPrefix} {
		var existing, existingName string
		switch err := r.db.QueryRow("SELECT image_url, name FROM icons WHERE id = ?", p+hash).Scan(&existing, &existingName); {
		case err == nil:
			if _, serr := os.Stat(r.iconFilePath(existing)); serr == nil {
				return savedFound{ID: p + hash, URL: existing, Name: existingName}, nil
			}
			// The row without its file: made again below.
			if _, derr := r.db.Exec("DELETE FROM icons WHERE id = ?", p+hash); derr != nil {
				return savedFound{}, foundErr("the icon library couldn't be updated; try again", derr)
			}
		case !errors.Is(err, sql.ErrNoRows):
			return savedFound{}, foundErr("the icon library couldn't be read; try again", err)
		}
	}

	out, ext, err := r.prepareFoundPicture(ct, data, subject)
	if err != nil {
		return savedFound{}, err
	}
	name := strings.TrimSpace(nameHint)
	if utf8.RuneCountInString(name) > maxIconNameLen {
		name = string([]rune(name)[:maxIconNameLen])
	}
	if cleaned, cerr := cleanDisplayName(name, "The icon"); cerr == nil {
		name = cleaned
	} else {
		name = "Found icon"
	}
	dir := filepath.Join(r.config.DataDir, "icons")
	if err := os.MkdirAll(dir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds), as uploads
		return savedFound{}, foundErr("HOPS couldn't make its icons folder (check the HOPS data folder's free space and permissions)", err)
	}
	file := id + ext
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, out, 0644); err != nil { // #nosec G306 -- non-secret public asset, as an uploaded icon
		return savedFound{}, foundErr("HOPS couldn't save the icon file (check the HOPS data folder's free space and permissions)", err)
	}
	url := "/icons/" + file
	if _, err := r.db.Exec(
		"INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 0)",
		id, name, database.FoundIconsCategoryID, url,
	); err != nil {
		_ = os.Remove(path)
		return savedFound{}, foundErr("the icon couldn't be added to the icon library; try again", err)
	}
	slog.Info("found icon saved to the icon library", "component", "icons", "id", id, "name", name)
	return savedFound{ID: id, URL: url, Name: name, Created: true}, nil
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

// icoImage takes the largest picture out of an ICO file: a PNG as it is, a
// bitmap made into a BMP file (its height halved: an ICO bitmap carries its
// transparency mask below the picture).
func icoImage(data []byte) ([]byte, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:]) != 0 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, errors.New("it is not an ICO file")
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	if n == 0 || len(data) < 6+16*n {
		return nil, errors.New("the ICO file has no pictures")
	}
	best, bestArea := -1, -1
	for i := 0; i < n; i++ {
		e := data[6+16*i:]
		w, h := int(e[0]), int(e[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		if w*h > bestArea {
			best, bestArea = i, w*h
		}
	}
	e := data[6+16*best:]
	size := int(binary.LittleEndian.Uint32(e[8:]))
	off := int(binary.LittleEndian.Uint32(e[12:]))
	if off < 0 || size <= 0 || off+size > len(data) || off+size < off {
		return nil, errors.New("the ICO file is cut off")
	}
	pic := data[off : off+size]
	if bytes.HasPrefix(pic, []byte("\x89PNG\r\n\x1a\n")) {
		return pic, nil
	}
	if len(pic) < 40 {
		return nil, errors.New("the ICO picture is cut off")
	}
	hdr := int(binary.LittleEndian.Uint32(pic[0:]))
	bpp := int(binary.LittleEndian.Uint16(pic[14:]))
	colours := int(binary.LittleEndian.Uint32(pic[32:]))
	if colours == 0 && bpp <= 8 {
		colours = 1 << bpp
	}
	dib := append([]byte(nil), pic...)
	h := int32(binary.LittleEndian.Uint32(dib[8:]))
	binary.LittleEndian.PutUint32(dib[8:], uint32(h/2))
	file := make([]byte, 14, 14+len(dib))
	file[0], file[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(file[2:], uint32(14+len(dib)))
	binary.LittleEndian.PutUint32(file[10:], uint32(14+hdr+4*colours))
	file = append(file, dib...)
	img, err := bmp.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// POST /api/icons/found {dataUrl, name}: the tile dialog and Add to HOPS save
// the page's own icon (the lookup's candidate) when the tile is made, and get
// its library address. Admin-only (protected).
func (r *Router) handleFoundIcon(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := int64(r.settings.GetInt(uploadIcon.key))
	var body struct {
		DataURL string `json:"dataUrl"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, limit*4/3+multipartOverhead)).Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, uploadTooLargeMessage(uploadIcon, 0, limit), http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, "The icon needs a JSON body: {\"dataUrl\": \"data:image/…\", \"name\": \"…\"}", http.StatusBadRequest)
		return
	}
	url, created, err := r.ensureFoundIcon(body.DataURL, body.Name)
	if err != nil {
		writeJSONError(w, "The page's icon couldn't be saved to the icon library: "+err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]interface{}{"url": url, "created": created})
}

// POST /api/icons/from-address: the icon picker's "From address" (tile,
// folder and tab dialogs, Add to HOPS). Admin-only (protected).
//
//   - {"url": "https://…/logo.png"}: the server fetches the picture once (the
//     lookup's fetcher: the shared SSRF policy, bounded redirects, no
//     credentials), runs an upload's checks on it, and returns it as a
//     preview {"dataUrl", "contentType", "bytes"}. Nothing is saved.
//   - {"dataUrl": "data:image/…", "name": "…"}: Add. The previewed picture is
//     saved into "Found on your network" with a found icon's de-duplication
//     (the same picture is one icon) and {"id", "url", "name", "created"} is
//     returned. The tile then uses the library's address, never the web address.
//
// Every refusal says what happened and what to do next.
func (r *Router) handleIconFromAddress(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := int64(r.settings.GetInt(uploadIcon.key))
	var body struct {
		URL     string `json:"url"`
		DataURL string `json:"dataUrl"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, limit*4/3+multipartOverhead)).Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, uploadTooLargeMessage(uploadIcon, 0, limit), http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, "The request needs a JSON body: {\"url\": \"https://…\"} to fetch a picture, or {\"dataUrl\": \"data:image/…\", \"name\": \"…\"} to add it", http.StatusBadRequest)
		return
	}

	if body.DataURL != "" {
		ct, data, err := decodeImageDataURL(body.DataURL)
		if err != nil {
			writeJSONError(w, "The picture couldn't be added: "+strings.Replace(err.Error(), pageIconSubject, pictureSubject, 1)+". Fetch it again with Preview.", http.StatusBadRequest)
			return
		}
		saved, err := r.saveFoundPicture(ct, data, body.Name, pictureSubject, addressIconPrefix)
		if err != nil {
			writeJSONError(w, "The picture couldn't be added to your icons: "+err.Error()+".", http.StatusBadRequest)
			return
		}
		writeJSON(w, saved)
		return
	}

	u, err := discovery.ParseLookupURL(body.URL)
	if err != nil {
		writeJSONError(w, "Paste the picture's whole web address, starting with http:// or https:// (for example https://example.com/logo.png).", http.StatusBadRequest)
		return
	}
	if !r.lookupLimiter.Allow(r.clientIP(req)) {
		writeJSONError(w, "Too many addresses fetched in the last minute. Wait a moment and try again.", http.StatusTooManyRequests)
		return
	}
	select {
	case r.lookupSlots <- struct{}{}:
		defer func() { <-r.lookupSlots }()
	default:
		writeJSONError(w, "HOPS is already fetching several addresses. Try again in a moment.", http.StatusTooManyRequests)
		return
	}
	img, err := discovery.FetchImage(req.Context(), u, limit, nil)
	if err != nil {
		if fe, ok := discovery.IsImageFetchError(err); ok && fe.TooLarge {
			writeJSONError(w, fmt.Sprintf("The picture at that address is larger than the largest %s (%s). Choose a smaller picture, or raise the limit in Settings › Global settings › Uploads.", uploadIcon.largest, formatMB(limit)), http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The same checks Add runs, so a picture that can't be used is said now.
	if _, _, err := r.prepareFoundPicture(img.ContentType, img.Data, pictureSubject); err != nil {
		msg := err.Error()
		writeJSONError(w, strings.ToUpper(msg[:1])+msg[1:]+". Choose another picture.", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]interface{}{
		"dataUrl":     discovery.FaviconDataURL(img.ContentType, img.Data),
		"contentType": img.ContentType,
		"bytes":       len(img.Data),
	})
}
