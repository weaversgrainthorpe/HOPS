package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// StaleError: the dashboard was saved again after the copy being saved was read.
type StaleError struct {
	ID           string // the dashboard, when the change named several ("" for a save of one)
	Stored, Base int64
}

func (e *StaleError) Error() string { return e.Plain() }

// Detail is the two revisions.
func (e *StaleError) Detail() string {
	return fmt.Sprintf("made from revision %d; the stored revision is %d", e.Base, e.Stored)
}

// SaveDashboard stores dashboard d (design §4.3), made from the stored revision baseRevision (0 for a new
// dashboard), and answers with the stored dashboard, read back inside the same transaction. It is one
// transaction, all or nothing:
//   - d is checked first (CheckDashboard, with the stored copy for the rule that keeps a folder at the
//     size it was stored, and the one id space across every dashboard); a refusal is a *Refusal naming
//     each item and rule;
//   - a stale base revision is a *StaleError; nothing is changed;
//   - rows are compared by id with the stored ones: only what changed is written, so a kept tile keeps
//     its status row, unless its address or check rules changed (R3: an old result isn't shown for a new
//     address); positions move in two steps (first to a free range, then to their places), so the order
//     rules never trip mid-way;
//   - a built-in icon or background gets its thin row on first use, and loses it when its last use goes
//     unless the admin changed it (decision 2);
//   - the revision goes up by one; PRAGMA foreign_key_check runs before the commit.
//
// Any other failure is a *Failure. A dashboard's place in the list is kept (a new one goes last):
// moving dashboards is its own action.
func SaveDashboard(ctx context.Context, db *sql.DB, d *Dashboard, baseRevision int64) (*Tree, error) {
	return save(ctx, db, d, baseRevision, nil)
}

// saveConverted saves a new dashboard the converter made, inside q, the caller's transaction
// (ConvertAndSave: the pictures and every dashboard in one transaction, design §5.2 step 6). Its link
// tiles with no address came from the old data (listed by the converter), so they are accepted. The
// caller commits or rolls back.
func saveConverted(ctx context.Context, q querier, d *Dashboard) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	return saveIn(ctx, q, d, 0, keptChoices{links: keptIn(d).links}, true) // the old data's addresses stay as they were
}

// save is SaveDashboard; wrap, in tests only, wraps the transaction (to count or fail its writes).
func save(ctx context.Context, db *sql.DB, d *Dashboard, base int64, wrap func(querier) querier) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, failure(saveFailed, "starting the save", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		}
	}()
	var q querier = tx
	if wrap != nil {
		q = wrap(tx)
	}
	tree, err := saveIn(ctx, q, d, base, keptChoices{}, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, failure(saveFailed, "committing", err)
	}
	committed = true
	return tree, nil
}

// saveIn is the save inside transaction q: every write, then the read-back. keep: what may stay as it is
// though nothing is stored yet (saveConverted: the old data's addresses).
// carryRevision: the conversion's save, where the dashboard keeps counting its saves on from the old
// revision (convert.go).
func saveIn(ctx context.Context, q querier, d *Dashboard, base int64, keep keptChoices, carryRevision bool) (*Tree, error) {
	s := &saver{ctx: ctx, q: q, d: d, now: hopstime.NowMillis(), icons: map[string]int64{}, backgrounds: map[string]int64{},
		keep: keep}
	if carryRevision {
		s.firstRevision = d.Revision
	}
	if err := s.run(base); err != nil {
		return nil, err
	}
	tree, _, err := assemble(ctx, q, d.ID)
	if err != nil {
		return nil, failure(saveFailed, "reading the saved dashboard back", err)
	}
	return tree, nil
}

type saver struct {
	ctx         context.Context
	q           querier
	d           *Dashboard
	now         int64
	icons       map[string]int64 // a pointer in the tree → its row id
	backgrounds map[string]int64
	old         *stored
	// copyKept: a copy's tab-level folders the source kept below their minimum, by the copy's ids
	// (DuplicateDashboard): kept so in the copy, as in the source.
	copyKept map[string]KeptBox
	// keep: what may stay as it is though it isn't stored on this dashboard: a copy's, as in its source
	// (DuplicateDashboard), and the old data's addresses (saveConverted).
	keep keptChoices
	// firstRevision is a new dashboard's revision (0: 1). The conversion carries the old one on (saveConverted).
	firstRevision int64
}

// The free range positions pass through on their way to their places (two-step positions).
const freePositions = int64(1) << 40

// place is where an item stands: its tab or its folder, and its place among its siblings.
type place struct {
	tab, parent string
	position    int
}

// flat is an item of the tree with its place.
type flat struct {
	it     *Item
	tab    *Tab
	folder *Item // the folder it is directly inside; nil on the tab
	at     place
}

// lazy is a Where, worked out only if a write fails (a big save names nothing it doesn't need to).
type lazy func() string

func words(s string) lazy                  { return func() string { return s } }
func tabAt(t *Tab) lazy                    { return func() string { return tabWhere(t) } }
func itemAt(t *Tab, folder, it *Item) lazy { return func() string { return itemWhere(t, folder, it) } }
func backgroundAt(where lazy) lazy         { return func() string { return where() + "'s background" } }
func (s *saver) dashAt() lazy              { return func() string { return dashWhere(s.d) } }
func refused(where, rule, detail string) error {
	return &Refusal{Problems: []Problem{{Where: where, Rule: rule, Detail: detail}}}
}

// The steps of a save's refusals that ask for another choice: where to make it, in edit mode (one sentence, as
// every refusal of a save).
const (
	// scriptComputerGone: a remote script tile's computer was removed from HOPS. Pairing that computer again makes it a
	// new computer to HOPS, so the tile must be pointed at it again either way.
	scriptComputerGone = "the computer it runs on isn't paired with HOPS any more; choose another under Computer " +
		"(click the tile's pencil), or delete the tile; to run it on that computer again, pair the computer on " +
		"Settings › HOPS helpers (click Add a computer), then choose it under Computer"
)

func (s *saver) run(base int64) error {
	ctx, d := s.ctx, s.d
	if err := s.exec(s.dashAt(), `PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	var revision int64
	var storedPath string
	err := s.q.QueryRowContext(ctx, `SELECT revision, path FROM dashboards WHERE id = ?`, d.ID).Scan(&revision, &storedPath)
	exists := err == nil
	switch {
	case errors.Is(err, sql.ErrNoRows) && base != 0:
		return &Failure{What: refusedStart + "it isn't there any more (it was deleted after you opened it). Reload the page",
			Technical: "no dashboards row for the id", Err: ErrNoDashboard}
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return failure(saveFailed, "reading the stored revision", err)
	case exists && base == 0:
		return refused(dashWhere(d), "a dashboard like it is already there; "+reloadAndRetry, "a new dashboard's id is taken")
	case exists && revision != base:
		return &StaleError{Stored: revision, Base: base}
	}
	// The address is checked as it was sent, then stored in its one form; only an address being set is checked, so a
	// stored one never blocks an unrelated save (as 3.1).
	if d.Path != "" {
		sent := d.Path
		d.Path = configdoc.OneAddressForm(sent)
		if !exists || d.Path != storedPath {
			if why := DashboardAddressProblem(sent); why != "" {
				return addressRefused(d, sent, why)
			}
		}
	}
	var clash, clashID string
	err = s.q.QueryRowContext(ctx, `SELECT name, id FROM dashboards WHERE path = ? AND id <> ?`, d.Path, d.ID).Scan(&clash, &clashID)
	if err == nil {
		return refused(dashWhere(d), fmt.Sprintf("the address %s is already used by the dashboard %s; choose another",
			trunc(d.Path), quotedText(nameOr(clash))), ruleDetail("dashboards.path: one dashboard each", d.Path+", used by "+clashID))
	} else if !errors.Is(err, sql.ErrNoRows) {
		return failure(saveFailed, "checking the address", err)
	}

	// What is stored now: the tree and, from the same reads, its places, choices and pictures.
	old := &Dashboard{}
	s.old = &stored{places: map[string]place{}, tabPos: map[string]int{}, choices: map[string]int64{}}
	if exists {
		t, st, err := assemble(ctx, s.q, d.ID)
		if err != nil {
			return failure(saveFailed, "reading the stored copy", err)
		}
		old, s.old = t.Dashboard, st
	}
	// Every rule, now that the stored copy is known (a folder kept at its stored size is allowed).
	kept := TabFolderBoxes(old)
	for id, k := range s.copyKept {
		kept[id] = k
	}
	// What is stored (a link tile's address, a picture HOPS can't draw) may stay so while unchanged (owner,
	// 2026-11-29: one old tile never blocks a save); a new or changed one is checked.
	if err := checkDashboardWith(d, kept, keptIn(old).with(s.keep)); err != nil {
		return err
	}
	oldItems, oldTabs := map[string]*Item{}, map[string]*Tab{}
	old.Walk(func(_ *Tab, _ []*Item, it *Item) { oldItems[it.ID] = it })
	for _, t := range old.Tabs {
		oldTabs[t.ID] = t
	}
	var items []flat
	newItems := map[string]bool{}
	for _, t := range d.Tabs {
		var walk func(folder *Item, list []*Item)
		walk = func(folder *Item, list []*Item) {
			for i, it := range list {
				at := place{position: i}
				if folder == nil {
					at.tab = t.ID
				} else {
					at.parent = folder.ID
				}
				items = append(items, flat{it, t, folder, at})
				newItems[it.ID] = true
				if it.Folder != nil {
					walk(it, it.Folder.Items)
				}
			}
		}
		walk(nil, t.Items)
	}
	if err := s.newIDsFree(exists, oldTabs, oldItems, items); err != nil {
		return err
	}
	if err := s.resolve(); err != nil {
		return err
	}

	// Step 1 of the positions: every tab and item whose place changes goes to the free range, at its
	// new parent (so nothing it holds goes with a parent deleted below).
	next := freePositions
	for i, t := range d.Tabs {
		if p, ok := s.old.tabPos[t.ID]; ok && p != i {
			if err := s.exec(tabAt(t), `UPDATE tabs SET position = ? WHERE id = ?`, next, t.ID); err != nil {
				return err
			}
			next++
		}
	}
	for _, f := range items {
		if p, ok := s.old.places[f.it.ID]; ok && p != f.at {
			x, y := xy(f.it)
			if err := s.exec(itemAt(f.tab, f.folder, f.it), `UPDATE items SET tab_id = ?, parent_folder_id = ?, x = ?, y = ?, position = ? WHERE id = ?`,
				nullText(f.at.tab), nullText(f.at.parent), x, y, next, f.it.ID); err != nil {
				return err
			}
			next++
		}
	}

	// What is gone: items, then tabs (their rows, kind rows, status rows and backgrounds go with them).
	var gone error
	old.Walk(func(tab *Tab, folders []*Item, it *Item) {
		if gone == nil && !newItems[it.ID] {
			gone = s.exec(itemAt(tab, innermost(folders), it), `DELETE FROM items WHERE id = ?`, it.ID)
		}
	})
	if gone != nil {
		return gone
	}
	newTabs := map[string]bool{}
	for _, t := range d.Tabs {
		newTabs[t.ID] = true
	}
	for _, t := range old.Tabs {
		if !newTabs[t.ID] {
			if err := s.exec(tabAt(t), `DELETE FROM tabs WHERE id = ?`, t.ID); err != nil {
				return err
			}
		}
	}

	// The dashboard row: new, or its values and the next revision.
	if err := s.writeDashboard(exists, revision); err != nil {
		return err
	}

	// Tabs: new ones added, changed ones (values or place) written.
	for i, t := range d.Tabs {
		ot := oldTabs[t.ID]
		if ot != nil && s.old.tabPos[t.ID] == i && sameTab(ot, t) {
			continue
		}
		if err := s.writeTab(t, i, ot != nil); err != nil {
			return err
		}
	}

	// Items: the items row, then the kind's row, each written only when it changed.
	for _, f := range items {
		if err := s.writeItem(f, oldItems[f.it.ID]); err != nil {
			return err
		}
	}

	// Backgrounds of the dashboard, its tabs and its folders.
	if err := s.writeBackgrounds(old); err != nil {
		return err
	}

	if err := s.sweep(); err != nil {
		return err
	}
	return s.foreignKeyCheck()
}

// newIDsFree: dashboards, tabs, tiles and folders share one id space across every dashboard (as
// configdoc's checkIDs). One statement finds which of the ids new to this dashboard are used anywhere; one is taken
// only when its user isn't this dashboard itself or one of its own stored tabs, tiles and folders (so
// an id freed in this save may be used again in it).
func (s *saver) newIDsFree(exists bool, oldTabs map[string]*Tab, oldItems map[string]*Item, items []flat) error {
	// Only the ids new to this dashboard are looked up (a stored one was checked when it was added).
	where := map[string]lazy{}
	var ids []any
	if !exists {
		where[s.d.ID] = s.dashAt()
		ids = append(ids, s.d.ID)
	}
	for _, t := range s.d.Tabs {
		if oldTabs[t.ID] == nil {
			where[t.ID] = tabAt(t)
			ids = append(ids, t.ID)
		}
	}
	for _, f := range items {
		if oldItems[f.it.ID] == nil {
			where[f.it.ID] = itemAt(f.tab, f.folder, f.it)
			ids = append(ids, f.it.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.QueryContext(s.ctx, `WITH new(id) AS (VALUES (?)`+strings.Repeat(", (?)", len(ids)-1)+`)
  SELECT 'd', id FROM new JOIN dashboards USING (id)
  UNION ALL SELECT 't', id FROM new JOIN tabs USING (id)
  UNION ALL SELECT 'i', id FROM new JOIN items USING (id)`, ids...)
	if err != nil {
		return failure(saveFailed, "checking the ids are free", err)
	}
	var used [][2]string // the table it is in ("d", "t" or "i") and the id
	for rows.Next() {
		var in, id string
		if err := rows.Scan(&in, &id); err != nil {
			rows.Close()
			return failure(saveFailed, "checking the ids are free", err)
		}
		used = append(used, [2]string{in, id})
	}
	if err := closeRows(rows); err != nil {
		return failure(saveFailed, "checking the ids are free", err)
	}
	c := &checker{}
	reported := map[string]bool{}
	for _, u := range used {
		in, id := u[0], u[1]
		if in == "d" && id == s.d.ID || in == "t" && oldTabs[id] != nil || in == "i" && oldItems[id] != nil || reported[id] ||
			where[id] == nil {
			continue // this dashboard's own (or said already)
		}
		reported[id] = true
		c.add(where[id](), "it is the same as a tab, tile or folder on another dashboard; "+reloadAndRetry,
			fmt.Sprintf("id %q is already used", trunc(id)))
	}
	return c.err()
}

// resolve turns every picture pointer of the tree into its row id: a built-in's thin row (added on first
// use, decision 2), or a row of yours, which must still be there. It also checks each remote script tile's
// computer is paired.
func (s *saver) resolve() error {
	c := &checker{}
	var failed error
	hard := func(step string, err error) {
		if failed == nil {
			failed = failure(saveFailed, step, err)
		}
	}
	icon := func(where lazy, kind, ref string) {
		if ref == "" || ref == "none" {
			return
		}
		if _, done := s.icons[ref]; done {
			return
		}
		id, ok, err := s.resolveRef("icons", ref)
		switch {
		case err != nil:
			hard("adding the icon "+ref, err)
		case !ok:
			c.add(where(), "its icon is no longer in Your icons; choose another (click "+placePencil(kind, false)+
				", then Edit icon)", "no icon of yours for "+ref)
		default:
			s.icons[ref] = id
		}
	}
	picture := func(where lazy, kind, ref string) {
		if _, done := s.backgrounds[ref]; done {
			return
		}
		id, ok, err := s.resolveRef("backgrounds", ref)
		switch {
		case err != nil:
			hard("adding the background "+ref, err)
		case !ok:
			c.add(where(), "its background is no longer in Your backgrounds; choose another (click "+
				placePencil(kind, false)+", and choose a background)", "no background of yours for "+ref)
		default:
			s.backgrounds[ref] = id
		}
	}
	background := func(where lazy, kind string, b *Background) {
		if b == nil {
			return
		}
		if b.Picture != "" {
			picture(where, kind, b.Picture)
		}
		for _, ref := range b.Images {
			picture(where, kind, ref)
		}
	}
	helpers := map[string]bool{}
	background(s.dashAt(), PlaceDashboard, s.d.Background)
	for _, t := range s.d.Tabs {
		icon(tabAt(t), PlaceTab, t.Icon)
		background(tabAt(t), PlaceTab, t.Background)
	}
	s.d.Walk(func(t *Tab, folders []*Item, it *Item) {
		w := itemAt(t, innermost(folders), it)
		icon(w, it.Kind, it.Icon)
		if it.Folder != nil {
			background(w, it.Kind, it.Folder.Background)
		}
		if it.Script != nil && !helpers[it.Script.Computer] {
			var one int
			err := s.q.QueryRowContext(s.ctx, `SELECT 1 FROM helpers WHERE id = ?`, it.Script.Computer).Scan(&one)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				c.add(w(), scriptComputerGone, "no helper "+it.Script.Computer)
			case err != nil:
				hard("checking a remote script tile's computer", err)
			default:
				helpers[it.Script.Computer] = true
			}
		}
	})
	if failed != nil {
		return failed
	}
	return c.err()
}

// resolveRef is resolvePicture inside this save.
func (s *saver) resolveRef(table, ref string) (int64, bool, error) {
	return resolvePicture(s.ctx, s.q, s.now, table, ref)
}

func (s *saver) writeDashboard(exists bool, revision int64) error {
	d := s.d
	st := d.Settings
	vals := []any{d.Name, d.Path, d.AdminOnly, nullText(d.NewItemSize), nullText(d.Header.Left), leftText(d.Header),
		nullText(d.Header.Title), titleText(d.Header), nullBool(st.StatusChecksEnabled), nullInt(st.StatusCheckIntervalMinutes),
		nullInt(st.StatusCheckTimeoutSeconds), nullInt(st.EditIdleTimeoutMinutes), nullBool(st.AnimatedFolderBackgrounds)}
	if exists {
		return s.exec(s.dashAt(), `UPDATE dashboards SET name = ?, path = ?, admin_only = ?, new_item_size = ?, header_left = ?,
  header_left_text = ?, header_title = ?, header_title_text = ?, status_checks_enabled = ?, status_interval_minutes = ?, status_timeout_seconds = ?,
  edit_idle_minutes = ?, animated_folder_backgrounds = ?, revision = ? WHERE id = ?`, append(vals, revision+1, d.ID)...)
	}
	return s.exec(s.dashAt(), `INSERT INTO dashboards (name, path, admin_only, new_item_size, header_left, header_left_text,
  header_title, header_title_text, status_checks_enabled, status_interval_minutes, status_timeout_seconds, edit_idle_minutes,
  animated_folder_backgrounds, revision, id, position)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT coalesce(max(position) + 1, 0) FROM dashboards))`,
		append(vals, max(s.firstRevision, 1), d.ID)...)
}

func leftText(h Header) any {
	if h.Left == "own" {
		return h.LeftText
	}
	return nil
}

func titleText(h Header) any {
	if h.Title == "own" {
		return h.TitleText
	}
	return nil
}

// sameTab: a tab's own values (not its items or background) are unchanged.
func sameTab(a, b *Tab) bool {
	return a.Name == b.Name && reflect.DeepEqual(a.Look, b.Look) && a.StopsStatusChecks == b.StopsStatusChecks
}

func (s *saver) lookArgs(l Look) []any {
	var choice, id any
	switch l.Icon {
	case "":
	case "none":
		choice = "none"
	default:
		choice, id = "icon", s.icons[l.Icon]
	}
	return []any{choice, id, nullText(l.IconBgColor), nullText(l.Color), nullFloat(l.Opacity), nullFloat(l.TextOpacity),
		nullFloat(l.IconOpacity), nullText(l.TextColor)}
}

const lookSet = `icon_choice = ?, icon_id = ?, icon_backing = ?, colour = ?, opacity = ?, text_opacity = ?, icon_opacity = ?, text_colour = ?`
const lookNames = `icon_choice, icon_id, icon_backing, colour, opacity, text_opacity, icon_opacity, text_colour`

func (s *saver) writeTab(t *Tab, position int, exists bool) error {
	args := append([]any{t.Name, position, t.StopsStatusChecks}, s.lookArgs(t.Look)...)
	if exists {
		return s.exec(tabAt(t), `UPDATE tabs SET name = ?, position = ?, stops_status_checks = ?, `+lookSet+` WHERE id = ?`,
			append(args, t.ID)...)
	}
	return s.exec(tabAt(t), `INSERT INTO tabs (name, position, stops_status_checks, `+lookNames+`, id, dashboard_id)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(args, t.ID, s.d.ID)...)
}

// itemRow is what an item's own row holds (not its place).
func itemRow(it *Item) any {
	x, y := xy(it)
	return []any{it.Kind, x, y, it.Size, it.Name, it.Description, it.Look}
}

func xy(it *Item) (any, any) {
	if it.Placement == nil {
		return nil, nil
	}
	return it.Placement.X, it.Placement.Y
}

// kindRow is what an item's kind row holds, to compare: the kind part without what lives in other
// rows (a folder's items and background, a link's up codes), plus the box stored with it.
func kindRow(it *Item) any {
	var w, h int
	if it.Placement != nil {
		w, h = it.Placement.W, it.Placement.H
	}
	switch {
	case it.Folder != nil:
		f := *it.Folder
		f.Items, f.Background = nil, nil
		return []any{f, w, h}
	case it.Link != nil:
		l := *it.Link
		l.UpCodes = nil
		return l // the up codes are compared on their own (writeUpCodes)
	case it.Note != nil:
		return []any{*it.Note, w, h}
	case it.Script != nil:
		return *it.Script
	}
	return nil
}

// checkTarget is what a link's status result is a result of: its addresses, whether it is checked,
// and the rules. When it changes, the stored result is of something else (R3).
func checkTarget(l *Link) any {
	return []any{l.URL, l.AwayURL, l.StatusCheck, l.TimeoutSeconds, l.MustContain, codes(l.UpCodes)}
}

// codes is a link's up codes with none and an empty list as one (nil), so sending [] for none is no change.
func codes(c []CodeRange) []CodeRange {
	if len(c) == 0 {
		return nil
	}
	return c
}

// kindTables is each kind's own table.
var kindTables = map[string]string{KindFolder: "folders", KindLink: "link_tiles", KindNote: "note_tiles", KindScript: "script_tiles"}

func (s *saver) writeItem(f flat, old *Item) error {
	it := f.it
	w := itemAt(f.tab, f.folder, it)
	x, y := xy(it)
	args := append([]any{it.Kind, nullText(f.at.tab), nullText(f.at.parent), f.at.position, x, y, nullText(it.Size), it.Name,
		nullText(it.Description)}, s.lookArgs(it.Look)...)
	kindChanged := old != nil && old.Kind != it.Kind
	switch {
	case old == nil:
		if err := s.exec(w, `INSERT INTO items (kind, tab_id, parent_folder_id, position, x, y, size, name, description, `+lookNames+`, id)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(args, it.ID)...); err != nil {
			return err
		}
	case kindChanged || s.old.places[it.ID] != f.at || !reflect.DeepEqual(itemRow(old), itemRow(it)):
		if kindChanged {
			// The old kind's row goes first (its key names the old kind); what it held has moved already.
			if err := s.exec(w, `DELETE FROM `+kindTables[old.Kind]+` WHERE item_id = ?`, it.ID); err != nil {
				return err
			}
		}
		if err := s.exec(w, `UPDATE items SET kind = ?, tab_id = ?, parent_folder_id = ?, position = ?, x = ?, y = ?, size = ?,
  name = ?, description = ?, `+lookSet+` WHERE id = ?`, append(args, it.ID)...); err != nil {
			return err
		}
	}
	insert := old == nil || kindChanged
	if !insert && it.Link != nil && !reflect.DeepEqual(checkTarget(old.Link), checkTarget(it.Link)) {
		// R3: the stored result was for another address or other rules; it goes, and the tile shows
		// "not checked yet" until its next check.
		if err := s.exec(w, `DELETE FROM tile_status WHERE item_id = ?`, it.ID); err != nil {
			return err
		}
	}
	// A box stored on an item inside a folder isn't in the tree (assemble's strays): its row is written again, without.
	if !insert && reflect.DeepEqual(kindRow(old), kindRow(it)) && !s.old.strays[it.ID] {
		return s.writeUpCodes(w, it, old)
	}
	if err := s.writeKind(w, it, insert); err != nil {
		return err
	}
	if insert {
		old = nil
	}
	return s.writeUpCodes(w, it, old)
}

func (s *saver) writeKind(w lazy, it *Item, insert bool) error {
	var cols []string
	var vals []any
	var box [2]any
	if it.Placement != nil && it.Placement.W != 0 {
		box = [2]any{it.Placement.W, it.Placement.H}
	}
	switch {
	case it.Folder != nil:
		f := it.Folder
		var mc, mr any
		if f.MaxTiles != nil {
			mc, mr = f.MaxTiles.Cols, f.MaxTiles.Rows
		}
		cols = []string{"open", "open_w", "open_h", "content_size", "item_sizing", "max_cols", "max_rows", "shape", "tab_position",
			"minimised_icon", "show_title", "stops_status_checks"}
		vals = []any{f.Open, box[0], box[1], nullText(f.ContentSize), nullText(f.ItemSizing), mc, mr, nullText(f.Shape),
			nullText(f.TabPosition), nullText(f.MinimisedIcon), f.ShowTitle, f.StopsStatusChecks}
	case it.Link != nil:
		l := it.Link
		cols = []string{"url", "away_url", "open_mode", "status_check", "check_timeout_seconds", "check_must_contain"}
		vals = []any{nullText(l.URL), nullText(l.AwayURL), nullText(l.OpenMode), l.StatusCheck, nullInt(l.TimeoutSeconds), nullText(l.MustContain)}
	case it.Note != nil:
		n := it.Note
		cols = []string{"shape", "pin", "pin_colour", "pin_metal", "pin_place", "droops", "tape", "tail", "fold", "wide_w", "wide_h"}
		vals = []any{nullText(n.Shape), nullText(n.Pin), nullText(n.PinColor), nullText(n.PinMetal), nullText(n.PinAt), n.Droop,
			nullText(n.Tape), nullText(n.Tail), nullText(n.Fold), box[0], box[1]}
	case it.Script != nil:
		sc := it.Script
		cols = []string{"helper_id", "script_name", "show_output", "when_clicked", "stop_after_minutes", "signed_in_only"}
		vals = []any{sc.Computer, sc.Action, sc.ShowOutput, sc.WhenClicked, nullInt(sc.StopAfterMinutes), sc.SignedInOnly}
	}
	table := kindTables[it.Kind]
	if insert {
		return s.exec(w, `INSERT INTO `+table+` (`+strings.Join(cols, ", ")+`, item_id) VALUES (`+
			strings.Repeat("?, ", len(cols))+`?)`, append(vals, it.ID)...)
	}
	return s.exec(w, `UPDATE `+table+` SET `+strings.Join(cols, " = ?, ")+` = ? WHERE item_id = ?`, append(vals, it.ID)...)
}

// writeUpCodes rewrites a link's up codes when they changed (old is nil for a new link row).
func (s *saver) writeUpCodes(w lazy, it, old *Item) error {
	if it.Link == nil {
		return nil
	}
	var before []CodeRange
	if old != nil && old.Link != nil {
		before = old.Link.UpCodes
	}
	if reflect.DeepEqual(codes(before), codes(it.Link.UpCodes)) {
		return nil
	}
	if len(before) > 0 {
		if err := s.exec(w, `DELETE FROM link_tile_up_codes WHERE item_id = ?`, it.ID); err != nil {
			return err
		}
	}
	for _, r := range it.Link.UpCodes {
		if err := s.exec(w, `INSERT INTO link_tile_up_codes (item_id, from_code, to_code) VALUES (?, ?, ?)`, it.ID, r.From, r.To); err != nil {
			return err
		}
	}
	return nil
}

// level is one place a background can be: its owner key ("d"/"t"/"f" + id), where, and the background.
type level struct {
	owner string
	where lazy
	b     *Background
}

// levels is every level of d that has a background, in tree order (so writes come in one order).
func levels(d *Dashboard) []level {
	var out []level
	if d.Background != nil {
		out = append(out, level{"d" + d.ID, func() string { return dashWhere(d) }, d.Background})
	}
	for _, t := range d.Tabs {
		if t.Background != nil {
			out = append(out, level{"t" + t.ID, tabAt(t), t.Background})
		}
	}
	d.Walk(func(t *Tab, folders []*Item, it *Item) {
		if it.Folder != nil && it.Folder.Background != nil {
			out = append(out, level{"f" + it.ID, itemAt(t, innermost(folders), it), it.Folder.Background})
		}
	})
	return out
}

// writeBackgrounds compares each level's background with the stored one and writes only the change.
func (s *saver) writeBackgrounds(old *Dashboard) error {
	before := map[string]*Background{}
	for _, lv := range levels(old) {
		before[lv.owner] = lv.b
	}
	after := levels(s.d)
	kept := map[string]bool{}
	for _, lv := range after {
		kept[lv.owner] = true
	}
	for _, lv := range levels(old) {
		if id, had := s.old.choices[lv.owner]; had && !kept[lv.owner] {
			if err := s.exec(backgroundAt(lv.where), `DELETE FROM background_choices WHERE id = ?`, id); err != nil {
				return err
			}
		}
	}
	for _, lv := range after {
		w := backgroundAt(lv.where)
		b := lv.b
		id, had := s.old.choices[lv.owner]
		oldB := before[lv.owner]
		var picture any
		if b.Picture != "" {
			picture = s.backgrounds[b.Picture]
		}
		vals := []any{b.Kind, nullText(b.Color), picture, nullFloat(b.Opacity), nullText(b.Fit), nullFloat(b.OverlayOpacity),
			nullInt(b.OverlayBlur), nullInt(b.Interval), nullText(b.Transition), nullFloat(b.TransitionDuration)}
		switch {
		case !had || oldB == nil:
			col := map[byte]string{'d': "dashboard_id", 't': "tab_id", 'f': "folder_id"}[lv.owner[0]]
			if err := s.exec(w, `INSERT INTO background_choices (kind, colour, picture_id, opacity, fit, overlay_opacity, overlay_blur,
  slide_seconds, transition, transition_seconds, `+col+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(vals, lv.owner[1:])...); err != nil {
				return err
			}
			if err := s.q.QueryRowContext(s.ctx, `SELECT id FROM background_choices WHERE `+col+` = ?`, lv.owner[1:]).Scan(&id); err != nil {
				return failure(saveFailed, "reading back a new background", err)
			}
			oldB = nil
		default:
			ob, nb := *oldB, *b
			ob.Images, nb.Images = nil, nil
			if !reflect.DeepEqual(ob, nb) {
				if err := s.exec(w, `UPDATE background_choices SET kind = ?, colour = ?, picture_id = ?, opacity = ?, fit = ?,
  overlay_opacity = ?, overlay_blur = ?, slide_seconds = ?, transition = ?, transition_seconds = ? WHERE id = ?`, append(vals, id)...); err != nil {
					return err
				}
			}
		}
		var oldImages []string
		if oldB != nil {
			oldImages = oldB.Images
		}
		if reflect.DeepEqual(oldImages, b.Images) {
			continue
		}
		if len(oldImages) > 0 {
			if err := s.exec(w, `DELETE FROM slideshow_pictures WHERE choice_id = ?`, id); err != nil {
				return err
			}
		}
		for i, ref := range b.Images {
			if err := s.exec(w, `INSERT INTO slideshow_pictures (choice_id, position, picture_id) VALUES (?, ?, ?)`,
				id, i, s.backgrounds[ref]); err != nil {
				return err
			}
		}
	}
	return nil
}

// sweep removes the thin rows this save stopped using: a built-in nothing points at any more and the
// admin hasn't changed (decision 2). Only rows the stored dashboard pointed at are looked at.
func (s *saver) sweep() error {
	refs, err := pictureReferences()
	if err != nil {
		return failure(saveFailed, "reading the schema's picture references", err)
	}
	for _, x := range []struct {
		table string
		ids   []int64
	}{{"icons", s.old.icons}, {"backgrounds", s.old.pictures}} {
		q := thinSweepQuery(x.table, refs[x.table])
		done := map[int64]bool{}
		for _, id := range x.ids {
			if done[id] {
				continue
			}
			done[id] = true
			if err := s.exec(words("the dashboard's pictures"), q, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// fkTables are the tables a save writes, for PRAGMA foreign_key_check.
var fkTables = []string{"dashboards", "tabs", "items", "folders", "link_tiles", "link_tile_up_codes", "note_tiles",
	"script_tiles", "background_choices", "slideshow_pictures", "icons", "backgrounds", "tile_status"}

// foreignKeyCheck runs PRAGMA foreign_key_check on the tables a save writes; any row it names fails
// the save, said plainly.
func (s *saver) foreignKeyCheck() error {
	c := &checker{}
	for _, table := range fkTables {
		rows, err := s.q.QueryContext(s.ctx, `PRAGMA foreign_key_check(`+table+`)`)
		if err != nil {
			return failure(saveFailed, "checking the links between tables", err)
		}
		for rows.Next() {
			var tb, parent string
			var rowid, fk sql.NullInt64
			if err := rows.Scan(&tb, &rowid, &parent, &fk); err != nil {
				rows.Close()
				return failure(saveFailed, "checking the links between tables", err)
			}
			c.add(dashWhere(s.d), "part of it points at something that is no longer there; "+reloadAndRetry,
				fmt.Sprintf("foreign_key_check: a %s row (rowid %d) points at a missing %s row", tb, rowid.Int64, parent))
		}
		if err := closeRows(rows); err != nil {
			return failure(saveFailed, "checking the links between tables", err)
		}
	}
	return c.err()
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

// exec runs one write. A value the database refuses is a *Refusal naming where and the rule in words;
// any other failure is a *Failure saying where in its detail.
func (s *saver) exec(where lazy, query string, args ...any) error {
	if _, err := s.q.ExecContext(s.ctx, query, args...); err != nil {
		if rule, detail, ok := dbRule(err); ok {
			return refused(where(), rule, detail)
		}
		return failure(saveFailed, "writing "+where(), err)
	}
	return nil
}

var (
	checkFailed   = regexp.MustCompile(`CHECK constraint failed: (.*?)(?: \(\d+\))?$`)
	uniqueFailed  = regexp.MustCompile(`UNIQUE constraint failed: ([\w.]+)`)
	notNullFailed = regexp.MustCompile(`NOT NULL constraint failed: (\w+)\.(\w+)`)
)

// dbRule puts a refusal by the database into plain words, with the database's own words as the detail;
// ok is false for a failure that isn't a refusal.
func dbRule(err error) (rule, detail string, ok bool) {
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code()&0xff != 19 { // SQLITE_CONSTRAINT
		return "", "", false
	}
	msg := se.Error()
	return ruleFromMessage(msg), msg, true
}

// ruleFromMessage is the plain words for the database's refusal msg: a column by its words
// (words.go), a table rule by its own name or its plain words, never a database name.
func ruleFromMessage(msg string) string {
	if m := checkFailed.FindStringSubmatch(msg); m != nil {
		if target, rule, found := strings.Cut(m[1], ": "); found {
			if _, col, isCol := strings.Cut(target, "."); isCol {
				if w, ok := columnWords[col]; ok {
					return "its " + w + " isn't allowed; " + reloadAndRetry
				}
				return "one of its values isn't allowed; " + reloadAndRetry
			}
			if w, ok := ruleWords[rule]; ok {
				rule = w
			}
			return "HOPS refused it, because " + rule + "; " + reloadAndRetry
		}
		return "one of its values isn't allowed with the others; " + reloadAndRetry
	}
	if m := uniqueFailed.FindStringSubmatch(msg); m != nil {
		switch m[1] {
		case "items.id", "tabs.id", "dashboards.id":
			return "it is the same as a tab, tile or folder on another dashboard; " + reloadAndRetry
		case "dashboards.path":
			return "its address is already used by another dashboard; choose another"
		}
		return "2 of its parts were given the same place; " + reloadAndRetry
	}
	if m := notNullFailed.FindStringSubmatch(msg); m != nil {
		if w, ok := columnWords[m[2]]; ok {
			return "its " + w + " is missing; " + reloadAndRetry
		}
		return "one of its values is missing; " + reloadAndRetry
	}
	if strings.Contains(msg, "FOREIGN KEY") {
		return "part of it points at something that is no longer there; " + reloadAndRetry
	}
	return "the database refused it; " + reloadAndRetry
}

func nullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullBool(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
}
