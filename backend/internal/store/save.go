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

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// StaleError: the dashboard was saved again after the copy being saved was read.
type StaleError struct{ Stored, Base int64 }

func (e *StaleError) Error() string {
	return fmt.Sprintf("couldn't save the dashboard, nothing was changed: another save came first (yours was made from "+
		"version %d, and it is now at version %d). Reload the page to get the latest, then make your changes again", e.Base, e.Stored)
}

// SaveDashboard stores dashboard d (design §4.3), made from the stored revision baseRevision (0 for a new
// dashboard), and answers with the stored dashboard, read back inside the same transaction. It is one
// transaction, all or nothing:
//   - d is checked first (CheckDashboard, with the stored copy for the rule that keeps a folder at the
//     size it was stored); a refusal is a *Refusal naming each item and rule;
//   - a stale base revision is a *StaleError; nothing is changed;
//   - rows are compared by id with the stored ones: only what changed is written, so a kept tile keeps
//     its status row; positions move in two steps (first to a free range, then to their places), so
//     the order rules never trip mid-way;
//   - a built-in icon or background gets its thin row on first use, and loses it when its last use goes
//     unless the admin changed it (decision 2);
//   - the revision goes up by one; PRAGMA foreign_key_check runs before the commit.
//
// A dashboard's place in the list is kept (a new one goes last): moving dashboards is its own action.
func SaveDashboard(ctx context.Context, db *sql.DB, d *Dashboard, baseRevision int64) (*Tree, error) {
	return save(ctx, db, d, baseRevision, nil)
}

// save is SaveDashboard; wrap, in tests only, wraps the transaction (to count or fail its writes).
func save(ctx context.Context, db *sql.DB, d *Dashboard, base int64, wrap func(querier) querier) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't start: %w", err)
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
	s := &saver{ctx: ctx, q: q, d: d, now: hopstime.NowMillis(), icons: map[string]int64{}, backgrounds: map[string]int64{}}
	if err := s.run(base); err != nil {
		return nil, err
	}
	tree, err := assemble(ctx, q, d.ID)
	if err != nil {
		return nil, fmt.Errorf("couldn't save the dashboard, nothing was changed: reading it back: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("couldn't save the dashboard, nothing was changed: %w", err)
	}
	committed = true
	return tree, nil
}

type saver struct {
	ctx         context.Context
	q           querier
	d           *Dashboard
	now         int64
	icons       map[string]int64 // a pointer in the tree → its row id
	backgrounds map[string]int64
	oldIcons    []int64 // the rows the stored dashboard pointed at: the sweep's candidates
	oldPictures []int64
}

// The free range positions pass through on their way to their places (two-step positions).
const freePositions = int64(1) << 40

// place is where an item or tab stands.
type place struct {
	tab, parent string
	position    int
}

// flat is an item of the tree with its place.
type flat struct {
	it  *Item
	tab *Tab
	at  place
}

func (s *saver) run(base int64) error {
	ctx, d := s.ctx, s.d
	if err := s.exec("the dashboard", `PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	var stored int64
	err := s.q.QueryRowContext(ctx, `SELECT revision FROM dashboards WHERE id = ?`, d.ID).Scan(&stored)
	exists := err == nil
	switch {
	case errors.Is(err, sql.ErrNoRows) && base != 0:
		return fmt.Errorf("couldn't save the dashboard, nothing was changed: %q isn't there any more (it was deleted "+
			"since you opened it). Reload the page: %w", d.Name, ErrNoDashboard)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't read its version: %w", err)
	case exists && base == 0:
		return &Refusal{Problems: []Problem{{fmt.Sprintf("the dashboard %q", nameOr(d.Name)), "a dashboard with its id is already there"}}}
	case exists && stored != base:
		return &StaleError{Stored: stored, Base: base}
	}
	var clash string
	err = s.q.QueryRowContext(ctx, `SELECT name FROM dashboards WHERE path = ? AND id <> ?`, d.Path, d.ID).Scan(&clash)
	if err == nil {
		return &Refusal{Problems: []Problem{{fmt.Sprintf("the dashboard %q", nameOr(d.Name)),
			fmt.Sprintf("the address %s is already used by the dashboard %q; choose another", d.Path, nameOr(clash))}}}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't check its address: %w", err)
	}

	// What is stored now: the old tree, the old places, and the pictures it points at.
	old := &Dashboard{}
	oldPlaces := map[string]place{}
	oldTabPos := map[string]int{}
	oldChoices := map[string]int64{} // owner → choice id
	if exists {
		t, err := assemble(ctx, s.q, d.ID)
		if err != nil {
			return fmt.Errorf("couldn't save the dashboard, nothing was changed: reading the stored copy: %w", err)
		}
		old = t.Dashboard
		if err := s.readOld(oldPlaces, oldTabPos, oldChoices); err != nil {
			return err
		}
	}
	// Every rule, now that the stored copy is known (a folder kept at its stored size is allowed).
	kept := map[string]Placement{}
	for _, t := range old.Tabs {
		for _, it := range t.Items {
			if it.Folder != nil && it.Placement != nil {
				kept[it.ID] = *it.Placement
			}
		}
	}
	if err := checkDashboard(d, kept); err != nil {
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
		var walk func(parent string, list []*Item)
		walk = func(parent string, list []*Item) {
			for i, it := range list {
				at := place{parent: parent, position: i}
				if parent == "" {
					at.tab = t.ID
				}
				items = append(items, flat{it, t, at})
				newItems[it.ID] = true
				if it.Folder != nil {
					walk(it.ID, it.Folder.Items)
				}
			}
		}
		walk("", t.Items)
	}

	if err := s.resolve(); err != nil {
		return err
	}

	// Step 1 of the positions: every tab and item whose place changes goes to the free range, at its
	// new parent (so nothing it holds goes with a parent deleted below).
	next := freePositions
	for i, t := range d.Tabs {
		if p, ok := oldTabPos[t.ID]; ok && p != i {
			if err := s.exec(tabWhere(t), `UPDATE tabs SET position = ? WHERE id = ?`, next, t.ID); err != nil {
				return err
			}
			next++
		}
	}
	for _, f := range items {
		if p, ok := oldPlaces[f.it.ID]; ok && p != f.at {
			x, y := xy(f.it)
			if err := s.exec(itemWhere(f.tab, f.it), `UPDATE items SET tab_id = ?, parent_folder_id = ?, x = ?, y = ?, position = ? WHERE id = ?`,
				nullText(f.at.tab), nullText(f.at.parent), x, y, next, f.it.ID); err != nil {
				return err
			}
			next++
		}
	}

	// What is gone: items, then tabs (their rows, kind rows, status rows and backgrounds go with them).
	var gone error
	old.Walk(func(tab *Tab, _ []*Item, it *Item) {
		if gone == nil && !newItems[it.ID] {
			gone = s.exec(itemWhere(tab, it), `DELETE FROM items WHERE id = ?`, it.ID)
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
			if err := s.exec(tabWhere(t), `DELETE FROM tabs WHERE id = ?`, t.ID); err != nil {
				return err
			}
		}
	}

	// The dashboard row: new, or its values and the next revision.
	if err := s.writeDashboard(exists, stored); err != nil {
		return err
	}

	// Tabs: new ones added, changed ones (values or place) written.
	for i, t := range d.Tabs {
		ot := oldTabs[t.ID]
		if ot != nil && oldTabPos[t.ID] == i && sameTab(ot, t) {
			continue
		}
		if err := s.writeTab(t, i, ot != nil); err != nil {
			return err
		}
	}

	// Items: the items row, then the kind's row, each written only when it changed.
	for _, f := range items {
		if err := s.writeItem(f, oldItems[f.it.ID], oldPlaces); err != nil {
			return err
		}
	}

	// Backgrounds of the dashboard, its tabs and its folders.
	if err := s.writeBackgrounds(old, oldChoices); err != nil {
		return err
	}

	if err := s.sweep(); err != nil {
		return err
	}
	return s.foreignKeyCheck()
}

// readOld reads the stored places of the dashboard's items and tabs, its background choices' ids, and
// the pictures it points at.
func (s *saver) readOld(places map[string]place, tabPos map[string]int, choices map[string]int64) error {
	fail := func(err error) error {
		return fmt.Errorf("couldn't save the dashboard, nothing was changed: reading the stored copy: %w", err)
	}
	rows, err := s.q.QueryContext(s.ctx, treeCTE+`SELECT id, coalesce(tab_id, ''), coalesce(parent_folder_id, ''), position
FROM items WHERE id IN (SELECT id FROM tree)`, s.d.ID)
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var id string
		var p place
		if err := rows.Scan(&id, &p.tab, &p.parent, &p.position); err != nil {
			rows.Close()
			return fail(err)
		}
		places[id] = p
	}
	if err := closeRows(rows); err != nil {
		return fail(err)
	}
	rows, err = s.q.QueryContext(s.ctx, `SELECT id, position FROM tabs WHERE dashboard_id = ?`, s.d.ID)
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var id string
		var p int
		if err := rows.Scan(&id, &p); err != nil {
			rows.Close()
			return fail(err)
		}
		tabPos[id] = p
	}
	if err := closeRows(rows); err != nil {
		return fail(err)
	}
	rows, err = s.q.QueryContext(s.ctx, treeCTE+`SELECT bc.id, coalesce('d' || bc.dashboard_id, 't' || bc.tab_id, 'f' || bc.folder_id)
FROM background_choices bc`+choicesWhere, s.d.ID)
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var id int64
		var owner string
		if err := rows.Scan(&id, &owner); err != nil {
			rows.Close()
			return fail(err)
		}
		choices[owner] = id
	}
	if err := closeRows(rows); err != nil {
		return fail(err)
	}
	for _, x := range []struct {
		into  *[]int64
		query string
	}{
		{&s.oldIcons, `SELECT icon_id FROM tabs WHERE dashboard_id = ?1
  UNION SELECT icon_id FROM items WHERE id IN (SELECT id FROM tree)`},
		{&s.oldPictures, `SELECT bc.picture_id FROM background_choices bc` + choicesWhere + `
  UNION SELECT sp.picture_id FROM slideshow_pictures sp WHERE sp.choice_id IN (SELECT bc.id FROM background_choices bc` + choicesWhere + `)`},
	} {
		rows, err := s.q.QueryContext(s.ctx, treeCTE+x.query, s.d.ID)
		if err != nil {
			return fail(err)
		}
		for rows.Next() {
			var id sql.NullInt64 // empty: no icon or picture there
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return fail(err)
			}
			if id.Valid {
				*x.into = append(*x.into, id.Int64)
			}
		}
		if err := closeRows(rows); err != nil {
			return fail(err)
		}
	}
	return nil
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

// resolve turns every picture pointer of the tree into its row id: a built-in's thin row (added on first
// use, decision 2), or a row of yours, which must still be there. It also checks each script tile's
// computer is paired.
func (s *saver) resolve() error {
	c := &checker{}
	var failed error
	hard := func(where, what string, err error) {
		if failed == nil {
			failed = fmt.Errorf("couldn't save the dashboard, nothing was changed: %s: couldn't add %s: %w", where, what, err)
		}
	}
	icon := func(where, ref string) {
		if ref == "" || ref == "none" {
			return
		}
		if _, done := s.icons[ref]; done {
			return
		}
		id, ok, err := s.resolveRef("icons", ref)
		if err != nil {
			hard(where, "its icon", err)
			return
		}
		if !ok {
			c.add(where, "its icon is no longer in Your icons; choose another")
			return
		}
		s.icons[ref] = id
	}
	picture := func(where, ref string) {
		if _, done := s.backgrounds[ref]; done {
			return
		}
		id, ok, err := s.resolveRef("backgrounds", ref)
		if err != nil {
			hard(where, "its background picture", err)
			return
		}
		if !ok {
			c.add(where, "its background picture is no longer in Your backgrounds; choose another")
			return
		}
		s.backgrounds[ref] = id
	}
	background := func(where string, b *Background) {
		if b == nil {
			return
		}
		if b.Picture != "" {
			picture(where, b.Picture)
		}
		for _, ref := range b.Images {
			picture(where, ref)
		}
	}
	helpers := map[string]bool{}
	background(fmt.Sprintf("the dashboard %q", nameOr(s.d.Name)), s.d.Background)
	for _, t := range s.d.Tabs {
		icon(tabWhere(t), t.Icon)
		background(tabWhere(t), t.Background)
	}
	s.d.Walk(func(t *Tab, _ []*Item, it *Item) {
		w := itemWhere(t, it)
		icon(w, it.Icon)
		if it.Folder != nil {
			background(w, it.Folder.Background)
		}
		if it.Script != nil && !helpers[it.Script.Computer] {
			var one int
			err := s.q.QueryRowContext(s.ctx, `SELECT 1 FROM helpers WHERE id = ?`, it.Script.Computer).Scan(&one)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				c.add(w, "the computer it runs on isn't paired with HOPS any more; choose another, or pair it again")
			case err != nil:
				hard(w, "a check of its computer", err)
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

// resolveRef is the row id in table (icons or backgrounds) for pointer ref; ok is false for a row of
// yours that isn't there. A built-in's thin row is added if it has none.
func (s *saver) resolveRef(table, ref string) (int64, bool, error) {
	var id int64
	if mine, ok := parseYours(ref); ok {
		err := s.q.QueryRowContext(s.ctx, `SELECT id FROM `+table+` WHERE id = ? AND picture_sha256 IS NOT NULL`, mine).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return id, err == nil, err
	}
	err := s.q.QueryRowContext(s.ctx, `SELECT id FROM `+table+` WHERE builtin_key = ?`, ref).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	r, err := s.q.ExecContext(s.ctx, `INSERT INTO `+table+` (builtin_key, added_at) VALUES (?, ?)`, ref, s.now)
	if err != nil {
		return 0, false, err
	}
	id, err = r.LastInsertId()
	return id, err == nil, err
}

func (s *saver) writeDashboard(exists bool, stored int64) error {
	d := s.d
	w := fmt.Sprintf("the dashboard %q", nameOr(d.Name))
	st := d.Settings
	vals := []any{d.Name, d.Path, d.AdminOnly, nullText(d.NewItemSize), nullText(d.Header.LeftText), nullText(d.Header.Title),
		titleText(d.Header), nullBool(st.StatusChecksEnabled), nullInt(st.StatusCheckIntervalMinutes),
		nullInt(st.StatusCheckTimeoutSeconds), nullInt(st.EditIdleTimeoutMinutes), nullBool(st.AnimatedFolderBackgrounds)}
	if exists {
		return s.exec(w, `UPDATE dashboards SET name = ?, path = ?, admin_only = ?, new_item_size = ?, header_left_text = ?,
  header_title = ?, header_title_text = ?, status_checks_enabled = ?, status_interval_minutes = ?, status_timeout_seconds = ?,
  edit_idle_minutes = ?, animated_folder_backgrounds = ?, revision = ? WHERE id = ?`, append(vals, stored+1, d.ID)...)
	}
	return s.exec(w, `INSERT INTO dashboards (name, path, admin_only, new_item_size, header_left_text, header_title,
  header_title_text, status_checks_enabled, status_interval_minutes, status_timeout_seconds, edit_idle_minutes,
  animated_folder_backgrounds, revision, id, position)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, (SELECT coalesce(max(position) + 1, 0) FROM dashboards))`,
		append(vals, d.ID)...)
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
		return s.exec(tabWhere(t), `UPDATE tabs SET name = ?, position = ?, stops_status_checks = ?, `+lookSet+` WHERE id = ?`,
			append(args, t.ID)...)
	}
	return s.exec(tabWhere(t), `INSERT INTO tabs (name, position, stops_status_checks, `+lookNames+`, id, dashboard_id)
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
		return l
	case it.Note != nil:
		return []any{*it.Note, w, h}
	case it.Script != nil:
		return *it.Script
	}
	return nil
}

// kindTables is each kind's own table.
var kindTables = map[string]string{KindFolder: "folders", KindLink: "link_tiles", KindNote: "note_tiles", KindScript: "script_tiles"}

func (s *saver) writeItem(f flat, old *Item, oldPlaces map[string]place) error {
	it := f.it
	w := itemWhere(f.tab, it)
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
	case kindChanged || oldPlaces[it.ID] != f.at || !reflect.DeepEqual(itemRow(old), itemRow(it)):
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
	if !insert && reflect.DeepEqual(kindRow(old), kindRow(it)) {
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

func (s *saver) writeKind(w string, it *Item, insert bool) error {
	var cols []string
	var vals []any
	var box [2]any
	if it.Placement != nil && it.Placement.W != 0 {
		box = [2]any{it.Placement.W, it.Placement.H}
	}
	switch {
	case it.Folder != nil:
		f := it.Folder
		var cols2, rows2 any
		if f.MaxTiles != nil {
			cols2, rows2 = f.MaxTiles.Cols, f.MaxTiles.Rows
		}
		cols = []string{"open", "open_w", "open_h", "content_size", "item_sizing", "max_cols", "max_rows", "shape", "tab_position",
			"minimised_icon", "show_title", "stops_status_checks"}
		vals = []any{f.Open, box[0], box[1], nullText(f.ContentSize), nullText(f.ItemSizing), cols2, rows2, nullText(f.Shape),
			nullText(f.TabPosition), nullText(f.MinimisedIcon), f.ShowTitle, f.StopsStatusChecks}
	case it.Link != nil:
		l := it.Link
		cols = []string{"url", "away_url", "open_mode", "status_check", "check_timeout_seconds", "check_must_contain"}
		vals = []any{l.URL, nullText(l.AwayURL), nullText(l.OpenMode), l.StatusCheck, nullInt(l.TimeoutSeconds), nullText(l.MustContain)}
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
func (s *saver) writeUpCodes(w string, it, old *Item) error {
	if it.Link == nil {
		return nil
	}
	var before []CodeRange
	if old != nil && old.Link != nil {
		before = old.Link.UpCodes
	}
	if reflect.DeepEqual(before, it.Link.UpCodes) {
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

// writeBackgrounds compares each level's background with the stored one and writes only the change.
func (s *saver) writeBackgrounds(old *Dashboard, oldChoices map[string]int64) error {
	type level struct {
		owner, where string
		b            *Background
	}
	collect := func(d *Dashboard) map[string]level {
		out := map[string]level{}
		if d.Background != nil {
			out["d"+d.ID] = level{"d" + d.ID, fmt.Sprintf("the dashboard %q", nameOr(d.Name)), d.Background}
		}
		for _, t := range d.Tabs {
			if t.Background != nil {
				out["t"+t.ID] = level{"t" + t.ID, tabWhere(t), t.Background}
			}
		}
		d.Walk(func(t *Tab, _ []*Item, it *Item) {
			if it.Folder != nil && it.Folder.Background != nil {
				out["f"+it.ID] = level{"f" + it.ID, itemWhere(t, it), it.Folder.Background}
			}
		})
		return out
	}
	before, after := collect(old), collect(s.d)
	for owner, id := range oldChoices {
		if _, kept := after[owner]; !kept {
			if err := s.exec("a background", `DELETE FROM background_choices WHERE id = ?`, id); err != nil {
				return err
			}
		}
	}
	for _, owner := range orderedOwners(s.d) {
		lv, ok := after[owner]
		if !ok {
			continue
		}
		w := lv.where + "'s background"
		b := lv.b
		id, had := oldChoices[owner]
		var oldB *Background
		if had {
			oldB = before[owner].b
		}
		var picture any
		if b.Picture != "" {
			picture = s.backgrounds[b.Picture]
		}
		vals := []any{b.Kind, nullText(b.Color), picture, nullFloat(b.Opacity), nullText(b.Fit), nullFloat(b.OverlayOpacity),
			nullInt(b.OverlayBlur), nullInt(b.Interval), nullText(b.Transition), nullFloat(b.TransitionDuration)}
		const set = `kind = ?, colour = ?, picture_id = ?, opacity = ?, fit = ?, overlay_opacity = ?, overlay_blur = ?,
  slide_seconds = ?, transition = ?, transition_seconds = ?`
		switch {
		case !had:
			col := map[byte]string{'d': "dashboard_id", 't': "tab_id", 'f': "folder_id"}[owner[0]]
			if err := s.exec(w, `INSERT INTO background_choices (kind, colour, picture_id, opacity, fit, overlay_opacity, overlay_blur,
  slide_seconds, transition, transition_seconds, `+col+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(vals, owner[1:])...); err != nil {
				return err
			}
			if err := s.q.QueryRowContext(s.ctx, `SELECT id FROM background_choices WHERE `+col+` = ?`, owner[1:]).Scan(&id); err != nil {
				return fmt.Errorf("couldn't save the dashboard, nothing was changed: reading back %s: %w", w, err)
			}
		default:
			ob, nb := *oldB, *b
			ob.Images, nb.Images = nil, nil
			if !reflect.DeepEqual(ob, nb) {
				if err := s.exec(w, `UPDATE background_choices SET `+set+` WHERE id = ?`, append(vals, id)...); err != nil {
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

// orderedOwners is every level that can have a background, in tree order (so writes come in one order).
func orderedOwners(d *Dashboard) []string {
	out := []string{"d" + d.ID}
	for _, t := range d.Tabs {
		out = append(out, "t"+t.ID)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.Folder != nil {
			out = append(out, "f"+it.ID)
		}
	})
	return out
}

// sweep removes the thin rows this save stopped using: a built-in nothing points at any more and the
// admin hasn't changed (decision 2). Only rows the stored dashboard pointed at are looked at.
func (s *saver) sweep() error {
	for _, id := range s.oldIcons {
		if err := s.exec("the dashboard's icons", `DELETE FROM icons WHERE id = ? AND builtin_key IS NOT NULL
  AND name IS NULL AND category_id IS NULL AND colour IS NULL
  AND NOT EXISTS (SELECT 1 FROM tabs WHERE icon_id = ?1) AND NOT EXISTS (SELECT 1 FROM items WHERE icon_id = ?1)
  AND NOT EXISTS (SELECT 1 FROM icon_categories WHERE icon_id = ?1)
  AND NOT EXISTS (SELECT 1 FROM background_categories WHERE icon_id = ?1)
  AND NOT EXISTS (SELECT 1 FROM discovery_categories WHERE icon_id = ?1)`, id); err != nil {
			return err
		}
	}
	for _, id := range s.oldPictures {
		if err := s.exec("the dashboard's backgrounds", `DELETE FROM backgrounds WHERE id = ? AND builtin_key IS NOT NULL
  AND name IS NULL AND category_id IS NULL
  AND NOT EXISTS (SELECT 1 FROM background_choices WHERE picture_id = ?1)
  AND NOT EXISTS (SELECT 1 FROM slideshow_pictures WHERE picture_id = ?1)`, id); err != nil {
			return err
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
			return fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't check its links between tables: %w", err)
		}
		for rows.Next() {
			var tb, parent string
			var rowid, fk sql.NullInt64
			if err := rows.Scan(&tb, &rowid, &parent, &fk); err != nil {
				rows.Close()
				return fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't check its links between tables: %w", err)
			}
			c.add("the dashboard", "a row of %s points at a %s row that isn't there", strings.ReplaceAll(tb, "_", " "), strings.ReplaceAll(parent, "_", " "))
		}
		if err := closeRows(rows); err != nil {
			return fmt.Errorf("couldn't save the dashboard, nothing was changed: couldn't check its links between tables: %w", err)
		}
	}
	return c.err()
}

// exec runs one write. A value the database refuses is a *Refusal naming where and the rule in words;
// any other failure is an error saying where.
func (s *saver) exec(where, query string, args ...any) error {
	if _, err := s.q.ExecContext(s.ctx, query, args...); err != nil {
		if rule, ok := dbRule(err); ok {
			return &Refusal{Problems: []Problem{{where, rule}}}
		}
		return fmt.Errorf("couldn't save the dashboard, nothing was changed: %s: %w", where, err)
	}
	return nil
}

var (
	checkFailed   = regexp.MustCompile(`CHECK constraint failed: (.*?)(?: \(\d+\))?$`)
	uniqueFailed  = regexp.MustCompile(`UNIQUE constraint failed: ([\w.]+)`)
	notNullFailed = regexp.MustCompile(`NOT NULL constraint failed: \w+\.(\w+)`)
)

// dbRule puts a refusal by the database into words, without the database's own words; ok is false for
// a failure that isn't a refusal.
func dbRule(err error) (string, bool) {
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code()&0xff != 19 { // SQLITE_CONSTRAINT
		return "", false
	}
	msg := se.Error()
	if m := checkFailed.FindStringSubmatch(msg); m != nil {
		name := m[1]
		if target, rule, ok := strings.Cut(name, ": "); ok {
			if _, col, isCol := strings.Cut(target, "."); isCol {
				return "its " + strings.ReplaceAll(col, "_", " ") + " must be " + rule, true
			}
			return "the rule " + rule + " isn't kept", true
		}
		return "a value isn't allowed", true
	}
	if m := uniqueFailed.FindStringSubmatch(msg); m != nil {
		switch m[1] {
		case "items.id", "tabs.id":
			return "its id is already used on another dashboard", true
		case "dashboards.path":
			return "its address is already used by another dashboard", true
		}
		return "two things were given the same place", true
	}
	if m := notNullFailed.FindStringSubmatch(msg); m != nil {
		return "its " + strings.ReplaceAll(m[1], "_", " ") + " is missing", true
	}
	if strings.Contains(msg, "FOREIGN KEY") {
		return "it points at something that isn't there", true
	}
	return "the database refused it", true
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
