package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Move to, Copy to and their Undo: both dashboards'
// rows in ONE transaction (store.SaveDashboards), with today's checks: the wire form's format, both edit leases,
// both revisions (re-checked inside the transaction), the target tab or folder still there. A move gives the
// items (or whole tabs) away first, so the dashboard receiving them finds their ids free.

// The answers when one of the two dashboards is gone.
const (
	transferSourceGone = "The dashboard you are moving or copying from is no longer on HOPS. Reload the page."
	transferTargetGone = "The dashboard you are moving or copying to is no longer on HOPS. Reload the page."
	undoGone           = "Can't undo the move: one of its 2 dashboards no longer exists. Nothing was changed."
)

// transferSide is one of the two dashboards as stored, and the revision the page made its change from.
type transferSide struct {
	tree *store.Tree
	rev  int
}

// readTransferSides reads the two dashboards and checks, before anything is written, what the store can't: each
// edit lease, and each revision (a stale one is the conflict naming that dashboard; the store checks it again
// inside the transaction). gone are the words for each when it isn't there.
func (r *Router) readTransferSides(req *http.Request, ids [2]string, revs [2]any, gone [2]string,
	conflict func(id, name string, cur int) *apiError) ([2]transferSide, *apiError) {
	var out [2]transferSide
	for i, id := range ids {
		tree, err := store.Assemble(req.Context(), r.storeDB, id)
		if errors.Is(err, store.ErrNoDashboard) {
			return out, newAPIError(http.StatusNotFound, gone[i])
		}
		if err != nil {
			return out, tablesRefusal(err, id, gone[i])
		}
		out[i].tree = tree
	}
	lw := leaseTokenOf(req)
	for i, id := range ids {
		if le := r.editLeaseRefusal(id, configdoc.Obj{"id": id, "name": out[i].tree.Dashboard.Name}, lw); le != nil {
			return out, le
		}
	}
	for i, id := range ids {
		cur := int(out[i].tree.Dashboard.Revision)
		in, ok := intRevision(revs[i])
		if !ok || in != cur {
			return out, conflict(id, out[i].tree.Dashboard.Name, cur)
		}
		out[i].rev = in
	}
	return out, nil
}

// namedConflict is the conflict for dashboard id, naming it (the page says which of the two changed).
func namedConflict(id, name string, cur int) *apiError {
	e := conflictError(id, cur)
	e.body["dashboardName"] = name
	return e
}

// sideRefusal is a store error as the answer, a conflict naming its dashboard.
func sideRefusal(err error, names map[string]string, gone string) *apiError {
	ids := make([]string, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ae := tablesRefusal(err, "", gone, ids...)
	if id, _ := ae.body["dashboardId"].(string); ae.status == http.StatusConflict && id != "" {
		ae.body["dashboardName"] = names[id]
	}
	return ae
}

// transferInTables is POST /api/dashboards/transfer on the tables.
func (r *Router) transferInTables(w http.ResponseWriter, req *http.Request) {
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
	if n, ok := intRevision(body.Format); !ok || n != store.ReadFormat {
		writeAPIError(w, formatRefusal())
		return
	}
	sides, ae := r.readTransferSides(req, [2]string{body.SourceID, body.TargetID}, [2]any{body.SourceRevision, body.TargetRevision},
		[2]string{transferSourceGone, transferTargetGone}, namedConflict)
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	src, dst := sides[0].tree.Dashboard, sides[1].tree.Dashboard
	// Both dashboards pass the checks their Undo and the editor's Save make (one rule, b13e): a name an upgrade kept
	// longer than HOPS allows is refused here, naming that dashboard and what to do, rather than letting the move
	// succeed and its Undo be refused. Checked before anything moves, as stored; nothing is written.
	for i, d := range []*store.Dashboard{src, dst} {
		if ae := r.tablesDashboardChecks(req.Context(), d, d, store.NameInEditMode, sides[1-i].tree.Dashboard); ae != nil {
			ae.body["dashboardId"] = d.ID
			writeAPIError(w, ae)
			return
		}
	}
	var newIDs []string
	var kept map[string]store.KeptBox
	if len(body.TabIDs) > 0 {
		newIDs, kept, ae = transferTabsOn(src, dst, body, want)
	} else {
		newIDs, kept, ae = transferItemsOn(src, dst, body, want)
	}
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	// What a moved item holds that its new place hides (decision 4, e.g. a folder's most per page once it is on a
	// tab) is left out, and said.
	dropped := store.DropHidden(dst)
	writes := []store.Write{{Dashboard: dst, Base: int64(sides[1].rev), CopyKept: kept}}
	var unchanged []store.IDRevision
	if body.Mode == "move" {
		writes = append([]store.Write{{Dashboard: src, Base: int64(sides[0].rev)}}, writes...)
	} else {
		unchanged = []store.IDRevision{{ID: src.ID, Revision: int64(sides[0].rev)}}
	}
	trees, err := store.SaveDashboards(req.Context(), r.storeDB, store.MoveOrCopy, writes, unchanged)
	if err != nil {
		writeAPIError(w, sideRefusal(err, map[string]string{src.ID: src.Name, dst.ID: dst.Name}, transferTargetGone))
		return
	}
	resp := map[string]interface{}{"sourceRevision": sides[0].rev, "targetRevision": trees[len(trees)-1].Dashboard.Revision}
	if body.Mode == "move" {
		resp["sourceRevision"] = trees[0].Dashboard.Revision
	} else {
		resp["newIds"] = newIDs
	}
	var notes []string
	if len(dropped) > 0 {
		notes = append(notes, droppedWords(dropped))
	}
	r.answerAfterTablesWrite(req, resp, notes)
	writeJSON(w, resp)
}

// copyOf is a deep copy of item it with fresh ids for it and everything it holds; kept gains, by the copy's id, the
// open box and minimum of a tab-level folder stored below its minimum (the copy at that size is kept so, as its
// original).
func copyOf(it *store.Item, kept map[string]store.KeptBox, stored map[string]store.KeptBox) (*store.Item, *apiError) {
	b, err := json.Marshal(it)
	if err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tiles and folders", err)
	}
	var c store.Item
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tiles and folders", err)
	}
	var ae *apiError
	var fresh func(x, orig *store.Item)
	fresh = func(x, orig *store.Item) {
		if ae != nil {
			return
		}
		prefix := "entry"
		if x.Kind == store.KindFolder {
			prefix = "folder"
		}
		if x.ID, ae = newNodeID(prefix); ae != nil {
			return
		}
		if p, ok := stored[orig.ID]; ok {
			kept[x.ID] = p
		}
		if x.Folder != nil {
			for i := range x.Folder.Items {
				fresh(x.Folder.Items[i], orig.Folder.Items[i])
			}
		}
	}
	fresh(&c, it)
	if ae != nil {
		return nil, ae
	}
	return &c, nil
}

// nameKind is what a copy's name clashes with: folders with folders, tiles with tiles (copyname.go).
func nameKind(it *store.Item) string {
	if it.Kind == store.KindFolder {
		return "folder"
	}
	return "tile"
}

// transferItemsOn moves or copies the items want of src (in the caller's order) into dst's target tab (below
// everything there with atEnd, else the first free cells) or folder (at the end of its list, a folder closed), in
// place. The answer is the copies' ids, in the caller's order, and the copies' folders kept below their minimum.
func transferItemsOn(src, dst *store.Dashboard, body transferRequest, want map[string]bool) ([]string, map[string]store.KeptBox, *apiError) {
	// The ticked items, each with the list it is in.
	found := map[string]*store.Item{}
	from := map[string]*[]*store.Item{}
	var walk func(list *[]*store.Item)
	walk = func(list *[]*store.Item) {
		for _, it := range *list {
			if want[it.ID] {
				found[it.ID], from[it.ID] = it, list
			}
			if it.Folder != nil {
				walk(&it.Folder.Items)
			}
		}
	}
	for _, t := range src.Tabs {
		walk(&t.Items)
	}
	for _, id := range body.NodeIDs {
		if found[id] == nil {
			return nil, nil, newAPIError(http.StatusBadRequest, "One of the ticked tiles or folders is no longer on that dashboard. Reload the page and try again.")
		}
	}
	for _, id := range body.NodeIDs {
		f := found[id]
		if f.Folder == nil {
			continue
		}
		inside := false
		(&store.Dashboard{Tabs: []*store.Tab{{Items: f.Folder.Items}}}).Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			inside = inside || want[it.ID]
		})
		if inside {
			return nil, nil, newAPIError(http.StatusBadRequest, fmt.Sprintf(
				"Some of the ticked tiles and folders are inside the ticked folder %s: untick them, then try again.", plainerr.Quoted(itemLabel(f))))
		}
	}
	// Where they go.
	var tab *store.Tab
	for _, t := range dst.Tabs {
		if t.ID == body.Target.TabID {
			tab = t
		}
	}
	if tab == nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "The tab you chose is no longer on that dashboard. Reload the page and choose again.")
	}
	list := &tab.Items
	if body.Target.FolderID != "" {
		var folder *store.Item
		(&store.Dashboard{Tabs: []*store.Tab{tab}}).Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if it.ID == body.Target.FolderID && it.Folder != nil {
				folder = it
			}
		})
		if folder == nil {
			return nil, nil, newAPIError(http.StatusBadRequest, "The folder you chose is no longer on that tab. Reload the page and choose again.")
		}
		list = &folder.Folder.Items
	}
	tabLevel := body.Target.FolderID == ""
	space := tabSpace(tab)
	minY := 0.0
	if tabLevel {
		if body.Target.AtEnd {
			minY = math.Ceil(space.bottom) // the bottom before anything moves
		}
	}
	namer := newNamesCopyNamer(true)
	for _, it := range *list {
		namer.addName(nameKind(it), it.Name)
	}
	kept := map[string]store.KeptBox{}
	stored := store.TabFolderBoxes(src)
	var newIDs []string
	for _, id := range body.NodeIDs {
		n := found[id]
		if body.Mode == "copy" {
			c, ae := copyOf(n, kept, stored)
			if ae != nil {
				return nil, nil, ae
			}
			c.Name = namer.nameFor(nameKind(c), c.Name) // "(Copy)" only when the name is taken there; a move never renames
			newIDs = append(newIDs, c.ID)
			n = c
		}
		if tabLevel {
			w, h, _ := store.TabSpan(n) // the tables hold no other size
			b := space.placeCells(minY, float64(w), float64(h))
			p := &store.Placement{X: int(b.x), Y: int(b.y)}
			if n.Folder != nil || (n.Note != nil && n.Placement != nil && n.Placement.W > 0) {
				p.W, p.H = int(b.w), int(b.h) // a folder's open box, a wide note's own box; a tile is its size's square
			}
			n.Placement = p
		} else {
			// Into a folder: appended to its list, with no place of its own; a folder lands closed (only one can be
			// open in a folder).
			n.Placement = nil
			if n.Folder != nil {
				n.Folder.Open = false
			}
		}
		*list = append(*list, n)
	}
	if !tabLevel {
		// Its tab-level box grows to what it now holds; never refused for room (the neighbours go below it).
		store.GrowFolderHolding(tab, body.Target.FolderID)
	}
	if body.Mode == "move" {
		for _, id := range body.NodeIDs {
			l := from[id]
			*l = removeItem(*l, id)
		}
	}
	return newIDs, kept, nil
}

// removeItem is list without the item id.
func removeItem(list []*store.Item, id string) []*store.Item {
	out := make([]*store.Item, 0, len(list))
	for _, it := range list {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

// itemLabel is an item's name for a message, "Untitled" when it has none.
func itemLabel(it *store.Item) string {
	return configdoc.Untitled(it.Name)
}

// transferTabsOn moves or copies the tabs want of src (in src's order) to the end of dst's tabs, in place. A copy
// gets fresh ids for the tab and everything on it, and "(Copy)" when dst has a tab by its name. A move that would
// leave src with no tab is refused (a dashboard keeps at least one, as Delete's rule).
func transferTabsOn(src, dst *store.Dashboard, body transferRequest, want map[string]bool) ([]string, map[string]store.KeptBox, *apiError) {
	var picked, left []*store.Tab
	for _, t := range src.Tabs {
		if want[t.ID] {
			picked = append(picked, t)
		} else {
			left = append(left, t)
		}
	}
	if len(picked) != len(want) {
		return nil, nil, newAPIError(http.StatusBadRequest, "One of the ticked tabs is no longer on that dashboard. Reload the page and try again.")
	}
	if body.Mode == "move" && len(left) == 0 {
		return nil, nil, newAPIError(http.StatusBadRequest, fmt.Sprintf(
			"Can't move every tab off the dashboard %s: a dashboard needs at least one tab. Nothing was moved.", plainerr.Quoted(untitled(src.Name))))
	}
	namer := newNamesCopyNamer(false)
	for _, t := range dst.Tabs {
		namer.addName("", t.Name)
	}
	kept := map[string]store.KeptBox{}
	stored := store.TabFolderBoxes(src)
	var newIDs []string
	for _, t := range picked {
		n := t
		if body.Mode == "copy" {
			b, err := json.Marshal(t)
			if err != nil {
				return nil, nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tab", err)
			}
			var c store.Tab
			if err := json.Unmarshal(b, &c); err != nil {
				return nil, nil, plainAPIError(http.StatusInternalServerError, "Couldn't copy the tab", err)
			}
			var ae *apiError
			if c.ID, ae = newNodeID("tab"); ae != nil {
				return nil, nil, ae
			}
			for i, it := range t.Items {
				if c.Items[i], ae = copyOf(it, kept, stored); ae != nil {
					return nil, nil, ae
				}
			}
			c.Name = namer.nameFor("", c.Name)
			newIDs = append(newIDs, c.ID)
			n = &c
		}
		dst.Tabs = append(dst.Tabs, n)
	}
	if body.Mode == "move" {
		src.Tabs = left
	}
	return newIDs, kept, nil
}

// undoInTables is POST /api/dashboards/transfer/undo on the tables: both dashboards back to the copies the page
// held before the move, in one transaction, only while neither has changed since (each revision must still be the
// one the move left) and only where a move changes anything (the items, or for kind "tabs" whole tabs).
func (r *Router) undoInTables(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Source wireUndoSide `json:"source"`
		Target wireUndoSide `json:"target"`
		Kind   string       `json:"kind"`
		Format any          `json:"format"`
	}
	if ae := decodeBody(w, req, 2*maxDashboardBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	bad := func(msg string) { writeDevRefusal(w, msg, http.StatusBadRequest) }
	switch {
	case body.Source.ID == "" || body.Target.ID == "":
		bad("source.id and target.id are required")
		return
	case body.Source.ID == body.Target.ID:
		writeAPIError(w, sameDashboardRefusal())
		return
	case len(body.Source.Dashboard) == 0 || len(body.Target.Dashboard) == 0:
		bad("source.dashboard and target.dashboard are required")
		return
	case body.Kind != "" && body.Kind != "tabs":
		bad(`kind must be "tabs" or left out`)
		return
	}
	if n, ok := intRevision(body.Format); !ok || n != store.ReadFormat {
		writeAPIError(w, formatRefusal())
		return
	}
	sent := [2]wireUndoSide{body.Source, body.Target}
	var in [2]*store.Dashboard
	for i, side := range sent {
		d, ae := decodeWireDashboard(side.Dashboard, side.ID)
		if ae != nil {
			writeAPIError(w, ae)
			return
		}
		if d.ID != side.ID {
			bad("Dashboard id in body does not match its id: " + side.ID)
			return
		}
		in[i] = d
	}
	sides, ae := r.readTransferSides(req, [2]string{body.Source.ID, body.Target.ID}, [2]any{body.Source.Revision, body.Target.Revision},
		[2]string{undoGone, undoGone}, func(id, name string, cur int) *apiError {
			return undoConflict(id, configdoc.Obj{"id": id, "name": name}, cur)
		})
	if ae != nil {
		writeAPIError(w, ae)
		return
	}
	// An undo puts back only what a move changes; everything else must be as stored. A dashboard's own settings
	// are never part of a move, and the page leaves them out of its copies: each side keeps its stored ones.
	var prevs, ins [2]configdoc.Obj
	for i := range sides {
		in[i].Settings = sides[i].tree.Dashboard.Settings
		var err error
		if prevs[i], err = wireObj(sides[i].tree.Dashboard); err == nil {
			ins[i], err = wireObj(in[i])
		}
		if err != nil {
			writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Couldn't undo the move, nothing was changed", err))
			return
		}
	}
	if body.Kind == "tabs" {
		if ae := undoOnlyMovedTabsDiffer(prevs, ins, [2]string{body.Source.ID, body.Target.ID}); ae != nil {
			writeAPIError(w, ae)
			return
		}
	} else {
		for i := range sides {
			if ae := undoOnlyItemsDiffer(prevs[i], ins[i]); ae != nil {
				ae.body["dashboardId"] = sent[i].ID
				writeAPIError(w, ae)
				return
			}
		}
	}
	for i := range sides {
		if ae := r.tablesDashboardChecks(req.Context(), in[i], sides[i].tree.Dashboard, store.NameInEditMode, sides[1-i].tree.Dashboard); ae != nil {
			ae.body["dashboardId"] = sent[i].ID
			writeAPIError(w, ae)
			return
		}
	}
	// The dashboard giving the items back first (the move's target), so the one receiving them finds their ids free.
	trees, err := store.SaveDashboards(req.Context(), r.storeDB, store.UndoMove, []store.Write{
		{Dashboard: in[1], Base: int64(sides[1].rev)}, {Dashboard: in[0], Base: int64(sides[0].rev)}}, nil)
	if err != nil {
		names := map[string]string{in[0].ID: sides[0].tree.Dashboard.Name, in[1].ID: sides[1].tree.Dashboard.Name}
		ae := sideRefusal(err, names, undoGone)
		if id, _ := ae.body["dashboardId"].(string); ae.status == http.StatusConflict && id != "" {
			ae = undoConflict(id, configdoc.Obj{"id": id, "name": names[id]}, int(ae.body["currentRevision"].(int)))
		}
		writeAPIError(w, ae)
		return
	}
	resp := map[string]interface{}{"sourceRevision": trees[1].Dashboard.Revision, "targetRevision": trees[0].Dashboard.Revision}
	r.answerAfterTablesWrite(req, resp, nil)
	writeJSON(w, resp)
}

// wireUndoSide is one dashboard of an undo: the wire tree as it was before the move, and the revision the move
// left it at.
type wireUndoSide struct {
	ID        string          `json:"id"`
	Revision  any             `json:"revision"`
	Dashboard json.RawMessage `json:"dashboard"`
}

// wireObj is d's wire tree as plain JSON values, to compare what an undo would change field by field.
func wireObj(d *store.Dashboard) (configdoc.Obj, error) {
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	var o configdoc.Obj
	return o, json.Unmarshal(b, &o)
}

// dashboardPartWords and tabPartWords name a part of a dashboard or a tab the way its dialog shows it (review 3.12 N1:
// never the field's key); a part with no name there is "a part".
func dashboardPartWords(key string) string {
	switch key {
	case "name":
		return "the name"
	case "path":
		return "the address"
	case "adminOnly":
		return `the setting "Admin only"`
	case "newItemSize":
		return `the setting "Size for new tiles and folders"`
	case "header":
		return "the header"
	case "background":
		return "the background"
	case "settings":
		return "the settings"
	}
	return "a part"
}

func tabPartWords(key string) string {
	switch key {
	case "name":
		return "the name"
	case "icon", "iconBgColor":
		return "the icon"
	case "color", "opacity", "textOpacity", "iconOpacity", "textColor":
		return "the colours"
	case "stopsStatusChecks":
		return `the setting "Status checks for tiles in this tab"`
	case "background":
		return "the background"
	}
	return "a part"
}

// undoOnlyItemsDiffer is the check of an Undo of a move of items, on the wire tree: the dashboard's own fields and every tab's
// (all but its items) must be as stored, the tabs the same, in the same order. nil when only items differ.
func undoOnlyItemsDiffer(prev, in configdoc.Obj) *apiError {
	name := dashboardLabel(prev)
	refuse := func(what string) *apiError {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Can't undo the move: it would change %s of the dashboard %s, which a move never changes. Nothing was changed.", what, plainerr.Quoted(name)))
	}
	for _, k := range unionKeys(prev, in) {
		if k == "tabs" || k == "revision" || k == "position" {
			continue
		}
		if !sameJSON(prev[k], in[k]) {
			return refuse(dashboardPartWords(k))
		}
	}
	pt, _ := prev["tabs"].([]any)
	it, _ := in["tabs"].([]any)
	if len(it) != len(pt) {
		return refuse("the tabs")
	}
	for i := range pt {
		ptab, _ := pt[i].(configdoc.Obj)
		itab, _ := it[i].(configdoc.Obj)
		if ptab == nil || itab == nil || ptab["id"] != itab["id"] {
			return refuse("the tabs")
		}
		for _, k := range unionKeys(ptab, itab) {
			if k != "items" && !sameJSON(ptab[k], itab[k]) {
				tn, _ := ptab["name"].(string)
				return refuse(tabPartWords(k) + " of the tab " + plainerr.Quoted(untitled(tn)))
			}
		}
	}
	return nil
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
	// Format is the wire form the page sends (store.ReadFormat).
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

// sameDashboardRefusal is the refusal of a move, copy or undo between a dashboard and itself.
func sameDashboardRefusal() *apiError {
	return newAPIError(http.StatusBadRequest, "That's the same dashboard: drag the tiles and folders where you want them instead.")
}

// transferRequestProblem checks a move or copy's request before anything is read (both storages): the mode, the
// two dashboards, and the items (or whole tabs) listed once each, with a target tab for items and none for tabs.
// The answer is the set of ids listed. Only a fault in the page sends any other request (devRefusal).
func transferRequestProblem(body *transferRequest) (map[string]bool, *apiError) {
	bad := func(msg string) (map[string]bool, *apiError) { return nil, devRefusal(msg, http.StatusBadRequest) }
	switch {
	case body.Mode != "move" && body.Mode != "copy":
		return bad(`mode must be "move" or "copy"`)
	case body.SourceID == "" || body.TargetID == "":
		return bad("sourceId and targetId are required")
	case body.SourceID == body.TargetID:
		return nil, sameDashboardRefusal()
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

// undoConflict is the 409 for an undo whose dashboard changed since the
// transfer: it names the dashboard, and says nothing was changed.
func undoConflict(id string, d configdoc.Obj, cur int) *apiError {
	e := conflictError(id, cur)
	e.body["dashboardName"] = dashboardLabel(d)
	e.body["detail"] = fmt.Sprintf("Can't undo the move: the dashboard %s has changed since. Nothing was changed.", plainerr.Quoted(dashboardLabel(d)))
	return e
}

// undoOnlyTabsDiffer is undoOnlyItemsDiffer for the undo of a move of whole
// tabs: the dashboard's own fields must be as stored, and every tab in both
// (by id) must be exactly as stored, in the same order; only whole tabs may
// be added or taken away (the ones the move took). nil when only that differs.
func undoOnlyTabsDiffer(prev, in configdoc.Obj) (added, removed []string, ae *apiError) {
	name := dashboardLabel(prev)
	refuse := func(what string) *apiError {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Can't undo the move: it would change %s of the dashboard %s, which a move of tabs never changes. Nothing was changed.", what, plainerr.Quoted(name)))
	}
	for _, k := range unionKeys(prev, in) {
		// position: the dashboard's place in the list, which the save keeps from the stored dashboard.
		if k == "tabs" || k == "revision" || k == "position" {
			continue
		}
		pv, inPrev := prev[k]
		iv, inBody := in[k]
		if inPrev != inBody || !sameJSON(pv, iv) {
			return nil, nil, refuse(dashboardPartWords(k))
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
			return nil, nil, refuse("the tab " + plainerr.Quoted(untitled(tn)))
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
// sides (index 0 the source, 1 the target; ins as the undo sends them, ids
// their ids): each side passes
// undoOnlyTabsDiffer, and the tabs the source gets back are exactly the
// tabs the target gives up (none added to the target, none taken from the
// source).
func undoOnlyMovedTabsDiffer(prevs, ins [2]configdoc.Obj, ids [2]string) *apiError {
	var diffs [2]struct{ added, removed []string }
	for i := range ins {
		a, r, ae := undoOnlyTabsDiffer(prevs[i], ins[i])
		if ae != nil {
			ae.body["dashboardId"] = ids[i]
			return ae
		}
		diffs[i].added, diffs[i].removed = a, r
	}
	back, gone := append([]string(nil), diffs[0].added...), append([]string(nil), diffs[1].removed...)
	sort.Strings(back)
	sort.Strings(gone)
	if len(back) == 0 || len(diffs[0].removed) > 0 || len(diffs[1].added) > 0 || !sameJSON(back, gone) {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf(
			"Can't undo the move: the tabs it would give back to %s are not the tabs it would take from %s. Nothing was changed.",
			plainerr.Quoted(dashboardLabel(prevs[0])), plainerr.Quoted(dashboardLabel(prevs[1]))))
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

// tabSpace is tab's occupied cells, for placing what lands on it (Move to, Copy to, Discovery's Add).
func tabSpace(tab *store.Tab) *freeSpace {
	space := &freeSpace{cols: configdoc.RootColumns, budget: freeCellBudget}
	for _, it := range tab.Items {
		if w, h, ok := store.TabSpan(it); ok && it.Placement != nil {
			space.add(box{float64(it.Placement.X), float64(it.Placement.Y), float64(w), float64(h)})
		}
	}
	return space
}
