package api

import (
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// handleDuplicateDashboard serves POST /api/dashboards/{id}/duplicate: a whole copy of the SAVED
// dashboard (every tab, folder and tile, its header, background and own settings), with fresh ids
// for the dashboard and everything in it. The copy is named by the copy rule (copyname.go:
// "<name> (Copy)", "(Copy 2)", …; a copy of a copy is numbered), gets a URL path made from that
// name that no dashboard uses (ensureUniqueDashboardPath: -2, -3, …), and goes right after the
// original in the dashboards' order. It is written through the normal path (pre-update backup,
// the dashboard checks and limits, the document-wide id check).
//
// Reading the original is enough, so a dashboard being edited elsewhere can still be duplicated:
// the copy is what was last saved (the caller says so when it holds unsaved changes).
func (r *Router) handleDuplicateDashboard(w http.ResponseWriter, id string) {
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		all := storedDashboards(stored)
		src, ok := all[id]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, "Not duplicated: the dashboard is no longer there (it was deleted somewhere else). Reload Settings › Dashboards.")
		}
		nd, ae := duplicateDashboard(stored, src)
		if ae != nil {
			return nil, nil, ae
		}
		// A folder stored below its minimum is copied at that size and kept, as in the original.
		keep := configdoc.StoredTileURLs(src)
		keep.KeepCopiedFolders(src, nd)
		if err := configdoc.VerifyDashboardKeeping(nd, keep); err != nil {
			return nil, nil, checkRefusal(err, "Not duplicated: ", duplicateFaultText)
		}
		placeAfter(stored, id, nd)
		return stored, map[string]interface{}{
			"id": nd["id"], "name": nd["name"], "path": nd["path"], "revision": 1,
		}, nil
	})
}

// duplicateFaultText is Duplicate's refusal when the copy fails HOPS's own check: a fault in HOPS (review 3.6c list r18,
// R18-6).
const duplicateFaultText = "Not duplicated: HOPS's own check found something in the copy that HOPS can't put right, so no copy was made. " + plainerr.FaultInHOPS + ": please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."

// duplicateDashboard builds the copy of src (not yet stored): fresh ids, copy name, free path.
func duplicateDashboard(stored, src configdoc.Obj) (configdoc.Obj, *apiError) {
	nd, err := deepCopyObj(src)
	if err != nil {
		return nil, plainAPIError(http.StatusInternalServerError, "Not duplicated: HOPS couldn't copy the dashboard", err)
	}
	newID, ae := newNodeID("dashboard")
	if ae != nil {
		return nil, ae
	}
	nd["id"] = newID
	nd["revision"] = 1
	tabs, _ := nd["tabs"].([]any)
	for i, t := range tabs {
		tm, ok := t.(configdoc.Obj)
		if !ok {
			continue
		}
		c, ae := cloneTabWithNewIDs(tm)
		if ae != nil {
			return nil, ae
		}
		tabs[i] = c
	}
	taken := map[string]bool{}
	for _, d := range storedDashboards(stored) {
		s, _ := d["name"].(string)
		taken[strings.TrimSpace(s)] = true
	}
	name, _ := src["name"].(string)
	nd["name"] = copyNameFitting(name, taken)
	list, _ := stored["dashboards"].([]any)
	nd["path"] = ensureUniqueDashboardPath(list, slugifyDashboardPath(nd["name"].(string)))
	return nd, nil
}

// copyNameFitting is the copy rule's name for a copy of `name`, kept within MaxDashboardNameRunes (nameFitting): a
// long original loses letters from the end of its own part, never the "(Copy N)" ending, and the result is still a
// name no dashboard uses.
func copyNameFitting(name string, taken map[string]bool) string {
	if c := copyName(name, taken, true); utf8.RuneCountInString(c) <= MaxDashboardNameRunes {
		return c
	}
	own := strings.TrimRight(copyEnding.ReplaceAllString(strings.TrimSpace(name), ""), " \t")
	return nameFitting(own, func(own string) string { return copyName(own, taken, true) })
}

// nameFitting is made(own), the name HOPS makes from own (the original's part of it) for a new dashboard, kept within
// MaxDashboardNameRunes: when it is longer, own loses letters from its end (never what made adds, such as "(Copy 2)"
// or "(2)"), and made is asked again, until the name fits. The one rule for it (tenet 12): Duplicate's copy name and
// Save as a new dashboard's numbered name both take it.
func nameFitting(own string, made func(own string) string) string {
	c := made(own)
	for {
		over := utf8.RuneCountInString(c) - MaxDashboardNameRunes
		if over <= 0 {
			return c
		}
		base := []rune(own)
		keep := max(len(base)-over, 1)
		if keep >= len(base) {
			return c // nothing of own left to take: what made adds is itself too long (never so for HOPS's endings)
		}
		own = strings.TrimRight(string(base[:keep]), " \t")
		c = made(own)
	}
}

// placeAfter adds nd to the stored dashboards right after the dashboard afterID in the display
// order, and renumbers every dashboard's order 0, 1, 2, … (order is not content: no revision is
// bumped).
func placeAfter(stored configdoc.Obj, afterID string, nd configdoc.Obj) {
	list, _ := stored["dashboards"].([]any)
	ds := make([]configdoc.Obj, 0, len(list)+1)
	for _, d := range list {
		if m, ok := d.(configdoc.Obj); ok {
			ds = append(ds, m)
		}
	}
	sort.SliceStable(ds, func(i, j int) bool {
		a, _ := toFloat(ds[i]["order"])
		b, _ := toFloat(ds[j]["order"])
		return a < b
	})
	out := make([]configdoc.Obj, 0, len(ds)+1)
	for _, d := range ds {
		out = append(out, d)
		if d["id"] == afterID {
			out = append(out, nd)
		}
	}
	for i, d := range out {
		d["order"] = i
	}
	stored["dashboards"] = append(list, nd)
}
