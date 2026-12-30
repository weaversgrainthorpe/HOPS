package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// "Where used", deleting an icon or background of yours, and the picture sweep (design §2.4).
//
// "Where used" is one query per column that points at the entry, and the columns are read from the
// schema (referencesTo), never a walk of a document. Every such column has its words (useQueries) and
// its way of being cleared (clearers); a test fails for a column that has neither, so a table added
// later (phase 1.7's detectors and Discovery rows) can't be left out quietly.

// use is a Use and the dashboard it is on (by id, to give that dashboard a new revision).
type use struct {
	Use
	dashID string
	tile   bool // a link or remote script tile's icon: without it, the tile shows HOPS's plain icon (showsPlainIcon)
}

// itemsCTE climbs from the items picked by %s (a query giving item, extra) to their tab, through the
// folders they are inside.
const itemsCTE = `WITH RECURSIVE climb(start, extra, cur, tab) AS (
  SELECT i.id, x.extra, i.parent_folder_id, i.tab_id FROM items i JOIN (%s) x ON x.item = i.id
  UNION ALL
  SELECT c.start, c.extra, p.parent_folder_id, p.tab_id FROM climb c JOIN items p ON p.id = c.cur WHERE c.tab IS NULL)
SELECT d.id, d.name, i.kind, i.name, t.name, c.extra, f.id IS NOT NULL, coalesce(f.name, '') FROM climb c
  JOIN items i ON i.id = c.start LEFT JOIN items f ON f.id = i.parent_folder_id
  JOIN tabs t ON t.id = c.tab JOIN dashboards d ON d.id = t.dashboard_id WHERE c.tab IS NOT NULL
  ORDER BY d.position, t.position, i.id`

// itemUses is the uses of the items picked by pick (a query giving item, extra, with ?1), each worded by
// place(itemWords, extra).
func itemUses(ctx context.Context, q querier, pick string, id any, place func(item, extra string) string) ([]use, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf(itemsCTE, pick), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []use
	for rows.Next() {
		var dashID, dash, kind, name, tab, extra, folder string
		var inFolder bool
		if err := rows.Scan(&dashID, &dash, &kind, &name, &tab, &extra, &inFolder, &folder); err != nil {
			return nil, err
		}
		// Dashboard › tab › folder › tile (round 29): an item in a folder names the folder it is in.
		item := fmt.Sprintf("the %s %q in the %q tab", kindWord(kind), nameOr(name), nameOr(tab))
		if inFolder {
			item = fmt.Sprintf("the %s %q in the folder %q in the %q tab", kindWord(kind), nameOr(name), nameOr(folder), nameOr(tab))
		}
		out = append(out, use{Use{Dashboard: dash, Place: place(item, extra)}, dashID, showsPlainIcon(kind)})
	}
	return out, rows.Err()
}

// rowUses runs query (giving dashboard id, dashboard name, and a name) with ?1 = id; place words each
// use from its name.
func rowUses(ctx context.Context, q querier, query string, id any, place func(name string) string) ([]use, error) {
	rows, err := q.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []use
	for rows.Next() {
		var u use
		var name string
		if err := rows.Scan(&u.dashID, &u.Dashboard, &name); err != nil {
			return nil, err
		}
		u.Place = place(name)
		out = append(out, u)
	}
	return out, rows.Err()
}

// backgroundUses is the uses of the background choices picked by choices (a query giving choice ids,
// with ?1): the dashboard's, a tab's or a folder's, worded with what ("background" or "slideshow").
func backgroundUses(ctx context.Context, q querier, choices, what string, id any) ([]use, error) {
	out, err := rowUses(ctx, q, `SELECT d.id, d.name, '' FROM background_choices bc
JOIN dashboards d ON d.id = bc.dashboard_id WHERE bc.id IN (`+choices+`) ORDER BY d.position`, id,
		func(string) string { return "the " + what })
	if err != nil {
		return nil, err
	}
	tabs, err := rowUses(ctx, q, `SELECT d.id, d.name, t.name FROM background_choices bc
JOIN tabs t ON t.id = bc.tab_id JOIN dashboards d ON d.id = t.dashboard_id WHERE bc.id IN (`+choices+`)
ORDER BY d.position, t.position`, id, func(tab string) string { return "the " + what + " of " + tabWhere(&Tab{Name: tab}) })
	if err != nil {
		return nil, err
	}
	folders, err := itemUses(ctx, q, `SELECT bc.folder_id AS item, '' AS extra FROM background_choices bc WHERE bc.id IN (`+choices+`)`,
		id, func(item, _ string) string { return "the " + what + " of " + item })
	if err != nil {
		return nil, err
	}
	return append(append(out, tabs...), folders...), nil
}

// categoryIconUses is the categories of list whose icon is ?1.
func categoryIconUses(list string) func(ctx context.Context, q querier, id any) ([]use, error) {
	return func(ctx context.Context, q querier, id any) ([]use, error) {
		rows, err := q.QueryContext(ctx, `SELECT builtin_key, name FROM `+list+` WHERE icon_id = ?1 ORDER BY position, id`, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []use
		for rows.Next() {
			var key, name sql.NullString
			if err := rows.Scan(&key, &name); err != nil {
				return nil, err
			}
			n := name.String
			if !name.Valid && key.Valid {
				b, _ := BuiltInCategory(list, key.String) // a key HOPS doesn't have is named by Check database
				n = b.Name
			}
			out = append(out, use{Use: Use{Place: categoryWords(list, n)}})
		}
		return out, rows.Err()
	}
}

// namedUses is the uses query gives (one name each, with ?1 = id), on no dashboard, worded by words.
func namedUses(ctx context.Context, q querier, query string, id any, words func(name string) string) ([]use, error) {
	rows, err := q.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []use
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, use{Use: Use{Place: words(name)}})
	}
	return out, rows.Err()
}

// useQueries: for each column that points at an icon or a background, where it is used, in words.
var useQueries = map[string]func(ctx context.Context, q querier, id any) ([]use, error){
	"tabs.icon_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return rowUses(ctx, q, `SELECT d.id, d.name, t.name FROM tabs t JOIN dashboards d ON d.id = t.dashboard_id
WHERE t.icon_id = ?1 ORDER BY d.position, t.position`, id, func(tab string) string { return tabWhere(&Tab{Name: tab}) })
	},
	"items.icon_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return itemUses(ctx, q, `SELECT id AS item, '' AS extra FROM items WHERE icon_id = ?1`, id,
			func(item, _ string) string { return item })
	},
	"icon_categories.icon_id":       categoryIconUses(IconCategories),
	"background_categories.icon_id": categoryIconUses(BackgroundCategories),
	"discovery_categories.icon_id":  categoryIconUses(DiscoveryCategories),
	"detectors.icon_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return namedUses(ctx, q, `SELECT coalesce(name, builtin_key) FROM detectors WHERE icon_id = ?1 ORDER BY id`, id, detectorWords)
	},
	"scan_results.icon_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return namedUses(ctx, q, `SELECT coalesce(edit_name, name) FROM scan_results WHERE icon_id = ?1 ORDER BY id`, id, resultWords)
	},
	"scan_results.edit_icon_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		// A result that names it in both columns is one use, already given above.
		return namedUses(ctx, q, `SELECT coalesce(edit_name, name) FROM scan_results WHERE edit_icon_id = ?1 AND icon_id IS NOT ?1 ORDER BY id`, id, resultWords)
	},
	"background_choices.picture_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return backgroundUses(ctx, q, `SELECT id FROM background_choices WHERE picture_id = ?1`, "background", id)
	},
	"slideshow_pictures.picture_id": func(ctx context.Context, q querier, id any) ([]use, error) {
		return backgroundUses(ctx, q, `SELECT DISTINCT choice_id FROM slideshow_pictures WHERE picture_id = ?1`, "slideshow", id)
	},
}

// usesOf is every use of row id of table (icons or backgrounds).
func usesOf(ctx context.Context, q querier, table string, id int64) ([]use, error) {
	refs, err := referencesTo(table + "(id)")
	if err != nil {
		return nil, err
	}
	var out []use
	for _, r := range refs {
		fn, ok := useQueries[r.table+"."+r.column]
		if !ok {
			return nil, fmt.Errorf("no where-used words for %s.%s", r.table, r.column)
		}
		u, err := fn(ctx, q, id)
		if err != nil {
			return nil, fmt.Errorf("finding where %s %d is used in %s: %w", table, id, r.table, err)
		}
		out = append(out, u...)
	}
	return out, nil
}

// clearers: for each column that points at an icon or a background, how a use is cleared: an icon back
// to nothing chosen (HOPS's plain icon), a background to what's behind (the choice goes), a slideshow
// picture out of its slideshow (and a slideshow left with none goes).
var clearers = map[string]func(ctx context.Context, q querier, id int64) error{
	"tabs.icon_id":                  clearIcon("tabs", "icon_backing = NULL", "icon_opacity = NULL"),
	"items.icon_id":                 clearIcon("items", noteLosesIts("icon_backing"), noteLosesIts("icon_opacity")),
	"icon_categories.icon_id":       clearIcon(IconCategories),
	"background_categories.icon_id": clearIcon(BackgroundCategories),
	"discovery_categories.icon_id":  clearIcon(DiscoveryCategories),
	"detectors.icon_id":             clearIcon("detectors"),
	"scan_results.icon_id":          clearIcon("scan_results"),
	"scan_results.edit_icon_id": func(ctx context.Context, q querier, id int64) error {
		_, err := q.ExecContext(ctx, `UPDATE scan_results SET edit_icon_choice = NULL, edit_icon_id = NULL WHERE edit_icon_id = ?`, id)
		return err
	},
	"background_choices.picture_id": func(ctx context.Context, q querier, id int64) error {
		_, err := q.ExecContext(ctx, `DELETE FROM background_choices WHERE picture_id = ?`, id)
		return err
	},
	"slideshow_pictures.picture_id": clearSlides,
}

// clearIcon sets the icon of table's rows back to nothing chosen, and also what goes with it: a tab or a note then
// draws no icon, so it keeps no icon background or icon opacity (NoIconDrawn; the layout's noIconLookRule).
func clearIcon(table string, also ...string) func(ctx context.Context, q querier, id int64) error {
	set := strings.Join(append([]string{"icon_choice = NULL", "icon_id = NULL"}, also...), ", ")
	return func(ctx context.Context, q querier, id int64) error {
		_, err := q.ExecContext(ctx, `UPDATE `+table+` SET `+set+` WHERE icon_id = ?`, id)
		return err
	}
}

// noteLosesIts empties an item's column when the item is a note; a tile (it shows the plain icon) and a folder keep it.
func noteLosesIts(column string) string {
	return column + ` = CASE WHEN kind = '` + KindNote + `' THEN NULL ELSE ` + column + ` END`
}

// clearSlides takes picture id out of every slideshow, closing up the others' places; a slideshow left
// with no pictures goes (what's behind shows).
func clearSlides(ctx context.Context, q querier, id int64) error {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT choice_id FROM slideshow_pictures WHERE picture_id = ?`, id)
	if err != nil {
		return err
	}
	var choices []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		choices = append(choices, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range choices {
		var keep []int64
		rs, err := q.QueryContext(ctx, `SELECT picture_id FROM slideshow_pictures WHERE choice_id = ? AND picture_id <> ? ORDER BY position`, c, id)
		if err != nil {
			return err
		}
		for rs.Next() {
			var p int64
			if err := rs.Scan(&p); err != nil {
				rs.Close()
				return err
			}
			keep = append(keep, p)
		}
		rs.Close()
		if err := rs.Err(); err != nil {
			return err
		}
		if len(keep) == 0 {
			if _, err := q.ExecContext(ctx, `DELETE FROM background_choices WHERE id = ?`, c); err != nil {
				return err
			}
			continue
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM slideshow_pictures WHERE choice_id = ?`, c); err != nil {
			return err
		}
		for i, p := range keep {
			if _, err := q.ExecContext(ctx, `INSERT INTO slideshow_pictures (choice_id, position, picture_id) VALUES (?, ?, ?)`, c, i, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// Deleted is what a delete did.
type Deleted struct {
	Cleared []Use  // the uses it cleared (only when asked to)
	Tiles   int    // how many of them were a tile's icon (LostIconPlaces)
	Swept   *Swept // the picture file, if nothing else needed it
}

// DeleteIcon deletes the icon of yours with row id. If it is used and clearUses is false, the delete
// is refused, naming where it is used (the database's RESTRICT, said plainly), so the admin can be
// asked first; with clearUses, every use goes back to nothing chosen (LostIconPlaces) in the same
// transaction, and each dashboard it was on gets a new revision. Its file goes after the commit, unless
// another entry or a backup still needs it.
func (p *Pictures) DeleteIcon(ctx context.Context, db *sql.DB, id int64, clearUses bool) (*Deleted, error) {
	return p.deleteEntry(ctx, db, iconList, id, clearUses)
}

// DeleteBackground is DeleteIcon for a background of yours: with clearUses, a background that showed
// it shows what's behind, and a slideshow loses it (a slideshow left empty goes).
func (p *Pictures) DeleteBackground(ctx context.Context, db *sql.DB, id int64, clearUses bool) (*Deleted, error) {
	return p.deleteEntry(ctx, db, backgroundList, id, clearUses)
}

func (p *Pictures) deleteEntry(ctx context.Context, db *sql.DB, list pictureList, id int64, clearUses bool) (*Deleted, error) {
	var sha string
	out := &Deleted{}
	err := inTx(ctx, db, func(q querier) error {
		var key, pic, name sql.NullString
		var cat sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT builtin_key, picture_sha256, name, category_id FROM `+list.table+` WHERE id = ?`, id).
			Scan(&key, &pic, &name, &cat)
		if errors.Is(err, sql.ErrNoRows) {
			return refusedChange(entryGone(list), fmt.Sprintf("no %s row %d", list.table, id))
		}
		if err != nil {
			return failure(changeFailed, "reading the entry", err)
		}
		if key.Valid {
			return refusedChange(entryBuiltIn(list), "built-in "+trunc(key.String))
		}
		sha = pic.String
		uses, err := usesOf(ctx, q, list.table, id)
		if err != nil {
			return failure(changeFailed, "finding where it is used", err)
		}
		if len(uses) > 0 && !clearUses {
			listed, more := uses, 0
			if len(listed) > maxUsesListed {
				listed, more = listed[:maxUsesListed], len(listed)-maxUsesListed
			}
			r := &Refused{
				What: fmt.Sprintf("couldn't delete it, nothing was changed: %s is used by %s. Choose another for each, or "+
					"delete it and let HOPS clear those uses", entryWords(list.table, name.String), usesPhrase(useList(listed), more)),
				Technical: fmt.Sprintf("%s %d has %d uses", list.table, id, len(uses)),
				Uses:      useList(listed), MoreUses: more,
			}
			return r
		}
		if len(uses) > 0 {
			refs, err := referencesTo(list.table + "(id)")
			if err != nil {
				return failure(changeFailed, "reading what points at "+list.table, err)
			}
			for _, r := range refs {
				clear, ok := clearers[r.table+"."+r.column]
				if !ok {
					return failure(changeFailed, "clearing its uses", fmt.Errorf("no way to clear %s.%s", r.table, r.column))
				}
				if err := clear(ctx, q, id); err != nil {
					return failure(changeFailed, "clearing its uses in "+r.table, err)
				}
			}
			if err := newRevisions(ctx, q, uses); err != nil {
				return err
			}
			out.Cleared = useList(uses)
			for _, u := range uses {
				if u.tile {
					out.Tiles++
				}
			}
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM `+list.table+` WHERE id = ?`, id); err != nil {
			return failure(changeFailed, "deleting the entry", err)
		}
		if cat.Valid {
			if err := sweepThin(ctx, q, list.categories, cat.Int64); err != nil {
				return failure(changeFailed, "removing a category nothing uses", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Swept = p.sweep(ctx, db, []string{sha})
	return out, nil
}

// newRevisions gives every dashboard a use was on a new revision, so an editor holding the old one is
// told another change came first.
func newRevisions(ctx context.Context, q querier, uses []use) error {
	done := map[string]bool{}
	for _, u := range uses {
		if u.dashID == "" || done[u.dashID] {
			continue
		}
		done[u.dashID] = true
		if _, err := q.ExecContext(ctx, `UPDATE dashboards SET revision = revision + 1 WHERE id = ?`, u.dashID); err != nil {
			return failure(changeFailed, "marking a dashboard changed", err)
		}
	}
	return nil
}

func useList(uses []use) []Use {
	out := make([]Use, len(uses))
	for i, u := range uses {
		out[i] = u.Use
	}
	return out
}

func entryGone(l pictureList) string {
	if l.table == "backgrounds" {
		return "that background isn't there any more. Reload the page"
	}
	return "that icon isn't there any more. Reload the page"
}

func entryBuiltIn(l pictureList) string {
	if l.table == "backgrounds" {
		return "it is one of HOPS's built-in backgrounds, which can't be deleted"
	}
	return "it is one of HOPS's built-in icons, which can't be deleted"
}

// Swept is what a picture sweep did.
type Swept struct {
	Removed    []string     // the picture files it deleted
	NotRemoved []NotRemoved // files it no longer needs but couldn't delete: listed for the admin
	// Failed: the sweep couldn't run at all (the database couldn't be read or written). Nothing was
	// deleted; the next sweep tries again.
	Failed *Failure
}

// NotRemoved is a picture file the sweep couldn't delete.
type NotRemoved struct {
	File   string
	Why    string // why, in plain words: "HOPS isn't allowed to change its pictures folder"
	Detail string
}

// removeWhy is why a picture file couldn't be deleted, in plain words.
func removeWhy(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "HOPS isn't allowed to change its pictures folder"
	}
	return "the disk wouldn't let HOPS delete it"
}

// Sweep deletes every picture file, and its row, that no icon, no background and no backup uses (design
// §2.4: one sweep, after the commit that dropped the last use; after a backup rotation too). A file an
// add is still working on is never deleted. A file it can't delete is listed, never left quietly.
func (p *Pictures) Sweep(ctx context.Context, db *sql.DB) (*Swept, error) {
	s := p.sweep(ctx, db, nil)
	if s.Failed != nil {
		return s, s.Failed
	}
	return s, nil
}

// sweep is Sweep over the fingerprints only (all when only is nil).
func (p *Pictures) sweep(ctx context.Context, db *sql.DB, only []string) *Swept {
	out := &Swept{}
	refs, err := referencesTo("picture_files(sha256)")
	if err != nil {
		out.Failed = failure(changeFailed, "reading what points at picture files", err)
		return out
	}
	type gone struct{ sha, media string }
	var goneRows []gone
	err = inTx(ctx, db, func(q querier) error {
		// A picture set no backup uses holds no picture for any backup (DeleteBackupRow drops them as it goes; this
		// also frees one any other path left).
		if err := dropUnusedPictureSets(ctx, q); err != nil {
			return err
		}
		where := unusedWhereSha(refs)
		args := []any{}
		if only != nil {
			if len(only) == 0 || (len(only) == 1 && only[0] == "") {
				return nil
			}
			where += ` AND sha256 IN (` + strings.TrimSuffix(strings.Repeat("?,", len(only)), ",") + `)`
			for _, s := range only {
				args = append(args, s)
			}
		}
		rows, err := q.QueryContext(ctx, `SELECT sha256, media_type FROM picture_files pf WHERE `+where+` ORDER BY sha256`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var g gone
			if err := rows.Scan(&g.sha, &g.media); err != nil {
				rows.Close()
				return err
			}
			goneRows = append(goneRows, g)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, g := range goneRows {
			if _, err := q.ExecContext(ctx, `DELETE FROM picture_files WHERE sha256 = ?`, g.sha); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		out.Failed = failure(changeFailed, "sweeping the pictures nothing uses", err)
		return out
	}
	if p.afterSweepRows != nil {
		p.afterSweepRows()
	}
	// Each file's turn count first (under filesMu, no database call), then whether its row came back
	// (a database call, outside filesMu), then the removals (under filesMu, no database call): a file
	// goes only if no add is working on it, none touched it since, and its row is still gone.
	paths := make([]string, len(goneRows))
	turn := make([]uint64, len(goneRows))
	busy := make([]bool, len(goneRows))
	filesMu.Lock()
	for i, g := range goneRows {
		paths[i] = p.path(g.sha, g.media)
		turn[i] = gens[paths[i]]
		// An add already working on the file may commit after the row check below and be settled
		// before the final turn, unseen by the turn count: keep the file then.
		busy[i] = inFlight[paths[i]] > 0
	}
	filesMu.Unlock()
	if p.sweepBeforeQueries != nil {
		p.sweepBeforeQueries()
	}
	back := make([]bool, len(goneRows))
	for i, g := range goneRows {
		if busy[i] {
			continue
		}
		var again int
		// Not cut short by the caller's request going away: the rows are already gone.
		if err := db.QueryRowContext(context.WithoutCancel(ctx), `SELECT count(*) FROM picture_files WHERE sha256 = ?`, g.sha).Scan(&again); err != nil {
			out.NotRemoved = append(out.NotRemoved, NotRemoved{File: fileName(g.sha, g.media),
				Why: "HOPS couldn't check that nothing had just started using it, so it kept it", Detail: "checking the picture wasn't added again: " + err.Error()})
			back[i] = true // not known: keep the file
			continue
		}
		back[i] = again > 0 // added again since: it is needed
	}
	if p.sweepBeforeLock != nil {
		p.sweepBeforeLock()
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	for i, g := range goneRows {
		if busy[i] || back[i] || inFlight[paths[i]] > 0 || gens[paths[i]] != turn[i] {
			continue // an add has it, or brought it in again; its row comes with it
		}
		if err := p.ops.remove(paths[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
			out.NotRemoved = append(out.NotRemoved, NotRemoved{File: fileName(g.sha, g.media), Why: removeWhy(err), Detail: err.Error()})
			continue
		}
		out.Removed = append(out.Removed, fileName(g.sha, g.media))
	}
	sort.Strings(out.Removed)
	return out
}

// unusedWhereSha is "nothing in refs points at this picture file" for picture_files pf.
func unusedWhereSha(refs []reference) string {
	var q []string
	for _, r := range refs {
		q = append(q, `NOT EXISTS (SELECT 1 FROM `+r.table+` x WHERE x.`+r.column+` = pf.sha256)`)
	}
	if len(q) == 0 {
		return "1"
	}
	return strings.Join(q, " AND ")
}
