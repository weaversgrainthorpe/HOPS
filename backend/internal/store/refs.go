package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// What points at what, read from the schema itself (every column whose foreign key names a table's
// key), so a table added later (phase 1.7's detectors and Discovery rows) is in every "where used",
// sweep and move without a hand-kept list.

// A reference is a table and column whose foreign key points at another table's key.
type reference struct{ table, column string }

var (
	refsOnce sync.Once
	refsAll  map[string][]reference // "icons(id)" → every column that points at it
	refsErr  error
)

// referencesTo is every column of the schema whose foreign key points at target, written as in the
// schema: "icons(id)", "picture_files(sha256)", "icon_categories(id)". A table key (FOREIGN KEY (…)
// REFERENCES …) pointing at a picture, a picture file or a category is refused: the readers here
// read column keys only, so one they can't read fails loudly, never quietly.
func referencesTo(target string) ([]reference, error) {
	refsOnce.Do(func() {
		tables, err := Schema()
		if err != nil {
			refsErr = err
			return
		}
		refsAll = map[string][]reference{}
		watched := []string{"icons(id)", "backgrounds(id)", "picture_files(sha256)"}
		for _, l := range CategoryLists {
			watched = append(watched, l+"(id)")
		}
		for _, t := range tables {
			for _, c := range t.Cols {
				if _, after, ok := strings.Cut(c.Decl, "REFERENCES "); ok {
					to := strings.Fields(after)[0]
					refsAll[to] = append(refsAll[to], reference{t.Name, c.Name})
				}
			}
			for _, k := range t.Keys {
				for _, w := range watched {
					if strings.Contains(k, "REFERENCES "+w) {
						refsErr = fmt.Errorf("table %s points at %s through a table key (%s), which the store can't read", t.Name, w, k)
					}
				}
			}
		}
	})
	return refsAll[target], refsErr
}

// pictureReferences is every column that points at icons(id) and at backgrounds(id).
func pictureReferences() (map[string][]reference, error) {
	out := map[string][]reference{}
	for _, table := range []string{"icons", "backgrounds"} {
		refs, err := referencesTo(table + "(id)")
		if err != nil {
			return nil, err
		}
		out[table] = refs
	}
	return out, nil
}

// unusedWhere is the SQL condition "nothing in refs points at ?1".
func unusedWhere(refs []reference) string {
	var q []string
	for _, r := range refs {
		q = append(q, `NOT EXISTS (SELECT 1 FROM `+r.table+` WHERE `+r.column+` = ?1)`)
	}
	if len(q) == 0 {
		return "1"
	}
	return strings.Join(q, " AND ")
}

// thinUnchanged is the condition for a thin row the admin hasn't changed, by table (decision 2).
func thinUnchanged(table string) string {
	switch table {
	case "icons":
		return "name IS NULL AND category_id IS NULL AND colour IS NULL"
	case "backgrounds":
		return "name IS NULL AND category_id IS NULL"
	}
	return "name IS NULL AND icon_choice IS NULL AND position IS NULL" // a category
}

// thinSweepQuery is the DELETE of one unused, unchanged thin row of table (icons, backgrounds or a
// category table): a built-in nothing points at.
func thinSweepQuery(table string, refs []reference) string {
	return `DELETE FROM ` + table + ` WHERE id = ?1 AND builtin_key IS NOT NULL AND ` + thinUnchanged(table) +
		` AND ` + unusedWhere(refs)
}

// sweepThin removes the thin rows ids of table that nothing uses any more and the admin hasn't
// changed (decision 2), inside q.
func sweepThin(ctx context.Context, q querier, table string, ids ...int64) error {
	refs, err := referencesTo(table + "(id)")
	if err != nil {
		return err
	}
	query := thinSweepQuery(table, refs)
	for _, id := range ids {
		if _, err := q.ExecContext(ctx, query, id); err != nil {
			return fmt.Errorf("removing an unused built-in from %s: %w", table, err)
		}
	}
	return nil
}

// resolvePicture is the row id in table (icons or backgrounds) for pointer ref; ok is false for a
// row of yours that isn't there (a "yours:<id>" naming a built-in's thin row isn't yours either). A
// built-in's thin row is added if it has none (decision 2). Whether the built-in is one this HOPS has
// is the caller's check (CheckDashboard, or knownPictureRef).
func resolvePicture(ctx context.Context, q querier, now int64, table, ref string) (int64, bool, error) {
	var id int64
	if mine, ok := parseYours(ref); ok {
		err := q.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE id = ? AND picture_sha256 IS NOT NULL`, mine).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return id, err == nil, err
	}
	err := q.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE builtin_key = ?`, ref).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	r, err := q.ExecContext(ctx, `INSERT INTO `+table+` (builtin_key, added_at) VALUES (?, ?)`, ref, now)
	if err != nil {
		return 0, false, err
	}
	id, err = r.LastInsertId()
	return id, err == nil, err
}

// resolveCategory is the row id in category table list for ref: a built-in category's key in that
// list (its thin row, added on first use) or "yours:<id>". ok is false for a key the list doesn't have
// built in, or a category of yours that isn't there.
func resolveCategory(ctx context.Context, q querier, list, ref string) (int64, bool, error) {
	var id int64
	if mine, ok := parseYours(ref); ok {
		err := q.QueryRowContext(ctx, `SELECT id FROM `+list+` WHERE id = ? AND builtin_key IS NULL`, mine).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return id, err == nil, err
	}
	if _, ok := BuiltInCategory(list, ref); !ok {
		return 0, false, nil
	}
	err := q.QueryRowContext(ctx, `SELECT id FROM `+list+` WHERE builtin_key = ?`, ref).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	r, err := q.ExecContext(ctx, `INSERT INTO `+list+` (builtin_key) VALUES (?)`, ref)
	if err != nil {
		return 0, false, err
	}
	id, err = r.LastInsertId()
	return id, err == nil, err
}
