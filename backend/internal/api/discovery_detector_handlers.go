package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// API for admin-defined detectors (Phase 4 of network discovery).
//
//   GET    /api/discovery/detectors                  list all detectors (bundled + user)
//   POST   /api/discovery/detectors                  create a new user detector
//   GET    /api/discovery/detectors/{id}             read one detector
//   PATCH  /api/discovery/detectors/{id}             update one user detector
//   DELETE /api/discovery/detectors/{id}             delete one user detector
//   POST   /api/discovery/detectors/{id}/keep        keep my customised copy of a changed built-in
//
// Bundled detector IDs (core/*) are read-only — PATCH/DELETE
// against them returns 403.
//
// All endpoints require auth + CSRF (mutations) via r.protected.

// detectorWire is the JSON shape used on the wire for both responses and
// create/update bodies. `source` is server-derived and distinguishes
// bundled vs user-defined. `overridden` is true when a bundled detector
// has a saved override (so the row's fields reflect the override, not
// the original bundled definition).
type detectorWire struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Category string `json:"category"`
	// CategoryNote: the category no longer exists (it shows as Other); set on lists only.
	CategoryNote  string   `json:"categoryNote,omitempty"`
	Description   string   `json:"description"`
	Ports         []int    `json:"ports"`
	Paths         []string `json:"paths"`
	URLPath       string   `json:"urlPath"`
	BodyContains  []string `json:"bodyContains"`
	TitleContains []string `json:"titleContains"`
	HeaderKeys    []string `json:"headerKeys"`
	Confidence    string   `json:"confidence"`
	// NothingToMatch: a stored detector with no rule left to match a site by
	// (its only rule was its favicon hashes, no longer used since 3.2); a
	// scan skips it with a warning. Set by the server, ignored on save.
	NothingToMatch bool `json:"nothingToMatch"`
	// AnyPort: the built-in also recognises its app on any other open web
	// port, by a mark only that app's own page has; a customised copy keeps
	// it. Set by the server, ignored on save (Task 110).
	AnyPort bool `json:"anyPort"`

	BodyPatterns   []string `json:"bodyPatterns"`
	TitlePatterns  []string `json:"titlePatterns"`
	HeaderPatterns []string `json:"headerPatterns"`
	CertNames      []string `json:"certNames"`
	CertPatterns   []string `json:"certPatterns"`

	Enabled    bool   `json:"enabled"`
	Source     string `json:"source"`     // "bundled" | "user"
	Overridden bool   `json:"overridden"` // bundled-only: true when an override exists
	// UpdatedSinceCustomised is true only for a bundled detector with an
	// override whose built-in changed after it was customised. Builtin
	// then (and for any override) carries the current built-in
	// definition, for the Compare view.
	UpdatedSinceCustomised bool          `json:"updatedSinceCustomised"`
	Builtin                *detectorWire `json:"builtin,omitempty"`
	CreatedAt              string        `json:"createdAt,omitempty"`
	UpdatedAt              string        `json:"updatedAt,omitempty"`
}

// handleDiscoveryDetectorsCollection routes /api/discovery/detectors.
func (r *Router) handleDiscoveryDetectorsCollection(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListDetectors(w, req)
	case http.MethodPost:
		r.handleCreateDetector(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleDiscoveryDetectorsItem routes /api/discovery/detectors/{id}
// and the special path /api/discovery/detectors/reset-bundled (bulk
// reset of all overrides — sentinel before generic ID handling).
func (r *Router) handleDiscoveryDetectorsItem(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, "/api/discovery/detectors/")
	if rest == "" {
		writeDevRefusal(w, "Detector ID required", http.StatusBadRequest)
		return
	}

	// Bulk reset is keyed on a sentinel path. Lives under the same
	// prefix to keep all detector routes in one place.
	if rest == "reset-bundled" {
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleResetAllOverrides(w, req)
		return
	}

	// POST {id}/keep: acknowledge a changed built-in, keep my version.
	if idPart, ok := strings.CutSuffix(rest, "/keep"); ok {
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleKeepOverride(w, req, idPart)
		return
	}

	// The bundled core/foo and user/bar IDs both have one slash. The
	// trailing-slash route /api/discovery/detectors/ catches them all.
	id := rest
	switch req.Method {
	case http.MethodGet:
		r.handleGetDetector(w, req, id)
	case http.MethodPatch:
		r.handleUpdateDetector(w, req, id)
	case http.MethodDelete:
		r.handleDeleteDetector(w, req, id)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleListDetectors: GET /api/discovery/detectors
// Returns bundled + user detectors, ordered bundled-first then by name.
// Lets the frontend's filter UI show "all/bundled/user" without two
// round-trips.
// loggedDetectorProblems holds the unreadable detectors already logged (id and raw reason).
var loggedDetectorProblems sync.Map

// unreadableDetectorText is why a saved detector is listed as unreadable, in plain words.
const unreadableDetectorText = "Its saved settings are damaged, so HOPS can't read them. The technical details are in Settings › Logs."

func (r *Router) handleListDetectors(w http.ResponseWriter, _ *http.Request) {
	stored, problems, err := r.discoveryStore.ListDetectors()
	if err != nil {
		slog.Error("discovery: failed to list user detectors",
			"component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the detectors", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// Split stored rows into overrides (keyed by bundled ID) and
	// user customs. Overrides shadow the bundled definition in the
	// wire response — admin sees their edited values, not the
	// original bundled fields.
	overrides := make(map[string]*discovery.UserDetector, len(stored))
	customs := make([]*discovery.UserDetector, 0, len(stored))
	for _, u := range stored {
		if strings.HasPrefix(u.ID, "user/") {
			customs = append(customs, u)
		} else {
			overrides[u.ID] = u
		}
	}

	out := make([]detectorWire, 0)
	for _, d := range r.discoveryOrch.Registry().BundledSpecific() {
		dw := wireFromBundled(d)
		if dw == nil {
			continue
		}
		if ov, ok := overrides[d.ID()]; ok {
			// Override exists — replace fields with override values
			// but keep source=bundled and set overridden=true so the
			// UI can show a "modified" badge and Reset button.
			merged := wireFromUser(ov)
			merged.Source = "bundled"
			merged.Overridden = true
			merged.UpdatedSinceCustomised = discovery.OverrideStale(d, ov)
			merged.Builtin = dw
			out = append(out, merged)
		} else {
			out = append(out, *dw)
		}
	}
	for _, u := range customs {
		out = append(out, wireFromUser(u))
	}
	// problems lists stored rows that could not be read, so the UI can
	// show them (they can still be deleted by id).
	if problems == nil {
		problems = []discovery.DetectorProblem{}
	}
	// Each reason reaches the page in plain words; the raw error goes to the log (plain-words audit 3
	// PW3-29), where the page's words point.
	for i := range problems {
		// Logged once per detector and reason while HOPS runs, not on every visit (fix round 1, M6).
		if _, seen := loggedDetectorProblems.LoadOrStore(problems[i].ID+"\x00"+problems[i].Reason, true); !seen {
			slog.Error("discovery: a saved detector can't be read", "component", "discovery", "id", problems[i].ID, "error", problems[i].Reason)
		}
		problems[i].Reason = unreadableDetectorText
	}
	cats, err := r.discoveryCategoryList()
	if err != nil {
		slog.Error("discovery: category list failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the discovery categories", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	for i := range out {
		_, out[i].CategoryNote = discovery.ResolveCategory(out[i].Category, cats)
	}
	writeJSON(w, map[string]interface{}{"detectors": out, "problems": problems})
}

// handleGetDetector: GET /api/discovery/detectors/{id}
func (r *Router) handleGetDetector(w http.ResponseWriter, _ *http.Request, id string) {
	if strings.HasPrefix(id, "user/") {
		u, err := r.discoveryStore.GetDetector(id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
				return
			}
			slog.Error("discovery: failed to get user detector",
				"component", "discovery", "id", id, "error", err)
			writeJSONError(w, plainFailure("Couldn't load the detector", err), http.StatusInternalServerError)
			return
		}
		writeJSON(w, wireFromUser(u))
		return
	}
	// Bundled lookup.
	for _, d := range r.discoveryOrch.Registry().BundledSpecific() {
		if d.ID() == id {
			if dw := wireFromBundled(d); dw != nil {
				writeJSON(w, *dw)
				return
			}
		}
	}
	writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
}

// detectorIconProblem: why a detector can't have this icon, or "" when it
// can. The icon is what the icon editor gives (an Iconify name, or a picture
// HOPS serves: one of the icon library's or a packaged Dashboard Icons
// picture), a packaged slug (a built-in detector's own), or none, checked by
// iconExistsLookup, so a tile made from a scan result
// gets an icon that draws (discovery.RouteTileIcon). The icon is normalised in
// place (discovery.NormaliseIcon). stored is the icon the detector has now
// ("" for a new one): when that one is no longer usable, the words name it.
// A check that failed is the error (a 500 through writeIconCheckFailure), never a problem with the icon.
func (r *Router) detectorIconProblem(icon *string, stored string) (string, error) {
	*icon = discovery.NormaliseIcon(*icon)
	if *icon == "" {
		return "", nil
	}
	ok, err := r.iconExistsLookup(*icon)
	if err != nil {
		return "", err
	}
	if ok {
		return "", nil
	}
	if stored != "" && discovery.NormaliseIcon(stored) == *icon {
		return "This detector's icon (" + shownIconName(*icon) + ") no longer exists. Choose another icon with Edit icon beside Icon, or No icon, and save.", nil
	}
	if otherIconSet(*icon) {
		return "That icon (" + shownIconName(*icon) + ") can't be used for a detector: " + iconSetsWords + ". Choose one with Edit icon beside Icon.", nil
	}
	return "That icon (" + shownIconName(*icon) + ") can't be used for a detector: use an icon name such as mdi:server, or choose one with Edit icon beside Icon.", nil
}

// handleCreateDetector: POST /api/discovery/detectors
// Body is a detectorWire-like payload; server generates ID from name.
func (r *Router) handleCreateDetector(w http.ResponseWriter, req *http.Request) {
	var body detectorWire
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeJSONError(w, "Give the detector a name.", http.StatusBadRequest)
		return
	}
	if p, err := r.detectorIconProblem(&body.Icon, ""); err != nil {
		writeIconCheckFailure(w, err)
		return
	} else if p != "" {
		writeJSONError(w, p, http.StatusBadRequest)
		return
	}
	id, err := r.uniqueUserDetectorID(body.Name)
	if err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Audit trail: capture creator user ID best-effort.
	createdBy := 0
	if sid := extractSessionID(req); sid != "" {
		if uid, err := r.authService.ValidateSession(sid); err == nil {
			createdBy = uid
		}
	}
	d := userDetectorFromWire(id, body)
	d.CreatedBy = createdBy
	if err := r.discoveryStore.CreateDetector(d); err != nil {
		// Validation errors get 400; storage errors get 500.
		if isValidationErr(err) {
			writeJSONError(w, err.Error(), http.StatusBadRequest)
			return
		}
		slog.Error("discovery: failed to create user detector",
			"component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't create the detector", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}
	created, err := r.discoveryStore.GetDetector(id)
	if err != nil {
		// Insert worked but read-back failed — fall back to the in-memory
		// view so the API still returns something useful.
		writeJSON(w, wireFromUser(d))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(wireFromUser(created)); err != nil {
		slog.Error("discovery: failed to encode detector response", "error", err)
	}
}

// handleUpdateDetector: PATCH /api/discovery/detectors/{id}
//
// Behaviour by ID namespace:
//   - `user/*` — edit an existing user detector. 404 if not found.
//   - `core/*` (or other bundled prefix) — UPSERT an override:
//   - If a row exists for this ID → updates it (edit existing override).
//   - If no row exists → creates a new override row (first customize).
//     The ID must match a real bundled detector; otherwise 404.
func (r *Router) handleUpdateDetector(w http.ResponseWriter, req *http.Request, id string) {
	var body detectorWire
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeJSONError(w, "Give the detector a name.", http.StatusBadRequest)
		return
	}

	isOverride := !strings.HasPrefix(id, "user/")
	if isOverride && !r.isBundledDetectorID(id) {
		writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
		return
	}

	// Audit trail for first-time-customize: capture creator user ID.
	createdBy := 0
	if sid := extractSessionID(req); sid != "" {
		if uid, err := r.authService.ValidateSession(sid); err == nil {
			createdBy = uid
		}
	}

	existing, err := r.discoveryStore.GetDetector(id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.Error("discovery: failed to load detector for update",
			"component", "discovery", "id", id, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't load the detector", err, "Reload the page; if it keeps happening, see Settings › Logs."), http.StatusInternalServerError)
		return
	}
	// The icon, checked once the detector it replaces is known (its own icon, if no longer
	// usable, is named; a built-in's override starts from the built-in's icon).
	stored := ""
	if existing != nil {
		stored = existing.Icon
	} else if b := r.bundledDetector(id); b != nil {
		if v := discovery.DetectorWireView(b); v != nil {
			stored = v.Icon
		}
	}
	if p, err := r.detectorIconProblem(&body.Icon, stored); err != nil {
		writeIconCheckFailure(w, err)
		return
	} else if p != "" {
		writeJSONError(w, p, http.StatusBadRequest)
		return
	}

	d := userDetectorFromWire(id, body)
	if existing != nil {
		// Update path.
		wasStale := isOverride && discovery.OverrideStale(r.bundledDetector(id), existing)
		d.CreatedAt = existing.CreatedAt
		d.CreatedBy = existing.CreatedBy
		if err := r.discoveryStore.UpdateDetector(d); err != nil {
			if isValidationErr(err) {
				writeJSONError(w, err.Error(), http.StatusBadRequest)
				return
			}
			slog.Error("discovery: failed to update detector",
				"component", "discovery", "id", id, "error", err)
			writeJSONError(w, plainFailureNext("Couldn't save the detector", err, "See Settings › Logs."), http.StatusInternalServerError)
			return
		}
		if isOverride && !wasStale {
			// An override that was current stays current. A stale one
			// stays flagged until Keep mine or Reset: editing an
			// unrelated field is not a review of the changed built-in.
			if err := r.discoveryStore.SetBaseHash(id, discovery.BundledHash(r.bundledDetector(id))); err != nil {
				slog.Error("discovery: saved override but could not record its base",
					"component", "discovery", "id", id, "error", err)
				writeJSONError(w, plainFailureNext("Saved, but HOPS couldn't note which built-in version your copy is based on, so it will still say the built-in was updated", err, "See Settings › Logs."), http.StatusInternalServerError)
				return
			}
		}
	} else {
		// Create path — only reachable for first-time bundled override
		// (regular user/ edits 404 above because they must already exist).
		if !isOverride {
			writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		d.CreatedBy = createdBy
		d.BaseHash = discovery.BundledHash(r.bundledDetector(id))
		if err := r.discoveryStore.CreateDetector(d); err != nil {
			if isValidationErr(err) {
				writeJSONError(w, err.Error(), http.StatusBadRequest)
				return
			}
			slog.Error("discovery: failed to create override",
				"component", "discovery", "id", id, "error", err)
			writeJSONError(w, plainFailureNext("Couldn't save your changes to the built-in detector", err, "See Settings › Logs."), http.StatusInternalServerError)
			return
		}
	}

	updated, _ := r.discoveryStore.GetDetector(id)
	if updated != nil {
		writeJSON(w, wireFromUser(updated))
		return
	}
	writeJSON(w, wireFromUser(d))
}

// isBundledDetectorID returns true if id matches one of the
// compiled-in bundled detector IDs. Used to gate override creation —
// you can't make up arbitrary "core/" IDs.
func (r *Router) isBundledDetectorID(id string) bool {
	return r.bundledDetector(id) != nil
}

// bundledDetector returns the compiled-in detector with this id, or nil.
func (r *Router) bundledDetector(id string) discovery.Detector {
	for _, d := range r.discoveryOrch.Registry().BundledSpecific() {
		if d.ID() == id {
			return d
		}
	}
	return nil
}

// handleKeepOverride: POST /api/discovery/detectors/{id}/keep
// The admin has seen that the built-in changed and chooses to keep
// their customised copy: record the current built-in hash so the
// "updated in this version" flag clears. The fields are untouched.
func (r *Router) handleKeepOverride(w http.ResponseWriter, _ *http.Request, id string) {
	b := r.bundledDetector(id)
	if b == nil {
		writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
		return
	}
	if err := r.discoveryStore.SetBaseHash(id, discovery.BundledHash(b)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "This detector has no changes of yours to keep. Reload the page.", http.StatusNotFound)
			return
		}
		slog.Error("discovery: failed to keep override",
			"component", "discovery", "id", id, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't keep your version", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}
	ov, err := r.discoveryStore.GetDetector(id)
	if err != nil {
		slog.Error("discovery: failed to read override after keep",
			"component", "discovery", "id", id, "error", err)
		writeJSONError(w, "Kept, but HOPS couldn't read the detector back. Reload the page.", http.StatusInternalServerError)
		return
	}
	merged := wireFromUser(ov)
	merged.Source = "bundled"
	merged.Overridden = true
	merged.UpdatedSinceCustomised = discovery.OverrideStale(b, ov)
	merged.Builtin = wireFromBundled(b)
	writeJSON(w, merged)
}

// handleDeleteDetector: DELETE /api/discovery/detectors/{id}
//
// For `user/*` IDs this removes the custom detector. For bundled-prefix
// IDs it removes the override row (i.e. "reset to bundled"). In either
// case, 404 if no row exists with that ID.
func (r *Router) handleDeleteDetector(w http.ResponseWriter, _ *http.Request, id string) {
	if err := r.discoveryStore.DeleteDetector(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, "That detector is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		slog.Error("discovery: failed to delete detector",
			"component", "discovery", "id", id, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't delete the detector", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleResetAllOverrides: POST /api/discovery/detectors/reset-bundled
// Removes every override row; bundled detectors revert to their
// shipped definitions on the next scan. User-defined `user/*`
// detectors are untouched.
func (r *Router) handleResetAllOverrides(w http.ResponseWriter, _ *http.Request) {
	n, err := r.discoveryStore.ResetAllOverrides()
	if err != nil {
		slog.Error("discovery: failed to reset overrides",
			"component", "discovery", "error", err)
		writeJSONError(w, plainFailureNext("Couldn't reset the detectors to built-in", err, "See Settings › Logs."), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]interface{}{"resetCount": n})
}

// --- helpers --------------------------------------------------------------

func wireFromUser(u *discovery.UserDetector) detectorWire {
	return detectorWire{
		ID:             u.ID,
		Name:           u.Name,
		Icon:           u.Icon,
		Category:       u.Category,
		Description:    u.Description,
		Ports:          nilToEmptyInts(u.Ports),
		Paths:          nilToEmptyStrings(u.Paths),
		URLPath:        u.URLPath,
		BodyContains:   nilToEmptyStrings(u.BodyContains),
		TitleContains:  nilToEmptyStrings(u.TitleContains),
		HeaderKeys:     nilToEmptyStrings(u.HeaderKeys),
		Confidence:     u.Confidence,
		NothingToMatch: discovery.NothingToMatchUser(u),
		AnyPort:        discovery.BundledAnyPort(u.ID),

		BodyPatterns:   nilToEmptyStrings(u.BodyPatterns),
		TitlePatterns:  nilToEmptyStrings(u.TitlePatterns),
		HeaderPatterns: nilToEmptyStrings(u.HeaderPatterns),
		CertNames:      nilToEmptyStrings(u.CertNames),
		CertPatterns:   nilToEmptyStrings(u.CertPatterns),

		Enabled:   u.Enabled,
		Source:    "user",
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

// nil-safe helpers — JSON encoder turns a nil slice into `null`, which
// crashes the frontend's `.length` checks. Always send `[]` instead.
func nilToEmptyStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
func nilToEmptyInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

// wireFromBundled introspects a bundled httpFingerprintDetector via the
// Registry's exposed accessor (BundledSpecific) and serialises the
// fields. Returns nil for detector types whose grammar doesn't fit
// the wire shape (HTTP fallback, etc.) so they don't appear in the
// list — they're not user-editable anyway.
func wireFromBundled(d discovery.Detector) *detectorWire {
	wd := discovery.DetectorWireView(d)
	if wd == nil {
		return nil
	}
	return &detectorWire{
		ID:            wd.ID,
		Name:          wd.Name,
		Icon:          wd.Icon,
		Category:      wd.Category,
		Description:   wd.Description,
		Ports:         wd.Ports,
		Paths:         wd.Paths,
		URLPath:       wd.URLPath,
		BodyContains:  wd.BodyContains,
		TitleContains: wd.TitleContains,
		HeaderKeys:    wd.HeaderKeys,
		Confidence:    wd.Confidence,

		BodyPatterns:   wd.BodyPatterns,
		TitlePatterns:  wd.TitlePatterns,
		HeaderPatterns: wd.HeaderPatterns,
		CertNames:      wd.CertNames,
		CertPatterns:   wd.CertPatterns,
		AnyPort:        len(wd.AnyPortBody) > 0 || len(wd.AnyPortHeaders) > 0,

		Enabled: true, // bundled are always considered enabled
		Source:  "bundled",
	}
}

// userDetectorFromWire converts the wire payload to a UserDetector
// suitable for store CRUD. ID is supplied separately because creation
// derives it server-side from the name.
func userDetectorFromWire(id string, w detectorWire) *discovery.UserDetector {
	conf := w.Confidence
	if conf == "" {
		conf = "medium"
	}
	return &discovery.UserDetector{
		ID:            id,
		Name:          w.Name,
		Icon:          w.Icon,
		Category:      w.Category,
		Description:   w.Description,
		Ports:         w.Ports,
		Paths:         w.Paths,
		URLPath:       w.URLPath,
		BodyContains:  w.BodyContains,
		TitleContains: w.TitleContains,
		HeaderKeys:    w.HeaderKeys,
		Confidence:    conf,

		BodyPatterns:   w.BodyPatterns,
		TitlePatterns:  w.TitlePatterns,
		HeaderPatterns: w.HeaderPatterns,
		CertNames:      w.CertNames,
		CertPatterns:   w.CertPatterns,

		Enabled: w.Enabled,
	}
}

// uniqueUserDetectorID slugifies the name, applies the user/ prefix,
// and appends a suffix if a detector with that ID already exists. We
// don't go higher than -99 — that's a hard error so admins can't blow
// away the system with thousands of "test"-named entries.
func (r *Router) uniqueUserDetectorID(name string) (string, error) {
	base := discovery.SlugifyDetectorName(name)
	id := "user/" + base
	if _, err := r.discoveryStore.GetDetector(id); errors.Is(err, sql.ErrNoRows) {
		return id, nil
	}
	for i := 2; i <= 99; i++ {
		candidate := fmt.Sprintf("user/%s-%d", base, i)
		if _, err := r.discoveryStore.GetDetector(candidate); errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("could not generate a unique ID for name %q — pick a different name", name)
}

// isValidationErr reports whether err is a refused detector (a
// *discovery.ValidationError, possibly wrapped) rather than a storage
// failure. Refusals are 400 with their reason; anything else is a 500.
func isValidationErr(err error) bool {
	var ve *discovery.ValidationError
	return errors.As(err, &ve)
}
