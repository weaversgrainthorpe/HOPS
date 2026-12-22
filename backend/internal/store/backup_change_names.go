package store

import (
	"context"
	"database/sql"
	"strings"
)

// The names the label of the backup before a change gives (Task 5.A8b, owner 2026-12-22: "yes to backup labels"):
// each thing a change acts on, by the name HOPS's screens show for it, read before the change, so the label says what
// the backup holds ("saving \"My Lab\"" holds My Lab as it was). ok false: HOPS couldn't read the name (the thing is
// gone, or the read failed); the label then names only the kind of thing, and the change itself says what went wrong.

// DashboardNameOf is the name of the dashboard with id.
func DashboardNameOf(ctx context.Context, db *sql.DB, id string) (string, bool) {
	return oneName(ctx, db, `SELECT name FROM dashboards WHERE id = ?`, id)
}

// EntryNameOf is the name of the icon or background (table: icons or backgrounds) ref points at: one of yours
// ("yours:<id>"), or a built-in by its key (the name you gave it, else HOPS's own).
func EntryNameOf(ctx context.Context, db *sql.DB, table, ref string) (string, bool) {
	if table != "icons" && table != "backgrounds" {
		return "", false
	}
	if id, mine := parseYours(ref); mine {
		return oneName(ctx, db, `SELECT name FROM `+table+` WHERE id = ?`, id)
	}
	if n, ok := oneName(ctx, db, `SELECT name FROM `+table+` WHERE builtin_key = ? AND name IS NOT NULL`, ref); ok {
		return n, true
	}
	if table == "icons" {
		b, ok, err := BuiltInIcon(ref)
		if err != nil || !ok {
			return "", false
		}
		return b.Name, b.Name != ""
	}
	b, ok := BuiltInBackground(ref)
	return b.Name, ok && b.Name != ""
}

// CategoryNameOf is the name of the category ref points at in list (IconCategories, BackgroundCategories or
// DiscoveryCategories): one of yours, or a built-in (the name you gave it, else HOPS's own).
func CategoryNameOf(ctx context.Context, db *sql.DB, list, ref string) (string, bool) {
	if !isCategoryList(list) {
		return "", false
	}
	if id, mine := parseYours(ref); mine {
		return oneName(ctx, db, `SELECT name FROM `+list+` WHERE id = ?`, id)
	}
	if n, ok := oneName(ctx, db, `SELECT name FROM `+list+` WHERE builtin_key = ? AND name IS NOT NULL`, ref); ok {
		return n, true
	}
	c, ok := BuiltInCategory(list, ref)
	return c.Name, ok && c.Name != ""
}

// DetectorNameOf is the name of the detector ref points at (yours, a built-in you changed, or a built-in).
func DetectorNameOf(ctx context.Context, db *sql.DB, ref string) (string, bool) {
	names, err := detectorNamesOf(ctx, db)
	if err != nil {
		return "", false
	}
	if n := names[ref]; n != "" {
		return n, true
	}
	loadBuiltInNames()
	if n := builtInNames[ref]; n != "" {
		return n, true
	}
	return "", false
}

func oneName(ctx context.Context, db *sql.DB, query string, arg any) (string, bool) {
	var n sql.NullString
	if err := db.QueryRowContext(ctx, query, arg).Scan(&n); err != nil || !n.Valid || strings.TrimSpace(n.String) == "" {
		return "", false
	}
	return n.String, true
}
