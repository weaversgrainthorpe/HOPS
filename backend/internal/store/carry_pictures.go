package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// The carry's picture lists (owner, 2026-12-05: "Keep them, as 3.1 did (Recommended)"; design decision 10 amended):
// a restore keeps today's icons and backgrounds of yours that the backup doesn't have, each in its category (found
// in the restored data by its name, or brought too), so Settings › Icons and Settings › Backgrounds still list them;
// the restored dashboards just don't use them. One of yours is the backup's when the backup has its picture (the
// same fingerprint): the backup's name and category win. For a backup made before backups held the backgrounds list
// (3.1 and older), today's list is kept the same way, as 3.1 kept it.

// pictureListTables are the tables the group reads from the live file: each list with its categories.
var pictureListTables = []struct{ entries, categories string }{
	{"icons", "icon_categories"},
	{"backgrounds", "background_categories"},
}

// readPictureLists reads today's icons, backgrounds and their categories, with the picture rows of yours.
func readPictureLists(ctx context.Context, q querier) (groupData, error) {
	d, err := readTables(nil, "icons", "icon_categories", "backgrounds", "background_categories")(ctx, q)
	if err != nil {
		return nil, err
	}
	pf, err := readTable(ctx, q, "picture_files", `WHERE sha256 IN (SELECT picture_sha256 FROM icons WHERE picture_sha256 IS NOT NULL
  UNION SELECT picture_sha256 FROM backgrounds WHERE picture_sha256 IS NOT NULL)`)
	if err != nil {
		return nil, err
	}
	d["picture_files"] = pf
	return d, nil
}

// row is one row of td by column name.
func (td *tableData) row(i int) map[string]any {
	m := make(map[string]any, len(td.cols))
	for j, c := range td.cols {
		m[c] = td.rows[i][j]
	}
	return m
}

// byID is td's rows by their id column.
func (td *tableData) byID() map[int64]map[string]any {
	out := make(map[int64]map[string]any, len(td.rows))
	for i := range td.rows {
		r := td.row(i)
		if id, ok := r["id"].(int64); ok {
			out[id] = r
		}
	}
	return out
}

// writePictureLists adds to the staged file today's icons and backgrounds of yours it doesn't have (see above).
func writePictureLists(ctx context.Context, q querier, d groupData, _ int64) error {
	if err := insertRows(ctx, q, d["picture_files"], `ON CONFLICT (sha256) DO NOTHING`); err != nil {
		return err
	}
	w := &pictureListCarry{ctx: ctx, q: q, liveIcons: d["icons"].byID(), iconIDs: map[int64]int64{}}
	type fix struct {
		table      string
		stagedID   int64
		liveIconID int64
	}
	var fixes []fix
	for _, t := range pictureListTables {
		cats := d[t.categories].byID()
		catIDs := map[int64]int64{}
		mapCat := func(liveID int64) (int64, error) {
			if id, ok := catIDs[liveID]; ok {
				return id, nil
			}
			c, ok := cats[liveID]
			if !ok {
				return 0, fmt.Errorf("today's %s has no category %d", t.entries, liveID)
			}
			id, found, err := w.findCategory(t.categories, c)
			if err != nil {
				return 0, err
			}
			if !found {
				if id, err = w.addCategory(t.categories, c); err != nil {
					return 0, err
				}
				if c["icon_choice"] == "icon" {
					if lid, ok := c["icon_id"].(int64); ok {
						fixes = append(fixes, fix{t.categories, id, lid})
					}
				}
			}
			catIDs[liveID] = id
			return id, nil
		}
		entries := d[t.entries]
		for i := range entries.rows {
			e := entries.row(i)
			sha, ok := e["picture_sha256"].(string)
			if !ok {
				continue // a built-in's thin row: the restored data has its own when it uses one
			}
			var n int
			if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+t.entries+` WHERE picture_sha256 = ?`, sha).Scan(&n); err != nil {
				return fmt.Errorf("looking for one of today's %s in the backup: %w", t.entries, err)
			}
			if n > 0 {
				continue // the backup's own: its name and category win
			}
			liveCat, _ := e["category_id"].(int64)
			catID, err := mapCat(liveCat)
			if err != nil {
				return err
			}
			id, err := w.insert(t.entries, e, map[string]any{"category_id": catID})
			if err != nil {
				return err
			}
			if t.entries == "icons" {
				w.iconIDs[e["id"].(int64)] = id
			}
		}
	}
	// A brought category's own icon, once every icon of yours is in.
	for _, f := range fixes {
		iconID, err := w.mapIcon(f.liveIconID)
		if err != nil {
			return err
		}
		if iconID == 0 {
			continue // its icon is gone from today's data: the category shows the generic icon, as when none is chosen
		}
		if _, err := q.ExecContext(ctx, `UPDATE `+f.table+` SET icon_choice = 'icon', icon_id = ? WHERE id = ?`, iconID, f.stagedID); err != nil {
			return fmt.Errorf("giving a kept category its icon: %w", err)
		}
	}
	return nil
}

type pictureListCarry struct {
	ctx       context.Context
	q         querier
	liveIcons map[int64]map[string]any
	iconIDs   map[int64]int64 // today's icon id → its id in the staged file
}

// findCategory finds today's category c in the staged file: a built-in by its key; one of yours by its name,
// ignoring case as the converter and Manage categories compare names (review R4, round 3), first among the backup's
// categories of yours, then among its built-ins by the name each shows (the admin's, else its own). So today's
// pictures join the backup's category of that name, and no two categories are left whose names differ only by case.
func (w *pictureListCarry) findCategory(table string, c map[string]any) (int64, bool, error) {
	if key, ok := c["builtin_key"].(string); ok {
		var id int64
		err := w.q.QueryRowContext(w.ctx, `SELECT id FROM `+table+` WHERE builtin_key = ?`, key).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		if err != nil {
			return 0, false, fmt.Errorf("looking for a category in the backup: %w", err)
		}
		return id, true, nil
	}
	name, _ := c["name"].(string)
	rows, err := w.q.QueryContext(w.ctx, `SELECT id, coalesce(builtin_key, ''), coalesce(name, '') FROM `+table+
		` ORDER BY builtin_key IS NOT NULL, position, id`)
	if err != nil {
		return 0, false, fmt.Errorf("looking for a category in the backup: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var key, shown string
		if err := rows.Scan(&id, &key, &shown); err != nil {
			return 0, false, fmt.Errorf("looking for a category in the backup: %w", err)
		}
		if shown == "" && key != "" {
			if b, ok := BuiltInCategory(table, key); ok {
				shown = b.Name
			}
		}
		if strings.EqualFold(shown, name) {
			return id, true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return 0, false, fmt.Errorf("looking for a category in the backup: %w", err)
	}
	return 0, false, nil
}

// addCategory brings today's category c into the staged file: one of yours after the backup's own; its icon is
// given afterwards (writePictureLists), as it may be one of the icons being brought.
func (w *pictureListCarry) addCategory(table string, c map[string]any) (int64, error) {
	set := map[string]any{"icon_choice": c["icon_choice"], "icon_id": nil}
	if c["icon_choice"] == "icon" {
		set["icon_choice"] = nil
	}
	if c["builtin_key"] == nil {
		var next int64
		if err := w.q.QueryRowContext(w.ctx, `SELECT coalesce(max(position) + 1, 0) FROM `+table).Scan(&next); err != nil {
			return 0, fmt.Errorf("finding a place for a kept category: %w", err)
		}
		set["position"] = next
	}
	return w.insert(table, c, set)
}

// mapIcon is today's icon liveID's id in the staged file (a built-in's thin row brought when the staged file has
// none); 0 when today's data has no such icon.
func (w *pictureListCarry) mapIcon(liveID int64) (int64, error) {
	if id, ok := w.iconIDs[liveID]; ok {
		return id, nil
	}
	i, ok := w.liveIcons[liveID]
	if !ok {
		return 0, nil
	}
	var id int64
	var err error
	if key, ok := i["builtin_key"].(string); ok {
		err = w.q.QueryRowContext(w.ctx, `SELECT id FROM icons WHERE builtin_key = ?`, key).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			id, err = w.insert("icons", i, nil)
		}
	} else {
		err = w.q.QueryRowContext(w.ctx, `SELECT id FROM icons WHERE picture_sha256 = ?`, i["picture_sha256"]).Scan(&id)
	}
	if err != nil {
		return 0, fmt.Errorf("finding a kept category's icon: %w", err)
	}
	w.iconIDs[liveID] = id
	return id, nil
}

// insert writes today's row r (without its id; set replaces columns) into the staged table, answering its new id.
func (w *pictureListCarry) insert(table string, r map[string]any, set map[string]any) (int64, error) {
	cols, err := tableColumns(table)
	if err != nil {
		return 0, err
	}
	var names []string
	var vals []any
	for _, c := range cols {
		if c == "id" {
			continue
		}
		v := r[c]
		if s, ok := set[c]; ok {
			v = s
		}
		names = append(names, c)
		vals = append(vals, v)
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")
	res, err := w.q.ExecContext(w.ctx, `INSERT INTO `+table+` (`+strings.Join(names, ", ")+`) VALUES (`+marks+`)`, vals...)
	if err != nil {
		return 0, fmt.Errorf("keeping one of today's %s: %w", table, err)
	}
	return res.LastInsertId()
}
