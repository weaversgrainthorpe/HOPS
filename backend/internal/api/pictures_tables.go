package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Pictures on screen (the data rework, phase 3.4): Settings ›
// Icons, Settings › Backgrounds, the icon and background pickers and Manage categories read and write the tables,
// and only the tables: the one mixed list (built-ins and yours), where each is used, upload / found / From
// address through the picture door, Edit… (rename, move to a category) and Delete, and the two category lists.
// They are these routes' only handlers.

// pictureRoutes is what differs between the icons' routes and the backgrounds'.
type pictureRoutes struct {
	table      string // icons, backgrounds
	categories string // its category list
	upload     uploadKind
	what       string // "icon", "background"
}

var (
	iconRoutes       = pictureRoutes{table: "icons", categories: store.IconCategories, upload: uploadIcon, what: "icon"}
	backgroundRoutes = pictureRoutes{table: "backgrounds", categories: store.BackgroundCategories, upload: uploadBackground, what: "background"}
)

func (r *Router) pictureStore() *store.Pictures {
	return store.NewPictures(filepath.Join(r.config.DataDir, "pictures"))
}

// pictureError is a store error as the answer: a refusal in its plain words (writeRefused), anything else a plain failure
// (500). The technical words go to the log only (R4).
func pictureError(w http.ResponseWriter, err error, what string) {
	var refused *store.Refused
	if errors.As(err, &refused) {
		slog.Info("a picture change was refused", "component", "pictures", "detail", refused.Detail())
		writeRefused(w, refused)
		return
	}
	var failure *store.Failure
	if errors.As(err, &failure) {
		slog.Error("a picture change failed", "component", "pictures", "what", what, "detail", failure.Detail())
		writeJSONError(w, sentence(failure.Plain()), http.StatusInternalServerError)
		return
	}
	writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't "+what, plainerr.ReloadAgain, err)
}

// writeRefused answers a refusal in its plain words: 400, or 409 with how many for a category's delete that must first
// be told where what is in it goes (the icon, background and Discovery categories').
func writeRefused(w http.ResponseWriter, refused *store.Refused) {
	if refused.InCategory == 0 {
		writeJSONError(w, sentence(refused.Plain()), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	writeJSONBody(w, store.CategoryNotEmpty{Error: sentence(refused.Plain()), InCategory: refused.InCategory})
}

// replaceWords is what Replace picture or Replace background does, after "Couldn't": a background is never a "picture"
// in its words (owner 2026-11-21).
func replaceWords(k pictureRoutes) string {
	if k.table == "backgrounds" {
		return "replace the background"
	}
	return "replace the picture"
}

// ---- the list and where used --------------------------------------------------------------------------------

func (r *Router) picturesList(k pictureRoutes) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		v := req.URL.Query()
		page, _ := strconv.Atoi(v.Get("page"))
		size, _ := strconv.Atoi(v.Get("size"))
		q := store.PictureListQuery{Source: v.Get("source"), Category: v.Get("category"), SetCategory: v.Get("setCategory"),
			Search: v.Get("q"), Sort: v.Get("sort"), Page: page, Size: size, At: v.Get("at")}
		p := r.pictureStore()
		var list *store.PictureList
		var err error
		if k.table == "icons" {
			list, err = p.ListIcons(req.Context(), r.storeDB, q)
		} else {
			list, err = p.ListBackgrounds(req.Context(), r.storeDB, q)
		}
		if err != nil {
			pictureError(w, err, "read the "+k.what+"s")
			return
		}
		w.Header().Set("Cache-Control", "no-store") // each change makes it out of date (as Removed pictures)
		writeJSON(w, list)
	}
}

func (r *Router) picturesUsage(k pictureRoutes) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		u, err := store.Usage(req.Context(), r.storeDB, k.table, hopstime.Stamp(time.Now()))
		if err != nil {
			pictureError(w, err, "read where each "+k.what+" is used")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, u)
	}
}

// ---- adding: upload, a found icon, From address --------------------------------------------------------------

// addPicture brings data in through the door as k's, and answers the entry (and, for a picture already there,
// which entry HOPS used).
func (r *Router) addPicture(w http.ResponseWriter, req *http.Request, k pictureRoutes, in store.NewPicture) {
	p := r.pictureStore()
	var added *store.Added
	var err error
	if k.table == "icons" {
		added, err = p.AddIcon(req.Context(), r.storeDB, in)
	} else {
		added, err = p.AddBackground(req.Context(), r.storeDB, in)
	}
	if err != nil {
		pictureError(w, err, "add the "+k.what)
		return
	}
	warning := backupWarning(req)
	if added.Reused {
		// Already one of yours, which keeps its name and category: nothing changed, so the backup made for it goes, and
		// one that couldn't be made is nothing to say.
		markNothingChanged(req)
		warning = ""
	}
	writeJSON(w, store.PictureAdded{Entry: added.Entry(), Reused: added.Reused, Notice: added.Notice, SameName: added.SameName,
		Warning: warning})
}

// uploadName is an upload's name: the one typed, as it is (the door holds it to the one name rule and refuses it
// in plain words), else one HOPS makes from the file's name, else from what was given (a tile's name), tidied to
// meet the rule (store.TidyName).
func uploadName(sent, filename, fallback string) string {
	if strings.TrimSpace(sent) != "" {
		return sent
	}
	stem := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	if stem == "." || stem == "/" {
		stem = ""
	}
	return store.TidyName(stem, store.TidyName(fallback, "Picture"))
}

// picturesUpload is Upload on Settings › Icons / Backgrounds and in the pickers (multipart: file, name,
// category). An icon that isn't an SVG is made a 128×128 PNG, as before; a background is checked as before.
func (r *Router) picturesUpload(k pictureRoutes) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		file, header, ok := r.readLimitedUpload(w, req, k.upload)
		if !ok {
			return
		}
		data, err := io.ReadAll(file)
		_ = file.Close() // read whole; a close error changes nothing
		if err != nil {
			writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusBadRequest)
			return
		}
		if k.table == "icons" {
			data, err = r.preparedIcon(data, pictureSubject)
		} else {
			_, err = checkBackgroundPicture(header.Header.Get("Content-Type"), data)
			var mis *store.MislabelledPicture
			if errors.As(err, &mis) {
				err = errors.New(mis.UploadWords()) // the file's name is what is wrong, and how to put it right
			}
		}
		if err != nil {
			writeJSONError(w, fmt.Sprintf("This %s can't be used: %s.", k.what, strings.TrimSuffix(err.Error(), ".")), http.StatusBadRequest)
			return
		}
		fallback := "Uploaded " + k.what
		if t := strings.TrimSpace(req.FormValue("tileName")); t != "" {
			fallback = t
		}
		r.addPicture(w, req, k, store.NewPicture{Bytes: data, Name: uploadName(req.FormValue("name"), header.Filename, fallback),
			Category: req.FormValue("category"), AddedBy: store.AddedByUpload})
	}
}

// preparedIcon is an icon's picture as HOPS keeps it, decided by what the bytes ARE, never by the type the sender
// claims (R3.4 review S4): a raster picture (PNG, JPEG, GIF, WebP, or an ICO) is made a 128×128 PNG after an
// upload's checks, its pixel limit included (prepareFoundPicture's); an SVG is kept as it is (the door checks it can
// be read); bytes that are no picture at all are refused, naming every kind an icon may be.
func (r *Router) preparedIcon(data []byte, subject string) ([]byte, error) {
	kind := iconBytesKind(data)
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon":
	case "image/svg+xml":
		return data, nil
	default:
		if store.PictureKind(data) != "" {
			return data, nil // a video: refused by the door for an icon, in its own words
		}
		// No picture at all: said in the icon upload's own words, which name every kind it takes (ICO too).
		return nil, errors.New(unreadable(subject))
	}
	out, _, err := r.prepareFoundPicture(kind, data, subject)
	return out, err
}

// iconBytesKind is the kind of icon data IS, told from its bytes (store.IconKind, which an import uses too).
var iconBytesKind = store.IconKind

// picturesAddDataURL is the Add of a found icon (POST /api/icons/found: {dataUrl, name}, Discovered) and of From
// address (POST …/from-address with a dataUrl: Uploads, or the category sent).
func (r *Router) picturesAddDataURL(w http.ResponseWriter, req *http.Request, k pictureRoutes, by string, body pictureDataBody) {
	ct, data, err := decodeImageDataURL(body.DataURL)
	if err != nil {
		writeJSONError(w, fmt.Sprintf("The %s couldn't be added: %s. Click Preview again.", k.what, strings.Replace(err.Error(), pageIconSubject, "the "+k.what, 1)), http.StatusBadRequest)
		return
	}
	if limit := int64(r.settings.Int(k.upload.key)); int64(len(data)) > limit {
		writeJSONError(w, uploadTooLargeMessage(k.upload, int64(len(data)), limit), http.StatusRequestEntityTooLarge)
		return
	}
	if k.table == "icons" {
		subject := pictureSubject
		if by == store.AddedByDiscovery {
			subject = pageIconSubject
		}
		if data, err = r.preparedIcon(data, subject); err != nil {
			writeJSONError(w, sentence(fmt.Sprintf("The %s couldn't be added: %s", k.what, err.Error())), http.StatusBadRequest)
			return
		}
	} else if _, err := checkBackgroundPicture(ct, data); err != nil {
		writeJSONError(w, sentence("The background couldn't be added: "+err.Error()), http.StatusBadRequest)
		return
	}
	// From address's name is the one the admin typed (the page fills it from the address): held to the one name
	// rule and refused in its words when blank, never named for them, even for a picture already there.
	name := body.Name
	if by == store.AddedByDiscovery { // a found icon's name is a tile's or a page's: HOPS's, tidied, never refused
		name = store.TidyName(body.Name, "Found "+k.what)
	} else if err := store.RefusedAddName(name); err != nil {
		pictureError(w, err, "add the "+k.what)
		return
	}
	r.addPicture(w, req, k, store.NewPicture{Bytes: data, Name: name, Category: body.Category, AddedBy: by})
}

type pictureDataBody struct {
	URL      string `json:"url"`
	DataURL  string `json:"dataUrl"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// readDataBody reads a found icon's or From address's JSON body, its size bounded by k's upload limit.
func (r *Router) readDataBody(w http.ResponseWriter, req *http.Request, k pictureRoutes) (pictureDataBody, bool) {
	var body pictureDataBody
	limit := int64(r.settings.Int(k.upload.key))
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, limit*4/3+multipartOverhead)).Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, uploadTooLargeMessage(k.upload, 0, limit), http.StatusRequestEntityTooLarge)
			return body, false
		}
		writeDevRefusal(w, `The request needs a JSON body: {"dataUrl": "data:image/…", "name": "…"}`, http.StatusBadRequest)
		return body, false
	}
	return body, true
}

func (r *Router) foundIconFromTables(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, ok := r.readDataBody(w, req, iconRoutes)
	if !ok {
		return
	}
	body.Category = "" // a found icon goes into Discovered
	r.picturesAddDataURL(w, req, iconRoutes, store.AddedByDiscovery, body)
}

// picturesFromAddress: From address's Add (a dataUrl) through the door; its Preview (a url) fetches the picture and
// stores nothing (previewIconAddress, previewBackgroundAddress).
func (r *Router) picturesFromAddress(k pictureRoutes, preview func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, ok := r.readDataBody(w, req, k)
		if !ok {
			return
		}
		if body.DataURL == "" {
			markNothingChanged(req) // one addressPreviewOnly couldn't tell (an over-long body): the backup made for it goes
			preview(w, req, body.URL)
			return
		}
		r.picturesAddDataURL(w, req, k, store.AddedByAddress, body)
	}
}

// addressPreviewOnly: the request is From address's Preview (no picture in its body, as picturesFromAddress reads it),
// which changes nothing, so HOPS takes no backup before it (withBackupBefore).
func addressPreviewOnly(req *http.Request) bool {
	if req.Method != http.MethodPost || (req.URL.Path != "/api/icons/from-address" && req.URL.Path != "/api/backgrounds/from-address") {
		return false
	}
	var body pictureDataBody
	return peekJSON(req, &body) && body.DataURL == ""
}

// ---- Edit… and Delete ----------------------------------------------------------------------------------------

// picturesEntry is PUT (Edit…: {name, category, categoryName}) and DELETE (?clear=1: Delete anyway) of
// /api/icons/{ref} and /api/backgrounds/{ref}.
func (r *Router) picturesEntry(k pictureRoutes, prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		// req.URL.Path is already unescaped: the ref is unescaped once, never twice (R3.4 review N4).
		ref := strings.TrimPrefix(req.URL.Path, prefix)
		if ref == "" || strings.Contains(ref, "/") {
			writeDevRefusal(w, "Not found", http.StatusNotFound)
			return
		}
		switch req.Method {
		case http.MethodPut:
			var e store.EntryEdit
			if err := decodeJSONBody(req, &e); err != nil {
				writeDevRefusal(w, `Edit needs a JSON body: {"name": "…", "category": "…"}`, http.StatusBadRequest)
				return
			}
			if err := store.EditEntry(req.Context(), r.storeDB, k.table, ref, e, time.Now().UnixMilli()); err != nil {
				pictureError(w, err, "change the "+k.what)
				return
			}
			writeJSON(w, store.PictureChanged{OK: true, Warning: backupWarning(req)})
		case http.MethodDelete:
			r.deletePicture(w, req, k, ref)
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

func (r *Router) deletePicture(w http.ResponseWriter, req *http.Request, k pictureRoutes, ref string) {
	id, mine := store.ParseYours(ref)
	if !mine {
		writeJSONError(w, fmt.Sprintf("It is one of HOPS's built-in %ss, which can't be deleted.", k.what), http.StatusBadRequest)
		return
	}
	clear := req.URL.Query().Get("clear") == "1"
	name, _ := store.EntryNameOf(req.Context(), r.storeDB, k.table, ref) // "" when it can't be read: said without
	p := r.pictureStore()
	var done *store.Deleted
	var err error
	if k.table == "icons" {
		done, err = p.DeleteIcon(req.Context(), r.storeDB, id, clear)
	} else {
		done, err = p.DeleteBackground(req.Context(), r.storeDB, id, clear)
	}
	var refused *store.Refused
	if errors.As(err, &refused) && len(refused.Uses) > 0 {
		places, perr := store.PlacesOfEntry(req.Context(), r.storeDB, k.table, ref)
		if perr != nil {
			pictureError(w, perr, "read where the "+k.what+" is used")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(store.PictureInUse{Error: sentence(refused.Plain()), Places: places}) // the status is sent
		return
	}
	if err != nil {
		pictureError(w, err, "delete the "+k.what)
		return
	}
	n := len(done.Cleared)
	the := "The " + k.what
	if name != "" {
		the += fmt.Sprintf(" %q", name)
	}
	msg := the + " was deleted."
	if n > 0 {
		// What each place shows now, as an import's report says it (Task 5.A8b, W10; 6.1, R5-2): one place "shows".
		if k.table == "backgrounds" {
			shows := "show"
			if n == 1 {
				shows = "shows"
			}
			msg = fmt.Sprintf("%s was deleted; %s that used it now %s what's behind.", the, counted.Words(n, "place", "places"), shows)
		} else if words, mixed := store.LostIconPlaces(n, done.Tiles); mixed {
			msg = the + " was deleted. " + plainerr.Capital(words) + "."
		} else {
			msg = the + " was deleted; " + words + "."
		}
	}
	kept := sweptWords(done.Swept, k.what)
	writeJSON(w, store.PictureDeleted{Message: msg + kept, Changed: n, FileKept: kept != "", Warning: backupWarning(req)})
}

// sweptWords says what Delete couldn't do with the picture's file after the entry went (R2, R3.4 review S2): a file
// left behind, or one HOPS couldn't tidy away; "" when the file went, or another entry or a backup still needs it.
func sweptWords(s *store.Swept, what string) string {
	switch {
	case s == nil:
		return ""
	case s.Failed != nil:
		slog.Warn("a deleted picture's file couldn't be tidied away", "component", "pictures", "what", what, "detail", s.Failed.Detail())
		return " Its file couldn't be tidied away just now: nothing uses it, and it does no harm."
	case len(s.NotRemoved) > 0:
		nr := s.NotRemoved[0]
		slog.Warn("a deleted picture's file couldn't be removed", "component", "pictures", "file", nr.File, "detail", nr.Detail)
		return fmt.Sprintf(" But its file couldn't be removed: %s. Nothing uses it; Check database (Settings › Database) lists it.", nr.Why)
	}
	return ""
}

// ---- the category lists --------------------------------------------------------------------------------------

// categoriesList: GET (the list) and POST (Add category: {name, icon}).
func (r *Router) categoriesList(k pictureRoutes) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet:
			list, err := r.pictureStore().ListCategories(req.Context(), r.storeDB, k.table)
			if err != nil {
				pictureError(w, err, "read the "+k.what+" categories")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, store.CategoryList{Categories: list, Max: store.MaxCategories})
		case http.MethodPost:
			var c store.CategoryChange
			if err := decodeJSONBody(req, &c); err != nil || c.Name == nil {
				writeDevRefusal(w, `Add category needs a JSON body: {"name": "…"}`, http.StatusBadRequest)
				return
			}
			icon := ""
			if c.Icon != nil {
				icon = *c.Icon
			}
			added, err := store.AddCategory(req.Context(), r.storeDB, k.categories, *c.Name, icon)
			if err != nil {
				pictureError(w, err, "add the category")
				return
			}
			writeJSON(w, store.CategoryAddedAnswer{Ref: added.Ref, Warning: backupWarning(req)})
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

// categoryEntry: PUT (Edit…: {name?, icon?}) and DELETE (?moveTo=<ref>) of one category of yours.
func (r *Router) categoryEntry(k pictureRoutes, prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		// req.URL.Path is already unescaped: the ref is unescaped once, never twice (R3.4 review N4).
		ref := strings.TrimPrefix(req.URL.Path, prefix)
		if ref == "" || strings.Contains(ref, "/") {
			writeDevRefusal(w, "Not found", http.StatusNotFound)
			return
		}
		ctx := req.Context()
		switch req.Method {
		case http.MethodPut:
			var c store.CategoryChange
			if err := decodeJSONBody(req, &c); err != nil || (c.Name == nil && c.Icon == nil) {
				writeDevRefusal(w, `Edit category needs a JSON body: {"name": "…", "icon": "…"}`, http.StatusBadRequest)
				return
			}
			if err := store.EditCategory(ctx, r.storeDB, k.categories, ref, c.Name, c.Icon); err != nil {
				pictureError(w, err, "change the category")
				return
			}
			writeJSON(w, store.PictureChanged{OK: true, Warning: backupWarning(req)})
		case http.MethodDelete:
			moved, err := store.DeleteCategory(ctx, r.storeDB, k.categories, ref, req.URL.Query().Get("moveTo"))
			if err != nil {
				pictureError(w, err, "delete the category")
				return
			}
			writeJSON(w, store.CategoryDeleted{Moved: moved, Warning: backupWarning(req)})
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	}
}

// The Replace picture routes (Task 5.A8b, owner 2026-12-22: "replace picture"): PUT <prefix>{ref}, multipart as an
// upload (file), with the name and category the same Edit… saves (name, category, categoryName), all in one change.
const (
	iconReplacePrefix       = "/api/icons/replace-picture/"
	backgroundReplacePrefix = "/api/backgrounds/replace-picture/"
)

// picturesReplace is Replace picture on an icon's or background's Edit…: the new file meets every check an upload
// meets (its kind and size, an SVG's checks, the upload limit), in the upload's own refusal words; then the entry gets
// it, keeping its name, category and uses (with any name or category the same Edit… changed), all or nothing.
func (r *Router) picturesReplace(k pictureRoutes, prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPut {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ref := strings.TrimPrefix(req.URL.Path, prefix)
		id, mine := store.ParseYours(ref)
		if ref == "" || strings.Contains(ref, "/") {
			writeDevRefusal(w, "Not found", http.StatusNotFound)
			return
		}
		if !mine {
			writeJSONError(w, fmt.Sprintf("It is one of HOPS's built-in %ss, which can't be replaced. Upload your own %s instead.", k.what, k.what), http.StatusBadRequest)
			return
		}
		file, header, ok := r.readLimitedUpload(w, req, k.upload)
		if !ok {
			return
		}
		data, err := io.ReadAll(file)
		_ = file.Close() // read whole; a close error changes nothing
		if err != nil {
			writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusBadRequest)
			return
		}
		if k.table == "icons" {
			data, err = r.preparedIcon(data, pictureSubject)
		} else {
			_, err = checkBackgroundPicture(header.Header.Get("Content-Type"), data)
			var mis *store.MislabelledPicture
			if errors.As(err, &mis) {
				err = errors.New(mis.UploadWords())
			}
		}
		if err != nil {
			writeJSONError(w, fmt.Sprintf("This %s can't be used: %s.", k.what, strings.TrimSuffix(err.Error(), ".")), http.StatusBadRequest)
			return
		}
		var edit *store.EntryEdit
		if c := req.FormValue("category"); c != "" {
			edit = &store.EntryEdit{Name: req.FormValue("name"), Category: c, CategoryName: req.FormValue("categoryName")}
		}
		p := r.pictureStore()
		var done *store.Replaced
		if k.table == "icons" {
			done, err = p.ReplaceIconPicture(req.Context(), r.storeDB, id, data, edit)
		} else {
			done, err = p.ReplaceBackgroundPicture(req.Context(), r.storeDB, id, data, edit)
		}
		if err != nil {
			pictureError(w, err, replaceWords(k))
			return
		}
		writeJSON(w, store.PictureReplaced{OK: true, Name: done.Name, Address: done.Address, Warning: backupWarning(req)})
	}
}
