package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The dashboards' other writes (design §4.3, "the same pattern serves every other write"; phase 3.2): delete,
// reorder and duplicate, each one transaction, all or nothing. Creating a dashboard is SaveDashboard with base
// revision 0 (it goes last).

// IDRevision is one dashboard and the revision the page holds of it.
type IDRevision struct {
	ID       string
	Revision int64
}

// DeleteDashboards deletes every dashboard in list, each only at the revision the page holds, in one
// transaction: one that is gone is a *Failure wrapping ErrNoDashboard (naming it in Failure.Technical), one saved
// again since is a *StaleError naming it (ID), and either deletes nothing. Everything on a deleted dashboard goes
// with it (its tabs, tiles, folders, backgrounds and status results); a built-in's thin row it alone pointed at
// goes too (decision 2).
func DeleteDashboards(ctx context.Context, db *sql.DB, list []IDRevision) error {
	return dashTx(ctx, db, deleteFailed, func(q querier) error {
		var icons, pictures []int64
		for _, x := range list {
			t, st, err := assemble(ctx, q, x.ID)
			switch {
			case errors.Is(err, ErrNoDashboard):
				return &Failure{What: "couldn't delete the dashboard, nothing was deleted: it isn't there any more. Reload the page",
					Technical: "no dashboards row for " + trunc(x.ID), Err: ErrNoDashboard}
			case err != nil:
				return failure(deleteFailed, "reading the dashboard "+trunc(x.ID), err)
			case t.Dashboard.Revision != x.Revision:
				return &StaleError{ID: x.ID, Stored: t.Dashboard.Revision, Base: x.Revision}
			}
			icons, pictures = append(icons, st.icons...), append(pictures, st.pictures...)
		}
		for _, x := range list {
			if _, err := q.ExecContext(ctx, `DELETE FROM dashboards WHERE id = ?`, x.ID); err != nil {
				return failure(deleteFailed, "deleting the dashboard "+trunc(x.ID), err)
			}
		}
		if err := sweepThin(ctx, q, "icons", icons...); err != nil {
			return failure(deleteFailed, "sweeping unused built-in icons", err)
		}
		if err := sweepThin(ctx, q, "backgrounds", pictures...); err != nil {
			return failure(deleteFailed, "sweeping unused built-in backgrounds", err)
		}
		return foreignKeysIntact(ctx, q, deleteFailed)
	})
}

// OrderRefusal: a new order that doesn't name every dashboard exactly once; nothing was changed.
type OrderRefusal struct {
	Unknown, Twice string // the first id not stored, or named twice ("" for none)
	Given, Stored  int    // how many were named, and how many are stored
}

func (e *OrderRefusal) Error() string {
	return fmt.Sprintf("the new order names %d dashboards (unknown %q, twice %q); %d are stored", e.Given, e.Unknown, e.Twice, e.Stored)
}

// ReorderDashboards puts the dashboards in the order of ids (every stored dashboard exactly once, or an
// *OrderRefusal), in one transaction. A dashboard's place isn't its content: no revision changes.
func ReorderDashboards(ctx context.Context, db *sql.DB, ids []string) error {
	return dashTx(ctx, db, reorderFailed, func(q querier) error {
		index, err := readIndex(ctx, q)
		if err != nil {
			return err
		}
		stored := map[string]bool{}
		for _, e := range index {
			stored[e.ID] = true
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if !stored[id] {
				return &OrderRefusal{Unknown: id, Given: len(ids), Stored: len(index)}
			}
			if seen[id] {
				return &OrderRefusal{Twice: id, Given: len(ids), Stored: len(index)}
			}
			seen[id] = true
		}
		if len(seen) != len(index) {
			return &OrderRefusal{Given: len(ids), Stored: len(index)}
		}
		// Two steps, so the one-place-each rule never trips mid-way: all to the free range, then each to its place.
		if _, err := q.ExecContext(ctx, `UPDATE dashboards SET position = position + ?`, freePositions); err != nil {
			return failure(reorderFailed, "moving the dashboards aside", err)
		}
		for i, id := range ids {
			if _, err := q.ExecContext(ctx, `UPDATE dashboards SET position = ? WHERE id = ?`, i, id); err != nil {
				return failure(reorderFailed, "placing the dashboard "+trunc(id), err)
			}
		}
		return nil
	})
}

// DuplicateDashboard copies the stored dashboard srcID, with everything on it, into a new dashboard right after
// it in the order, in one transaction. makeCopy turns the source (the caller's own copy) into the copy: new ids
// for the dashboard and everything on it, its name and its address, chosen with every dashboard's index entry
// in hand. A folder the source keeps below its minimum (stored so before the rule) is kept so in the copy, and a
// link tile the source keeps with no address stays so in the copy.
// The answer is the stored copy; a source that is gone is a *Failure wrapping ErrNoDashboard.
func DuplicateDashboard(ctx context.Context, db *sql.DB, srcID string, makeCopy func(d *Dashboard, index []IndexEntry) error) (*Tree, error) {
	var tree *Tree
	err := dashTx(ctx, db, duplicateFailed, func(q querier) error {
		index, err := readIndex(ctx, q)
		if err != nil {
			return err
		}
		src, _, err := assemble(ctx, q, srcID)
		if errors.Is(err, ErrNoDashboard) {
			return &Failure{What: DuplicateGone, Technical: "no dashboards row for " + trunc(srcID), Err: ErrNoDashboard}
		}
		if err != nil {
			return failure(duplicateFailed, "reading the dashboard to copy", err)
		}
		d := src.Dashboard
		srcPos := d.Position
		srcName := d.Name
		boxes := map[*Item]KeptBox{}
		for _, t := range d.Tabs {
			for _, it := range t.Items {
				if it.Folder != nil && it.Placement != nil {
					boxes[it] = KeptBoxOf(it)
				}
			}
		}
		if err := makeCopy(d, index); err != nil {
			return err
		}
		kept := map[string]KeptBox{}
		for it, k := range boxes {
			kept[it.ID] = k
		}
		d.Revision, d.Position = 1, 0
		s := &saver{ctx: ctx, q: q, d: d, now: hopstime.NowMillis(), icons: map[string]int64{}, backgrounds: map[string]int64{},
			copyKept: kept, keep: keptIn(d)} // the copy keeps what its source keeps
		if err := s.run(0); err != nil {
			return duplicateRefused(err, srcName, d)
		}
		// Right after the source: the dashboards after it move down one, in two steps (the one-place-each rule).
		if _, err := q.ExecContext(ctx, `UPDATE dashboards SET position = position + ? WHERE position > ? AND id <> ?`,
			freePositions, srcPos, d.ID); err != nil {
			return failure(duplicateFailed, "moving the dashboards after it aside", err)
		}
		if _, err := q.ExecContext(ctx, `UPDATE dashboards SET position = ? WHERE id = ?`, srcPos+1, d.ID); err != nil {
			return failure(duplicateFailed, "placing the copy", err)
		}
		if _, err := q.ExecContext(ctx, `UPDATE dashboards SET position = position - ? + 1 WHERE position >= ?`, freePositions, freePositions); err != nil {
			return failure(duplicateFailed, "moving the dashboards after it back", err)
		}
		tree, _, err = assemble(ctx, q, d.ID)
		if err != nil {
			return failure(duplicateFailed, "reading the copy back", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tree, nil
}

// SaveAsNewDashboard saves d, a whole dashboard as a page holds it (an edit's draft, kept by the conflict banner's
// "Save as a new dashboard"), as a NEW dashboard, last in the order at revision 1, in one transaction. The
// dashboard and everything on it get fresh ids (NewNodeID); place then gives it its name and address, with every
// dashboard's index entry in hand (the clash rule is the caller's). What the stored dashboard d was made from still
// keeps (a folder below its minimum, a link tile with no address, a picture HOPS can't draw) stays so in the new one,
// as in a copy (DuplicateDashboard); when it is gone, a link tile with no address at all is still kept (the old data's,
// as the draft holds it: there is nothing to check). Everything else is checked as a save is.
func SaveAsNewDashboard(ctx context.Context, db *sql.DB, d *Dashboard, place func(d *Dashboard, index []IndexEntry) error) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	// The draft's address is checked as it was sent, before place moves one that is taken (or one of HOPS's own
	// pages) to a free one: an address the rule refuses is refused, never moved.
	if why := DashboardAddressProblem(d.Path); d.Path != "" && why != "" {
		return nil, addressRefused(d, d.Path, why)
	}
	var tree *Tree
	err := dashTx(ctx, db, saveAsNewFailed, func(q querier) error {
		index, err := readIndex(ctx, q)
		if err != nil {
			return err
		}
		var src *Dashboard
		switch t, _, err := assemble(ctx, q, d.ID); {
		case err == nil:
			src = t.Dashboard
		case !errors.Is(err, ErrNoDashboard):
			return failure(saveAsNewFailed, "reading the stored dashboard", err)
		}
		fresh := map[string]string{}
		renew := func(kind, old string) (string, error) {
			id, err := NewNodeID(kind)
			if err != nil {
				return "", failure(saveAsNewFailed, "making a new id", err)
			}
			fresh[old] = id
			return id, nil
		}
		if d.ID, err = renew("dashboard", d.ID); err != nil {
			return err
		}
		for _, t := range d.Tabs {
			if t == nil {
				return CheckDashboard(d)
			}
			if t.ID, err = renew("tab", t.ID); err != nil {
				return err
			}
		}
		var items []*Item // every tile and folder, then each its new id (a failure returns at once)
		d.Walk(func(_ *Tab, _ []*Item, it *Item) { items = append(items, it) })
		for _, it := range items {
			kind := "entry"
			if it.Kind == KindFolder {
				kind = "folder"
			}
			if it.ID, err = renew(kind, it.ID); err != nil {
				return err
			}
		}
		keep := keptChoices{links: map[string]Link{}, pictures: map[string]bool{}}
		copyKept := map[string]KeptBox{}
		if src != nil {
			k := keptIn(src)
			for old, l := range k.links {
				if id, ok := fresh[old]; ok {
					keep.links[id] = l
				}
			}
			keep.pictures = k.pictures
			for _, t := range src.Tabs {
				for _, it := range t.Items {
					if id, ok := fresh[it.ID]; ok && it.Folder != nil && it.Placement != nil {
						copyKept[id] = KeptBoxOf(it)
					}
				}
			}
		}
		keepNoAddress(d, keep)
		if err := place(d, index); err != nil {
			return err
		}
		d.Revision, d.Position = 1, 0
		s := &saver{ctx: ctx, q: q, d: d, now: hopstime.NowMillis(), icons: map[string]int64{}, backgrounds: map[string]int64{},
			copyKept: copyKept, keep: keep}
		if err := s.run(0); err != nil {
			return err
		}
		tree, _, err = assemble(ctx, q, d.ID)
		if err != nil {
			return failure(saveAsNewFailed, "reading the new dashboard back", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tree, nil
}

// The plain words of the writes' failures.
const (
	deleteFailed = "couldn't delete the dashboard, nothing was deleted. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	reorderFailed = "couldn't move the dashboards, nothing was changed. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	duplicateFailed = "couldn't duplicate the dashboard, nothing was added. Try again; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	saveAsNewFailed = "couldn't save your changes as a new dashboard, nothing was added. Try again; if it keeps happening, " +
		"restart HOPS from Settings › Global settings"
)

// dashTx runs fn in one write transaction (what: its failure's plain words): committed when fn succeeds, rolled back (nothing changed) otherwise.
func dashTx(ctx context.Context, db *sql.DB, what string, fn func(q querier) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return failure(what, "starting the change", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		}
	}()
	var q querier = tx
	if _, err := q.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return failure(what, "starting the change", err)
	}
	if err := fn(q); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return failure(what, "committing", err)
	}
	committed = true
	return nil
}

// foreignKeysIntact runs PRAGMA foreign_key_check on the dashboards' tables; a broken key fails the change.
func foreignKeysIntact(ctx context.Context, q querier, what string) error {
	for _, table := range fkTables {
		rows, err := q.QueryContext(ctx, `PRAGMA foreign_key_check(`+table+`)`)
		if err != nil {
			return failure(what, "checking the links between tables", err)
		}
		broken := rows.Next()
		if err := closeRows(rows); err != nil {
			return failure(what, "checking the links between tables", err)
		}
		if broken {
			return failure(what, "foreign_key_check: a "+table+" row points at a missing row", nil)
		}
	}
	return nil
}

// DuplicateGone is a Duplicate's words when the dashboard to copy isn't there any more (R7: one pattern for every
// refused Duplicate, b4w B4).
const DuplicateGone = "couldn't duplicate the dashboard: it isn't there any more (it was deleted somewhere else). " +
	"Reload Settings › Dashboards"

// duplicateRefused says a refused copy as a Duplicate (b4w B4: it said "couldn't save the dashboard" and named the
// copy, which was never made): it names the dashboard duplicated, says a reason about the dashboard itself without
// naming it again, and ends with what to do, as the reasons' own steps are clicks in that dashboard's edit mode.
// Any other error is err.
func duplicateRefused(err error, srcName string, copied *Dashboard) error {
	var r *Refusal
	if !errors.As(err, &r) || r.whole != "" {
		return err
	}
	src := dashWhere(&Dashboard{Name: srcName})
	own := dashWhere(copied)
	problems := make([]Problem, len(r.Problems))
	for i, p := range r.Problems {
		switch rest, ok := strings.CutPrefix(p.Where, own); {
		case ok && rest == "":
			p.Where = ""
		case ok && strings.HasPrefix(rest, "'s "):
			p.Where = "its " + rest[len("'s "):]
		}
		problems[i] = p
	}
	name := quotedText(nameOr(srcName))
	return &Refusal{Problems: problems, start: "couldn't duplicate " + src + ", nothing was changed: ",
		end: ". To fix it: open " + name + ", click the pencil in the top bar, make that change and click Save; then " +
			"duplicate it again"}
}
