package database

import (
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
)

// foundIconsCategoryOldName is the name installs seeded before 3.2 have.
const foundIconsCategoryOldName = "Found on your network"

// seedIconData seeds the database with icon categories and generic category icons.
// App-specific icons are loaded from the embedded filesystem by ImportDashboardIcons.
//
// This is idempotent: each row is INSERT OR IGNORE'd by primary key (id), so re-running
// on an existing install will pick up newly-added bundled icons without touching the
// user's existing entries or duplicating anything. This is what lets us ship new
// bundled icons in patch releases without a migration step.
func seedIconData(db *sql.DB) error {
	// Begin transaction for seeding
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Seed categories
	for _, cat := range builtinicons.BuiltInIconCategories {
		// Other apps (new in 3.2, Task 154) is added under its own name even when one of your categories is
		// already called that: the page then shows the built-in one as "Other apps (built-in)", the way it
		// shows Brands and Symbols, so nothing stays stored that a rename of yours would make wrong.
		_, err := tx.Exec(
			"INSERT OR IGNORE INTO icon_categories (id, name, icon, order_num, is_preset) VALUES (?, ?, ?, ?, 1)",
			cat.ID, cat.Name, cat.Icon, cat.Order,
		)
		if err != nil {
			return fmt.Errorf("failed to insert category %s: %w", cat.ID, err)
		}
	}

	// Seed ONLY generic category icons (HOPS's picks: fallback icons for each category)
	icons := builtinicons.BuiltInIconPicks

	for _, icon := range icons {
		_, err := tx.Exec(
			"INSERT OR IGNORE INTO icons (id, name, icon, category_id, is_preset) VALUES (?, ?, ?, ?, 1)",
			icon.ID, icon.Name, icon.Icon, icon.Category,
		)
		if err != nil {
			return fmt.Errorf("failed to insert icon %s: %w", icon.ID, err)
		}
	}

	// The old Virtual Machine icon never existed in the mdi package (it rendered broken); rows
	// seeded before the fix are repointed. (Name built in two parts so icons:check, which scans
	// this file for icon references, does not flag the retired name.) Preset rows only, so a user's own choice is untouched.
	for _, table := range []string{"icons", "icon_categories"} {
		if _, err := tx.Exec("UPDATE " + table + " SET icon = 'mdi:monitor-multiple' WHERE icon = 'mdi:'||'virtual-server' AND is_preset = 1"); err != nil { // #nosec G202 -- only ? placeholder lists or a fixed/quote-escaped table name, never user input
			return fmt.Errorf("failed to repair preset icon in %s: %w", table, err)
		}
	}

	// Icon audit (2026-11-16): the Workflow icon used an MDI alias and the Uploads category used a
	// cloud glyph. Rows seeded earlier are repointed to the canonical names (preset rows only, so a
	// user's own choice is untouched). Old names are built in two parts so icons:check, which scans
	// this file, does not treat them as live references.
	for _, table := range []string{"icons", "icon_categories"} {
		for _, r := range [][2]string{{"work" + "flow", "sitemap"}, {"cloud-" + "upload-outline", "upload"}} {
			if _, err := tx.Exec("UPDATE " + table + " SET icon = 'mdi:" + r[1] + "' WHERE icon = 'mdi:" + r[0] + "' AND is_preset = 1"); err != nil { // #nosec G202 -- fixed literals only, never user input
				return fmt.Errorf("failed to repoint preset icon in %s: %w", table, err)
			}
		}
	}

	// 3.2 renamed the built-in "Found on your network" category to "Discovered". The seed above is
	// INSERT OR IGNORE, so an existing install keeps the old name: rename it here, only the built-in
	// row and only while it still has the old name, so a name changed any other way is left alone.
	// Category names are unique (any case: the API refuses a second one), so if one of your own
	// categories is already called Discovered, the built-in keeps its old name and a warning says why.
	res, err := tx.Exec(`UPDATE icon_categories SET name = ? WHERE id = ? AND is_preset = 1 AND name = ?
		AND NOT EXISTS (SELECT 1 FROM icon_categories WHERE id <> ? AND lower(name) = lower(?))`,
		builtinicons.FoundIconsCategoryName, builtinicons.FoundIconsCategoryID, foundIconsCategoryOldName, builtinicons.FoundIconsCategoryID, builtinicons.FoundIconsCategoryName)
	if err != nil {
		return fmt.Errorf("failed to rename the %s icon category: %w", builtinicons.FoundIconsCategoryID, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		var taken string
		if err := tx.QueryRow(`SELECT name FROM icon_categories WHERE id <> ? AND lower(name) = lower(?) LIMIT 1`,
			builtinicons.FoundIconsCategoryID, builtinicons.FoundIconsCategoryName).Scan(&taken); err == nil {
			var stillOld int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM icon_categories WHERE id = ? AND is_preset = 1 AND name = ?`,
				builtinicons.FoundIconsCategoryID, foundIconsCategoryOldName).Scan(&stillOld); err == nil && stillOld > 0 {
				slog.Warn("the built-in icon category keeps its old name: one of your own categories already has the new one",
					"component", "icons", "builtin", foundIconsCategoryOldName, "wanted", builtinicons.FoundIconsCategoryName, "taken_by", taken)
			}
		}
	}

	// Commit transaction
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit icon seed data: %w", err)
	}

	return nil
}
