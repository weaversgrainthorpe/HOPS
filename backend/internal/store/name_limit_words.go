package store

import "github.com/weaversgrainthorpe/HOPS/internal/counted"

// HOPS's one refusal for a dashboard's or a tab's name longer than MaxDashboardNameRunes (phase 3.9 b13d; tenet 12: one
// set of words on every path that keeps such a name: the editor's Save, Save as a new dashboard, Move or copy to…, a
// new dashboard, Discovery's add). From the reader's side (Ruling R29): which dashboard or tab, the limit, what to do,
// and, for one HOPS already has, where its name is changed.

// NameTooLongCore is the part every one of them says, in one sentence as a save's refusals are. The Edit dashboard
// dialog's own check says exactly it (the frontend's dashboardNameProblem; shared cases:
// api/testdata/dashboard_name_path_rules.json).
var NameTooLongCore = "its name is longer than " + counted.Text(MaxDashboardNameRunes) + " characters, the most HOPS allows; " +
	"shorten it to " + counted.Text(MaxDashboardNameRunes) + " characters or fewer"

// DashboardNameTooLong is the refusal for the dashboard named name. kept: a dashboard HOPS already has (an editor's
// draft, or one Move or copy to… writes), so the words say where its name is changed; false for a new name typed in a
// dialog, which the reader is looking at.
func DashboardNameTooLong(name string, kept bool) string {
	return "Dashboard " + quotedText(nameOr(name)) + ": " + NameTooLongCore + tooLongWhere(PlaceDashboard, kept)
}

// TabNameTooLong is the refusal for the tab named tab on the dashboard named dashboard ("" when the words can't name
// it: a new tab Discovery adds to a dashboard it names by its id). kept as for DashboardNameTooLong.
func TabNameTooLong(dashboard, tab string, kept bool) string {
	where := "Tab " + quotedText(nameOr(tab))
	if dashboard != "" {
		where = "Dashboard " + quotedText(nameOr(dashboard)) + ", tab " + quotedText(nameOr(tab))
	}
	return where + ": " + NameTooLongCore + tooLongWhere(PlaceTab, kept)
}

// tooLongWhere ends the refusal: where the name of a dashboard or tab HOPS already has is changed (kept), then "try
// again".
func tooLongWhere(kind string, kept bool) string {
	if !kept {
		return ", then try again."
	}
	return " (in edit mode on that dashboard, click " + placePencil(kind, false) + "), then try again."
}
