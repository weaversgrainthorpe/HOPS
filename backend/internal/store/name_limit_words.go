package store

import "github.com/weaversgrainthorpe/HOPS/internal/counted"

// HOPS's one refusal for a dashboard's or a tab's name longer than MaxDashboardNameRunes (phase 3.9 b13d; tenet 12: one
// set of words on every path that keeps such a name: the editor's Save, the Edit dashboard dialog's Save, Save as a new
// dashboard, Move or copy to…, a new dashboard, Discovery's add). From the reader's side (Ruling R29): which dashboard
// or tab, the limit, what to do, and, for one HOPS already has, where its name is changed (NameWhere, per path).

// NameTooLongCore is the part every one of them says, in one sentence as a save's refusals are. The Edit dashboard
// dialog's own check says exactly it (the frontend's dashboardNameProblem; shared cases:
// api/testdata/dashboard_name_path_rules.json).
var NameTooLongCore = "its name is longer than " + counted.Text(MaxDashboardNameRunes) + " characters, the most HOPS allows; " +
	"shorten it to " + counted.Text(MaxDashboardNameRunes) + " characters or fewer"

// NameWhere is where the reader changes the name a refusal is about, which ends its words (tooLongWhere).
type NameWhere int

const (
	// NameInFront: a new name typed in a dialog the reader is looking at: the words say no more than to shorten it.
	NameInFront NameWhere = iota
	// NameInEditMode: the name of a dashboard or tab HOPS already has (an editor's draft, or one Move or copy to…
	// writes): changed in edit mode on that dashboard.
	NameInEditMode
	// NameInEditDialog: the name of the dashboard the Edit dashboard dialog (Settings › Dashboards › Edit) saves:
	// changed in that dialog's own Dashboard name field. A tab's name isn't in that dialog: it is NameInEditMode's.
	NameInEditDialog
)

// DashboardNameTooLong is the refusal for the dashboard named name, ending with where its name is changed.
func DashboardNameTooLong(name string, where NameWhere) string {
	return "Dashboard " + quotedText(nameOr(name)) + ": " + NameTooLongCore + tooLongWhere(PlaceDashboard, where)
}

// TabNameTooLong is the refusal for the tab named tab on the dashboard named dashboard ("" when the words can't name
// it: a new tab Discovery adds to a dashboard it names by its id), ending as for DashboardNameTooLong.
func TabNameTooLong(dashboard, tab string, where NameWhere) string {
	at := "Tab " + quotedText(nameOr(tab))
	if dashboard != "" {
		at = "Dashboard " + quotedText(nameOr(dashboard)) + ", tab " + quotedText(nameOr(tab))
	}
	if where == NameInEditDialog {
		where = NameInEditMode
	}
	return at + ": " + NameTooLongCore + tooLongWhere(PlaceTab, where)
}

// tooLongWhere ends the refusal: where the name is changed, then "try again".
func tooLongWhere(kind string, where NameWhere) string {
	switch where {
	case NameInEditMode:
		return " (in edit mode on that dashboard, click " + placePencil(kind, false) + "), then try again."
	case NameInEditDialog:
		return " (in Dashboard name, under Name in this dialog), then try again."
	}
	return ", then try again."
}
