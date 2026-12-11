package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A row of the latest scan, changed (PATCH /api/discovery/scan/results/{id}, phase 3.7b step b8): ticked, ignored,
// moved to a category, or given its Edit… changes. Edit…'s changes are checked when they are saved, by the same
// builder Add makes the tile with (resultTile) and the checks every tile save runs, so a refusal shows in the
// dialog, at the row, not later at Add. A change to the latest scan's working list only: it makes no backup first
// (owner, 2026-12-11, D1 "a").

// resultTile is the link tile Add makes from res: HOPS's name, address and description with the Edit… changes over
// them, the icon pointer (Edit…'s, else the row's; "none" is No icon), how it opens, its away address, its status
// check (its rules only while it is on, decision 4), its colours and opacities, and its size (Edit…'s, else
// newSize, the dashboard's New item size). pageIcon: the tile's icon is the page's own picture (Edit…'s "page", or
// the row's suggestion when it found no other), which Add saves through the one door; the item has no icon until
// then.
func resultTile(res store.ShownResult, newSize string) (it *store.Item, pageIcon bool, ae *apiError) {
	e := res.Edits
	id, ae := newNodeID("tile")
	if ae != nil {
		return nil, false, ae
	}
	name, address := resultTileName(res), resultTileAddress(res)
	it = &store.Item{ID: id, Kind: store.KindLink, Name: name, Size: newSize, Description: res.Description,
		Link: &store.Link{URL: address, AwayURL: e.AwayURL}}
	if e.Description != "" {
		it.Description = e.Description
	}
	if e.Size != "" {
		it.Size = e.Size
	}
	if e.OpenMode != "newtab" { // a new tab is the tile's default, stored empty
		it.Link.OpenMode = e.OpenMode
	}
	if e.StatusCheck != nil && *e.StatusCheck {
		it.Link.StatusCheck = true
		if e.CheckTimeoutSeconds != 0 {
			n := e.CheckTimeoutSeconds
			it.Link.TimeoutSeconds = &n
		}
		it.Link.MustContain = e.CheckMustContain
		it.Link.UpCodes = e.UpCodes
	}
	it.Color, it.IconBgColor = e.Colour, e.IconBacking
	if e.TextColour != "auto" { // Auto is the default, stored empty
		it.TextColor = e.TextColour
	}
	it.Opacity, it.TextOpacity, it.IconOpacity = e.Opacity, e.TextOpacity, e.IconOpacity
	switch {
	case e.Icon == store.PageIcon:
		pageIcon = true
	case e.Icon != "":
		it.Icon = e.Icon
	case res.Icon != "":
		it.Icon = res.Icon
	case res.PageIconURL != "":
		pageIcon = true
	}
	return it, pageIcon, nil
}

// resultTileName is the name a row's tile gets: the name typed in Edit…, else HOPS's, else its address (as the
// store names an Added row's tile).
func resultTileName(res store.ShownResult) string {
	switch {
	case strings.TrimSpace(res.Edits.Name) != "":
		return res.Edits.Name
	case res.Name != "":
		return res.Name
	}
	return res.Host
}

// resultTileAddress is a row's tile's address: the one typed in Edit…, else the one HOPS found.
func resultTileAddress(res store.ShownResult) string {
	if res.Edits.URL != "" {
		return res.Edits.URL
	}
	return res.URL
}

// The stand-in dashboard and tab a row's tile is checked on (never saved).
const (
	rowCheckDashboard = "row-check"
	rowCheckTab       = "row-check-tab"
)

// rowTileProblems is why it (a tile resultTile made) can't be saved, in the words of every tile save's check
// ("its away address must …"), or "". err: HOPS couldn't check it (its own built-in icons unreadable).
func rowTileProblems(it *store.Item) (string, error) {
	if utf8.RuneCountInString(it.Description) > maxDescriptionRunes {
		return "its description is longer than " + counted.Text(maxDescriptionRunes) + " characters; make it shorter", nil
	}
	t := *it
	t.Placement = &store.Placement{}
	d := &store.Dashboard{ID: rowCheckDashboard, Name: "Check", Path: "/" + rowCheckDashboard,
		Tabs: []*store.Tab{{ID: rowCheckTab, Name: "Check", Items: []*store.Item{&t}}}}
	err := store.CheckDashboard(d)
	var refusal *store.Refusal
	if err == nil || !errors.As(err, &refusal) {
		return "", err
	}
	rules := make([]string, len(refusal.Problems))
	for i, p := range refusal.Problems {
		rules[i] = p.Rule
	}
	slog.Info("discovery: a row's tile was refused at Save", "component", "discovery", "detail", refusal.Detail())
	return strings.Join(rules, "; "), nil
}

// The words of a row's change (plain words, R4/R29).
const (
	// resultGoneText: the row isn't in the latest scan any more (a new scan or Clear replaced it).
	resultGoneText = "That result is no longer in the latest scan (a new scan or Clear replaced it), so nothing was " +
		"changed. Reload the page to see the latest scan."
	// resultChangeFailedLead: the change couldn't be saved (the database), so nothing was changed.
	resultChangeFailedLead = "Couldn't save your change to that result, nothing was changed"
)

// resultAddedWords: the row is already a tile, named as its tile is.
func resultAddedWords(a *store.ResultAdded) string {
	return fmt.Sprintf("%q at %s is already a tile on a dashboard, so this result can't be changed here, and nothing "+
		"was changed. To change it, edit the tile on its dashboard.", a.Name, a.URL)
}

// resultChangeBody is what PATCH /api/discovery/scan/results/{id} takes: each part only when given.
type resultChangeBody struct {
	Choice   *string      `json:"choice"`   // none, ticked or ignored
	Category *string      `json:"category"` // a key or "yours:<id>"; "" = Other
	Edits    *store.Edits `json:"edits"`    // Edit…'s changes, whole
}

// errRowRefused stops a change whose row's tile the check refused (its words are kept beside it).
var errRowRefused = errors.New("the row's tile is refused")

// handleScanResult: PATCH /api/discovery/scan/results/{id}, resultChangeBody, answers store.ResultAnswer (the row
// as it now reads); GET …/{id}/page-icon is the row's page icon (handleScanPageIcon). All or nothing (store.ChangeResult). Refused, nothing changed: a row no longer in the latest
// scan (404), a row already a tile (409, named as its tile), Edit…'s changes whose tile a save would refuse or
// that HOPS can't keep (400, naming the row by its name and address, ending with what to do in the open dialog).
func (r *Router) handleScanResult(w http.ResponseWriter, req *http.Request) {
	if id, ok := pageIconID(req.URL.Path); ok {
		r.handleScanPageIcon(w, req, id)
		return
	}
	if req.Method != http.MethodPatch {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB == nil {
		slog.Error("discovery: a result was changed on a router without its tables", "component", "discovery")
		writeJSONError(w, scanNoTablesWords("Couldn't change the result"), http.StatusInternalServerError)
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(req.URL.Path, "/api/discovery/scan/results/"), 10, 64)
	if err != nil || id <= 0 {
		writeJSONError(w, resultGoneText, http.StatusNotFound)
		return
	}
	var body resultChangeBody
	dec := json.NewDecoder(req.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	if body.Choice == nil && body.Category == nil && body.Edits == nil {
		writeDevRefusal(w, "Nothing to change: send choice, category or edits", http.StatusBadRequest)
		return
	}
	change := store.ResultChange{Choice: body.Choice, Edits: body.Edits}
	if body.Category != nil {
		cat := strings.TrimSpace(*body.Category)
		change.Category = &cat
	}
	// The row's tile as Add would make it, checked now (Save in Edit…). Its name and address name the row in any
	// refusal of the edits.
	var refused *apiError
	var rowName, rowAddress string
	shown, err := store.ChangeResult(req.Context(), r.storeDB, id, change, func(row store.ShownResult) error {
		rowName, rowAddress = resultTileName(row), resultTileAddress(row)
		it, _, ae := resultTile(row, "medium") // the dashboard isn't chosen yet: Medium stands in, as Add's own size
		if ae != nil {
			refused = ae
			return errRowRefused
		}
		problem, err := rowTileProblems(it)
		if err != nil {
			return err
		}
		if problem != "" {
			refused = rowRefusal(rowName, rowAddress, problem, rowSaveHint)
			return errRowRefused
		}
		return nil
	})
	var added *store.ResultAdded
	var storeRefused *store.Refused
	switch {
	case err == nil:
		row := []store.ShownResult{*shown}
		r.markHeldPageIcons(row)
		writeJSON(w, store.ResultAnswer{Result: row[0]})
	case refused != nil:
		writeAPIError(w, refused)
	case errors.Is(err, store.ErrResultGone):
		writeJSONError(w, resultGoneText, http.StatusNotFound)
	case errors.As(err, &added):
		writeJSONError(w, resultAddedWords(added), http.StatusConflict)
	case errors.As(err, &storeRefused):
		slog.Info("discovery: a change to a result was refused", "component", "discovery", "detail", storeRefused.Detail())
		if rowName != "" {
			// Edit…'s changes: the row named, then the store's reason, which says what to do.
			reason := strings.TrimPrefix(storeRefused.Plain(), store.ChangeRefusedLead)
			writeAPIError(w, rowRefusal(rowName, rowAddress, reason, ""))
			return
		}
		writeJSONError(w, sentence(storeRefused.Plain()), http.StatusBadRequest)
	default:
		slog.Error("discovery: couldn't change a result", "component", "discovery", "detail", storeDetail(err))
		writeJSONError(w, plainFailureNext(resultChangeFailedLead, err, plainerr.TryAgain), http.StatusInternalServerError)
	}
}
