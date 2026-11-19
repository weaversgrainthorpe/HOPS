package api

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// API for the Icon fingerprints list (favicon hash -> name/category/icon).
//
//   GET    /api/discovery/fingerprints               list (built-in + admin)
//   POST   /api/discovery/fingerprints               add
//   GET    /api/discovery/fingerprints/{hash}        one entry, or the detector that claims it
//   PATCH  /api/discovery/fingerprints/{hash}        edit an admin entry
//   DELETE /api/discovery/fingerprints/{hash}        delete an admin entry
//   POST   /api/discovery/fingerprints/import         multipart "file" (CSV, 1 MB): per-line report
//                                                     ?preview=1: the same report, nothing stored
//                                                     (any other preview value is refused: never a real import)
//   GET    /api/discovery/fingerprints/export         admin entries as CSV
//   POST   /api/discovery/fingerprints/{hash}/builtin  body {"off":bool}: switch a built-in off/on
//   GET    /api/discovery/fingerprints/{hash}/site-icon the stored site icon picture (site_icon_picture.go)
//
// {hash} is a signed 32-bit decimal. Built-ins are 403 on edit/delete.
// All endpoints require auth + CSRF (mutations) via r.protected.

const fingerprintsPath = "/api/discovery/fingerprints"

// fingerprintBody is the add/edit request. Pointers distinguish "absent".
type fingerprintBody struct {
	Hash     *int32  `json:"hash"`
	Name     *string `json:"name"`
	Category *string `json:"category"`
	Icon     *string `json:"icon"`
	Hint     *string `json:"hint"`
	Source   *string `json:"source"`
	// SiteIcon is the site icon's picture (a data: address), stored on add
	// only; an edit keeps the stored picture.
	SiteIcon *string `json:"siteIcon"`
}

func (r *Router) handleDiscoveryFingerprintsCollection(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListFingerprints(w)
	case http.MethodPost:
		r.handleAddFingerprint(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) handleDiscoveryFingerprintsItem(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, fingerprintsPath+"/")
	switch rest {
	case "import":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleImportFingerprints(w, req)
		return
	case "export":
		if req.Method != http.MethodGet {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleExportFingerprints(w)
		return
	}
	hashPart, sub, _ := strings.Cut(rest, "/")
	if hashPart == "" {
		writeDevRefusal(w, "Fingerprint hash required", http.StatusBadRequest)
		return
	}
	n, err := strconv.ParseInt(hashPart, 10, 32)
	if err != nil {
		writeJSONError(w, "That fingerprint isn't on HOPS. Reload the page.", http.StatusBadRequest)
		return
	}
	h := int32(n)
	switch sub {
	case "":
		switch req.Method {
		case http.MethodGet:
			r.handleGetFingerprint(w, h)
		case http.MethodPatch:
			r.handleUpdateFingerprint(w, req, h)
		case http.MethodDelete:
			r.handleDeleteFingerprint(w, h)
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	case "site-icon":
		r.handleFingerprintSiteIcon(w, req, h)
	case "builtin":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleSwitchBuiltin(w, req, h)
	default:
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	}
}

// writeFingerprintErr maps store errors to a status plus a reason. Anything
// unmapped is a 500 that still carries a reason.
func writeFingerprintErr(w http.ResponseWriter, what string, err error) {
	var exists *discovery.FingerprintExistsError
	switch {
	case isValidationErr(err):
		writeJSONError(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, discovery.ErrIconCheck):
		writeIconCheckFailure(w, err)
	case errors.As(err, &exists):
		writeJSONError(w, err.Error(), http.StatusConflict)
	case errors.Is(err, discovery.ErrFingerprintBuiltinShadowed):
		writeJSONError(w, err.Error(), http.StatusConflict)
	case errors.Is(err, discovery.ErrFingerprintLimit):
		// 409: the request is fine, the list is full.
		writeJSONError(w, err.Error(), http.StatusConflict)
	case errors.Is(err, discovery.ErrFingerprintBuiltin):
		writeJSONError(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, discovery.ErrFingerprintNotFound):
		writeJSONError(w, err.Error(), http.StatusNotFound)
	default:
		slog.Error("discovery: fingerprint "+what+" failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't "+what+" the icon fingerprint", err), http.StatusInternalServerError)
	}
}

func (r *Router) handleListFingerprints(w http.ResponseWriter) {
	list, err := r.discoveryStore.ListFingerprints()
	if err != nil {
		slog.Error("discovery: fingerprint list failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't load the icon fingerprints", err), http.StatusInternalServerError)
		return
	}
	if list == nil {
		list = []discovery.Fingerprint{}
	}
	cats, err := r.discoveryCategoryList()
	if err != nil {
		slog.Error("discovery: category list failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't load the discovery categories", err), http.StatusInternalServerError)
		return
	}
	for i := range list {
		_, list[i].CategoryNote = discovery.ResolveCategory(list[i].Category, cats)
	}
	writeJSON(w, map[string]any{"fingerprints": list, "limit": discovery.MaxFingerprints})
}

func (r *Router) handleAddFingerprint(w http.ResponseWriter, req *http.Request) {
	var b fingerprintBody
	if err := decodeJSONBody(req, &b); err != nil {
		writeDevRefusal(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if b.Hash == nil {
		writeJSONError(w, "Get the site's icon first: enter the site's address and click Get icon.", http.StatusBadRequest)
		return
	}
	f := discovery.Fingerprint{Hash: *b.Hash, Name: str(b.Name), Category: str(b.Category), Icon: fingerprintIcon(str(b.Icon)), Hint: str(b.Hint), Source: str(b.Source), SiteIcon: str(b.SiteIcon)}
	if err := r.discoveryStore.AddFingerprint(f, r.discoveryOrch.Registry().FaviconClaimant()); err != nil {
		writeFingerprintErr(w, "add", err)
		return
	}
	got, ok, err := r.discoveryStore.LookupFingerprint(f.Hash)
	if err != nil || !ok {
		// Stored, but the read-back failed: say so rather than pretend.
		if err != nil {
			logRaw("discovery: fingerprint read-back failed", err)
		}
		writeJSONError(w, "The icon fingerprint was saved, but HOPS couldn't read it back. Reload the page to check it.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSONBody(w, got)
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (r *Router) handleGetFingerprint(w http.ResponseWriter, h int32) {
	f, ok, err := r.discoveryStore.LookupFingerprint(h)
	if err != nil {
		slog.Error("discovery: fingerprint lookup failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't look up the icon fingerprint", err), http.StatusInternalServerError)
		return
	}
	if ok {
		writeJSON(w, f)
		return
	}
	if id, name := r.discoveryOrch.Registry().FaviconClaimantDetector(h); id != "" {
		writeJSON(w, map[string]any{"source": "detector", "name": name, "detectorId": id, "hash": h})
		return
	}
	writeJSONError(w, "No fingerprint or detector recognises that site icon", http.StatusNotFound)
}

func (r *Router) handleUpdateFingerprint(w http.ResponseWriter, req *http.Request, h int32) {
	var b fingerprintBody
	if err := decodeJSONBody(req, &b); err != nil {
		writeDevRefusal(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	// Overlay the sent fields on the current row. When there is no row
	// (unknown, or a switched-off built-in) the store itself answers 404/403.
	cur, found, err := r.discoveryStore.LookupFingerprint(h)
	if err != nil {
		writeFingerprintErr(w, "read", err)
		return
	}
	if !found {
		// Placeholders so only the store's built-in / not-found answer
		// can come back (no row exists to write to).
		cur = discovery.Fingerprint{Name: "-", Category: discovery.CategoryOther}
	}
	cur.Hash = h
	if b.Name != nil {
		cur.Name = *b.Name
	}
	if b.Category != nil {
		cur.Category = *b.Category
	}
	if b.Icon != nil {
		cur.Icon = fingerprintIcon(*b.Icon)
	}
	if b.Hint != nil {
		cur.Hint = *b.Hint
	}
	if err := r.discoveryStore.UpdateFingerprint(cur); err != nil {
		if b.Icon == nil && found && cur.Icon != "" && isValidationErr(err) && strings.Contains(err.Error(), discovery.UnknownIconWords) {
			slog.Warn("fingerprint: its stored icon is no longer known", "component", "discovery", "icon", cur.Icon, "error", err)
			writeJSONError(w, "This fingerprint's icon ("+cur.Icon+") no longer exists. Choose another icon, or No icon, and save.", http.StatusBadRequest)
			return
		}
		writeFingerprintErr(w, "update", err)
		return
	}
	got, ok, err := r.discoveryStore.LookupFingerprint(h)
	if err != nil || !ok {
		if err != nil {
			logRaw("discovery: fingerprint read-back failed", err)
		}
		writeJSONError(w, "The icon fingerprint was saved, but HOPS couldn't read it back. Reload the page to check it.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, got)
}

func (r *Router) handleDeleteFingerprint(w http.ResponseWriter, h int32) {
	if err := r.discoveryStore.DeleteFingerprint(h); err != nil {
		writeFingerprintErr(w, "delete", err)
		return
	}
	writeJSONSuccess(w)
}

func (r *Router) handleSwitchBuiltin(w http.ResponseWriter, req *http.Request, h int32) {
	var b struct {
		Off *bool `json:"off"`
	}
	if err := decodeJSONBody(req, &b); err != nil || b.Off == nil {
		writeJSONError(w, `Body must be {"off": true|false}`, http.StatusBadRequest)
		return
	}
	if err := r.discoveryStore.SetBuiltinOff(h, *b.Off); err != nil {
		writeFingerprintErr(w, "switch", err)
		return
	}
	writeJSONSuccess(w)
}

var (
	iconifyName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*:[a-z0-9]+(-[a-z0-9]+)*$`)

	packagedIconsOnce sync.Once
	packagedIconSet   map[string]bool
	packagedIconErr   error
)

// packagedIconKnown reports whether slug is an embedded Dashboard Icons SVG.
// The embed is read once; a read failure is an error (a broken build), never a
// quiet "unknown icon".
func packagedIconKnown(slug string) (bool, error) {
	packagedIconsOnce.Do(func() {
		names, err := shippedDashboardIcons()
		packagedIconErr = err
		packagedIconSet = make(map[string]bool, len(names))
		for _, n := range names {
			packagedIconSet[n] = true
		}
	})
	if packagedIconErr != nil {
		return false, fmt.Errorf("read the packaged icons: %w", packagedIconErr)
	}
	return packagedIconSet[slug], nil
}

// fingerprintIcon is how a fingerprint's icon is stored (discovery.NormaliseIcon).
func fingerprintIcon(icon string) string { return discovery.NormaliseIcon(icon) }

// iconExistsLookup is the Store's icon check (fingerprints, and detectors
// through detectorIconProblem): an icon is valid only when a tile made from it
// draws (discovery.RouteTileIcon). That is an Iconify "prefix:name", a
// packaged Dashboard Icons slug, a packaged Dashboard Icons picture
// (/api/icons/dashboard/<slug>.svg), or a picture of the icon library
// (/icons/…, with its row). A bare icon id is refused: it would be routed as a
// Dashboard Icons slug and draw nothing. A lookup that fails (the database, the
// packaged icons or the icon names list can't be read) is an error, wrapped in
// discovery.ErrIconCheck: the caller answers 500 "Couldn't check the icon",
// never "that icon can't be used" (Task 82 fix round 1, no silent failures).
func (r *Router) iconExistsLookup(id string) (bool, error) {
	ok, err := r.iconExistsCheck(id)
	if err != nil {
		slog.Error("icons: icon existence check failed", "component", "icons", "icon", id, "error", err)
		return false, fmt.Errorf("%w: %w", discovery.ErrIconCheck, err)
	}
	return ok, nil
}

// iconLookupQuery is the icon library lookup by picture address (a var so a test can break it).
var iconLookupQuery = `SELECT COUNT(*) FROM icons WHERE image_url = ?`

func (r *Router) iconExistsCheck(id string) (bool, error) {
	if strings.HasPrefix(id, "/") {
		if !discovery.IsServedIconPath(id) {
			return false, nil
		}
		if slug, ok := strings.CutPrefix(id, "/api/icons/dashboard/"); ok {
			slug, svg := strings.CutSuffix(slug, ".svg")
			if !svg {
				return false, nil
			}
			return packagedIconKnown(slug)
		}
		var n int
		if err := r.db.QueryRow(iconLookupQuery, id).Scan(&n); err != nil {
			return false, fmt.Errorf("read the icon library: %w", err)
		}
		return n > 0, nil
	}
	id = strings.ToLower(id)
	if iconifyName.MatchString(id) {
		return iconifyNameKnown(id)
	}
	return packagedIconKnown(id)
}

// iconifyNameKnown: a well-formed Iconify name that is short enough to store (the icon library's
// limits: a prefix of at most 50 characters, a name of at most 100) and, in a collection HOPS bundles
// (mdi, simple-icons), a real icon: "mdi:nope" would draw nothing (Task 80 fix round 1, C5). A name of
// another collection can't be checked here (HOPS has no list of it) and is accepted; it shows online.
// The embedded list failing to read is a broken build: an error, never a quiet refusal.
func iconifyNameKnown(id string) (bool, error) {
	prefix, name, _ := strings.Cut(id, ":")
	if len(prefix) > 50 || len(name) > 100 {
		return false, nil
	}
	if !iconnames.Checked(id) {
		return true, nil
	}
	ok, err := iconnames.Known(id)
	if err != nil {
		return false, fmt.Errorf("read the icon names list: %w", err)
	}
	return ok, nil
}

// writeIconCheckFailure: the icon couldn't be checked (a server problem, not a bad icon).
func writeIconCheckFailure(w http.ResponseWriter, err error) {
	writePlainError(w, http.StatusInternalServerError, "Couldn't check the icon", err)
}

// handleImportFingerprints imports a CSV (one file, 1 MB). A whole-file
// refusal imports nothing and says why; otherwise the 200 report accounts for
// every data line.
func (r *Router) handleImportFingerprints(w http.ResponseWriter, req *http.Request) {
	tooBig := fmt.Sprintf("The file is larger than the %d MB limit; nothing was imported.", discovery.MaxImportBytes>>20)
	if req.ContentLength > discovery.MaxImportBytes+multipartOverhead {
		writeJSONError(w, tooBig, http.StatusRequestEntityTooLarge)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, discovery.MaxImportBytes+multipartOverhead)
	if err := req.ParseMultipartForm(uploadMaxMemory); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, tooBig, http.StatusRequestEntityTooLarge)
			return
		}
		writeJSONError(w, "HOPS couldn't read the upload. Try again.", http.StatusBadRequest)
		return
	}
	if n := countFileParts(req.MultipartForm); n > 1 {
		writeJSONError(w, fmt.Sprintf("Send one file at a time: this request had %d files, so none of them was used.", n), http.StatusBadRequest)
		return
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		writeJSONError(w, "Choose a file first.", http.StatusBadRequest)
		return
	}
	defer file.Close()
	if header.Size > discovery.MaxImportBytes {
		writeJSONError(w, tooBig, http.StatusRequestEntityTooLarge)
		return
	}
	importCSV := r.discoveryStore.ImportFingerprintsCSV
	// Only "1" asks for the dry run. Any other value is refused before anything is imported, so a client that
	// meant a preview (?preview=true) never gets a real import instead.
	previewVals, previewAsked := req.URL.Query()["preview"]
	if previewAsked && (len(previewVals) != 1 || previewVals[0] != "1") {
		writeJSONError(w, `Use preview=1 to see what an import would do; nothing was imported.`, http.StatusBadRequest)
		return
	}
	if previewAsked {
		importCSV = r.discoveryStore.PreviewFingerprintsCSV
	}
	rep, err := importCSV(file, r.discoveryOrch.Registry().FaviconClaimant(), r.iconExistsLookup)
	if err != nil {
		var fe *discovery.ImportFileError
		if errors.As(err, &fe) {
			code := http.StatusBadRequest
			if fe.TooLarge {
				code = http.StatusRequestEntityTooLarge
			}
			writeJSONError(w, fe.Reason, code)
			return
		}
		slog.Error("discovery: fingerprint import failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't import the icon fingerprints", err), http.StatusInternalServerError)
		return
	}
	if rep.Lines == nil {
		rep.Lines = []discovery.ImportLine{}
	}
	writeJSON(w, map[string]any{
		"added": rep.Added, "skipped": rep.Skipped, "refused": rep.Refused,
		"blankLines": rep.BlankLines, "storeErrors": rep.StoreErrors, "filedUnderOther": rep.FiledUnderOther,
		"lines": rep.Lines, "summary": rep.Summary(),
	})
}

// handleExportFingerprints streams the admin entries as CSV. Buffered first so
// a read failure is a clean 500 and never a truncated 200 file.
func (r *Router) handleExportFingerprints(w http.ResponseWriter) {
	var buf bytes.Buffer
	if err := r.discoveryStore.ExportFingerprintsCSV(&buf); err != nil {
		slog.Error("discovery: fingerprint export failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't export the icon fingerprints", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="hops-icon-fingerprints.csv"`)
	if _, err := w.Write(buf.Bytes()); err != nil {
		slog.Warn("discovery: fingerprint export write failed", "component", "discovery", "error", err)
	}
}
