package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 169: HOPS's own data, the third part of the database check
// (database.CheckDatabase runs all three). The saved dashboards are re-run
// through the checks a save of each one uses (prepareDashboardWrite: the
// verifier, the bounds, status rules, the address rules; the dashboard
// settings: configdoc.InvalidOverrides), and checked for what a save can't
// see across the whole document: duplicated internal names (ids) and
// dashboard addresses, pictures that aren't there, a background picture in a
// category that no longer exists, and a tile with no address. Each problem
// says where it is, by name, with Locate and Edit… where the item can be
// reached. It only reads: nothing is ever fixed by itself.
//
// Locks: none. backgrounds.json is read without bgMu (it is only ever
// replaced whole, by a rename, so a read sees one whole version), and picture
// files are only looked up (os.Stat); so the check never waits on bgMu or
// iconFilesMu and can't break their order (bgMu, iconFilesMu, then a
// transaction), and it holds no lock while it reads the database.

// startCheckWait is how long start-up waits for the start check before
// serving pages (the rule: no more than ~2 s on a Pi Zero). A check still
// running after it carries on, and its notice arrives when it is done.
var startCheckWait = 2 * time.Second

// startDatabaseCheck runs the start check (NewRouter): quick_check, the
// links, and HOPS's own data.
func (r *Router) startDatabaseCheck() {
	_, done := r.backupManager.StartCheck(r.db, false, database.CheckAtStart)
	select {
	case <-done:
	case <-time.After(startCheckWait):
		slog.Info("the database check started with HOPS is still running; HOPS starts serving meanwhile", "component", "backup")
	}
}

// handleDatabaseCheck serves /api/backups/check: GET is the last check and
// the one running now; POST starts Check database (the full check), unless a
// check is already running, which the answer says.
func (r *Router) handleDatabaseCheck(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		writeJSON(w, r.backupManager.CheckStatus())
	case http.MethodPost:
		started, _ := r.backupManager.StartCheck(r.db, true, database.CheckByButton)
		writeJSON(w, map[string]interface{}{"started": started, "status": r.backupManager.CheckStatus()})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// checkStoredData is the database.DataChecker the router installs.
func (r *Router) checkStoredData(ctx context.Context, q database.CheckQuerier, emit func(database.CheckFinding)) error {
	var raw string
	if err := q.QueryRowContext(ctx, "SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			emit(dataFinding("HOPS has no saved dashboards at all: its saved layout is missing. Restore a recent backup (Settings › Backups).", nil))
			return nil
		}
		return err
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		// The start-up conversion's words for the same thing (MigrationFailCorrupt).
		emit(dataFinding(capitalize(migrationHint(configdoc.MigrationFailCorrupt))+".", nil))
		return nil
	}
	raw = ""
	if !configdoc.IsV3(doc) || r.migration.Failed {
		emit(dataFinding("HOPS couldn't bring its saved dashboards to this version's form when it started, so they weren't checked: "+
			migrationHint(r.migration.Kind)+".", nil))
		return nil
	}
	bg, bgErr := r.loadBackgroundData()
	if bgErr != nil {
		slog.Warn("database check: can't read the backgrounds list", "component", "backup", "error", bgErr)
		emit(dataFinding("HOPS couldn't read its list of backgrounds (Settings › Backgrounds), so the categories of your background pictures weren't checked. Details are in Settings › Logs.", nil))
		bg = nil
	}
	ck := &docCheck{r: r, emit: emit, dataDir: r.config.DataDir, pictures: map[string]string{}}
	return ck.run(ctx, doc, bg)
}

// dataFinding is a problem in HOPS's own data, at place (nil: nowhere to go).
func dataFinding(text string, place *iconUse) database.CheckFinding {
	f := database.CheckFinding{Kind: database.FindingData, Text: text}
	if place != nil {
		f.Place = place
	}
	return f
}

// docCheck walks one stored document.
type docCheck struct {
	r       *Router
	emit    func(database.CheckFinding)
	dataDir string
	// pictures: each picture address looked up, and its problem ("" none).
	pictures map[string]string
	// statErr: a picture that couldn't be looked up (not "missing"): the
	// check couldn't finish, said as such.
	statErr error
}

func (ck *docCheck) run(ctx context.Context, doc configdoc.Obj, bg *BackgroundData) error {
	if err := configdoc.CheckLayoutVersion(doc); err != nil {
		ck.emit(dataFinding("HOPS's saved dashboards are in a layout this version doesn't read ("+err.Error()+").", nil))
	}
	ck.duplicates(doc)
	list, _ := doc["dashboards"].([]any)
	for i, x := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, ok := x.(configdoc.Obj)
		if !ok {
			ck.emit(dataFinding(fmt.Sprintf("Entry %d in the list of saved dashboards isn't a dashboard.", i+1), nil))
			continue
		}
		ck.dashboard(doc, d)
	}
	if bg != nil {
		ck.backgroundCategories(bg)
	}
	if ck.statErr != nil {
		return ck.statErr
	}
	return nil
}

// dashboard runs a save's checks on d as it is stored, then the pictures and
// addresses of everything on it.
func (ck *docCheck) dashboard(doc, d configdoc.Obj) {
	place := dashboardIconUse(d)
	id, _ := d["id"].(string)
	if _, _, err := prepareDashboardWrite(doc, id, d, d["revision"]); err != nil {
		if words := saveRefusalWords(err); words != "" {
			ck.emit(dataFinding("This dashboard couldn't be saved as it is now. A save says: "+words, &place))
		}
	}
	if ck.r.settings != nil {
		for _, b := range configdoc.InvalidOverrides(ck.r.settings, d) {
			if b.Key == "" {
				ck.emit(dataFinding("Its settings can't be read, so HOPS uses the global settings for it. Save new ones in Settings › Dashboards (the pencil beside it, Settings tab).", &place))
				continue
			}
			ck.emit(dataFinding(fmt.Sprintf("Its \"%s\" setting (%s) isn't allowed any more, so HOPS uses the global value (%s). Save a new one in Settings › Dashboards (the pencil beside it, Settings tab).",
				b.Label, b.Stored, b.Global), &place))
		}
	}
	ck.pictureFields(d, &place)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tab, _ := t.(configdoc.Obj)
		if tab == nil {
			continue
		}
		tp := tabIconUse(d, tab)
		ck.pictureFields(tab, &tp)
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(dash, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		np := nodeIconUse(dash, tab, path, n)
		ck.pictureFields(n, &np)
		if n["kind"] == "tile" && needsAddress(n) {
			ck.emit(dataFinding("This tile has no address, so clicking it opens nothing, and a save of it is refused. Give it an address (Edit…), or delete it.", &np))
		}
		return true
	})
}

// needsAddress: a link tile (not a note or a script tile) with no address.
func needsAddress(n configdoc.Obj) bool {
	if t, _ := n["type"].(string); t == "note" || t == "sshScript" {
		return false
	}
	u, _ := n["url"].(string)
	return strings.TrimSpace(u) == ""
}

// saveRefusalWords is a save refusal's own words (what the editor would
// show), less the duplicate ids, which duplicates says in plain words with
// where each one is ("" when nothing else is left).
func saveRefusalWords(err error) string {
	msg := err.Error()
	var ae *apiError
	if errors.As(err, &ae) {
		msg, _ = ae.body["error"].(string)
		if d, _ := ae.body["detail"].(string); d != "" {
			msg = d
		}
	}
	const lead = "Invalid dashboard: "
	if rest, ok := strings.CutPrefix(msg, lead); ok {
		var kept []string
		for _, p := range strings.Split(rest, "; ") {
			if !strings.HasPrefix(p, "duplicate id ") {
				kept = append(kept, p)
			}
		}
		if len(kept) == 0 {
			return ""
		}
		msg = lead + strings.Join(kept, "; ")
	}
	return strings.TrimRight(msg, ".") + "."
}

// pictureFields checks the pictures o shows: its icon and its background
// (every picture of a slideshow, and one kept while switched off).
func (ck *docCheck) pictureFields(o configdoc.Obj, place *iconUse) {
	if u, _ := o["iconUrl"].(string); u != "" {
		if p := ck.picture(u); p != "" {
			ck.emit(dataFinding("Its icon "+p+". Pick another icon: "+howToChange(place.Kind)+".", place))
		}
	}
	bg, ok := o["background"].(configdoc.Obj)
	if !ok {
		return
	}
	var urls []string
	collectStrings(bg, &urls)
	for _, u := range urls {
		if p := ck.picture(u); p != "" {
			ck.emit(dataFinding("Its background "+p+". Pick another background: "+howToChange(place.Kind)+".", place))
		}
	}
}

// howToChange says where a place's icon or background is changed.
func howToChange(kind string) string {
	switch kind {
	case "tile":
		return "click Edit… beside it below"
	case "dashboard":
		return "in Settings › Dashboards, click the pencil beside it"
	}
	return "click Locate beside it below, then click the pencil in the top bar and the " + kind + "'s own pencil"
}

// collectStrings adds every string in v (objects and lists, any depth).
func collectStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case configdoc.Obj:
		for _, e := range x {
			collectStrings(e, out)
		}
	case []any:
		for _, e := range x {
			collectStrings(e, out)
		}
	}
}

// picture is why the picture at u can't be shown ("" when it can, or when
// it isn't one of HOPS's own: a web address is never fetched here).
func (ck *docCheck) picture(u string) string {
	u = strings.TrimSpace(u)
	if !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") {
		return ""
	}
	if p, seen := ck.pictures[u]; seen {
		return p
	}
	p := ""
	if bundled, present := bundledAsset(u); bundled {
		if !present {
			p = fmt.Sprintf("is one built into HOPS (%s) that this version doesn't have", trunc(u, 80))
		}
	} else if kind, name, ok := userAssetKindName(u); ok && database.ValidImageName(name) {
		_, err := os.Stat(filepath.Join(ck.dataDir, kind, name))
		switch {
		case err == nil:
		case errors.Is(err, os.ErrNotExist):
			what := "uploaded picture"
			if kind == "icons" {
				what = "uploaded icon"
			}
			p = fmt.Sprintf("is an %s (%s) that is no longer in HOPS", what, name)
		default:
			if ck.statErr == nil {
				ck.statErr = fmt.Errorf("looking up %s: %w", u, err)
			}
		}
	}
	ck.pictures[u] = p
	return p
}

// placeWords names a place in plain words: `tile "Plex" (Home › Main › Media)`.
func placeWords(u iconUse) string {
	where := []string{named(u.Dashboard)}
	if u.Kind != "dashboard" && u.Kind != "tab" {
		where = append(where, named(u.Tab))
		for _, f := range u.Folders {
			where = append(where, named(f))
		}
	}
	switch u.Kind {
	case "dashboard":
		return fmt.Sprintf("dashboard %q", named(u.Name))
	case "tab":
		return fmt.Sprintf("tab %q (on %s)", named(u.Name), where[0])
	}
	return fmt.Sprintf("%s %q (%s)", u.Kind, named(u.Name), strings.Join(where, " › "))
}

func named(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(no name)"
	}
	return trunc(s, 80)
}

// duplicates finds internal names (ids) used twice anywhere in the document,
// and two dashboards with the same address: a save checks only what it
// changes, so these can only be seen across the whole document.
func (ck *docCheck) duplicates(doc configdoc.Obj) {
	first := map[string]iconUse{}
	firstPath := map[string]iconUse{}
	see := func(id string, u iconUse) {
		if id == "" {
			return // an empty id is the save checks' to say
		}
		if f, dup := first[id]; dup {
			ck.emit(dataFinding(fmt.Sprintf("It has the same internal name as %s, so HOPS can't tell them apart (Locate and links may open the other one). HOPS hasn't changed either. To mend it, delete one and add it again if you need it (a new one gets its own internal name).",
				placeWords(f)), &u))
			return
		}
		first[id] = u
	}
	list, _ := doc["dashboards"].([]any)
	for _, x := range list {
		d, _ := x.(configdoc.Obj)
		if d == nil {
			continue
		}
		du := dashboardIconUse(d)
		see(du.ID, du)
		if p, _ := d["path"].(string); p != "" {
			key := normPath(p)
			if f, dup := firstPath[key]; dup {
				ck.emit(dataFinding(fmt.Sprintf("It has the same address (%s) as %s, so only one of them can be opened. Change one's address in Settings › Dashboards (the pencil beside it).",
					trunc(p, 80), placeWords(f)), &du))
			} else {
				firstPath[key] = du
			}
		}
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tab, _ := t.(configdoc.Obj); tab != nil {
				tu := tabIconUse(d, tab)
				see(tu.ID, tu)
			}
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		nu := nodeIconUse(dash, tab, path, n)
		see(nu.ID, nu)
		return true
	})
}

// backgroundCategories: each background picture's category must be one of
// the categories (Settings › Backgrounds).
func (ck *docCheck) backgroundCategories(bg *BackgroundData) {
	known := map[string]bool{}
	for _, c := range bg.Categories {
		known[c.ID] = true
	}
	for _, img := range bg.Images {
		if img.Category == "" || known[img.Category] {
			continue
		}
		name := img.Name
		if strings.TrimSpace(name) == "" {
			name = filepath.Base(img.URL)
		}
		ck.emit(dataFinding(fmt.Sprintf("The background picture %q is in a category that no longer exists. In Settings › Backgrounds, click Edit… on it and pick another category.",
			trunc(name, 80)), nil))
	}
}
