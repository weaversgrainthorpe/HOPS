package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// The removed-pictures lists (design §2.13; Task 195, reworked; feature ruling "Removed pictures list"):
// what an upgrade, a restore, an import or Check database's Remove couldn't keep, and where each was used,
// named as it was then and with the ids of that thing (RemovalsNow reads them against today's data, for Locate).
// Carried across a restore (decision 10). Shown on Settings › Database › Removed pictures.
//
// Keep rule: kept until the admin deletes it there; a pass that removed nothing writes no row. The list
// has no cap: it is bounded by what the old data held (new data can't hold an outside picture).

// ErrNoRemoval: no removed-pictures list has that id.
var ErrNoRemoval = errors.New("that list of removed pictures isn't there any more; reload the page")

const (
	removalFailed = "couldn't record the list of removed pictures, so nothing was changed. Try again; if it keeps " +
		"happening, restart HOPS from Settings › Global settings"
	removalReadFailed = "couldn't read the lists of removed pictures. Reload the page; if it keeps happening, restart " +
		"HOPS from Settings › Global settings"
)

// Removal is one pass's list.
type Removal struct {
	ID                int64 // set when read
	At                int64
	Event             string // one of RemovalEvents
	FileName          string // an import's file; "" otherwise
	CopiedIcons       int
	CopiedBackgrounds int
	Pictures          []RemovedPicture
}

// RemovedPicture is one picture that couldn't be kept.
type RemovedPicture struct {
	Kind    string // icon or background
	Address string // the outside address, or the missing file's name
	Reason  string // one of RemovalReasons; its technical side is in HOPS's log, from when it happened
	Uses    []RemovedUse
}

// RemovedUse is where a removed picture was used, made from names at the time, and which thing it was: at most one
// of DashboardID, TabID and ItemID (a place on a dashboard: the dashboard, a tab, a tile or folder), or RowTable and
// RowID (a row on a Settings page); none for one of Your icons or Your backgrounds (removed with its picture).
type RemovedUse struct {
	Dashboard, Place           string
	DashboardID, TabID, ItemID string
	RowTable                   string // one of removedUseRows
	RowID                      int64
	// Now is the place as it is today, while it is still there (RemovalsNow only; nil: gone, or not read).
	Now *UsePlace
}

// removedUseRows are the Settings pages' rows a removed picture's use can be (useWords names each).
var removedUseRows = []string{IconCategories, BackgroundCategories, "detectors"}

// RecordRemoval writes a pass's list inside q (the conversion's or the check's own transaction), and
// returns its id; a pass that removed nothing writes no row and returns 0. All of it, or (q rolled
// back by the caller on the error) nothing.
func RecordRemoval(ctx context.Context, q querier, r Removal) (int64, error) {
	if len(r.Pictures) == 0 {
		return 0, nil
	}
	// Every value checked against its Go list before anything is written, so a list that breaks a rule
	// writes nothing even when the caller isn't in a transaction (the CHECK rules are built from the same lists).
	if !contains(RemovalEvents, r.Event) {
		return 0, failure(removalFailed, "checking the list", errors.New("event "+strconv.Quote(r.Event)+" is not one of RemovalEvents"))
	}
	for i, p := range r.Pictures {
		if !contains(PictureKinds, p.Kind) || !contains(RemovalReasons, p.Reason) {
			return 0, failure(removalFailed, "checking removed picture "+strconv.Itoa(i),
				errors.New("kind "+strconv.Quote(p.Kind)+" or reason "+strconv.Quote(p.Reason)+" is not one HOPS names"))
		}
	}
	res, err := q.ExecContext(ctx, `INSERT INTO picture_removals (happened_at, event, file_name, copied_icons, copied_backgrounds)
VALUES (?, ?, ?, ?, ?)`, r.At, r.Event, nullText(r.FileName), r.CopiedIcons, r.CopiedBackgrounds)
	if err != nil {
		return 0, failure(removalFailed, "adding the list of removed pictures", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, failure(removalFailed, "reading the new list's number", err)
	}
	for i, p := range r.Pictures {
		if _, err := q.ExecContext(ctx, `INSERT INTO removed_pictures (removal_id, position, kind, address, reason)
VALUES (?, ?, ?, ?, ?)`, id, i, p.Kind, p.Address, p.Reason); err != nil {
			return 0, failure(removalFailed, "adding removed picture "+strconv.Itoa(i), err)
		}
		for j, u := range p.Uses {
			var row any
			if u.RowTable != "" {
				row = u.RowID
			}
			if _, err := q.ExecContext(ctx, `INSERT INTO removed_picture_uses (removal_id, position, use_no, dashboard, place,
  dashboard_id, tab_id, item_id, row_table, row_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, i, j, u.Dashboard, u.Place,
				nullText(u.DashboardID), nullText(u.TabID), nullText(u.ItemID), nullText(u.RowTable), row); err != nil {
				return 0, failure(removalFailed, "adding where removed picture "+strconv.Itoa(i)+" was used", err)
			}
		}
	}
	return id, nil
}

// ListRemovals is every removed-pictures list, newest first.
func ListRemovals(ctx context.Context, q querier) ([]Removal, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, happened_at, event, coalesce(file_name, ''), copied_icons, copied_backgrounds
FROM picture_removals ORDER BY happened_at DESC, id DESC`)
	if err != nil {
		return nil, failure(removalReadFailed, "reading the lists", err)
	}
	var out []Removal
	at := map[int64]int{}
	for rows.Next() {
		var r Removal
		if err := rows.Scan(&r.ID, &r.At, &r.Event, &r.FileName, &r.CopiedIcons, &r.CopiedBackgrounds); err != nil {
			rows.Close()
			return nil, failure(removalReadFailed, "reading a list", err)
		}
		at[r.ID] = len(out)
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, failure(removalReadFailed, "reading the lists", err)
	}
	if err := eachRow(ctx, q, `SELECT removal_id, kind, address, reason FROM removed_pictures
ORDER BY removal_id, position`, func(s scanner) error {
		var id int64
		var p RemovedPicture
		if err := s.Scan(&id, &p.Kind, &p.Address, &p.Reason); err != nil {
			return err
		}
		if i, ok := at[id]; ok {
			out[i].Pictures = append(out[i].Pictures, p)
		}
		return nil
	}); err != nil {
		return nil, failure(removalReadFailed, "reading the removed pictures", err)
	}
	if err := eachRow(ctx, q, `SELECT removal_id, position, dashboard, place, coalesce(dashboard_id, ''), coalesce(tab_id, ''),
  coalesce(item_id, ''), coalesce(row_table, ''), coalesce(row_id, 0) FROM removed_picture_uses
ORDER BY removal_id, position, use_no`, func(s scanner) error {
		var id int64
		var pos int
		var u RemovedUse
		if err := s.Scan(&id, &pos, &u.Dashboard, &u.Place, &u.DashboardID, &u.TabID, &u.ItemID, &u.RowTable, &u.RowID); err != nil {
			return err
		}
		i, ok := at[id]
		if !ok || pos < 0 || pos >= len(out[i].Pictures) {
			// Never dropped quietly: the database's own key should make this impossible, so it is damage.
			return fmt.Errorf("a use of removed picture %d in list %d, which has no such picture", pos, id)
		}
		out[i].Pictures[pos].Uses = append(out[i].Pictures[pos].Uses, u)
		return nil
	}); err != nil {
		return nil, failure(removalReadFailed, "reading where the removed pictures were used", err)
	}
	return out, nil
}

// DeleteRemoval deletes one list (its pictures and uses go with it) and, in the same transaction, the notice that points
// at it: an import's "Some pictures couldn't be kept when "<file>" was imported" goes with the last list from a file of
// that name (one notice per file name: raiseNotice's keep rule), so no notice is left pointing at a list that is gone. An upgrade's or a restore's lines are part of its report, which stays.
func DeleteRemoval(ctx context.Context, db *sql.DB, id int64) error {
	what := "deleting removed-pictures list " + strconv.FormatInt(id, 10)
	return inTxAs(ctx, db, changeFailed, func(q querier) error {
		var event, file string
		switch err := q.QueryRowContext(ctx, `SELECT event, coalesce(file_name, '') FROM picture_removals WHERE id = ?`, id).
			Scan(&event, &file); {
		case errors.Is(err, sql.ErrNoRows):
			return ErrNoRemoval
		case err != nil:
			return failure(changeFailed, what+": reading it", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM picture_removals WHERE id = ?`, id); err != nil {
			return failure(changeFailed, what, err)
		}
		if event != "import" {
			return nil
		}
		var left int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM picture_removals WHERE event = 'import' AND coalesce(file_name, '') = ?`,
			file).Scan(&left); err != nil {
			return failure(changeFailed, what+": looking for another list from the same file", err)
		}
		if left > 0 {
			return nil
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = ? AND subject IS ?`, ImportPicturesRemovedKind,
			nullText(file)); err != nil {
			return failure(changeFailed, what+": removing its notice", err)
		}
		return nil
	})
}

type scanner interface{ Scan(dest ...any) error }

// eachRow runs fn over each row of query.
func eachRow(ctx context.Context, q querier, query string, fn func(s scanner) error, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// RemovalWhy is why the picture at address was removed (one of RemovalReasons), in the listing's plain words.
func RemovalWhy(reason, address string) string { return removalWhy(whyKind(reason, address)) }

// RemovalWhyBrackets is why, in brackets after "HOPS couldn't copy …" (a space before them), as the conversion's lines
// say it; "" when the reason says no more.
func RemovalWhyBrackets(reason, address string) string {
	return removalWhyBrackets(whyKind(reason, address))
}

// whyKind is reason, as the words need it: "missing" is said of the website that answered so. A file that wasn't among
// the old data's own has the same reason, and no website said anything about it.
func whyKind(reason, address string) string {
	if reason == removalMissing && !isOutside(address) {
		return ""
	}
	return reason
}
