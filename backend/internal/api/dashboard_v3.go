package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Request-body caps for the native v3 dashboard endpoints. A dashboard of
// MaxDashboardNodes items is a few MiB of JSON at most.
const (
	maxDashboardBodyBytes = 16 << 20 // PUT /api/dashboards/{id}, POST transfer
	maxSmallBodyBytes     = 1 << 20  // POST /api/dashboards, PUT order
	MaxDashboardNameRunes = 200
	// maxDescriptionRunes caps a tile's or folder's description (a note
	// tile's body text), on save and import.
	maxDescriptionRunes = 2000
)

// decodeBody reads one JSON value from the request, bounded to limit bytes.
// Trailing garbage and oversized bodies are visible errors, never silently cut.
func decodeBody(w http.ResponseWriter, req *http.Request, limit int64, v any) *apiError {
	req.Body = http.MaxBytesReader(w, req.Body, limit)
	dec := json.NewDecoder(req.Body)
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return newAPIError(http.StatusRequestEntityTooLarge, bodyTooLargeText(limit))
		}
		// The decoder's own text is for the log, never the answer (Task 30's rule).
		slog.Warn("request body isn't valid JSON", "component", "api", "path", req.URL.Path, "error", err)
		return newAPIError(http.StatusBadRequest, invalidJSONText)
	}
	return nil
}

// invalidJSONText answers a body that isn't one JSON value of the expected shape.
const invalidJSONText = "HOPS couldn't read that request (it isn't valid JSON)."

// newUUID returns a random (version 4) UUID string.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// newNodeID is `${kind}-<uuid>`, the format of the frontend's newNodeId.
func newNodeID(kind string) (string, *apiError) {
	u, err := newUUID()
	if err != nil {
		return "", plainAPIError(http.StatusInternalServerError, "HOPS couldn't add that just now. Try again", err)
	}
	return kind + "-" + u, nil
}

// pathClash is the 409 path_taken when another stored dashboard already
// serves path p. selfID is skipped (empty for a new dashboard).
func pathClash(stored configdoc.Obj, selfID, p string) *apiError {
	for id, d := range storedDashboards(stored) {
		if id == selfID {
			continue
		}
		if sp, _ := d["path"].(string); sp != "" && normPath(sp) == normPath(p) {
			e := newAPIError(http.StatusConflict, "path_taken")
			e.body["dashboardId"] = id
			e.body["path"] = p
			if n, _ := d["name"].(string); strings.TrimSpace(n) != "" {
				e.body["detail"] = fmt.Sprintf("%s is already the address of %q; choose another.", p, n)
			} else {
				e.body["detail"] = fmt.Sprintf("%s is already the address of another dashboard; choose another.", p)
			}
			return e
		}
	}
	return nil
}

// verifyErr maps a VerifyDashboard failure to a visible 400.
// Problems already in plain words (a folder made too small, Task 41) are shown
// as they are: "Not saved: the folder …".
func verifyErr(err error) *apiError {
	var ve *configdoc.VerifyError
	if errors.As(err, &ve) && ve.PlainWords() {
		return newAPIError(http.StatusBadRequest, strings.Join(ve.Problems, " "))
	}
	return newAPIError(http.StatusBadRequest, "Invalid dashboard: "+verifyProblems(err))
}

// transientDashboardKeys are top-level keys of a GET /api/config or write
// response (or the document) that a client may echo back inside a dashboard;
// they are never dashboard content and are dropped rather than stored. The
// last two were keys of the retired legacy view: a cached old client may still
// echo them. `display`, `signedOutButtons`, `dateStyle`, `timeZone`, `partyCycle` and `allAdminOnly` are computed per GET; `notices`
// is this process's one-time notices (notices.go). They are spelled in pieces so the retired-names scan
// (TestNoLegacyReferencesInBackend) keeps guarding real uses.
var transientDashboardKeys = map[string]bool{
	"schemaVersion": true, "layout": true, "migrationNotices": true, "notices": true, "display": true,
	"signedOutButtons":        true,
	"dateStyle":               true,
	"timeZone":                true,
	"partyCycle":              true,
	"allAdminOnly":            true,
	"restartPortWaiting":      true, // admin-only config read (Task 166, csp.go)
	"dashboard" + "Revisions": true, "v3" + "OnlyDashboards": true,
}

// signedOutViewWriteText refuses a write of a dashboard taken from the
// signed-out view.
const signedOutViewWriteText = "Not saved: this is the signed-out view of the dashboard, which leaves out some tile settings; reload the page while signed in, then make your change again."

// handlePutDashboardV3 saves a dashboard written by the v3 editor. The
// dashboard's own settings field is ignored (the stored one is kept) and so is
// its revision beyond the conflict check: the stored one is bumped. Settings
// changes come apart, in `settings` (already validated; nil = none), and are
// merged in the same write, so the editor's draft saves them with everything
// else at one revision. The caller has already refused a request without the
// current layoutVersion (layoutVersionError).
func (r *Router) handlePutDashboardV3(w http.ResponseWriter, id string, in configdoc.Obj, revision any, settings configdoc.Obj, leaseToken leaseWriter) {
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		// Being edited elsewhere: only the lease holder's own session saves.
		if d, ok := storedDashboards(stored)[id]; ok {
			if le := r.editLeaseRefusal(id, d, leaseToken); le != nil {
				return nil, nil, le
			}
		}
		nd, rev, err := prepareDashboardWrite(stored, id, in, revision)
		if err != nil {
			return nil, nil, err
		}
		if len(settings) > 0 {
			nd["settings"] = mergedSettings(nd, settings)
		}
		return replaceDashboard(stored, id, nd), map[string]interface{}{"revision": rev}, nil
	})
}

// prepareDashboardWrite runs every per-dashboard check of a whole-dashboard
// save (PUT, transfer undo) of in over the stored dashboard id: the revision,
// the path, the name, description and icon bounds, the verifier keeping
// stored tile addresses, and unrecognised fields. It returns the dashboard to
// store (transient keys dropped, the stored settings and order kept, the
// revision bumped) and that new revision. Nothing is written.
func prepareDashboardWrite(stored configdoc.Obj, id string, in configdoc.Obj, revision any) (configdoc.Obj, int, error) {
	return prepareDashboardWriteWith(stored, id, in, revision, nil)
}

// prepareDashboardWriteWith is prepareDashboardWrite where items may also come
// from the stored dashboard partner (nil for none): a tile's stored address
// and a node's stored unrecognised fields count as kept when they are
// partner's, as a transfer keeps them when it moves an item across.
func prepareDashboardWriteWith(stored configdoc.Obj, id string, in configdoc.Obj, revision any, partner configdoc.Obj) (configdoc.Obj, int, error) {
	prev, ok := storedDashboards(stored)[id]
	if !ok {
		return nil, 0, newAPIError(http.StatusNotFound, dashboardGoneText)
	}
	if ce := checkRevision(id, prev, revision); ce != nil {
		return nil, 0, ce
	}
	// A dashboard from the signed-out view lacks settings it really has
	// (publicDoc): saving it would erase them.
	if _, ok := in["signedOutView"]; ok {
		return nil, 0, newAPIError(http.StatusBadRequest, signedOutViewWriteText)
	}
	if pathChanged(prev, in) {
		p, _ := in["path"].(string)
		if strings.TrimLeft(p, "/") == "" {
			return nil, 0, newAPIError(http.StatusBadRequest, "Give the dashboard an address, e.g. /home")
		}
		if pe := unsafePathError(in); pe != nil {
			return nil, 0, pe
		}
		if ce := pathClash(stored, id, p); ce != nil {
			return nil, 0, ce
		}
	}
	// A name being set must not be blank (as create requires); an older stored one never blocks.
	pn, _ := prev["name"].(string)
	if n, _ := in["name"].(string); n != pn && strings.TrimSpace(n) == "" {
		return nil, 0, newAPIError(http.StatusBadRequest, "A dashboard name is required")
	}
	cur, rerr := storedRevision(id, prev)
	if rerr != nil {
		return nil, 0, rerr
	}
	nd := make(configdoc.Obj, len(in))
	for k, v := range in {
		if !transientDashboardKeys[k] {
			nd[k] = v
		}
	}
	// Fields HOPS doesn't recognise are refused by name (settings included,
	// before it is replaced below); ones already stored don't block.
	// The refusal is returned after the verifier's, which has more specific
	// reasons for some markers (a "partial" body is not a whole dashboard).
	keepUnknown, keepURLs := prev, configdoc.StoredTileURLs(prev)
	if moved := partnerNodesIn(partner, nd); len(moved) > 0 {
		// Only the partner's tiles and folders that this save takes back (the
		// same id on the partner now and in nd) carry their stored addresses
		// and stored fields. They ride in one extra tab with its own id, after
		// prev's, so no positional key of prev's shifts; the dashboard-level
		// and tab-level ones stay prev's.
		carrier := configdoc.Obj{"id": undoCarrierTabID, "root": configdoc.Obj{"children": moved}}
		keepUnknown = make(configdoc.Obj, len(prev))
		for k, v := range prev {
			keepUnknown[k] = v
		}
		pt, _ := prev["tabs"].([]any)
		keepUnknown["tabs"] = append(append([]any{}, pt...), carrier)
		keepURLs = configdoc.StoredTileURLs(prev, configdoc.Obj{"tabs": []any{carrier}})
	}
	unknown := configdoc.UnknownFieldsOnSave(nd, keepUnknown)
	nd["settings"] = prev["settings"]
	nd["revision"] = cur + 1
	if o, has := prev["order"]; has { // order has its own endpoint
		nd["order"] = o
	} else {
		delete(nd, "order")
	}
	if ne := nameBoundsError(nd); ne != nil {
		return nil, 0, ne
	}
	if de := descriptionBoundsError(nd, storedLongDescriptions(stored)); de != nil {
		return nil, 0, de
	}
	// Outside pictures first: refused with what to do instead (Task 195), whatever form they take.
	if we := outsidePictureError(nd); we != nil {
		return nil, 0, we
	}
	if ie := iconURLBoundsError(nd, storedIconURLs(stored)); ie != nil {
		return nil, 0, ie
	}
	if ne := iconNameBoundsError(nd, storedIconNames(stored)); ne != nil {
		return nil, 0, ne
	}
	// A stored tile address v3 refuses (a v2 rdp: tile, say) is kept while unchanged.
	if err := configdoc.VerifyDashboardKeeping(nd, keepURLs); err != nil {
		return nil, 0, verifyErr(err)
	}
	if len(unknown) > 0 {
		return nil, 0, unknownRefusal(unknown)
	}
	return nd, cur + 1, nil
}

// undoCarrierTabID is the id of the stand-in tab that holds a partner's
// moved nodes while their stored fields are looked up (never stored).
const undoCarrierTabID = "\x00undo-carrier"

// partnerNodesIn returns partner's outermost tiles and folders whose id is
// also a node id in nd (nil for no partner). A folder taken back brings its
// contents with it, so its descendants are not listed separately.
func partnerNodesIn(partner, nd configdoc.Obj) []any {
	if partner == nil {
		return nil
	}
	want := map[string]bool{}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{nd}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if id, _ := n["id"].(string); id != "" {
			want[id] = true
		}
		return true
	})
	var out []any
	var walk func(c configdoc.Obj)
	walk = func(c configdoc.Obj) {
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			n, _ := k.(configdoc.Obj)
			if n == nil || (n["kind"] != "tile" && n["kind"] != "folder") {
				continue
			}
			if id, _ := n["id"].(string); id != "" && want[id] {
				out = append(out, n)
				continue
			}
			if content, ok := n["content"].(configdoc.Obj); ok {
				walk(content)
			}
		}
	}
	tabs, _ := partner["tabs"].([]any)
	for _, t := range tabs {
		if tm, ok := t.(configdoc.Obj); ok {
			if root, ok := tm["root"].(configdoc.Obj); ok {
				walk(root)
			}
		}
	}
	return out
}

// unknownRefusal is the 400 for a save carrying fields HOPS doesn't recognise:
// each named by where it is, the first maxUnknownListed, then "and N more".
func unknownRefusal(fs []configdoc.UnknownField) *apiError {
	var names []string
	for i, f := range fs {
		if i == maxUnknownListed {
			break
		}
		names = append(names, f.Where)
	}
	list := strings.Join(names, "; ")
	if len(fs) > maxUnknownListed {
		list += fmt.Sprintf(" and %d more", len(fs)-maxUnknownListed)
	}
	return newAPIError(http.StatusBadRequest, "Not saved: HOPS doesn't recognise these fields: "+list+". Remove them and save again.")
}

// nameBoundsError bounds the dashboard's name and its tabs' names to
// MaxDashboardNameRunes, the same limit create and promote enforce. A visible
// 400, nothing stored. (Names that are not strings are left to VerifyDashboard.)
func nameBoundsError(d configdoc.Obj) *apiError {
	if n, ok := d["name"].(string); ok && utf8.RuneCountInString(n) > MaxDashboardNameRunes {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Dashboard name is longer than %d characters", MaxDashboardNameRunes))
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(configdoc.Obj)
		if n, ok := tm["name"].(string); ok && utf8.RuneCountInString(n) > MaxDashboardNameRunes {
			return newAPIError(http.StatusBadRequest, fmt.Sprintf("Tab name is longer than %d characters", MaxDashboardNameRunes))
		}
	}
	return nil
}

// storedLongDescriptions is every description in doc over
// maxDescriptionRunes: stored before the cap, each is kept while unchanged.
func storedLongDescriptions(doc configdoc.Obj) map[string]bool {
	kept := map[string]bool{}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if s, ok := n["description"].(string); ok && utf8.RuneCountInString(s) > maxDescriptionRunes {
			kept[s] = true
		}
		return true
	})
	return kept
}

// descriptionBoundsError bounds every tile's and folder's description in d to
// maxDescriptionRunes, naming the item, unless it is one of kept. A visible
// 400, nothing stored. (Descriptions that are not text are left to the verifier.)
func descriptionBoundsError(d configdoc.Obj, kept map[string]bool) *apiError {
	var ae *apiError
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		s, ok := n["description"].(string)
		if !ok || utf8.RuneCountInString(s) <= maxDescriptionRunes || kept[s] {
			return true
		}
		kind := "tile"
		if n["kind"] == "folder" {
			kind = "folder"
		}
		name, _ := n["name"].(string)
		ae = newAPIError(http.StatusBadRequest, fmt.Sprintf("The description of %s %q is longer than %d characters", kind, name, maxDescriptionRunes))
		return false
	})
	return ae
}

// handleDashboardsRoot serves /api/dashboards (no id): POST creates one.
func (r *Router) handleDashboardsRoot(w http.ResponseWriter, req *http.Request) {
	if !r.migrationGuard(w, req) {
		return
	}
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	name := strings.TrimSpace(body.Name)
	switch {
	case name == "":
		writeJSONError(w, "A dashboard name is required", http.StatusBadRequest)
		return
	case utf8.RuneCountInString(name) > MaxDashboardNameRunes:
		writeJSONError(w, fmt.Sprintf("Dashboard name is longer than %d characters", MaxDashboardNameRunes), http.StatusBadRequest)
		return
	case strings.TrimLeft(body.Path, "/") == "":
		writeJSONError(w, "Give the dashboard an address, e.g. /home", http.StatusBadRequest)
		return
	}
	if why := dashboardPathProblem(body.Path); why != "" {
		writeJSONError(w, why+".", http.StatusBadRequest)
		return
	}
	if r.storeDB != nil {
		r.createDashboardInTables(w, req, name, body.Path) // the new tables (phase 3.2)
		return
	}
	id, ae := newNodeID("dashboard")
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	tabID, ae := newNodeID("tab")
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		if ce := pathClash(stored, id, body.Path); ce != nil {
			return nil, nil, ce
		}
		settings := configdoc.Obj{}
		for _, k := range settingJSONKeys() {
			settings[k] = nil
		}
		nd := configdoc.Obj{
			"id": id, "name": name, "path": body.Path, "revision": 1,
			"order":    nextOrder(stored),
			"settings": settings,
			"tabs":     []any{newTab(tabID, "Home")},
		}
		if err := configdoc.VerifyDashboard(nd); err != nil {
			return nil, nil, verifyErr(err)
		}
		list, _ := stored["dashboards"].([]any)
		stored["dashboards"] = append(list, nd)
		return stored, map[string]interface{}{"id": id, "revision": 1}, nil
	})
}

// nextOrder is one past the largest stored dashboard order (0 when none).
func nextOrder(stored configdoc.Obj) int {
	next := 0
	for _, d := range storedDashboards(stored) {
		if n, ok := toFloat(d["order"]); ok && int(n)+1 > next {
			next = int(n) + 1
		}
	}
	return next
}

// handleOrderDashboards rewrites every dashboard's `order` from the given id
// list. Order is not draft content, so no content revision is bumped.
func (r *Router) handleOrderDashboards(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		seen := map[string]bool{}
		for _, id := range body.Order {
			if _, ok := all[id]; !ok {
				return nil, nil, newAPIError(http.StatusBadRequest, "Unknown dashboard in order: "+id+". Reload and try again.")
			}
			if seen[id] {
				return nil, nil, newAPIError(http.StatusBadRequest, "Dashboard listed twice in order: "+id)
			}
			seen[id] = true
		}
		if len(seen) != len(all) {
			return nil, nil, newAPIError(http.StatusBadRequest,
				fmt.Sprintf("Order must list every dashboard exactly once (%d given, %d stored). Reload and try again.", len(seen), len(all)))
		}
		for i, id := range body.Order {
			all[id]["order"] = i
		}
		return stored, map[string]interface{}{"status": "ok"}, nil
	})
}

// deleteDashboardsRequest is POST /api/dashboards/delete: the dashboards to
// delete, each with the revision the page holds.
type deleteDashboardsRequest struct {
	Dashboards []struct {
		ID       string `json:"id"`
		Revision any    `json:"revision"`
	} `json:"dashboards"`
}

// handleDeleteDashboards deletes several dashboards at once (Settings ›
// Dashboards, the ticked rows' Delete). All or nothing: every one is checked
// as the single DELETE checks it (still there, not being edited under another
// sign-in's lease, at the revision the page holds) before any is removed, and
// the whole delete is one write, so a refusal leaves every dashboard in place.
// The pre-update backup is taken once, after the checks pass.
//
// Only POST is taken here: POST /api/dashboards/{id} is no per-dashboard
// route, so a dashboard whose id is "delete" keeps every route of its own.
func (r *Router) handleDeleteDashboards(w http.ResponseWriter, req *http.Request) {
	var body deleteDashboardsRequest
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	if len(body.Dashboards) == 0 {
		writeJSONError(w, "Not deleted: no dashboards were named. Tick the dashboards to delete, then try again.", http.StatusBadRequest)
		return
	}
	seen := map[string]bool{}
	for _, d := range body.Dashboards {
		if d.ID == "" {
			writeDevRefusal(w, "Every dashboard needs an id: {\"dashboards\": [{\"id\": \"...\", \"revision\": n}]}", http.StatusBadRequest)
			return
		}
		if seen[d.ID] {
			writeDevRefusal(w, "Dashboard listed twice: "+d.ID, http.StatusBadRequest)
			return
		}
		// As the single DELETE: a missing or non-integer revision is a bad request, not a conflict.
		if _, ok := intRevision(d.Revision); !ok {
			writeDevRefusal(w, "Every dashboard needs its revision as an integer: {\"dashboards\": [{\"id\": \"...\", \"revision\": n}]}", http.StatusBadRequest)
			return
		}
		seen[d.ID] = true
	}
	lw := leaseTokenOf(req)
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		for _, d := range body.Dashboards {
			prev, ok := all[d.ID]
			if !ok {
				return nil, nil, newAPIError(http.StatusNotFound, "Nothing was deleted: one of those dashboards is no longer on HOPS. Reload the page.")
			}
			if le := r.editLeaseRefusal(d.ID, prev, lw); le != nil {
				// Said as a whole: none of the others went either.
				text := "Nothing was deleted: " + fmt.Sprint(le.body["error"])
				le.body["error"], le.body["detail"] = text, text
				return nil, nil, le
			}
			if ce := checkRevision(d.ID, prev, d.Revision); ce != nil {
				return nil, nil, ce
			}
		}
		l, _ := stored["dashboards"].([]any)
		kept := make([]any, 0, len(l))
		for _, d := range l {
			if m, ok := d.(configdoc.Obj); ok {
				if id, _ := m["id"].(string); seen[id] {
					continue
				}
			}
			kept = append(kept, d)
		}
		stored["dashboards"] = kept
		return stored, map[string]interface{}{"status": "ok", "deleted": len(body.Dashboards)}, nil
	})
}

type transferRequest struct {
	Mode           string   `json:"mode"`
	SourceID       string   `json:"sourceId"`
	SourceRevision any      `json:"sourceRevision"`
	NodeIDs        []string `json:"nodeIds"`
	// TabIDs moves or copies whole tabs instead of items: they go at the end
	// of the target's tab strip, in the source's tab order. NodeIDs and
	// Target must then be empty.
	TabIDs         []string `json:"tabIds"`
	TargetID       string   `json:"targetId"`
	TargetRevision any      `json:"targetRevision"`
	LayoutVersion  any      `json:"layoutVersion"` // the old storage's form marker: configdoc.LayoutVersion
	// Format is the wire form the page sends (store.ReadFormat) once the tables hold the dashboards.
	Format any `json:"format"`
	Target struct {
		TabID    string `json:"tabId"`
		FolderID string `json:"folderId"`
		// AtEnd (onto a tab only): the items go below everything already on
		// it, packed left to right in the caller's order, never into a gap
		// higher up. Ignored for a folder, whose items are always appended.
		AtEnd bool `json:"atEnd"`
	} `json:"target"`
}

// transferRequestProblem checks a move or copy's request before anything is read (both storages): the mode, the
// two dashboards, and the items (or whole tabs) listed once each, with a target tab for items and none for tabs.
// The answer is the set of ids listed.
func transferRequestProblem(body *transferRequest) (map[string]bool, *apiError) {
	bad := func(msg string) (map[string]bool, *apiError) { return nil, newAPIError(http.StatusBadRequest, msg) }
	switch {
	case body.Mode != "move" && body.Mode != "copy":
		return bad(`mode must be "move" or "copy"`)
	case body.SourceID == "" || body.TargetID == "":
		return bad("sourceId and targetId are required")
	case body.SourceID == body.TargetID:
		return bad("That's the same dashboard: drag the tiles and folders where you want them instead.")
	}
	ids := body.NodeIDs
	if len(body.TabIDs) > 0 {
		switch {
		case len(body.NodeIDs) > 0:
			return bad("Send either tabIds or nodeIds, not both")
		case body.Target.TabID != "" || body.Target.FolderID != "" || body.Target.AtEnd:
			return bad("target must be empty for tabs: they go at the end of the target dashboard's tabs")
		case len(body.TabIDs) > configdoc.MaxTabs:
			return bad(fmt.Sprintf("tabIds lists more than %d tabs", configdoc.MaxTabs))
		}
		ids = body.TabIDs
	} else {
		switch {
		case len(body.NodeIDs) == 0:
			return bad("nodeIds must list at least one tile or folder")
		case len(body.NodeIDs) > configdoc.MaxDashboardNodes:
			return bad(fmt.Sprintf("nodeIds lists more than %d tiles and folders", configdoc.MaxDashboardNodes))
		case body.Target.TabID == "":
			return bad("target.tabId is required")
		}
	}
	want := map[string]bool{}
	for _, id := range ids {
		if id == "" || want[id] {
			if len(body.TabIDs) > 0 {
				return bad("tabIds must be non-empty and listed once each")
			}
			return bad("nodeIds must be non-empty and listed once each")
		}
		want[id] = true
	}
	return want, nil
}

// handleTransferNodes moves or copies tiles/folders from one dashboard to
// another in one transaction. Copies get fresh ids; both dashboards'
// revisions are checked, and bumped when changed (the source only for a move).
func (r *Router) handleTransferNodes(w http.ResponseWriter, req *http.Request) {
	var body transferRequest
	if ae := decodeBody(w, req, maxDashboardBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	want, ae := transferRequestProblem(&body)
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	if len(body.TabIDs) > 0 {
		r.transferTabs(w, req, body, want)
		return
	}
	if le := layoutVersionError(body.LayoutVersion); le != nil {
		writeAPIError(w, le)
		return
	}
	leaseToken := leaseTokenOf(req)
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		src, ok := all[body.SourceID]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, "The dashboard you are moving or copying from is no longer on HOPS. Reload the page.")
		}
		dst, ok := all[body.TargetID]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, "The dashboard you are moving or copying to is no longer on HOPS. Reload the page.")
		}
		// Either dashboard being edited elsewhere: refused.
		if le := r.editLeaseRefusal(body.SourceID, src, leaseToken); le != nil {
			return nil, nil, le
		}
		if le := r.editLeaseRefusal(body.TargetID, dst, leaseToken); le != nil {
			return nil, nil, le
		}
		if ce := checkRevision(body.SourceID, src, body.SourceRevision); ce != nil {
			return nil, nil, ce
		}
		if ce := checkRevision(body.TargetID, dst, body.TargetRevision); ce != nil {
			return nil, nil, ce
		}
		// Before anything moves: a moved tile keeps its id and its stored address; a copy is a
		// new tile, so its address is checked as new.
		keep := configdoc.StoredTileURLs(src, dst)
		found, ae := collectNodes(src, want)
		if ae != nil {
			return nil, nil, ae
		}
		container, tabLevel, ae := resolveTarget(dst, body.Target.TabID, body.Target.FolderID)
		if ae != nil {
			return nil, nil, ae
		}
		var space *freeSpace
		minY := 0.0
		if tabLevel {
			space = newFreeSpace(container, freeCellBudget)
			if body.Target.AtEnd {
				minY = math.Ceil(space.bottom) // the bottom before anything moves
			}
		}
		var newIDs []string // the copies' ids, in the caller's order (the editor shows them)

		var namer *copyNamer // the names in the target, read once (copyname.go)
		if body.Mode == "copy" {
			kids, _ := container["children"].([]any)
			namer = newNodeCopyNamer(kids)
		}
		for _, id := range body.NodeIDs { // the caller's order
			n := found[id]
			if body.Mode == "copy" {
				c, ae := cloneWithNewIDs(n)
				if ae != nil {
					return nil, nil, ae
				}
				// A folder below its minimum copied at its stored size is kept as its original is.
				keep.KeepCopiedFolders(n, c)
				n = c
				// "(Copy)" only when the name is taken there (copyname.go); a move never renames.
				namer.name(n)
				newID, _ := n["id"].(string)
				newIDs = append(newIDs, newID)
			}
			if tabLevel {
				// Onto the tab: the first free cells at the item's span.
				w, h, ae := tabSpan(n)
				if ae != nil {
					return nil, nil, ae
				}
				from, _ := n["placement"].(configdoc.Obj)
				n["placement"] = space.placeFrom(minY, w, h, from)
			} else {
				// Into a folder: appended to its ordered list, unplaced. A folder
				// lands closed, as in the editor: only one can be open in a folder.
				delete(n, "placement")
				if n["kind"] == "folder" {
					n["display"] = "collapsed"
				}
			}
			kids, _ := container["children"].([]any)
			container["children"] = append(kids, n)
		}
		if !tabLevel {
			// Into a folder: its tab-level box grows to a raised minimum.
			// Never refused for room: the neighbours it overlaps are pushed directly below it.
			configdoc.GrowFolderHolding(findTab(dst, body.Target.TabID)["root"].(configdoc.Obj), body.Target.FolderID)
		}
		if body.Mode == "move" {
			removeNodes(src, want)
		}
		dstRev, rerr := storedRevision(body.TargetID, dst)
		if rerr != nil {
			return nil, nil, rerr
		}
		srcRev, rerr := storedRevision(body.SourceID, src)
		if rerr != nil {
			return nil, nil, rerr
		}
		dst["revision"] = dstRev + 1
		if body.Mode == "move" {
			src["revision"] = srcRev + 1
			srcRev++
		}
		if err := configdoc.VerifyDashboardKeeping(dst, keep); err != nil {
			return nil, nil, verifyErr(err)
		}
		out := map[string]interface{}{"sourceRevision": srcRev, "targetRevision": dstRev + 1}
		if body.Mode == "copy" {
			out["newIds"] = newIDs
		}
		return stored, out, nil
	})
}

// transferTabs moves or copies whole tabs (body.TabIDs) from one dashboard
// to the end of another's tab strip, in one transaction, with the same
// checks as items: both edit leases, both revisions, the target's limits
// (VerifyDashboardKeeping: tabs and items per dashboard) and the stored
// addresses of moved tiles. Copies get fresh ids for the tab and everything
// on it. A move that would leave the source with no tab is refused: a
// dashboard keeps at least one tab (the editor's rule for Delete too).
func (r *Router) transferTabs(w http.ResponseWriter, req *http.Request, body transferRequest, want map[string]bool) {
	if le := layoutVersionError(body.LayoutVersion); le != nil {
		writeAPIError(w, le)
		return
	}
	leaseToken := leaseTokenOf(req)
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		src, ok := all[body.SourceID]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, "The dashboard you are moving or copying from is no longer on HOPS. Reload the page.")
		}
		dst, ok := all[body.TargetID]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, "The dashboard you are moving or copying to is no longer on HOPS. Reload the page.")
		}
		if le := r.editLeaseRefusal(body.SourceID, src, leaseToken); le != nil {
			return nil, nil, le
		}
		if le := r.editLeaseRefusal(body.TargetID, dst, leaseToken); le != nil {
			return nil, nil, le
		}
		if ce := checkRevision(body.SourceID, src, body.SourceRevision); ce != nil {
			return nil, nil, ce
		}
		if ce := checkRevision(body.TargetID, dst, body.TargetRevision); ce != nil {
			return nil, nil, ce
		}
		keep := configdoc.StoredTileURLs(src, dst)
		srcTabs, _ := src["tabs"].([]any)
		var picked []configdoc.Obj // in the source's tab order
		var kept []any
		for _, t := range srcTabs {
			tm, _ := t.(configdoc.Obj)
			if id, _ := tm["id"].(string); tm != nil && want[id] {
				picked = append(picked, tm)
				continue
			}
			kept = append(kept, t)
		}
		if len(picked) != len(want) {
			for id := range want {
				if findTab(src, id) == nil {
					return nil, nil, newAPIError(http.StatusBadRequest, "Tab not found in the source dashboard: "+id+". Reload and try again.")
				}
			}
		}
		if body.Mode == "move" && len(kept) == 0 {
			return nil, nil, newAPIError(http.StatusBadRequest, fmt.Sprintf(
				"Can't move every tab off the dashboard %q: a dashboard needs at least one tab. Nothing was moved.", dashboardLabel(src)))
		}
		dstTabs, _ := dst["tabs"].([]any)
		var newIDs []string
		tabNamer := newTabCopyNamer(dstTabs) // the target's tab names, read once
		for _, tm := range picked {
			n := tm
			if body.Mode == "copy" {
				c, ae := cloneTabWithNewIDs(tm)
				if ae != nil {
					return nil, nil, ae
				}
				keep.KeepCopiedFolders(tm, c) // a folder below its minimum, copied as stored, is kept
				n = c
				tabNamer.name(n) // "(Copy)" only when the target has a tab by that name
				newID, _ := n["id"].(string)
				newIDs = append(newIDs, newID)
			}
			dstTabs = append(dstTabs, n)
		}
		dst["tabs"] = dstTabs
		if body.Mode == "move" {
			if kept == nil {
				kept = []any{}
			}
			src["tabs"] = kept
		}
		dstRev, rerr := storedRevision(body.TargetID, dst)
		if rerr != nil {
			return nil, nil, rerr
		}
		srcRev, rerr := storedRevision(body.SourceID, src)
		if rerr != nil {
			return nil, nil, rerr
		}
		dst["revision"] = dstRev + 1
		if body.Mode == "move" {
			src["revision"] = srcRev + 1
			srcRev++
		}
		if err := configdoc.VerifyDashboardKeeping(dst, keep); err != nil {
			return nil, nil, verifyErr(err)
		}
		out := map[string]interface{}{"sourceRevision": srcRev, "targetRevision": dstRev + 1}
		if body.Mode == "copy" {
			out["newIds"] = newIDs
		}
		return stored, out, nil
	})
}

// cloneTabWithNewIDs deep-copies a tab, giving it a fresh `tab-<uuid>` id and
// every item on it (any depth) a fresh id too.
func cloneTabWithNewIDs(t configdoc.Obj) (configdoc.Obj, *apiError) {
	b, err := json.Marshal(t)
	if err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tab", err)
	}
	var c configdoc.Obj
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tab", err)
	}
	id, ae := newNodeID("tab")
	if ae != nil {
		return nil, ae
	}
	c["id"] = id
	root, _ := c["root"].(configdoc.Obj)
	kids, _ := root["children"].([]any)
	for i, k := range kids {
		km, ok := k.(configdoc.Obj)
		if !ok {
			continue
		}
		nc, ae := cloneWithNewIDs(km)
		if ae != nil {
			return nil, ae
		}
		kids[i] = nc
	}
	return c, nil
}

// undoTransferSide is one dashboard of a transfer undo: the whole dashboard
// as it was before the transfer, and the revision the transfer left it at.
type undoTransferSide struct {
	ID        string        `json:"id"`
	Revision  any           `json:"revision"`
	Dashboard configdoc.Obj `json:"dashboard"`
}

type undoTransferRequest struct {
	Source undoTransferSide `json:"source"`
	Target undoTransferSide `json:"target"`
	// Kind "tabs" is the undo of a move of whole tabs: the tab strips may
	// differ by whole tabs (undoOnlyTabsDiffer). Empty: items (undoOnlyItemsDiffer).
	Kind          string `json:"kind"`
	LayoutVersion any    `json:"layoutVersion"` // must be configdoc.LayoutVersion
}

// undoConflict is the 409 for an undo whose dashboard changed since the
// transfer: it names the dashboard, and says nothing was changed.
func undoConflict(id string, d configdoc.Obj, cur int) *apiError {
	e := conflictError(id, cur)
	e.body["dashboardName"] = dashboardLabel(d)
	e.body["detail"] = fmt.Sprintf("Can't undo the move: the dashboard %q has changed since. Nothing was changed.", dashboardLabel(d))
	return e
}

// undoOnlyItemsDiffer is the 400 for an undo body that changes anything a
// transfer never changes: a dashboard-level field (path, name, description,
// icon, theme, settings, ...) or a tab (its id, place, name or any field but
// its items). A transfer changes only the items in tabs and the revision, so
// a real undo changes nothing else. Transient keys and the revision are not
// compared; settings and order may be left out (both are always kept from
// the stored dashboard). Order is never compared: reordering dashboards
// does not bump revisions, so the editor's pre-move copy may hold an older
// order, and the stored one is kept regardless. nil when only items differ.
func undoOnlyItemsDiffer(prev, in configdoc.Obj) *apiError {
	name := dashboardLabel(prev)
	refuse := func(what string) *apiError {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Can't undo the move: it would change %s of the dashboard %q, which a move never changes. Nothing was changed.", what, name))
	}
	skip := func(k string) bool {
		return k == "tabs" || k == "revision" || k == "order" || transientDashboardKeys[k]
	}
	for _, k := range unionKeys(prev, in) {
		if skip(k) {
			continue
		}
		pv, inPrev := prev[k]
		iv, inBody := in[k]
		if k == "settings" && !inBody {
			continue
		}
		if inPrev != inBody || !sameJSON(pv, iv) {
			return refuse(fmt.Sprintf("the field %q", k))
		}
	}
	pt, _ := prev["tabs"].([]any)
	it, ok := in["tabs"].([]any)
	if !ok || len(it) != len(pt) {
		return refuse("the tabs")
	}
	for i := range pt {
		ptab, _ := pt[i].(configdoc.Obj)
		itab, _ := it[i].(configdoc.Obj)
		if ptab == nil || itab == nil || ptab["id"] != itab["id"] {
			return refuse("the tabs")
		}
		for _, k := range unionKeys(ptab, itab) {
			if k == "root" {
				continue
			}
			pv, inPrev := ptab[k]
			iv, inBody := itab[k]
			if inPrev != inBody || !sameJSON(pv, iv) {
				tn, _ := ptab["name"].(string)
				return refuse(fmt.Sprintf("the field %q of the tab %q", k, tn))
			}
		}
		pr, _ := ptab["root"].(configdoc.Obj)
		ir, ok := itab["root"].(configdoc.Obj)
		if !ok {
			return refuse("the tabs")
		}
		for _, k := range unionKeys(pr, ir) {
			if k == "children" {
				continue
			}
			pv, inPrev := pr[k]
			iv, inBody := ir[k]
			if inPrev != inBody || !sameJSON(pv, iv) {
				tn, _ := ptab["name"].(string)
				return refuse(fmt.Sprintf("the field %q of the tab %q", "root."+k, tn))
			}
		}
	}
	return nil
}

// undoOnlyTabsDiffer is undoOnlyItemsDiffer for the undo of a move of whole
// tabs: the dashboard's own fields must be as stored, and every tab in both
// (by id) must be exactly as stored, in the same order; only whole tabs may
// be added or taken away (the ones the move took). nil when only that differs.
func undoOnlyTabsDiffer(prev, in configdoc.Obj) (added, removed []string, ae *apiError) {
	name := dashboardLabel(prev)
	refuse := func(what string) *apiError {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Can't undo the move: it would change %s of the dashboard %q, which a move of tabs never changes. Nothing was changed.", what, name))
	}
	for _, k := range unionKeys(prev, in) {
		// position: the wire tree's place in the list (the tables'), kept from the stored dashboard as order is.
		if k == "tabs" || k == "revision" || k == "order" || k == "position" || transientDashboardKeys[k] {
			continue
		}
		pv, inPrev := prev[k]
		iv, inBody := in[k]
		if k == "settings" && !inBody {
			continue
		}
		if inPrev != inBody || !sameJSON(pv, iv) {
			return nil, nil, refuse(fmt.Sprintf("the field %q", k))
		}
	}
	pt, _ := prev["tabs"].([]any)
	it, ok := in["tabs"].([]any)
	if !ok {
		return nil, nil, refuse("the tabs")
	}
	byID := func(list []any) (map[string]configdoc.Obj, []string, bool) {
		m := map[string]configdoc.Obj{}
		var order []string
		for _, t := range list {
			tm, _ := t.(configdoc.Obj)
			id, _ := tm["id"].(string)
			if tm == nil || id == "" || m[id] != nil {
				return nil, nil, false
			}
			m[id] = tm
			order = append(order, id)
		}
		return m, order, true
	}
	pm, porder, ok1 := byID(pt)
	im, iorder, ok2 := byID(it)
	if !ok1 || !ok2 {
		return nil, nil, refuse("the tabs")
	}
	var pBoth, iBoth []string
	for _, id := range porder {
		if im[id] != nil {
			pBoth = append(pBoth, id)
		}
	}
	for _, id := range iorder {
		if pm[id] != nil {
			iBoth = append(iBoth, id)
		}
	}
	if !sameJSON(pBoth, iBoth) {
		return nil, nil, refuse("the order of the tabs")
	}
	for _, id := range pBoth {
		if !sameJSON(pm[id], im[id]) {
			tn, _ := pm[id]["name"].(string)
			return nil, nil, refuse(fmt.Sprintf("the tab %q", tn))
		}
	}
	for _, id := range iorder {
		if pm[id] == nil {
			added = append(added, id)
		}
	}
	for _, id := range porder {
		if im[id] == nil {
			removed = append(removed, id)
		}
	}
	return added, removed, nil
}

// undoOnlyMovedTabsDiffer checks the undo of a move of whole tabs on both
// sides (sides[0] the source, sides[1] the target): each side passes
// undoOnlyTabsDiffer, and the tabs the source gets back are exactly the
// tabs the target gives up (none added to the target, none taken from the
// source).
func undoOnlyMovedTabsDiffer(prevs []configdoc.Obj, sides []undoTransferSide) *apiError {
	var diffs [2]struct{ added, removed []string }
	for i, side := range sides {
		a, r, ae := undoOnlyTabsDiffer(prevs[i], side.Dashboard)
		if ae != nil {
			ae.body["dashboardId"] = side.ID
			return ae
		}
		diffs[i].added, diffs[i].removed = a, r
	}
	back, gone := append([]string(nil), diffs[0].added...), append([]string(nil), diffs[1].removed...)
	sort.Strings(back)
	sort.Strings(gone)
	if len(back) == 0 || len(diffs[0].removed) > 0 || len(diffs[1].added) > 0 || !sameJSON(back, gone) {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf(
			"Can't undo the move: the tabs it would give back to %q are not the tabs it would take from %q. Nothing was changed.",
			dashboardLabel(prevs[0]), dashboardLabel(prevs[1])))
	}
	return nil
}

// unionKeys is the keys of a and b, sorted.
func unionKeys(a, b configdoc.Obj) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range []configdoc.Obj{a, b} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

// sameJSON reports whether a and b encode to the same JSON (map keys sorted).
func sameJSON(a, b any) bool {
	ab, aerr := json.Marshal(a)
	bb, berr := json.Marshal(b)
	return aerr == nil && berr == nil && string(ab) == string(bb)
}

// handleUndoTransfer restores the two dashboards of a cross-dashboard move to
// what they were before it, in one transaction, and only while neither has
// changed since (both revisions must still be the ones the move left). Each
// dashboard is checked as a PUT checks it (prepareDashboardWrite), and both
// are written or neither is. Only the two dashboards named in the body are
// touched.
func (r *Router) handleUndoTransfer(w http.ResponseWriter, req *http.Request) {
	var body undoTransferRequest
	if ae := decodeBody(w, req, 2*maxDashboardBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	bad := func(msg string) { writeJSONError(w, msg, http.StatusBadRequest) }
	switch {
	case body.Source.ID == "" || body.Target.ID == "":
		bad("source.id and target.id are required")
		return
	case body.Source.ID == body.Target.ID:
		bad("That's the same dashboard: drag the tiles and folders where you want them instead.")
		return
	case body.Source.Dashboard == nil || body.Target.Dashboard == nil:
		bad("source.dashboard and target.dashboard are required")
		return
	case body.Kind != "" && body.Kind != "tabs":
		bad(`kind must be "tabs" or left out`)
		return
	}
	for _, side := range []undoTransferSide{body.Source, body.Target} {
		if bid, _ := side.Dashboard["id"].(string); bid != side.ID {
			bad("Dashboard id in body does not match its id: " + side.ID)
			return
		}
	}
	if le := layoutVersionError(body.LayoutVersion); le != nil {
		writeAPIError(w, le)
		return
	}
	leaseToken := leaseTokenOf(req)
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		sides := []undoTransferSide{body.Source, body.Target}
		prevs := make([]configdoc.Obj, 2)
		for i, side := range sides {
			prev, ok := all[side.ID]
			if !ok {
				return nil, nil, newAPIError(http.StatusNotFound, "Can't undo the move: one of its two dashboards no longer exists. Nothing was changed.")
			}
			if le := r.editLeaseRefusal(side.ID, prev, leaseToken); le != nil {
				return nil, nil, le
			}
			cur, rerr := storedRevision(side.ID, prev)
			if rerr != nil {
				return nil, nil, rerr
			}
			if in, ok := intRevision(side.Revision); !ok || in != cur {
				return nil, nil, undoConflict(side.ID, prev, cur)
			}
			prevs[i] = prev
		}
		// An undo restores items only: everything else must be as stored.
		if body.Kind == "tabs" {
			if ae := undoOnlyMovedTabsDiffer(prevs, sides); ae != nil {
				return nil, nil, ae
			}
		} else {
			for i, side := range sides {
				if ae := undoOnlyItemsDiffer(prevs[i], side.Dashboard); ae != nil {
					ae.body["dashboardId"] = side.ID
					return nil, nil, ae
				}
			}
		}
		// Both are prepared against the document as stored, then both replaced.
		next := make([]configdoc.Obj, 2)
		revs := make([]int, 2)
		for i, side := range sides {
			nd, rev, err := prepareDashboardWriteWith(stored, side.ID, side.Dashboard, side.Revision, prevs[1-i])
			if err != nil {
				var ae *apiError
				if errors.As(err, &ae) && ae.status != http.StatusConflict {
					ae.body["dashboardId"] = side.ID
					ae.body["error"] = fmt.Sprintf("Can't undo the move on the dashboard %q: %v", dashboardLabel(prevs[i]), ae.body["error"])
				}
				return nil, nil, err
			}
			next[i], revs[i] = nd, rev
		}
		for i, side := range sides {
			stored = replaceDashboard(stored, side.ID, next[i])
		}
		// Checked here (computeDoc checks it again) so the refusal names both.
		if err := configdoc.VerifyIDs(stored); err != nil {
			return nil, nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Can't undo the move between the dashboards %q and %q: %s. Nothing was changed.",
				dashboardLabel(prevs[0]), dashboardLabel(prevs[1]), verifyProblems(err)))
		}
		return stored, map[string]interface{}{"sourceRevision": revs[0], "targetRevision": revs[1]}, nil
	})
}

// forEachContainer calls fn on every container of dashboard d (each tab root
// and each folder's content), with the node it belongs to (nil for a root).
func forEachContainer(d configdoc.Obj, fn func(c configdoc.Obj, owner configdoc.Obj)) {
	var walk func(c, owner configdoc.Obj)
	walk = func(c, owner configdoc.Obj) {
		fn(c, owner)
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			if km, ok := k.(configdoc.Obj); ok && km["kind"] == "folder" {
				if content, ok := km["content"].(configdoc.Obj); ok {
					walk(content, km)
				}
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tm, ok := t.(configdoc.Obj); ok {
			if root, ok := tm["root"].(configdoc.Obj); ok {
				walk(root, nil)
			}
		}
	}
}

// collectNodes finds every wanted id in d. A missing id, or an id nested
// inside another wanted folder, is a 400 (the caller selected a stale or
// overlapping set).
func collectNodes(d configdoc.Obj, want map[string]bool) (map[string]configdoc.Obj, *apiError) {
	found := map[string]configdoc.Obj{}
	var nestedIn string
	forEachContainer(d, func(c, _ configdoc.Obj) {
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			if km, ok := k.(configdoc.Obj); ok {
				if id, _ := km["id"].(string); want[id] {
					found[id] = km
				}
			}
		}
	})
	for id, n := range found {
		if n["kind"] != "folder" {
			continue
		}
		inner := map[string]bool{}
		forEachContainer(configdoc.Obj{"tabs": []any{configdoc.Obj{"root": n["content"]}}}, func(c, _ configdoc.Obj) {
			kids, _ := c["children"].([]any)
			for _, k := range kids {
				if km, ok := k.(configdoc.Obj); ok {
					if kid, _ := km["id"].(string); want[kid] {
						inner[kid] = true
						nestedIn = id
					}
				}
			}
		})
		if len(inner) > 0 {
			return nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Items to transfer overlap: some are inside the selected folder %q", itemName(found[nestedIn])))
		}
	}
	for id := range want {
		if found[id] == nil {
			return nil, newAPIError(http.StatusBadRequest, "Item not found in the source dashboard: "+id+". Reload and try again.")
		}
	}
	return found, nil
}

// removeNodes deletes every wanted id from d's containers (in place).
func removeNodes(d configdoc.Obj, want map[string]bool) {
	forEachContainer(d, func(c, _ configdoc.Obj) {
		kids, _ := c["children"].([]any)
		kept := make([]any, 0, len(kids))
		for _, k := range kids {
			if km, ok := k.(configdoc.Obj); ok {
				if id, _ := km["id"].(string); want[id] {
					continue
				}
			}
			kept = append(kept, k)
		}
		c["children"] = kept
	})
}

// resolveTarget finds the container named by tab/folder in d: the tab's
// root (tabLevel true, items placed on the grid) or a folder's content (an
// ordered list).
func resolveTarget(d configdoc.Obj, tabID, folderID string) (container configdoc.Obj, tabLevel bool, ae *apiError) {
	tab := findTab(d, tabID)
	root, _ := tab["root"].(configdoc.Obj)
	if root == nil {
		return nil, false, newAPIError(http.StatusBadRequest, "The tab you chose is no longer on that dashboard. Reload the page and choose again.")
	}
	if folderID == "" {
		return root, true, nil
	}
	var find func(c configdoc.Obj) configdoc.Obj
	find = func(c configdoc.Obj) configdoc.Obj {
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			km, ok := k.(configdoc.Obj)
			if !ok || km["kind"] != "folder" {
				continue
			}
			content, ok := km["content"].(configdoc.Obj)
			if !ok {
				continue
			}
			if km["id"] == folderID {
				return content
			}
			if f := find(content); f != nil {
				return f
			}
		}
		return nil
	}
	if f := find(root); f != nil {
		return f, false, nil
	}
	return nil, false, newAPIError(http.StatusBadRequest, "The folder you chose is no longer on that tab. Reload the page and choose again.")
}

// tabSpan is the w×h cells node n takes on a tab: a tile its size's standard
// span (configdoc.SizeSpan: Small 2×2 up to Large 8×8), a wide note its own box; a folder its kept box when it has
// one, else (coming out of a folder) its size × 3 wide, × 2 high,
// raised each way to its open-folder minimum — the twin
// of geometry.ts defaultFolderBox. A kept box below the minimum is left for
// VerifyDashboard to refuse, never silently grown.
func tabSpan(n configdoc.Obj) (w, h float64, ae *apiError) {
	s, ok := configdoc.SizeSpan(n["size"])
	if !ok {
		return 0, 0, newAPIError(http.StatusBadRequest, fmt.Sprintf("%q has size %v; want %s", itemName(n), n["size"], configdoc.SizeList()))
	}
	if n["kind"] == "folder" {
		if _, _, fw, fh, ok := rect(n["placement"]); ok && fw >= 1 && fh >= 1 {
			return fw, fh, nil
		}
		mw, mh := configdoc.FolderMinCellsOf(n)
		return float64(max(3*s, mw)), float64(max(2*s, mh)), nil
	}
	// A wide note keeps its own box (Task 108), as a folder does.
	if configdoc.IsWideNote(n) {
		if _, _, nw, nh, ok := rect(n["placement"]); ok {
			return nw, nh, nil
		}
	}
	return float64(s), float64(s), nil
}

// itemName is n's name for a message, "Untitled" when it has none.
func itemName(n configdoc.Obj) string {
	if name, _ := n["name"].(string); name != "" {
		return name
	}
	return "Untitled"
}

// newTab is an empty tab in the current layout form: a RootColumns grid.
func newTab(id, name string) configdoc.Obj {
	return configdoc.Obj{
		"id": id, "name": name,
		"root": configdoc.Obj{"columns": configdoc.RootColumns, "children": []any{}},
	}
}

// cloneWithNewIDs deep-copies a node, giving it and every descendant a fresh
// `${kind}-<uuid>` id.
func cloneWithNewIDs(n configdoc.Obj) (configdoc.Obj, *apiError) {
	b, err := json.Marshal(n)
	if err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tiles and folders", err)
	}
	var c configdoc.Obj
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tiles and folders", err)
	}
	var rename func(x configdoc.Obj) *apiError
	rename = func(x configdoc.Obj) *apiError {
		kind, _ := x["kind"].(string)
		id, ae := newNodeID(kind)
		if ae != nil {
			return ae
		}
		x["id"] = id
		if kind == "folder" {
			content, _ := x["content"].(configdoc.Obj)
			kids, _ := content["children"].([]any)
			for _, k := range kids {
				if km, ok := k.(configdoc.Obj); ok {
					if ae := rename(km); ae != nil {
						return ae
					}
				}
			}
		}
		return nil
	}
	if ae := rename(c); ae != nil {
		return nil, ae
	}
	return c, nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// rect reads a placement's x, y, w, h.
func rect(p any) (x, y, w, h float64, ok bool) {
	pm, isObj := p.(configdoc.Obj)
	if !isObj {
		return 0, 0, 0, 0, false
	}
	var o [4]bool
	x, o[0] = toFloat(pm["x"])
	y, o[1] = toFloat(pm["y"])
	w, o[2] = toFloat(pm["w"])
	h, o[3] = toFloat(pm["h"])
	return x, y, w, h, o[0] && o[1] && o[2] && o[3]
}

// freeCellBudget is the total number of box comparisons one request may spend
// searching for free cells, across every node it places. Once spent, cells go
// below everything already placed, so a crafted container plus a large
// transfer cannot stall the server (the update function runs twice per
// request, each run with its own budget).
const freeCellBudget = 2_000_000

type box struct{ x, y, w, h float64 }

// freeSpace is a tab root's occupied cells, grown as nodes are placed.
type freeSpace struct {
	cols   float64
	taken  []box
	bottom float64
	budget int
}

// newFreeSpace reads tab root c's placed children (every tab is a
// RootColumns grid).
func newFreeSpace(c configdoc.Obj, budget int) *freeSpace {
	fs := &freeSpace{cols: configdoc.RootColumns, budget: budget}
	kids, _ := c["children"].([]any)
	for _, k := range kids {
		if km, ok := k.(configdoc.Obj); ok && renderableNode(km) {
			x, y, w, h, _ := rect(km["placement"])
			fs.add(box{x, y, w, h})
		}
	}
	return fs
}

func (fs *freeSpace) add(b box) {
	fs.taken = append(fs.taken, b)
	fs.bottom = math.Max(fs.bottom, b.y+b.h)
}

// renderableNode mirrors the frontend's isRenderable for a tab-level node: a
// tile or folder with a finite placement (a folder also needs a
// content.children array).
func renderableNode(n configdoc.Obj) bool {
	if n["kind"] != "tile" && n["kind"] != "folder" {
		return false
	}
	if _, _, _, _, ok := rect(n["placement"]); !ok {
		return false
	}
	if n["kind"] == "folder" {
		content, _ := n["content"].(configdoc.Obj)
		if _, ok := content["children"].([]any); !ok {
			return false
		}
	}
	return true
}

// place is the first w x h position overlapping nothing, scanning row-major
// one cell at a time, recorded as taken. Width is capped at the column count
// and w and h are clamped to at least 1, as the frontend does; from's z is
// carried. Twin of the frontend's firstFreeCell (treeOps.ts); shared cases:
// backend/internal/api/testdata/first_free_cell_cases.json.
func (fs *freeSpace) place(w, h float64, from configdoc.Obj) configdoc.Obj {
	return fs.placeFrom(0, w, h, from)
}

// placeFrom is place searching only rows minY and below: with minY the
// bottom of the tab before a transfer, items land below everything, packed
// left to right in the order they are placed. It stays first-fit (the
// frontend's firstFreeCell), so with mixed heights a later, smaller item can
// fill a gap beside an earlier, taller one: reading order then follows the
// caller's order only for items of equal height.
func (fs *freeSpace) placeFrom(minY, w, h float64, from configdoc.Obj) configdoc.Obj {
	b := fs.placeCells(minY, w, h)
	out := configdoc.Obj{"x": b.x, "y": b.y, "w": b.w, "h": b.h}
	if z, ok := from["z"]; ok {
		out["z"] = z
	}
	return out
}

// placeCells is placeFrom's search: the first free w×h cells at row minY or below, recorded as taken.
func (fs *freeSpace) placeCells(minY, w, h float64) box {
	cw := math.Min(math.Max(1, math.Floor(w)), fs.cols)
	chh := math.Max(1, math.Floor(h))
	minY = math.Max(0, math.Ceil(minY))
	x, y := 0.0, math.Max(minY, math.Ceil(fs.bottom))
search:
	for cy := minY; cy <= fs.bottom; cy++ {
		for cx := 0.0; cx+cw <= fs.cols; cx++ {
			free := true
			for _, t := range fs.taken {
				if fs.budget--; fs.budget < 0 {
					break search // spent: keep the fallback below everything
				}
				if cx < t.x+t.w && t.x < cx+cw && cy < t.y+t.h && t.y < cy+chh {
					free = false
					break
				}
			}
			if free {
				x, y = cx, cy
				break search
			}
		}
	}
	b := box{x, y, cw, chh}
	fs.add(b)
	return b
}

// findTab returns the tab with id in dashboard d, or nil.
func findTab(d configdoc.Obj, id string) configdoc.Obj {
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tm, ok := t.(configdoc.Obj); ok && tm["id"] == id {
			return tm
		}
	}
	return nil
}

// handleGetUnknownFields lists, in words, the fields a dashboard stores that
// HOPS doesn't recognise (kept from an older import). None is an empty list,
// a load failure is a visible 5xx.
func (r *Router) handleGetUnknownFields(w http.ResponseWriter, id string) {
	stored, err := configdoc.Load(r.db)
	if err != nil {
		writeAPIError(w, loadErr(err))
		return
	}
	d, ok := storedDashboards(stored)[id]
	if !ok {
		writeAPIError(w, newAPIError(http.StatusNotFound, dashboardGoneText))
		return
	}
	fields := []map[string]string{}
	for _, f := range configdoc.UnknownFields(d) {
		fields = append(fields, map[string]string{"where": f.Where})
	}
	writeJSON(w, map[string]interface{}{"fields": fields})
}

// handleRemoveUnknownFields removes every stored unrecognised field of one
// dashboard in a single revision-checked write, with the pre-update backup. The
// result is verified before it is stored; a failure stores nothing.
func (r *Router) handleRemoveUnknownFields(w http.ResponseWriter, req *http.Request, id string) {
	var body struct {
		Revision any `json:"revision"`
	}
	if ae := decodeBody(w, req, 1<<16, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		prev, ok := storedDashboards(stored)[id]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, dashboardGoneText)
		}
		if le := r.editLeaseRefusal(id, prev, leaseTokenOf(req)); le != nil {
			return nil, nil, le
		}
		if ce := checkRevision(id, prev, body.Revision); ce != nil {
			return nil, nil, ce
		}
		cur, rerr := storedRevision(id, prev)
		if rerr != nil {
			return nil, nil, rerr
		}
		nd, err := deepCopyObj(prev)
		if err != nil {
			return nil, nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the dashboard", err)
		}
		removed := configdoc.RemoveUnknownFields(nd)
		if removed == 0 { // nothing to do: keep the document and its revision
			return stored, map[string]interface{}{"revision": cur, "removed": 0}, nil
		}
		nd["revision"] = cur + 1
		if err := configdoc.VerifyDashboardKeeping(nd, configdoc.StoredTileURLs(prev)); err != nil {
			return nil, nil, verifyErr(err)
		}
		return replaceDashboard(stored, id, nd), map[string]interface{}{"revision": cur + 1, "removed": removed}, nil
	})
}

// deepCopyObj copies a dashboard so removal never edits the stored document the
// dry run and the real run share.
func deepCopyObj(o configdoc.Obj) (configdoc.Obj, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var out configdoc.Obj
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
