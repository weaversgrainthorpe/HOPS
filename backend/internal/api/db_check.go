package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
	// Damage only the full check finds is on record: the start runs the full
	// check, or a quick one would pass and say nothing (Task 169 Q3).
	r.backupManager.NoteOverNumber() // at start too: the count is said, never stale (T1)
	_, done := r.backupManager.StartCheck(r.db, r.backupManager.StartNeedsFullCheck(), database.CheckAtStart)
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

// recheckAfterSave runs the quick check again after a save has committed,
// while problems are on record: the check before the save's backup saw the
// document before the change, so the save that fixes the last problem would
// otherwise leave its notice up (review M3). About 6 ms on the dev data.
func (r *Router) recheckAfterSave() {
	if r.backupManager == nil || !r.backupManager.HasDataProblems() {
		return
	}
	r.backupManager.RecordCheck(r.backupManager.CheckDatabase(context.Background(), r.db, false, database.CheckAfterSave))
}

// checkStoredData is the database.DataChecker the router installs.
// It counts what it walks in counts as it goes (Task 178): the dashboards,
// tabs, folders, tiles and notes, from the walk the checks already do.
func (r *Router) checkStoredData(ctx context.Context, q database.CheckQuerier, emit func(database.CheckFinding), counts *database.DataCounts) error {
	var raw string
	if err := q.QueryRowContext(ctx, "SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			counts.Read = true // read: there are none
			slog.Warn("database check: HOPS has no saved dashboards at all", "component", "backup")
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
		// Not checked, so "couldn't check", never counted as a problem (review N3).
		return &database.PlainCheckError{Words: "HOPS couldn't bring its saved dashboards to this version's form when it started, so they weren't checked (" +
			r.migrationHintFor(r.migration.Kind) + ")"}
	}
	if r.storeDB != nil {
		ck := &docCheck{r: r, emit: emit, dataDir: r.config.DataDir, pictures: map[string]string{}, counts: counts, tablesPictures: true}
		if err := ck.run(ctx, doc, nil); err != nil {
			return err
		}
		if err := ck.detectorCategories(ctx, q); err != nil {
			return err
		}
		return r.picturesFromTables(ctx, emit)
	}
	bg, bgErr := r.loadBackgroundData()
	if bgErr != nil {
		slog.Warn("database check: can't read the backgrounds list", "component", "backup", "error", bgErr)
		bg = nil
	}
	ck := &docCheck{r: r, emit: emit, dataDir: r.config.DataDir, pictures: map[string]string{}, counts: counts}
	if err := ck.run(ctx, doc, bg); err != nil {
		return err
	}
	if err := ck.detectorCategories(ctx, q); err != nil {
		return err
	}
	if bgErr != nil {
		return &database.PlainCheckError{Words: "HOPS couldn't read its list of backgrounds (Settings › Backgrounds), so the categories of your background " +
			"pictures weren't checked (details in Settings › Logs)"}
	}
	return nil
}

// detectorCategories: each of your Discovery detectors must be in a category
// that exists: a built-in one (known in code) or one of yours (stored). An
// empty one is Other. A database without Discovery's tables has none to check.
func (ck *docCheck) detectorCategories(ctx context.Context, q database.CheckQuerier) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('user_detectors', 'discovery_categories')`).Scan(&n); err != nil {
		return err
	}
	if n < 2 {
		slog.Info("database check: no Discovery tables, so no detector categories to check", "component", "backup")
		return nil
	}
	mine := map[string]bool{}
	rows, err := q.QueryContext(ctx, `SELECT slug FROM discovery_categories`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			rows.Close() // #nosec G104 -- read-only query on an error path; the scan error is returned
			return err
		}
		mine[slug] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close() // #nosec G104 -- read-only query on an error path; the read error is returned
		return err
	}
	rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	rows, err = q.QueryContext(ctx, `SELECT id, name, category FROM user_detectors ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	for rows.Next() {
		var id, name, cat string
		if err := rows.Scan(&id, &name, &cat); err != nil {
			return err
		}
		if cat == "" || discovery.IsBuiltinCategory(cat) || mine[cat] {
			continue
		}
		place := iconUse{Kind: "detector", ID: id, Name: name}
		ck.emit(dataFinding("This Discovery detector is in a category that no longer exists, so Discovery files what it finds under Other. "+
			"Click Locate beside it below, open the detector and pick another category.", &place))
	}
	return rows.Err()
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
	// counts is what has been walked so far (never nil).
	counts *database.DataCounts
	// inUse is each icon and picture shown so far (counts.Pictures is its size).
	inUse map[string]bool
	// tablesPictures: the tables hold the pictures (phase 3.4), so their missing files and unknown built-ins
	// are the store's check (picturesFromTables), not the old copy's addresses and backgrounds list.
	tablesPictures bool
}

func (ck *docCheck) run(ctx context.Context, doc configdoc.Obj, bg *BackgroundData) error {
	if err := configdoc.CheckLayoutVersion(doc); err != nil {
		ck.emit(dataFinding("HOPS's saved dashboards are in a layout this version doesn't read ("+err.Error()+").", nil))
	}
	ck.duplicates(doc)
	list, _ := doc["dashboards"].([]any)
	if ck.counts == nil {
		ck.counts = &database.DataCounts{}
	}
	ck.counts.Read = true
	for _, x := range list {
		if _, ok := x.(configdoc.Obj); ok {
			ck.counts.DashboardsTotal++
		}
	}
	if ck.counts.DashboardsTotal == 0 {
		slog.Warn("database check: HOPS's saved data has no dashboards", "component", "backup")
	}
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
		ck.counts.Dashboards++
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
	ck.usePictures(d)
	id, _ := d["id"].(string)
	if _, _, err := prepareDashboardWrite(doc, id, d, d["revision"]); err != nil {
		if text, detail := saveRefusalFinding(err); text != "" {
			f := dataFinding(text, &place)
			f.Detail = detail
			ck.emit(f)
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
		ck.counts.Tabs++
		ck.usePictures(tab)
		tp := tabIconUse(d, tab)
		ck.pictureFields(tab, &tp)
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(dash, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		np := nodeIconUse(dash, tab, path, n)
		ck.count(n)
		ck.pictureFields(n, &np)
		if n["kind"] == "tile" && needsAddress(n) {
			ck.emit(dataFinding("This tile has no address, so clicking it opens nothing, and its Edit… dialog won't save it without one. Give it an address (Edit…), or delete it.", &np))
		}
		return true
	})
}

// count counts node n: a folder or a tile (every tile, notes included, as
// Import counts them), and the icons and pictures it shows.
func (ck *docCheck) count(n configdoc.Obj) {
	switch n["kind"] {
	case "folder":
		ck.counts.Folders++
	case "tile":
		ck.counts.Tiles++
		if t, _ := n["type"].(string); t == "note" {
			ck.counts.Notes++
		}
	}
	ck.usePictures(n)
}

// usePictures notes the icon o shows (its picture, else its built-in icon;
// a note shows none) and every picture of its background (one kept while
// switched off too, as Settings › Backgrounds lists it), each once.
func (ck *docCheck) usePictures(o configdoc.Obj) {
	if ck.inUse == nil {
		ck.inUse = map[string]bool{}
	}
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" && !ck.inUse[s] {
			ck.inUse[s] = true
			ck.counts.Pictures++
		}
	}
	if t, _ := o["type"].(string); t != "note" {
		if u := useStr(o, "iconUrl"); strings.TrimSpace(u) != "" {
			add(u)
		} else {
			add(useStr(o, "icon"))
		}
	}
	urls, _ := backgroundURLs(o["background"])
	for _, u := range urls {
		add(u)
	}
}

// needsAddress: a link tile (not a note or a script tile) with no address.
func needsAddress(n configdoc.Obj) bool {
	if t, _ := n["type"].(string); t == "note" || t == "sshScript" {
		return false
	}
	u, _ := n["url"].(string)
	return strings.TrimSpace(u) == ""
}

// checkFaultFindingText is the Database check's finding for a dashboard HOPS's own check refuses with problems that
// aren't in plain words: a fault in HOPS. The problems are behind its Details and in the log (review 3.6c list r17,
// R17-2; R29, R4).
const checkFaultFindingText = "This dashboard couldn't be saved as it is now: HOPS's own check found something in it that HOPS can't put right, so any change you make to it will be refused. This is a fault in HOPS, not something you did: please report it, with the Details below, in " + plainerr.ReportWhere + "."

// saveRefusalFinding is the Database check's finding for a dashboard a save would refuse, and the technical words for
// its Details: told apart by the refusal's type, not its words. The duplicate ids are left out (duplicates says them in
// plain words with where each one is); "" when nothing else is left. A refusal in plain words is said as the editor
// would say it; HOPS's own check's other problems are checkFaultFindingText, the problems behind Details and logged.
func saveRefusalFinding(err error) (text, detail string) {
	var ve *configdoc.VerifyError
	if errors.As(err, &ve) {
		var kept []string
		plain := true
		for i, p := range ve.Problems {
			if strings.HasPrefix(p, "duplicate id ") {
				continue
			}
			kept = append(kept, p)
			if i >= len(ve.Plain) || !ve.Plain[i] {
				plain = false
			}
		}
		switch {
		case len(kept) == 0:
			return "", ""
		case !plain:
			slog.Warn("database check: a dashboard fails HOPS's own check", "component", "backup", "problems", strings.Join(kept, "; "))
			return checkFaultFindingText, strings.Join(kept, "; ")
		}
		return "This dashboard couldn't be saved as it is now. A save says: " + strings.TrimRight(strings.Join(kept, " "), ".") + ".", ""
	}
	msg := err.Error()
	var ae *apiError
	if errors.As(err, &ae) {
		msg, _ = ae.body["error"].(string)
		if d, _ := ae.body["detail"].(string); d != "" {
			msg = d
		}
	}
	return "This dashboard couldn't be saved as it is now. A save says: " + strings.TrimRight(msg, ".") + ".", ""
}

// pictureFields checks the pictures o shows: its icon and its background
// (every picture of a slideshow, and one kept while switched off).
func (ck *docCheck) pictureFields(o configdoc.Obj, place *iconUse) {
	if ck.tablesPictures {
		return
	}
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
	return trunc(untitled(s), 80)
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
			ck.emit(dataFinding(fmt.Sprintf("It has the same internal name as %s, so HOPS can't tell them apart (Locate and links may open the other one), "+
				"and a save of the dashboard is refused while both are there. HOPS hasn't changed either. %s", placeWords(f), duplicateAdvice(f, u)), &u))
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

// duplicateAdvice is how to mend two items sharing an internal name, as HOPS
// really behaves (Task 169 Q5, tested): on one dashboard, edit mode's Delete
// (and every change) acts on both, as it finds them by that name; on two
// dashboards, deleting the one leaves the other alone.
func duplicateAdvice(first, this iconUse) string {
	switch {
	case first.Kind == "dashboard" || this.Kind == "dashboard":
		return "To mend it, restore a recent backup from before this appeared (Settings › Backups): deleting or changing either dashboard may delete or change the other."
	case first.DashboardID == this.DashboardID:
		return "In edit mode, deleting or changing one deletes or changes both, as HOPS finds them by that name. To mend it, note what both hold, " +
			"delete this one in edit mode (the other goes with it), save, and add them again; or restore a recent backup from before this appeared (Settings › Backups)."
	}
	return "To mend it, note what this one holds, delete it in edit mode on this dashboard and save (the other one stays as it is), then add it again: a new one gets its own internal name."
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

// picturesFromTables is Check database's pictures once the tables hold them (phase 3.4): each picture of yours
// whose file has gone and each built-in this HOPS doesn't have, from the store's check, each naming where it is
// used. "Couldn't check" is an error, never "all clear" (R2).
func (r *Router) picturesFromTables(ctx context.Context, emit func(database.CheckFinding)) error {
	c, err := r.pictureStore().Check(ctx, r.storeDB, false)
	if err != nil {
		slog.Warn("database check: couldn't check the pictures", "component", "backup", "error", err)
		return &database.PlainCheckError{Words: "HOPS couldn't check its pictures (Settings › Icons and Settings › Backgrounds), so a " +
			"missing picture file or a built-in this HOPS doesn't have wasn't looked for (details in Settings › Logs)"}
	}
	for _, p := range c.Missing {
		emit(dataFinding(sentence(p.Plain(true)), nil))
	}
	for _, u := range c.UnknownKeys {
		emit(dataFinding(sentence(capitalize(u.Plain())), nil))
	}
	for _, f := range c.NoRow { // a file HOPS couldn't delete when nothing used it any more (R3.4 review S2)
		emit(dataFinding(fmt.Sprintf("HOPS's pictures folder holds a file nothing uses: %q. HOPS couldn't delete it when it "+
			"stopped being used. It does no harm; to free its room, delete it from the pictures folder in HOPS's data folder.", f), nil))
	}
	return nil
}

// handleDamagedCopy serves /api/backups/damaged-copy?name=…: the damaged copy
// kept aside before a restore or a factory reset.
//
//	GET          → the scrubbed copy as a .zip (409 when the damage stops the
//	               scrub: the page then asks before a raw one);
//	GET ?raw=1   → the file as it is (and its WAL), after the page's warning;
//	DELETE       → delete it (the page asks first).
func (r *Router) handleDamagedCopy(w http.ResponseWriter, req *http.Request) {
	name := req.URL.Query().Get("name")
	gone := func() {
		writeJSONError(w, "That damaged copy is no longer there. Reload the page.", http.StatusNotFound)
	}
	switch req.Method {
	case http.MethodGet:
		raw := req.URL.Query().Get("raw") == "1"
		if raw {
			files, err := r.backupManager.DamagedCopyFiles(name)
			if err != nil {
				gone()
				return
			}
			slog.Warn("downloading a damaged copy as it is (it holds sign-in records and secret keys)", "component", "backup", "name", name)
			sendZip(w, damagedCopyDownloadName(files[0], true), files, name)
			return
		}
		if _, err := r.backupManager.DamagedCopyFiles(name); err != nil {
			gone()
			return
		}
		// One scrub per download (re-review R4): its 409 is the page's "can't
		// scrub" answer, which then asks before ?raw=1.
		scrubbed, drop, err := r.backupManager.ScrubbedDamagedCopy(name)
		if err != nil {
			slog.Warn("a damaged copy can't be scrubbed for download", "component", "backup", "name", name, "error", err)
			writeJSONError(w, "The damage stops HOPS from taking the sign-ins and secret keys out of this copy, so it wasn't downloaded. Reload the page and click "+database.DownloadButton+" on its row again to get it as it is.", http.StatusConflict)
			return
		}
		defer drop()
		copyFiles, err := r.backupManager.DamagedCopyFiles(name)
		if err != nil {
			gone()
			return
		}
		sendZip(w, damagedCopyDownloadName(copyFiles[0], false), []string{scrubbed}, name)
	case http.MethodDelete:
		if err := r.backupManager.DeleteDamagedCopy(name); err != nil {
			if errors.Is(err, database.ErrDamagedCopyNotFound) {
				gone()
				return
			}
			writePlainError(w, http.StatusInternalServerError, "Couldn't delete the damaged copy", err)
			return
		}
		writeJSON(w, map[string]interface{}{"success": true})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// damagedCopyDownloadName is a damaged copy's download name (the one namer, hopstime.DownloadName), with the time it
// was kept (its file's), as the page lists it: the browser's damagedCopyDownloadName gives the same.
func damagedCopyDownloadName(file string, asItIs bool) string {
	what := "damaged copy"
	if filepath.Base(file) == "hops.db"+database.FailedRestoreSuffix {
		what = "restore that failed" // the backup's unpacked file a failed restore set aside (3.6b review S2)
	}
	if asItIs {
		what += " as it is"
	}
	at := time.Now()
	if fi, err := os.Stat(file); err == nil {
		at = fi.ModTime()
	} else {
		logRaw("backups: couldn't read when a damaged copy was kept; its download is named with now", err, "file", filepath.Base(file))
	}
	return hopstime.DownloadName(what, "zip", at, true, "")
}

// sendZip sends files as the .zip archive, the first one named name inside
// it and the others (its WAL, or a set-aside restore's journal) name with their own ending.
func sendZip(w http.ResponseWriter, archive string, files []string, name string) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+archive+`"`)
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	for i, f := range files {
		inside := name
		if i > 0 {
			inside = name + strings.TrimPrefix(f, files[0])
		}
		if err := addFileToZip(zw, f, inside); err != nil {
			// The headers are sent: the download is cut short, which the browser shows as failed.
			logRaw("backups: couldn't send a damaged copy", err, "name", name)
			return
		}
	}
	if err := zw.Close(); err != nil {
		logRaw("backups: couldn't finish sending a damaged copy", err, "name", name)
	}
}

// addFileToZip adds the file at path to zw as inside.
func addFileToZip(zw *zip.Writer, path, inside string) error {
	f, err := os.Open(path) // #nosec G304 -- a damaged copy's path, from a name checked against its strict pattern in the data folder
	if err != nil {
		return err
	}
	defer f.Close() // #nosec G104 -- read-only file; nothing to lose on close
	out, err := zw.Create(inside)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	return err
}

// renewKeysAfterDamagedCopy replaces the live server keys (the CSRF key and
// the helper-update key) and ends every sign-in, so the damaged copy just kept
// aside holds only ones that no longer work, and says so in its notice. Paired
// HOPS helpers don't use these keys (they keep working); an update line copied
// before now carries an update key made with the old one.
// It returns what the factory reset's answer says, in plain words.
func (r *Router) renewKeysAfterDamagedCopy() string {
	if err := database.RenewSecretsAndSignOut(r.db); err != nil {
		slog.Error("couldn't replace the server keys after keeping a damaged copy", "component", "auth", "error", err)
		r.backupManager.NoteKeysRenewed("HOPS couldn't replace its secret keys, so the copy still holds ones that work: don't share it (details in Settings › Logs).")
		return "Factory reset done. HOPS kept a copy of the old, damaged database (Settings › Backups lists it), but it couldn't make new secret keys, " +
			"so that copy still holds ones that work: don't share it. Details are in Settings › Logs."
	}
	r.csrfKeyMu.Lock()
	r.csrfKey = nil
	r.csrfKeyMu.Unlock()
	r.helperKeyMu.Lock()
	r.helperKey = nil
	r.helperKeyMu.Unlock()
	r.backupManager.NoteKeysRenewed("So the sign-ins and secret keys in that copy no longer work, HOPS made new keys and signed everyone out: sign in again. " +
		"Paired HOPS helpers keep working, but an update line for a helper copied before now no longer does: copy a new one from Settings › HOPS helpers.")
	return "Factory reset done. Everyone was signed out and HOPS made new secret keys, because the old database was damaged (a copy of it is listed in " +
		"Settings › Backups). Sign in again. Paired HOPS helpers keep working; an update line for a helper copied before now must be copied again from Settings › HOPS helpers."
}
