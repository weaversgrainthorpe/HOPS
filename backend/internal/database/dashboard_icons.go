package database

import (
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// ImportDashboardIcons keeps the app-icon library rows in step with the Dashboard Icons that ship
// with HOPS. It runs on every start (an upgraded install gets the icons a newer release packages):
//
//  1. Import (one transaction; a failure is returned and stops the start, as before): each shipped
//     logo with no row gets one, in the category the rules give it (AppIconRules). A light or dark
//     copy (name-dark / name-light whose name is shipped too) gets no row: it is listed with its
//     logo. An existing icon with the same id (including a user's own) is left alone.
//  2. Re-sort (Task 154; its own transaction): each row HOPS made and you haven't changed (untouched)
//     moves to the category the rules give it now; a copy's row to its logo's built-in row's category.
//     Rows you changed or made are never touched. It logs "Re-sorted n app icons: …" and how many
//     were left alone. A failure here does NOT stop HOPS: it is rolled back (every row keeps the
//     category it had), logged as an error, and returned as `notice`.
//
// notice is a sentence for the admin ("" when there is nothing to say): the re-sort failed, or the
// built-in Other apps category can't be used. Initialize shows it as a warning until a start without it.
// Pass an fs.FS rooted at the directory holding the .svg files (the embedded dashboard-icons).
func ImportDashboardIcons(db *sql.DB, iconsFS fs.FS) (notice string, err error) {
	data, err := builtinicons.DashboardCategoryData()
	if err != nil {
		return "", err
	}
	entries, err := fs.ReadDir(iconsFS, ".")
	if err != nil {
		return "", fmt.Errorf("failed to read dashboard icons filesystem: %w", err)
	}
	shipped := map[string]bool{}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		n := strings.TrimSuffix(e.Name(), ".svg")
		shipped[n] = true
		files = append(files, n)
	}
	sort.Strings(files)

	rules, err := importAppIcons(db, data, files, shipped)
	if err != nil {
		return "", err
	}
	if !rules.OtherApps {
		notice = otherAppsUnusableNotice(rules.Cats)
		slog.Warn(notice, "component", "icons", "category", builtinicons.OtherAppsCategoryID)
	}
	if rerr := resortAppIcons(db, rules, files, shipped); rerr != nil {
		slog.Error("the app icons couldn't be re-sorted; they keep the categories they had", "component", "icons", "error", rerr)
		failed := "HOPS couldn't sort its app icons into categories when it started (" + rerr.Error() + "). They keep the categories " +
			"they had, and HOPS tries again at the next start. " + plainerr.LogsHaveReason
		if notice != "" {
			notice += ". " + failed
		} else {
			notice = failed
		}
	}
	return notice, nil
}

// otherAppsUnusableNotice: the built-in Other apps category is missing, or its id is one of your own
// categories (HOPS 1 and 2 let you type a category's id).
func otherAppsUnusableNotice(cats map[string]builtinicons.CategoryRow) string {
	if c, ok := cats[builtinicons.OtherAppsCategoryID]; ok && !c.Preset {
		return fmt.Sprintf("Your icon category %q uses the id HOPS needs for its built-in Other apps category, so app icons HOPS "+
			"can't place stay where they are. To fix it, delete %q in Settings › Icons › Manage categories (move its icons to "+
			"another category when asked); HOPS adds Other apps at the next start", c.Name, c.Name)
	}
	return "HOPS's built-in Other apps icon category is missing, so app icons HOPS can't place stay where they are. HOPS adds it again at the next start"
}

// importAppIcons is step 1: a row for each shipped logo that has none.
func importAppIcons(db *sql.DB, data map[string][]string, files []string, shipped map[string]bool) (builtinicons.AppIconRules, error) {
	tx, err := db.Begin()
	if err != nil {
		return builtinicons.AppIconRules{}, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned

	cats, err := readIconCategories(tx)
	if err != nil {
		return builtinicons.AppIconRules{}, err
	}
	rules := builtinicons.NewAppIconRules(data, cats)
	rows, err := readAppIconRows(tx)
	if err != nil {
		return builtinicons.AppIconRules{}, err
	}
	imported, copies := 0, 0
	for _, f := range files {
		if _, ok := builtinicons.CopyBase(f, shipped); ok {
			copies++
			continue
		}
		id := strings.ToLower(f)
		if _, ok := rows[id]; ok {
			continue
		}
		category, ok := rules.Category(f)
		if !ok {
			// Only when Other apps can't be used (the notice says so): where HOPS always put them.
			category = "development"
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 1)`,
			id, builtinicons.IconDisplayName(f), category, builtinicons.DashboardImageURL(f)); err != nil {
			return builtinicons.AppIconRules{}, fmt.Errorf("failed to add the %s icon: %w", f, err)
		}
		imported++
	}
	if err := tx.Commit(); err != nil {
		return builtinicons.AppIconRules{}, fmt.Errorf("failed to commit dashboard icons: %w", err)
	}
	if imported > 0 {
		slog.Info("imported dashboard icons", "component", "icons", "imported", imported, "copies_with_their_logo", copies)
	}
	return rules, nil
}

// resortAppIcons is step 2, all or nothing.
func resortAppIcons(db *sql.DB, rules builtinicons.AppIconRules, files []string, shipped map[string]bool) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't start: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path every change is undone

	rows, err := readAppIconRows(tx)
	if err != nil {
		return err
	}
	moved := map[string]int{}
	resorted, leftAlone := 0, 0
	for _, f := range files { // sorted: a logo ("foo") always before its copies ("foo-dark")
		r, ok := rows[strings.ToLower(f)]
		if !ok || !r.Preset || r.ImageURL != builtinicons.DashboardImageURL(f) {
			continue
		}
		want, ok := rules.Category(f)
		if base, isCopy := builtinicons.CopyBase(f, shipped); isCopy {
			if b, has := rows[strings.ToLower(base)]; has && b.Preset {
				want, ok = b.Category, true // its logo's built-in row, even in a category you chose
			} else {
				want, ok = rules.Category(base) // never a row of your own
			}
		}
		if !ok || r.Category == want {
			continue
		}
		if !rules.Untouched(r, f) {
			leftAlone++
			continue
		}
		if _, err := tx.Exec(`UPDATE icons SET category_id = ? WHERE id = ? AND is_preset = 1`, want, r.ID); err != nil {
			return fmt.Errorf("the %s icon: %w", f, err)
		}
		r.Category = want
		rows[r.ID] = r
		moved[want]++
		resorted++
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't save: %w", err)
	}
	if resorted > 0 {
		slog.Info(resortSummary(resorted, moved, rules.Cats), "component", "icons", "left_alone", leftAlone)
	}
	if leftAlone > 0 {
		slog.Info(fmt.Sprintf("Left %d app %s in a category you chose (HOPS only moves the ones it filed itself)", leftAlone, plural(leftAlone, "icon", "icons")),
			"component", "icons", "left_alone", leftAlone)
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// resortSummary is the log line: "Re-sorted 1,215 app icons: 640 to Other apps, 120 to Media & Streaming, …"
// (largest first, then by name).
func resortSummary(n int, moved map[string]int, cats map[string]builtinicons.CategoryRow) string {
	ids := make([]string, 0, len(moved))
	for id := range moved {
		ids = append(ids, id)
	}
	name := func(id string) string {
		if c, ok := cats[id]; ok {
			return c.Name
		}
		return id
	}
	sort.Slice(ids, func(i, j int) bool {
		if moved[ids[i]] != moved[ids[j]] {
			return moved[ids[i]] > moved[ids[j]]
		}
		return name(ids[i]) < name(ids[j])
	})
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("%d to %s", moved[id], name(id))
	}
	return fmt.Sprintf("Re-sorted %d app %s: %s", n, plural(n, "icon", "icons"), strings.Join(parts, ", "))
}
