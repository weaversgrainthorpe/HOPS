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

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// A page's own icon (its favicon), found by the address lookup or a scan, is
// only a candidate until a tile is made with it: then it is saved into the
// icon library (Settings › Icons › "Found on your network"), once per
// picture (by a hash of its bytes: the same picture twice is one icon), and
// the tile uses the library's address. HOPS never links a tile to the
// device's own icon address. The checks are an upload's: the icon size limit
// (Settings › Global settings), the image types, the header check and the
// 128×128 re-encode.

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
	limit := int64(r.settings.GetInt(uploadIcon.key))
	if int64(len(data)) > limit {
		return "", false, fmt.Errorf("the page's icon is %s, larger than the largest %s (%s; Settings › Global settings)", formatMB(int64(len(data))), uploadIcon.largest, formatMB(limit))
	}
	sum := sha256.Sum256(data)
	id := foundIconPrefix + hex.EncodeToString(sum[:16])

	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()

	var existing string
	switch err := r.db.QueryRow("SELECT image_url FROM icons WHERE id = ?", id).Scan(&existing); {
	case err == nil:
		if _, serr := os.Stat(r.iconFilePath(existing)); serr == nil {
			return existing, false, nil
		}
		// The row without its file: made again below.
		if _, derr := r.db.Exec("DELETE FROM icons WHERE id = ?", id); derr != nil {
			return "", false, foundErr("the icon library couldn't be updated; try again", derr)
		}
	case !errors.Is(err, sql.ErrNoRows):
		return "", false, foundErr("the icon library couldn't be read; try again", err)
	}

	var out []byte
	ext := ".png"
	switch ct {
	case "image/svg+xml":
		out, ext = data, ".svg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		raster, ierr := icoImage(data)
		if ierr != nil {
			return "", false, foundErr(unreadableIcon, ierr)
		}
		data = raster
		fallthrough
	default:
		if _, herr := checkIconHeader(data); herr != nil {
			if strings.HasPrefix(herr.Error(), "its size") {
				return "", false, fmt.Errorf("the page's icon can't be used: %s", herr.Error()) // already in words
			}
			return "", false, foundErr(unreadableIcon, herr)
		}
		png, derr := decodeIconPNG(data)
		if derr != nil {
			return "", false, foundErr(unreadableIcon, derr)
		}
		out = png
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
		return "", false, foundErr("HOPS couldn't make its icons folder (check the HOPS data folder's free space and permissions)", err)
	}
	file := id + ext
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, out, 0644); err != nil { // #nosec G306 -- non-secret public asset, as an uploaded icon
		return "", false, foundErr("HOPS couldn't save the icon file (check the HOPS data folder's free space and permissions)", err)
	}
	url := "/icons/" + file
	if _, err := r.db.Exec(
		"INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 0)",
		id, name, database.FoundIconsCategoryID, url,
	); err != nil {
		_ = os.Remove(path)
		return "", false, foundErr("the icon couldn't be added to the icon library; try again", err)
	}
	slog.Info("found icon saved to the icon library", "component", "icons", "id", id, "name", name)
	return url, true, nil
}

// unreadableIcon is what an admin is told when the picture can't be read (the
// decoder's own text is logged, never shown).
const unreadableIcon = "the page's icon isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"

// foundErr logs the raw cause and returns the words.
func foundErr(words string, raw error) error {
	slog.Warn("found icon: "+words, "component", "icons", "error", raw)
	return errors.New(words)
}

// removeFoundIcon takes back a found icon saved for a tile that was then not
// made (best effort, logged).
func (r *Router) removeFoundIcon(url string) {
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	// Kept if anything uses it now: another Add or a tile dialog may have been
	// given the same picture (same hash) since this request saved it.
	if used, err := r.iconURLInUse(url); err != nil || used {
		if err != nil {
			slog.Warn("found icon: could not check whether it is used, so it is kept", "component", "icons", "url", url, "error", err)
		}
		return
	}
	if _, err := r.db.Exec("DELETE FROM icons WHERE image_url = ? AND id LIKE ?", url, foundIconPrefix+"%"); err != nil {
		slog.Warn("found icon: could not remove its row", "component", "icons", "url", url, "error", err)
		return
	}
	if err := os.Remove(r.iconFilePath(url)); err != nil && !os.IsNotExist(err) {
		slog.Warn("found icon: could not remove its file", "component", "icons", "url", url, "error", err)
	}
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

// iconURLInUse says whether any stored tab, folder or tile uses the icon address.
func (r *Router) iconURLInUse(url string) (bool, error) {
	doc, err := configdoc.Load(r.db)
	if err != nil {
		return false, err
	}
	return storedIconURLs(doc)[url], nil
}
