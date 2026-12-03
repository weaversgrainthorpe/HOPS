package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// EntryEdit is Edit… on Settings › Icons or Settings › Backgrounds: a new name and a category.
type EntryEdit struct {
	// Name: one of yours must have one; for a built-in, "" (or HOPS's own name) gives it back HOPS's own.
	Name string `json:"name"`
	// Category is the category's ref; for a built-in, "" gives it back HOPS's own category.
	Category string `json:"category"`
	// CategoryName is the category's name as the admin saw it: it names the category if it has gone.
	CategoryName string `json:"categoryName,omitempty"`
}

// The Edit… refusals.
const (
	entryNoCategory = "choose a category for it, then try again"
)

func entryCategoryGone(name string) string {
	if strings.TrimSpace(name) == "" {
		return "the category you chose isn't there any more. Reload the page, choose another, then try again"
	}
	return fmt.Sprintf("the category %q isn't there any more. Reload the page, choose another, then try again", trunc(name))
}

func entryUnknownBuiltIn(l pictureList) string {
	if l.table == "backgrounds" {
		return "that background isn't one HOPS has. Reload the page"
	}
	return "that icon isn't one HOPS has. Reload the page"
}

// EditEntry renames the entry ref of table (icons or backgrounds) and moves it to a category: one of yours keeps
// its origin tag, a built-in keeps its mark (its name and category live in its thin row, which goes again once it
// is HOPS's own and unused). Nothing is changed if any part is refused.
func EditEntry(ctx context.Context, db *sql.DB, table, ref string, e EntryEdit, now int64) error {
	list := iconList
	if table == "backgrounds" {
		list = backgroundList
	} else if table != "icons" {
		return fmt.Errorf("store: %q has no entries", table)
	}
	name := strings.TrimSpace(e.Name)
	return inTx(ctx, db, func(q querier) error {
		if id, mine := parseYours(ref); mine {
			return editYours(ctx, q, list, id, name, e)
		}
		if name != "" { // a built-in's blank name gives it back HOPS's own
			n, err := cleanNameOr(name, refusedChange)
			if err != nil {
				return err
			}
			name = n
		}
		var own BuiltIn
		var known bool
		if list.table == "icons" {
			b, ok, err := BuiltInIcon(ref)
			if err != nil {
				return failure(changeFailed, "reading the built-in icons", err)
			}
			own, known = b, ok
		} else {
			own, known = BuiltInBackground(ref)
		}
		if !known {
			return refusedChange(entryUnknownBuiltIn(list), "unknown built-in "+trunc(ref))
		}
		var cat any
		if e.Category != "" && e.Category != own.Category {
			c, ok, err := resolveCategory(ctx, q, list.categories, e.Category)
			if err != nil {
				return failure(changeFailed, "finding the category", err)
			}
			if !ok {
				return refusedChange(entryCategoryGone(e.CategoryName), "no category "+trunc(e.Category))
			}
			cat = c
		}
		var newName any
		if name != "" && name != own.Name {
			newName = name
		}
		id, _, err := resolvePicture(ctx, q, now, list.table, ref)
		if err != nil {
			return failure(changeFailed, "finding the built-in's row", err)
		}
		if _, err := q.ExecContext(ctx, `UPDATE `+list.table+` SET name = ?, category_id = ? WHERE id = ?`, newName, cat, id); err != nil {
			return failure(changeFailed, "changing the built-in", err)
		}
		if err := sweepThin(ctx, q, list.table, id); err != nil {
			return failure(changeFailed, "tidying the built-in's row", err)
		}
		return nil
	})
}

func editYours(ctx context.Context, q querier, list pictureList, id int64, name string, e EntryEdit) error {
	var have int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM `+list.table+` WHERE id = ? AND picture_sha256 IS NOT NULL`, id).Scan(&have)
	if errors.Is(err, sql.ErrNoRows) {
		return refusedChange(entryGone(list), fmt.Sprintf("no %s row %d", list.table, id))
	}
	if err != nil {
		return failure(changeFailed, "reading the entry", err)
	}
	name, err = cleanNameOr(name, refusedChange)
	if err != nil {
		return err
	}
	if e.Category == "" {
		return refusedChange(entryNoCategory, "no category")
	}
	cat, ok, err := resolveCategory(ctx, q, list.categories, e.Category)
	if err != nil {
		return failure(changeFailed, "finding the category", err)
	}
	if !ok {
		return refusedChange(entryCategoryGone(e.CategoryName), "no category "+trunc(e.Category))
	}
	if _, err := q.ExecContext(ctx, `UPDATE `+list.table+` SET name = ?, category_id = ? WHERE id = ?`, name, cat, id); err != nil {
		return failure(changeFailed, "changing the entry", err)
	}
	return nil
}
