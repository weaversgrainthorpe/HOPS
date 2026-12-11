package api

import (
	"fmt"
	"net/http"
)

// A Discovery row's tile is checked on its own, by the checks a normal tile save runs (rowTileProblems), when the row
// is saved in Edit… and again when it is added. A refusal names the row by its name and address, never by an id: the
// tile does not exist yet, so an id would point at nothing the admin can find.

// rowTileRefusal is the 400 for a row whose tile is refused at Add, ending with rowAddHint.
func rowTileRefusal(name, address, problem string) *apiError {
	return rowRefusal(name, address, problem, rowAddHint)
}

// rowRefusal is the 400 for a row whose settings are refused, named by its name and address, ending with hint
// (rowAddHint at Add, rowSaveHint at Save in Edit…, "" when problem says what to do).
func rowRefusal(name, address, problem, hint string) *apiError {
	where := fmt.Sprintf("%q", name)
	if address != "" {
		where += " at " + address
	}
	return newAPIError(http.StatusBadRequest, fmt.Sprintf("The settings for %s were refused: %s.%s", where, problem, hint))
}

// rowAddHint ends a refusal at Add; at Save in Edit… (the dialog is open) it is
// replaced by rowSaveHint.
const (
	rowAddHint  = " Click Edit… on that row and change it."
	rowSaveHint = " Change it and click Save."
)

// fieldLabels maps a tile's JSON key to the tile dialog's label, longest first. Nothing in HOPS reads it since the
// old scan routes went (phase 3.7b b18: a row's tile is now refused in store.CheckDashboard's words, as every tile
// save); it is kept only because the plainWordsGuard test reads it, until that guard's change (guards-3.7-b18.patch)
// is approved, when it goes.
var fieldLabels = []struct{ key, label string }{
	{"statusCheck.timeoutSeconds", "Status check › Wait for an answer for"},
	{"statusCheck.upCodes", "Status check › Only these answer codes"},
	{"statusCheck.mustContain", "Status check › Page must contain"},
	{"statusCheck.enabled", "Status check"},
	{"statusCheck", "Status check"},
	{"awayUrl", "Away address"},
	{"textColor", "Text colour"},
	{"iconUrl", "Icon"},
	{"openMode", "When clicked, open"},
	{"description", "Description"},
	{"size", "Size"},
	{"url", "Address"},
}
