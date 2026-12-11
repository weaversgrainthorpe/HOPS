package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The three category lists (decision 15, owner 2026-11-28: "Three tables"): icon_categories,
// background_categories and discovery_categories have the same columns and rules, and this is the one
// piece of code for all three, written once over the list's name (tenet 12).
//
// A built-in category is read from HOPS (the built-in catalogue); its thin row exists only while
// something of yours is in it (decision 2), and is removed when its last use goes. Built-in categories
// can't be renamed, changed or deleted (as today: HOPS 3 refuses it, api/icons_manage.go
// loadUserCategory; this settles design §9's open question for phase 1.4). Yours always has a name and a
// place in the list (after the built-ins, which keep HOPS's order).

// MaxCategories is the most categories of your own one list holds (today's limit, shared by the three
// lists: discovery.MaxCategories).
const MaxCategories = discovery.MaxCategories

// CategoryAdded is a new category of yours.
type CategoryAdded struct {
	ID  int64
	Ref string // "yours:<id>"
}

// ChangeRefusedLead opens the words of every change refusedChange refuses (a caller that names the thing itself
// words the reason after it).
const ChangeRefusedLead = "couldn't make the change, nothing was changed: "

func refusedChange(what, detail string) *Refused {
	return &Refused{What: ChangeRefusedLead + what, Technical: detail}
}

// AddCategory adds a category of yours called name to list, with icon ("" nothing chosen, "none" No
// icon, a built-in icon's key, or "yours:<id>"), last in the list.
func AddCategory(ctx context.Context, db *sql.DB, list, name, icon string) (*CategoryAdded, error) {
	if !isCategoryList(list) {
		return nil, fmt.Errorf("store: %q is not a category list", list)
	}
	var added *CategoryAdded
	err := inTx(ctx, db, func(q querier) error {
		name, err := cleanNameOr(name, refusedChange)
		if err != nil {
			return err
		}
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+list+` WHERE builtin_key IS NULL`).Scan(&n); err != nil {
			return failure(changeFailed, "counting the categories of "+list, err)
		}
		if n >= MaxCategories {
			return refusedChange(categoryFull(MaxCategories), fmt.Sprintf("%d of %d", n, MaxCategories))
		}
		if err := nameFree(ctx, q, list, name, 0); err != nil {
			return err
		}
		choice, iconID, err := categoryIcon(ctx, q, icon)
		if err != nil {
			return err
		}
		r, err := q.ExecContext(ctx, `INSERT INTO `+list+` (name, icon_choice, icon_id, position)
VALUES (?, ?, ?, (SELECT coalesce(max(position), -1) + 1 FROM `+list+`))`, name, choice, iconID)
		if err != nil {
			return failure(changeFailed, "adding the category to "+list, err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			return failure(changeFailed, "reading the new category's number", err)
		}
		added = &CategoryAdded{ID: id, Ref: YoursRef(id)}
		return nil
	})
	return added, err
}

// RenameCategory renames a category of yours.
func RenameCategory(ctx context.Context, db *sql.DB, list, ref, name string) error {
	return EditCategory(ctx, db, list, ref, &name, nil)
}

// SetCategoryIcon changes a category of yours' icon (as AddCategory's icon). A built-in icon it no
// longer points at loses its thin row if nothing else uses it.
func SetCategoryIcon(ctx context.Context, db *sql.DB, list, ref, icon string) error {
	return EditCategory(ctx, db, list, ref, nil, &icon)
}

// EditCategory is Edit… on a category of yours: its name, its icon, or both (nil leaves that part as it is), in
// one transaction: all of it, or nothing.
func EditCategory(ctx context.Context, db *sql.DB, list, ref string, name, icon *string) error {
	if !isCategoryList(list) {
		return fmt.Errorf("store: %q is not a category list", list)
	}
	return inTx(ctx, db, func(q querier) error {
		id, err := yourCategory(ctx, q, list, ref)
		if err != nil {
			return err
		}
		if name != nil {
			n, err := cleanNameOr(*name, refusedChange)
			if err != nil {
				return err
			}
			if err := nameFree(ctx, q, list, n, id); err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `UPDATE `+list+` SET name = ? WHERE id = ?`, n, id); err != nil {
				return failure(changeFailed, "renaming the category", err)
			}
		}
		if icon == nil {
			return nil
		}
		var old sql.NullInt64
		if err := q.QueryRowContext(ctx, `SELECT icon_id FROM `+list+` WHERE id = ?`, id).Scan(&old); err != nil {
			return failure(changeFailed, "reading the category's icon", err)
		}
		choice, iconID, err := categoryIcon(ctx, q, *icon)
		if err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `UPDATE `+list+` SET icon_choice = ?, icon_id = ? WHERE id = ?`, choice, iconID, id); err != nil {
			return failure(changeFailed, "changing the category's icon", err)
		}
		if old.Valid {
			if err := sweepThin(ctx, q, "icons", old.Int64); err != nil {
				return failure(changeFailed, "removing an icon nothing uses", err)
			}
		}
		return nil
	})
}

// DeleteCategory deletes a category of yours. What is in it (icons, backgrounds, detectors…) moves to
// moveTo (a built-in key or "yours:<id>" in the same list) in the same transaction, as today
// (api/icons_manage.go, api/discovery_categories.go moveTo). If something is in it and moveTo is empty,
// the delete is refused, saying how many, so the admin can be asked where they go. It answers how
// many moved.
func DeleteCategory(ctx context.Context, db *sql.DB, list, ref, moveTo string) (int, error) {
	if !isCategoryList(list) {
		return 0, fmt.Errorf("store: %q is not a category list", list)
	}
	moved := 0
	err := inTx(ctx, db, func(q querier) error {
		id, err := yourCategory(ctx, q, list, ref)
		if err != nil {
			return err
		}
		refs, err := referencesTo(list + "(id)")
		if err != nil {
			return failure(changeFailed, "reading what points at "+list, err)
		}
		n, what, err := countUses(ctx, q, refs, id)
		if err != nil {
			return failure(changeFailed, "counting what is in the category", err)
		}
		if n > 0 {
			if moveTo == "" {
				return refusedChange(categoryHasUses(n, what), fmt.Sprintf("%d uses, no category to move them to", n))
			}
			to, ok, err := resolveCategory(ctx, q, list, moveTo)
			switch {
			case err != nil:
				return failure(changeFailed, "finding the category to move to", err)
			case !ok:
				return refusedChange(categoryMoveToGone, "no category "+trunc(moveTo))
			case to == id:
				return refusedChange(categoryMoveToSelf, "moving to itself")
			}
			for _, r := range refs {
				res, err := q.ExecContext(ctx, `UPDATE `+r.table+` SET `+r.column+` = ? WHERE `+r.column+` = ?`, to, id)
				if err != nil {
					return failure(changeFailed, "moving what is in the category", err)
				}
				k, err := res.RowsAffected()
				if err != nil {
					return failure(changeFailed, "counting what moved", err)
				}
				moved += int(k)
			}
		}
		var icon sql.NullInt64
		if err := q.QueryRowContext(ctx, `SELECT icon_id FROM `+list+` WHERE id = ?`, id).Scan(&icon); err != nil {
			return failure(changeFailed, "reading the category's icon", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM `+list+` WHERE id = ?`, id); err != nil {
			return failure(changeFailed, "deleting the category", err)
		}
		if icon.Valid {
			if err := sweepThin(ctx, q, "icons", icon.Int64); err != nil {
				return failure(changeFailed, "removing an icon nothing uses", err)
			}
		}
		return nil
	})
	return moved, err
}

// yourCategory is the row id of the category of yours ref in list; a built-in or a category that
// isn't there is refused.
func yourCategory(ctx context.Context, q querier, list, ref string) (int64, error) {
	if _, ok := BuiltInCategory(list, ref); ok {
		return 0, refusedChange(categoryBuiltIn, "built-in "+trunc(ref))
	}
	id, ok := parseYours(ref)
	if !ok {
		return 0, refusedChange(categoryGone, "no category "+trunc(ref))
	}
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM `+list+` WHERE id = ? AND builtin_key IS NULL`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, refusedChange(categoryGone, "no category "+trunc(ref))
	}
	if err != nil {
		return 0, failure(changeFailed, "finding the category", err)
	}
	return id, nil
}

// nameFree refuses a name another category in list already has, ignoring case: one of yours or a
// built-in (whose name comes from HOPS). except is the category being renamed.
func nameFree(ctx context.Context, q querier, list, name string, except int64) error {
	for _, b := range BuiltInCategories(list) {
		if strings.EqualFold(b.Name, name) {
			return refusedChange(categoryNameTaken(name), "a built-in category has the name")
		}
	}
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+list+` WHERE builtin_key IS NULL AND lower(name) = lower(?) AND id <> ?`,
		name, except).Scan(&n); err != nil {
		return failure(changeFailed, "checking the category's name", err)
	}
	if n > 0 {
		return refusedChange(categoryNameTaken(name), "a category of yours has the name")
	}
	return nil
}

// categoryIcon is a category's icon choice and icon row for icon (decision 3), adding a built-in's thin
// row on first use.
func categoryIcon(ctx context.Context, q querier, icon string) (any, any, error) {
	switch icon {
	case "":
		return nil, nil, nil
	case "none":
		return "none", nil, nil
	}
	if _, ok := parseYours(icon); !ok {
		_, known, err := BuiltInIcon(icon)
		if err != nil {
			return nil, nil, failure(changeFailed, "reading HOPS's built-in icons", err)
		}
		if !known {
			return nil, nil, refusedChange(categoryIconGone, "icon "+trunc(icon))
		}
	}
	id, ok, err := resolvePicture(ctx, q, hopstime.NowMillis(), "icons", icon)
	if err != nil {
		return nil, nil, failure(changeFailed, "adding the icon", err)
	}
	if !ok {
		return nil, nil, refusedChange(categoryIconGone, "no icon of yours "+trunc(icon))
	}
	return "icon", id, nil
}

// countUses is how many rows of refs point at id, and what they are in words, each kind counted on its own
// ("1 detector and 2 scan results"; review 1, finding 5).
func countUses(ctx context.Context, q querier, refs []reference, id any) (int, string, error) {
	total := 0
	var order []string
	byWord := map[string]int{}
	for _, r := range refs {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM `+r.table+` WHERE `+r.column+` = ?`, id).Scan(&n); err != nil {
			return 0, "", err
		}
		if n == 0 {
			continue
		}
		w, ok := usedByWords[r.table]
		if !ok {
			w = "thing"
		}
		if _, seen := byWord[w]; !seen {
			order = append(order, w)
		}
		byWord[w] += n
		total += n
	}
	parts := make([]string, len(order))
	for i, w := range order {
		parts[i] = counted.Words(byWord[w], w, w+"s")
	}
	switch len(parts) {
	case 0:
		return 0, "", nil
	case 1:
		return total, parts[0], nil
	}
	return total, strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1], nil
}

// usedByWords names one row of a table that is in a category (a test checks every table that points at
// a category has its word here).
var usedByWords = map[string]string{"icons": "icon", "backgrounds": "background", "detectors": "detector",
	"scan_results": "scan result"}

// inTx runs fn in one transaction: all of it, or nothing.
func inTx(ctx context.Context, db *sql.DB, fn func(q querier) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return failure(changeFailed, "starting the change", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		return err
	}
	if err := tx.Commit(); err != nil {
		return failure(changeFailed, "committing the change", err)
	}
	return nil
}

// CategoryFolder is a Discovery category as Discovery's Add makes its folder: its name, and its icon ("" none
// chosen, "none" No icon, a built-in icon's key or "yours:<id>").
type CategoryFolder struct {
	Name, Icon string
}

// discoveryCategoriesReadFailed: the Discovery categories couldn't be read.
const discoveryCategoriesReadFailed = "couldn't read the Discovery categories. Reload the page; if it keeps happening, " +
	"restart HOPS from Settings › Global settings"

// DiscoveryCategoryFolders is every Discovery category by its ref (a built-in's key, or "yours:<id>"): HOPS's
// built-ins and yours, as Manage categories lists them. A built-in category this HOPS doesn't have is named by its
// key, with no icon.
func DiscoveryCategoryFolders(ctx context.Context, db *sql.DB) (map[string]CategoryFolder, error) {
	cats, err := listCategories(ctx, db, DiscoveryCategories)
	if err != nil {
		return nil, failure(discoveryCategoriesReadFailed, "reading the Discovery categories", err)
	}
	out := make(map[string]CategoryFolder, len(cats.ordered))
	for _, c := range cats.ordered {
		f := CategoryFolder{Name: c.name, Icon: c.icon.Ref}
		if c.noIcon {
			f.Icon = "none"
		}
		out[c.ref] = f
	}
	return out, nil
}
