package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// RemovalsNow is every removed-pictures list (ListRemovals), each place read against today's data in the same read
// (owner, 2026-12-10: Settings › Database › Removed pictures keeps Locate for every place that still exists). A place
// still there gets Now: today's place, with today's names and the ids Locate and Edit… need (the usage screens'
// UsePlace). One since deleted is left as it was then (Now nil).
//
// An id is never given to another thing: dashboards, tabs, tiles and folders get a new random id when made (a copy,
// an import or a duplicate too; a move keeps it), so the thing with that id is the one the list names, perhaps renamed
// or moved. A row on a Settings page has a number SQLite may give again once that row is deleted, so a row is today's
// place only while it is still named as it was then; renamed, it is named as it was then, with no Locate (never a
// Locate to another category or detector).
//
// Today's data that can't be read is a failure (the page's can't-load message), never a list of places all gone.
func RemovalsNow(ctx context.Context, db *sql.DB) ([]Removal, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(removalReadFailed, "starting to read the lists", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	list, err := ListRemovals(ctx, tx)
	if err != nil {
		return nil, err
	}
	l, err := readLayoutNames(ctx, tx)
	if err != nil {
		return nil, failure(removalReadFailed, "reading today's dashboards, tabs and folders", err)
	}
	for i := range list {
		for j := range list[i].Pictures {
			uses := list[i].Pictures[j].Uses
			for k := range uses {
				if uses[k].Now, err = useNow(ctx, tx, l, uses[k]); err != nil {
					return nil, failure(removalReadFailed, "reading where a removed picture was used, as it is today", err)
				}
			}
		}
	}
	return list, nil
}

// useNow is u's place today, or nil when it is gone (or u names no thing: one of Your icons or Your backgrounds).
func useNow(ctx context.Context, q querier, l *layoutNames, u RemovedUse) (*UsePlace, error) {
	var p UsePlace
	var ok bool
	switch {
	case u.DashboardID != "":
		p, ok = choicePlace(l, sql.NullString{String: u.DashboardID, Valid: true}, sql.NullString{}, sql.NullString{})
	case u.TabID != "":
		p, ok = choicePlace(l, sql.NullString{}, sql.NullString{String: u.TabID, Valid: true}, sql.NullString{})
	case u.ItemID != "":
		p, ok = l.itemPlace(u.ItemID)
	case u.RowTable != "":
		return rowNow(ctx, q, u)
	}
	if !ok {
		return nil, nil
	}
	return &p, nil
}

// rowNow is the Settings page row u names, today, while it is still named as it was then.
func rowNow(ctx context.Context, q querier, u RemovedUse) (*UsePlace, error) {
	if !contains(removedUseRows, u.RowTable) {
		// The table's own rule allows only these: anything else is damage, said, never a place dropped quietly.
		return nil, fmt.Errorf("a removed picture's place names the list %q, which HOPS doesn't have", u.RowTable)
	}
	var key, name sql.NullString
	err := q.QueryRowContext(ctx, `SELECT builtin_key, name FROM `+u.RowTable+` WHERE id = ?`, u.RowID).Scan(&key, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := name.String
	if !name.Valid {
		now = key.String
	}
	if rowUseWords(u.RowTable, now) != u.Place {
		return nil, nil
	}
	if u.RowTable == "detectors" {
		return &UsePlace{Kind: UseDetector, ID: strconv.FormatInt(u.RowID, 10), Name: now}, nil
	}
	// As the usage screens name a category (categoryPlaces): its ref, and a built-in's own name when it has none.
	kind := UseIconCategory
	if u.RowTable == BackgroundCategories {
		kind = UseBackgroundCategory
	}
	p := UsePlace{Kind: kind, ID: YoursRef(u.RowID), Name: name.String}
	if key.Valid {
		p.ID = key.String
		if !name.Valid {
			b, _ := BuiltInCategory(u.RowTable, key.String)
			p.Name = b.Name
		}
	}
	return &p, nil
}

// rowUseWords names a row that used a removed picture, for the list: `the detector "My box"` (one wording for the
// upgrade that writes it and the list that reads it against today's row).
func rowUseWords(table, name string) string {
	return useWords[table] + " " + quotedText(nameOr(name))
}
