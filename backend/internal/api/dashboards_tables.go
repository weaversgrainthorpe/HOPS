package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Saving dashboards to the new tables (the data rework, phase 3.2a; design §4.3). Once start-up has converted
// the data (SetStore), every write of a whole dashboard goes to the store, in ONE transaction each: Save (PUT
// /api/dashboards/{id}, the design §4.1 tree only, with the dashboard's own settings in it), create, duplicate,
// delete (one or several) and reorder; the dashboard's own settings and the edit lease are read from the
// tables. Decision 4's drops are made at Save and said back. The old code never writes dashboards while the
// tables hold them (oldDocWriteRefused). Move to, Copy to and their Undo (phase 3.3) are in transfer_tables.go.

// dashboardsFromTables serves the routes of /api/dashboards/{id}… the tables take; false for the others (the
// old code's; its writes meet oldDocWriteRefused).
func (r *Router) dashboardsFromTables(w http.ResponseWriter, req *http.Request, id, sub string) bool {
	switch {
	case id == "delete" && sub == "" && req.Method == http.MethodPost:
		r.deleteDashboardsInTables(w, req)
	case id == "order" && sub == "" && req.Method == http.MethodPut:
		r.reorderDashboardsInTables(w, req)
	case id == "transfer" && sub == "" && req.Method == http.MethodPost:
		r.transferInTables(w, req)
	case id == "transfer" && sub == "undo" && req.Method == http.MethodPost:
		r.undoInTables(w, req)
	case id == "order" || id == "transfer":
		return false
	case sub == "" && req.Method == http.MethodPut:
		r.saveDashboardInTables(w, req, id)
	case sub == "" && req.Method == http.MethodDelete:
		r.deleteDashboardInTables(w, req, id)
	case sub == "settings" && req.Method == http.MethodGet:
		r.dashboardSettingsFromTables(w, req, id)
	case sub == "unknown-fields" && req.Method == http.MethodGet:
		// The tables hold only what HOPS knows: an unrecognised field is refused at Save and listed at the
		// upgrade, never stored. So the answer is "none", and it is true (not the old copy's list).
		writeJSON(w, map[string]interface{}{"fields": []any{}})
	case sub == "unknown-fields/remove" && req.Method == http.MethodPost:
		writeJSONError(w, unknownFieldsNoneOnTables, http.StatusConflict) // reads and writes nothing (phase 3.12 b4c)
	case sub == "duplicate" && req.Method == http.MethodPost:
		r.duplicateDashboardInTables(w, req, id)
	default:
		return false // edit-lease reads its dashboard through leaseDashboard; the rest is the old code's
	}
	return true
}

// unknownFieldsNoneOnTables is the refusal of "remove unrecognised settings" on the tables: they hold only what HOPS
// knows (an unrecognised setting is refused at Save and listed at the upgrade, never stored), so there is nothing
// to remove.
const unknownFieldsNoneOnTables = "Nothing was removed: HOPS keeps only the settings it knows, so this dashboard " +
	"has no unrecognised settings. Nothing to do."

// tablesRefusal is a store error as the answer: a refusal says which part and why, a stale save is the
// conflict, a dashboard that is gone is the 404, anything else a plain failure. Nothing was changed in any case.
// The technical words go to the log only (R4), with the dashboard's id in its own field (review R17-2): id, or, when
// the change was of several dashboards (id empty), named, their ids.
func tablesRefusal(err error, id, gone string, named ...string) *apiError {
	logged := id
	if len(named) > 0 {
		logged = strings.Join(named, ",")
	}
	var stale *store.StaleError
	var refusal *store.Refusal
	var failure *store.Failure
	var order *store.OrderRefusal
	switch {
	case errors.As(err, &stale):
		if stale.ID != "" {
			id = stale.ID
		}
		return conflictError(id, int(stale.Stored))
	case errors.Is(err, store.ErrNoDashboard):
		return newAPIError(http.StatusNotFound, gone)
	case errors.As(err, &refusal):
		slog.Info("a dashboard change was refused", "component", "dashboards", "dashboard", logged, "detail", refusal.Detail())
		return newAPIError(http.StatusBadRequest, sentence(refusal.Plain()))
	case errors.As(err, &order):
		slog.Info("a new order of the dashboards was refused", "component", "dashboards", "detail", order.Error())
		return newAPIError(http.StatusBadRequest, "Couldn't move the dashboards, nothing was changed: the list on this page "+
			"isn't the dashboards HOPS has now. Reload the page and try again.")
	case errors.As(err, &failure):
		slog.Error("a dashboard change failed", "component", "dashboards", "dashboard", logged, "detail", failure.Detail())
		return newAPIError(http.StatusInternalServerError, sentence(failure.Plain()))
	}
	return plainAPIError(http.StatusInternalServerError, "Couldn't change the dashboard, nothing was changed", err)
}

// idsOf is the ids of list, for a log line naming the dashboards of a change of several.
func idsOf(list []store.IDRevision) []string {
	ids := make([]string, len(list))
	for i, x := range list {
		ids[i] = x.ID
	}
	return ids
}

// sentence is s with a capital first letter and a full stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// wireRequest is PUT /api/dashboards/{id}'s body: the design §4.1 tree, at the wire's format number, made from the
// stored revision `revision`.
type wireRequest struct {
	Format    any             `json:"format"`
	Dashboard json.RawMessage `json:"dashboard"`
	Revision  any             `json:"revision"`
	// From: which screen sent the save, only where the words of a refusal depend on it: fromEditDashboardDialog for
	// the Edit dashboard dialog's Save (Settings › Dashboards › Edit); absent for every other (the editor's Save
	// among them). Any other value reads as absent: it only chooses where a refusal says a name is changed.
	From string `json:"from"`
}

// fromEditDashboardDialog is wireRequest.From for the Edit dashboard dialog's Save: a name too long is refused
// pointing at that dialog's own Dashboard name field (store.NameInEditDialog).
const fromEditDashboardDialog = "edit-dashboard-dialog"

// nameWhereOf is where a save's refusal says a name is changed, from the screen that sent it.
func nameWhereOf(from string) store.NameWhere {
	if from == fromEditDashboardDialog {
		return store.NameInEditDialog
	}
	return store.NameInEditMode
}

// formatRefusal is the answer to a page whose build sends another form than this HOPS reads (it was loaded
// before HOPS was updated): as layoutVersion's, so the page says to reload.
func formatRefusal() *apiError {
	e := newAPIError(http.StatusConflict, "layout_version_mismatch")
	e.body["detail"] = "HOPS was updated since this page was loaded, so this change was not saved; reload the page, then make the change again."
	return e
}

// saveDashboardInTables is PUT /api/dashboards/{id}: the whole dashboard, saved by comparison in one transaction
// (store.SaveDashboard), after decision 4's drops (said back).
func (r *Router) saveDashboardInTables(w http.ResponseWriter, req *http.Request, id string) {
	var body wireRequest
	if ae := decodeBody(w, req, maxDashboardBodyBytes, &body); ae != nil {
		if ae.status == http.StatusRequestEntityTooLarge {
			ae = newAPIError(http.StatusRequestEntityTooLarge, "Not saved: "+bodyTooLargeText(maxDashboardBodyBytes))
		}
		writeAPIError(w, ae)
		return
	}
	if n, ok := intRevision(body.Format); !ok || n != store.ReadFormat {
		writeAPIError(w, formatRefusal())
		return
	}
	base, ok := intRevision(body.Revision)
	if !ok || base < 1 || len(body.Dashboard) == 0 {
		writeDevRefusal(w, "a revision (a whole number from 1) and the dashboard are required", http.StatusBadRequest)
		return
	}
	d, ae := decodeWireDashboard(body.Dashboard, id)
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	if d.ID != id {
		writeDevRefusal(w, "Dashboard id in body does not match the URL", http.StatusBadRequest)
		return
	}
	stored, err := store.Assemble(req.Context(), r.storeDB, id)
	if err != nil {
		writeAPIError(w, tablesRefusal(err, id, dashboardGoneText))
		return
	}
	if le := r.editLeaseRefusal(id, configdoc.Obj{"id": id, "name": stored.Dashboard.Name}, leaseTokenOf(req)); le != nil {
		writeAPIError(w, le)
		return
	}
	if ae := r.tablesDashboardChecks(req.Context(), d, stored.Dashboard, nameWhereOf(body.From)); ae != nil {
		writeAPIError(w, ae)
		return
	}
	dropped := store.DropHidden(d)
	tree, err := store.SaveDashboard(req.Context(), r.storeDB, d, int64(base))
	if err != nil {
		writeAPIError(w, tablesRefusal(err, id, dashboardGoneText))
		return
	}
	resp := map[string]interface{}{"revision": tree.Dashboard.Revision}
	var notes []string
	if len(dropped) > 0 {
		list := make([]string, len(dropped))
		for i, x := range dropped {
			list[i] = x.Plain()
		}
		resp["dropped"] = list
		notes = append(notes, droppedWords(dropped))
	}
	r.answerAfterTablesWrite(req, resp, notes)
	writeJSON(w, resp)
}

// decodeWireDashboard reads the §4.1 tree, refusing anything not in the model by name (design §4.3 step 1) and a
// dashboard taken from the signed-out view. id is the dashboard the request names (its address's, or its side's), for
// the log lines (review R17-2); empty (save as new), the id the tree itself gives.
func decodeWireDashboard(raw json.RawMessage, id string) (*store.Dashboard, *apiError) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		slog.Warn("dashboard save: unreadable dashboard", "component", "dashboards", "dashboard", id, "error", err)
		return nil, newAPIError(http.StatusBadRequest, "Not saved: HOPS couldn't read what this page sent; reload the page and try again.")
	}
	if id == "" {
		_ = json.Unmarshal(top["id"], &id) // only the log's: a tree with no id, or not a text one, is logged with none
	}
	if _, ok := top["signedOutView"]; ok {
		return nil, newAPIError(http.StatusBadRequest, signedOutViewWriteText)
	}
	// What a read sends beside the dashboard (computed per read, never stored) may come back: it is dropped.
	for _, k := range store.DashboardAnswerOnly() { // signedOutView, the one of them never taken back, is refused above
		delete(top, k)
	}
	clean, _ := json.Marshal(top) // plain values read just now: can't fail
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.DisallowUnknownFields()
	var d store.Dashboard
	if err := dec.Decode(&d); err != nil {
		if _, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			field, where, found := store.UnknownField(clean)
			if !found { // the decoder and the model disagree: the place isn't known, so it says only "this dashboard"
				field, where = strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`), "this dashboard"
			}
			slog.Warn("dashboard save: a field HOPS doesn't know", "component", "dashboards", "dashboard", id, "field", field, "where", where)
			return nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Not saved: this page sent a setting HOPS doesn't know (%q) "+
				"on %s; reload the page, then make your change again.", field, where))
		}
		slog.Warn("dashboard save: unreadable dashboard", "component", "dashboards", "dashboard", id, "error", err)
		return nil, newAPIError(http.StatusBadRequest, "Not saved: HOPS couldn't read what this page sent; reload the page and try again.")
	}
	// A yes/no that is always stored, left out, is refused by name: never read as false (its absent and its false
	// would both mean "hidden", while the table's own default is "shown").
	if field, where, ok := store.MissingField(clean); ok {
		slog.Warn("dashboard save: a required setting left out", "component", "dashboards", "dashboard", id, "field", field, "where", where)
		return nil, newAPIError(http.StatusBadRequest, fmt.Sprintf("Not saved: this page left out a setting HOPS needs (%q) "+
			"on %s; reload the page, then make your change again.", field, where))
	}
	return &d, nil
}

// tablesDashboardChecks are the save's checks that are the API's, as today's (prepareDashboardWrite): the
// address (said as path_taken when another dashboard has it), and the bounds on names and descriptions (a
// description stored before the bound, on prev or on also, is kept while unchanged: an Undo puts back tiles from
// the other dashboard). The address is stored in its one form.
func (r *Router) tablesDashboardChecks(ctx context.Context, d, prev *store.Dashboard, where store.NameWhere, also ...*store.Dashboard) *apiError {
	if ae := dashboardBounds(d, prev, where, also...); ae != nil {
		return ae
	}
	return r.pathTakenInTables(ctx, d.ID, d.Path)
}

// dashboardBounds are tablesDashboardChecks without the address another dashboard may have: they read nothing.
func dashboardBounds(d, prev *store.Dashboard, where store.NameWhere, also ...*store.Dashboard) *apiError {
	if strings.TrimLeft(d.Path, "/") == "" {
		return newAPIError(http.StatusBadRequest, "Give the dashboard an address, e.g. /home")
	}
	sent := d.Path
	d.Path = normPath(sent)
	if prev == nil || d.Path != prev.Path {
		if ae := pathRefusal(d.Name, sent); ae != nil {
			return ae
		}
	}
	if (prev == nil || d.Name != prev.Name) && strings.TrimSpace(d.Name) == "" {
		return newAPIError(http.StatusBadRequest, "A dashboard name is required")
	}
	if utf8.RuneCountInString(d.Name) > MaxDashboardNameRunes {
		return newAPIError(http.StatusBadRequest, store.DashboardNameTooLong(d.Name, where))
	}
	for _, t := range d.Tabs {
		if t != nil && utf8.RuneCountInString(t.Name) > MaxDashboardNameRunes {
			return newAPIError(http.StatusBadRequest, store.TabNameTooLong(d.Name, t.Name, where))
		}
	}
	kept := map[string]bool{}
	for _, k := range append([]*store.Dashboard{prev}, also...) {
		if k == nil {
			continue
		}
		k.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if utf8.RuneCountInString(it.Description) > maxDescriptionRunes {
				kept[it.Description] = true
			}
		})
	}
	var ae *apiError
	d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if ae != nil || utf8.RuneCountInString(it.Description) <= maxDescriptionRunes || kept[it.Description] {
			return
		}
		kind := "tile"
		if it.Kind == store.KindFolder {
			kind = "folder"
		}
		ae = newAPIError(http.StatusBadRequest, fmt.Sprintf("The description of %s %q is longer than %s characters", kind, it.Name, counted.Text(maxDescriptionRunes)))
	})
	return ae
}

// pathTakenInTables is the 409 path_taken when another dashboard has address p (as pathClash), or nil.
func (r *Router) pathTakenInTables(ctx context.Context, selfID, p string) *apiError {
	index, err := store.Index(ctx, r.storeDB)
	if err != nil {
		return tablesRefusal(err, selfID, dashboardGoneText)
	}
	doc := configdoc.Obj{}
	list := make([]any, 0, len(index))
	for _, e := range index {
		list = append(list, configdoc.Obj{"id": e.ID, "name": e.Name, "path": e.Path})
	}
	doc["dashboards"] = list
	return pathClash(doc, selfID, p)
}

// droppedListed is how many drops the answer's words name before "and N more" (R2: a capped list says so).
const droppedListed = 10

// droppedWords says what decision 4 left out of the save.
func droppedWords(dropped []store.Dropped) string {
	parts := make([]string, 0, droppedListed+1)
	for i, x := range dropped {
		if i == droppedListed {
			parts = append(parts, "and "+counted.Text(len(dropped)-droppedListed)+" more")
			break
		}
		parts = append(parts, x.Plain())
	}
	return "Saved. HOPS left out settings that other choices hide, so they no longer apply: " + strings.Join(parts, "; ") + "."
}

// answerAfterTablesWrite adds what every write's answer carries: the dashboards as they are now (`layout`, the
// wire form GET /api/config sends a signed-in admin), and a warning made of notes plus the backup HOPS didn't
// take before this change (tenet 9: said every time). A layout that can't be read after the commit is said:
// the change was saved, the page reloads to see it.
func (r *Router) answerAfterTablesWrite(req *http.Request, resp map[string]interface{}, notes []string) {
	if s := backupWarning(req); s != "" {
		notes = append(notes, s)
	}
	index, trees, err := store.ReadAll(req.Context(), r.storeDB)
	var view *store.WireConfig
	if err == nil {
		view, err = r.tablesView(index, trees, true)
	}
	if err != nil {
		slog.Error("a dashboard change was saved, but the dashboards couldn't be read back", "component", "dashboards", "error", err)
		notes = append(notes, "Saved, but HOPS couldn't read the dashboards back to show them. Reload the page.")
	} else {
		resp["layout"] = view
	}
	if len(notes) > 0 {
		resp["warning"] = strings.Join(notes, " ")
	}
}

// createDashboardInTables is POST /api/dashboards once the checks of handleDashboardsRoot passed: a new
// dashboard with one tab, "Home", last in the order.
func (r *Router) createDashboardInTables(w http.ResponseWriter, req *http.Request, name, path string) {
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
	path = normPath(path)
	if ae := r.pathTakenInTables(req.Context(), id, path); ae != nil {
		writeAPIError(w, ae)
		return
	}
	d := &store.Dashboard{ID: id, Name: name, Path: path, Tabs: []*store.Tab{{ID: tabID, Name: "Home", Items: []*store.Item{}}}}
	tree, err := store.SaveDashboard(req.Context(), r.storeDB, d, 0)
	if err != nil {
		writeAPIError(w, tablesRefusal(err, id, dashboardGoneText))
		return
	}
	resp := map[string]interface{}{"id": id, "revision": tree.Dashboard.Revision}
	r.answerAfterTablesWrite(req, resp, nil)
	writeJSON(w, resp)
}

// saveAsNewInTables is POST /api/dashboards with {format, dashboard}: the conflict banner's "Save as a new
// dashboard", the edit's whole draft (as PUT /api/dashboards/{id} sends it) saved as a NEW dashboard
// (store.SaveAsNewDashboard): fresh ids, last in the order, at revision 1, the dashboard it was made from left alone.
// Its name and address are the draft's, or by the one clash rule (database.SampleTaken.Place, as import's Keep
// both) the next free pair, "Home (2)" at /home-2. It is checked as a save is; a picture it points at must be here.
func (r *Router) saveAsNewInTables(w http.ResponseWriter, req *http.Request, format any, raw json.RawMessage) {
	if n, ok := intRevision(format); !ok || n != store.ReadFormat {
		writeAPIError(w, formatRefusal())
		return
	}
	d, ae := decodeWireDashboard(raw, "")
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	var prev *store.Dashboard // what the draft was made from, when it is still here: its long descriptions stay
	if t, err := store.Assemble(req.Context(), r.storeDB, d.ID); err == nil {
		prev = t.Dashboard
	} else if !errors.Is(err, store.ErrNoDashboard) {
		writeAPIError(w, tablesRefusal(err, d.ID, dashboardGoneText))
		return
	}
	if ae := dashboardBounds(d, prev, store.NameInEditMode); ae != nil {
		writeAPIError(w, ae)
		return
	}
	dropped := store.DropHidden(d)
	tree, err := store.SaveAsNewDashboard(req.Context(), r.storeDB, d, func(d *store.Dashboard, index []store.IndexEntry) error {
		taken := database.NewSampleTaken()
		for _, e := range index {
			taken.AddDashboard(e.Name, e.Path)
		}
		// The draft's name, or the next free one; when "(2)" makes that too long, the draft's part is shortened as
		// Duplicate's is (store.NameFitting), so a name that fits is never refused for the number HOPS adds.
		var path string
		var err error
		name := store.NameFitting(strings.TrimSpace(d.Name), func(own string) string {
			var n string
			n, path, err = taken.Free(own, d.Path)
			return n
		})
		if err != nil {
			return newAPIError(http.StatusBadRequest, fmt.Sprintf("Not saved: every name like %q is taken. Rename some of those "+
				"dashboards on Settings › Dashboards, then try again.", strings.TrimSpace(d.Name)))
		}
		d.Name, d.Path = name, path
		if ae := dashboardBounds(d, prev, store.NameInEditMode); ae != nil {
			return ae
		}
		return nil
	})
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			writeAPIError(w, ae)
			return
		}
		writeAPIError(w, tablesRefusal(err, "", dashboardGoneText, d.ID))
		return
	}
	nd := tree.Dashboard
	resp := map[string]interface{}{"id": nd.ID, "name": nd.Name, "path": nd.Path, "revision": nd.Revision}
	var notes []string
	if len(dropped) > 0 {
		notes = append(notes, droppedWords(dropped))
	}
	r.answerAfterTablesWrite(req, resp, notes)
	writeJSON(w, resp)
}

// duplicateDashboardInTables is POST /api/dashboards/{id}/duplicate: a whole copy of the SAVED dashboard with
// fresh ids, named by the copy rule, at a free address made from that name, right after the original.
func (r *Router) duplicateDashboardInTables(w http.ResponseWriter, req *http.Request, id string) {
	tree, err := store.DuplicateDashboard(req.Context(), r.storeDB, id, func(d *store.Dashboard, index []store.IndexEntry) error {
		newID, ae := newNodeID("dashboard")
		if ae != nil {
			return ae
		}
		d.ID = newID
		for _, t := range d.Tabs {
			if t.ID, ae = newNodeID("tab"); ae != nil {
				return ae
			}
		}
		d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if ae != nil {
				return
			}
			prefix := "entry"
			if it.Kind == store.KindFolder {
				prefix = "folder"
			}
			it.ID, ae = newNodeID(prefix)
		})
		if ae != nil {
			return ae
		}
		taken := map[string]bool{}
		paths := make([]interface{}, 0, len(index))
		for _, e := range index {
			taken[strings.TrimSpace(e.Name)] = true
			paths = append(paths, map[string]interface{}{"path": e.Path})
		}
		d.Name = copyNameFitting(d.Name, taken)
		d.Path = normPath(ensureUniqueDashboardPath(paths, slugifyDashboardPath(d.Name)))
		return nil
	})
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			writeAPIError(w, ae)
			return
		}
		writeAPIError(w, tablesRefusal(err, id, "Not duplicated: the dashboard is no longer there (it was deleted somewhere else). Reload Settings › Dashboards."))
		return
	}
	d := tree.Dashboard
	resp := map[string]interface{}{"id": d.ID, "name": d.Name, "path": d.Path, "revision": d.Revision}
	r.answerAfterTablesWrite(req, resp, nil)
	writeJSON(w, resp)
}

// deleteDashboardInTables is DELETE /api/dashboards/{id}?revision=n.
func (r *Router) deleteDashboardInTables(w http.ResponseWriter, req *http.Request, id string) {
	raw := req.URL.Query().Get("revision")
	rev, err := strconv.Atoi(raw)
	if raw == "" || err != nil {
		writeDevRefusal(w, "revision query parameter required as a whole number: DELETE /api/dashboards/{id}?revision=n", http.StatusBadRequest)
		return
	}
	r.deleteInTables(w, req, []store.IDRevision{{ID: id, Revision: int64(rev)}}, "", dashboardGoneText)
}

// deleteDashboardsInTables is POST /api/dashboards/delete: several at once, all or none (as handleDeleteDashboards).
func (r *Router) deleteDashboardsInTables(w http.ResponseWriter, req *http.Request) {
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
	list := make([]store.IDRevision, 0, len(body.Dashboards))
	for _, d := range body.Dashboards {
		rev, ok := intRevision(d.Revision)
		switch {
		case d.ID == "":
			writeDevRefusal(w, "Every dashboard needs an id: {\"dashboards\": [{\"id\": \"...\", \"revision\": n}]}", http.StatusBadRequest)
			return
		case seen[d.ID]:
			writeDevRefusal(w, "Dashboard listed twice: "+d.ID, http.StatusBadRequest)
			return
		case !ok:
			writeDevRefusal(w, "Every dashboard needs its revision as an integer: {\"dashboards\": [{\"id\": \"...\", \"revision\": n}]}", http.StatusBadRequest)
			return
		}
		seen[d.ID] = true
		list = append(list, store.IDRevision{ID: d.ID, Revision: int64(rev)})
	}
	r.deleteInTables(w, req, list, "Nothing was deleted: ", "Nothing was deleted: one of those dashboards is no longer on HOPS. Reload the page.")
}

// deleteInTables checks every dashboard's lease, then deletes them all in one transaction. lead starts a lease
// refusal's words when several were asked for; gone is the answer when one is no longer there.
func (r *Router) deleteInTables(w http.ResponseWriter, req *http.Request, list []store.IDRevision, lead, gone string) {
	index, err := store.Index(req.Context(), r.storeDB)
	if err != nil {
		writeAPIError(w, tablesRefusal(err, "", gone))
		return
	}
	names := map[string]string{}
	for _, e := range index {
		names[e.ID] = e.Name
	}
	lw := leaseTokenOf(req)
	for _, x := range list {
		name, ok := names[x.ID]
		if !ok {
			writeAPIError(w, newAPIError(http.StatusNotFound, gone))
			return
		}
		if le := r.editLeaseRefusal(x.ID, configdoc.Obj{"id": x.ID, "name": name}, lw); le != nil {
			if lead != "" {
				text := lead + fmt.Sprint(le.body["error"])
				le.body["error"], le.body["detail"] = text, text
			}
			writeAPIError(w, le)
			return
		}
	}
	if err := store.DeleteDashboards(req.Context(), r.storeDB, list); err != nil {
		writeAPIError(w, tablesRefusal(err, "", gone, idsOf(list)...))
		return
	}
	resp := map[string]interface{}{"status": "ok"}
	if lead != "" {
		resp["deleted"] = len(list)
	}
	r.answerAfterTablesWrite(req, resp, nil)
	writeJSON(w, resp)
}

// reorderDashboardsInTables is PUT /api/dashboards/order {order: [every id once]}: one position each, no
// revision changes.
func (r *Router) reorderDashboardsInTables(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	if err := store.ReorderDashboards(req.Context(), r.storeDB, body.Order); err != nil {
		writeAPIError(w, tablesRefusal(err, "", dashboardGoneText))
		return
	}
	resp := map[string]interface{}{"status": "ok"}
	r.answerAfterTablesWrite(req, resp, nil)
	writeJSON(w, resp)
}

// dashboardSettingsFromTables is GET /api/dashboards/{id}/settings from the tables: the dashboard's own settings
// (absent = follow the global), what applies, and the global values.
func (r *Router) dashboardSettingsFromTables(w http.ResponseWriter, req *http.Request, id string) {
	tree, err := store.Assemble(req.Context(), r.storeDB, id)
	if err != nil {
		writeAPIError(w, tablesRefusal(err, id, dashboardGoneText))
		return
	}
	own := settingsObj(tree.Dashboard.Settings)
	overrides := map[string]interface{}{}
	for _, k := range settingJSONKeys() {
		overrides[k] = own[k] // nil when absent
	}
	eff := configdoc.Resolve(r.settings, configdoc.Obj{"id": id, "settings": own})
	inh := configdoc.Resolve(r.settings, configdoc.Obj{"id": id})
	effective := func(e configdoc.Effective) map[string]interface{} {
		return map[string]interface{}{
			"statusChecksEnabled":        e.StatusChecksEnabled,
			"statusCheckIntervalMinutes": e.StatusCheckIntervalMinutes,
			"statusCheckTimeoutSeconds":  e.StatusCheckTimeoutSeconds,
			"editIdleTimeoutMinutes":     e.EditIdleTimeoutMinutes,
			"animatedFolderBackgrounds":  e.AnimatedFolderBackgrounds,
		}
	}
	writeJSON(w, map[string]interface{}{"overrides": overrides, "effective": effective(eff), "inherited": effective(inh),
		"revision": tree.Dashboard.Revision})
}

// settingsObj is a dashboard's own settings in today's form (absent = follow the global), for configdoc.Resolve.
func settingsObj(s store.DashSettings) configdoc.Obj {
	own := configdoc.Obj{}
	if s.StatusChecksEnabled != nil {
		own["statusChecksEnabled"] = *s.StatusChecksEnabled
	}
	if s.StatusCheckIntervalMinutes != nil {
		own["statusCheckIntervalMinutes"] = float64(*s.StatusCheckIntervalMinutes)
	}
	if s.StatusCheckTimeoutSeconds != nil {
		own["statusCheckTimeoutSeconds"] = float64(*s.StatusCheckTimeoutSeconds)
	}
	if s.EditIdleTimeoutMinutes != nil {
		own["editIdleTimeoutMinutes"] = float64(*s.EditIdleTimeoutMinutes)
	}
	if s.AnimatedFolderBackgrounds != nil {
		own["animatedFolderBackgrounds"] = *s.AnimatedFolderBackgrounds
	}
	return own
}

// leaseDashboard is what the edit lease needs of dashboard id: its name and its edit idle timeout, from the
// tables once they hold the dashboards, else from the old document. A dashboard that isn't there is the 404.
func (r *Router) leaseDashboard(req *http.Request, id string) (configdoc.Obj, time.Duration, *apiError) {
	if r.storeDB == nil {
		stored, err := configdoc.Load(r.db)
		if err != nil {
			return nil, 0, loadErr(err)
		}
		d, ok := storedDashboards(stored)[id]
		if !ok {
			return nil, 0, newAPIError(http.StatusNotFound, dashboardGoneText)
		}
		return d, time.Duration(configdoc.Resolve(r.settings, d).EditIdleTimeoutMinutes) * time.Minute, nil
	}
	index, err := store.Index(req.Context(), r.storeDB)
	if err != nil {
		return nil, 0, tablesRefusal(err, id, dashboardGoneText)
	}
	for _, e := range index {
		if e.ID == id {
			d := configdoc.Obj{"id": e.ID, "name": e.Name, "settings": settingsObj(e.Settings)}
			return d, time.Duration(configdoc.Resolve(r.settings, d).EditIdleTimeoutMinutes) * time.Minute, nil
		}
	}
	return nil, 0, newAPIError(http.StatusNotFound, dashboardGoneText)
}
