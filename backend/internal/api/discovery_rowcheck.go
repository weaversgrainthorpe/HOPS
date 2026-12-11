package api

import (
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// A Discovery row's tile is checked on its own, by the checks a normal tile
// save runs (VerifyDashboard, the icon-address and description bounds), when
// the row is saved (Done) and again when it is added. A refusal names the row
// by its name and address and the field by the tile dialog's label, never by
// an id or a JSON key: the tile does not exist yet, so an id would point at
// nothing the admin can find.

// rowCheckID is the stand-in tile's id while it is checked (stripped from messages).
const rowCheckID = "row-tile-being-checked"

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): rowCheckForTest stands in for HOPS's own check of
// a row's tile, so a test can give it a problem no field of the tile dialog holds.
var rowCheckForTest func(configdoc.Obj) error

// rowCheckFault is rowTileProblem's answer when HOPS's own check finds something no field of the tile dialog holds: a
// fault in HOPS, which the admin can't change, so its refusal has no "change it" (review 3.6c list r18, R18-1, R18-2).
const rowCheckFault = "HOPS's own check found something in them that HOPS can't put right. " + plainerr.FaultInHOPS + ": please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason

// rowTileProblem returns why tile can't be saved, in the dialog's words, or "": rowCheckFault when the admin can't
// change what caused it, any other answer when a field of the dialog can.
func rowTileProblem(tile configdoc.Obj) string {
	t := make(configdoc.Obj, len(tile))
	for k, v := range tile {
		t[k] = v
	}
	t["id"] = rowCheckID
	t["name"] = "" // the row is named by the caller
	span, ok := configdoc.SizeSpan(t["size"])
	if !ok {
		span, _ = configdoc.SizeSpan("medium") // the size itself is reported below
	}
	t["placement"] = configdoc.Obj{"x": 0, "y": 0, "w": float64(span), "h": float64(span)}
	settings := configdoc.Obj{}
	for _, k := range settingJSONKeys() {
		settings[k] = nil
	}
	tab := newTab("row-check-tab", "Check")
	tab["root"].(configdoc.Obj)["children"] = []any{t}
	d := configdoc.Obj{
		"id": "row-check", "name": "Check", "path": "/row-check", "revision": 1, "order": 0,
		"settings": settings, "tabs": []any{tab},
	}
	if ae := descriptionBoundsError(d, nil); ae != nil {
		return "Description is longer than " + counted.Text(maxDescriptionRunes) + " characters"
	}
	// Task 195: the same rule as every save: never a picture at an outside address (Edit… and Add).
	if outsidePictureError(d) != nil {
		return "Icon: it is a picture at a web address on another site, and HOPS only shows its own copy of a picture (copy it in with From address on Settings › Icons, then choose the copy)"
	}
	if ie := iconURLBoundsError(d, nil); ie != nil {
		u, _ := t["iconUrl"].(string)
		return "Icon: its image address can't be used (" + iconURLProblem(u) + ")"
	}
	if unknown := configdoc.UnknownFields(d); len(unknown) > 0 {
		// The setting's own name, under the setting it sits inside (the row's form names Status check's own settings).
		u := unknown[0]
		name := u.Key
		switch u.Under {
		case "":
		case "statusCheck":
			name = "statusCheck › " + u.Key
		default:
			name = u.Under + "." + u.Key
		}
		return "HOPS doesn't recognise the setting " + dialogWords(name)
	}
	verify := configdoc.VerifyDashboard
	if rowCheckForTest != nil {
		verify = rowCheckForTest
	}
	if err := verify(d); err != nil {
		var ve *configdoc.VerifyError
		if errors.As(err, &ve) && len(ve.Problems) > 0 {
			// A problem with a setting of the tile dialog is named by its label (the admin can change it there); any
			// other is HOPS's own check finding a fault in HOPS, kept off the screen (review 3.6c list r17, R17-2).
			if ve.PlainWords() || namesADialogField(ve.Problems[0]) {
				return dialogWords(ve.Problems[0])
			}
		}
		slog.Warn("discovery: a row's tile fails HOPS's own check", "component", "discovery", "problems", verifyProblems(err))
		return rowCheckFault
	}
	return ""
}

// namesADialogField is whether a check's problem about the row's tile is about one of the tile dialog's settings
// (fieldLabels), so dialogWords names it by the dialog's label.
func namesADialogField(p string) bool {
	return fieldKeyRE.MatchString(rowCheckPrefix.ReplaceAllString(p, ""))
}

// rowTileRefusal is the 400 for a row whose tile is refused; it ends with rowAddHint only when the admin can change what
// caused it (any problem but rowCheckFault).
func rowTileRefusal(name, address, problem string) *apiError {
	return rowRefusal(name, address, problem, rowAddHint)
}

// rowRefusal is the 400 for a row whose settings are refused, named by its name and address, ending with hint
// (rowAddHint at Add, rowSaveHint at Save in Edit…, "" when problem says what to do) unless HOPS's own check found a
// fault the admin can't change (rowCheckFault).
func rowRefusal(name, address, problem, hint string) *apiError {
	where := fmt.Sprintf("%q", name)
	if address != "" {
		where += " at " + address
	}
	if problem == rowCheckFault {
		hint = ""
	}
	return newAPIError(http.StatusBadRequest, fmt.Sprintf("The settings for %s were refused: %s.%s", where, problem, hint))
}

// rowAddHint ends a refusal at Add; at Save in Edit… (the dialog is open) it is
// replaced by rowSaveHint.
const (
	rowAddHint  = " Click Edit… on that row and change it."
	rowSaveHint = " Change it and click Save."
)

// The verifier names the item first ("tile "x" ("id"): …", "… item "id": …"):
// everything up to the stand-in id's colon goes.
var rowCheckPrefix = regexp.MustCompile(`^.*` + regexp.QuoteMeta(rowCheckID) + `"?\)?:\s*`)

// fieldLabels maps a tile's JSON key (as the verifier names it) to the tile
// dialog's label, longest first.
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

var fieldKeyRE = func() *regexp.Regexp {
	keys := make([]string, len(fieldLabels))
	for i, f := range fieldLabels {
		keys[i] = regexp.QuoteMeta(f.key)
	}
	return regexp.MustCompile(`\b(` + strings.Join(keys, "|") + `)\b`)
}()

// dialogWords turns one verifier problem about the stand-in tile into the
// dialog's words: no id, labels for keys, "it must be" for "want".
func dialogWords(p string) string {
	p = rowCheckPrefix.ReplaceAllString(p, "")
	p = fieldKeyRE.ReplaceAllStringFunc(p, func(k string) string {
		for _, f := range fieldLabels {
			if f.key == k {
				return f.label
			}
		}
		return k
	})
	p = strings.ReplaceAll(p, ", want ", "; it must be ")
	p = strings.ReplaceAll(p, "(or null)", "(or empty)")
	p = strings.ReplaceAll(p, "(or absent)", "(or empty)")
	p = strings.ReplaceAll(p, rowCheckID, "the tile")
	return strings.TrimSpace(p)
}
