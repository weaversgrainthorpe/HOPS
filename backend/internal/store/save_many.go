package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// TwoWayChange is what a write of several dashboards at once is, for its words: Move to / Copy to, or the Undo of a move.
type TwoWayChange int

const (
	// MoveOrCopy is Move to or Copy to another dashboard (items or whole tabs).
	MoveOrCopy TwoWayChange = iota
	// UndoMove is the Undo of a move to another dashboard: both put back.
	UndoMove
)

// The plain words of a change of several dashboards: its refusals start with lead, its failures are Failed.
func (c TwoWayChange) lead() string {
	if c == UndoMove {
		return "couldn't undo the move, neither dashboard was changed: "
	}
	return "couldn't move or copy between the dashboards, neither dashboard was changed: "
}

// Failed is the change's words for a failure: nothing was changed, what to do.
func (c TwoWayChange) Failed() string {
	what := "couldn't move or copy between the dashboards"
	if c == UndoMove {
		what = "couldn't undo the move"
	}
	return what + ", neither dashboard was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings"
}

// Write is one dashboard of a change that writes several: the tree to store, the stored revision it was made
// from, and, by the copy's id, the open box of each copied tab-level folder kept below its minimum as its
// original was (a copy at the stored size doesn't make a folder too small; Task 41).
type Write struct {
	Dashboard *Dashboard
	Base      int64
	CopyKept  map[string]KeptBox
}

// SaveDashboards stores several dashboards in ONE transaction, all or nothing (design §4.3: Move to, Copy to and
// their Undo, which work on two dashboards at once), each saved by comparison exactly as SaveDashboard saves one,
// in the order given: the dashboard giving items or tabs away first, so the one receiving them finds their ids
// free (one id space across every dashboard). unchanged are dashboards the change only reads (a copy's source):
// each must still be at its revision, and isn't written.
//
//   - a stale revision on any of them is a *StaleError naming that dashboard; one that is gone, a *Failure wrapping
//     ErrNoDashboard;
//   - what each dashboard holds that may stay as it is (a link tile's stored address, a picture HOPS can't draw, a
//     folder kept below its minimum) may stay so on whichever of them it lands (a moved tile keeps its stored
//     address; a copy has a new id, so it is checked as new);
//   - a moved tile keeps its status result while what is checked is unchanged (its id is the same tile);
//   - a refusal or failure is said as the change's ("neither dashboard was changed"), never as one save's.
//
// The answer is each written dashboard as stored, read back inside the transaction, in the order given.
func SaveDashboards(ctx context.Context, db *sql.DB, change TwoWayChange, writes []Write, unchanged []IDRevision) ([]*Tree, error) {
	return saveMany(ctx, db, change, writes, unchanged, nil)
}

// saveMany is SaveDashboards; wrap, in tests only, wraps the transaction.
func saveMany(ctx context.Context, db *sql.DB, change TwoWayChange, writes []Write, unchanged []IDRevision, wrap func(querier) querier) ([]*Tree, error) {
	trees, err := saveManyTx(ctx, db, writes, unchanged, wrap)
	return trees, changeWords(change, err)
}

// changeWords says a refusal or failure as the change's (stale and gone stay as they are: their words name it).
func changeWords(change TwoWayChange, err error) error {
	var r *Refusal
	var f *Failure
	switch {
	case err == nil:
		return nil
	case errors.As(err, &r) && r.whole != "":
		return r // words of its own (the address rule's), as every save says them
	case errors.As(err, &r):
		return &Refusal{Problems: r.Problems, start: change.lead()}
	case errors.As(err, &f) && !errors.Is(f.Err, ErrNoDashboard):
		return &Failure{What: change.Failed(), Technical: f.Technical, Err: f.Err}
	}
	return err
}

func saveManyTx(ctx context.Context, db *sql.DB, writes []Write, unchanged []IDRevision, wrap func(querier) querier) ([]*Tree, error) {
	for _, w := range writes {
		if w.Dashboard == nil {
			return nil, CheckDashboard(nil)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, failure(saveFailed, "starting the change", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		}
	}()
	var q querier = tx
	if wrap != nil {
		q = wrap(tx)
	}
	// The dashboards only read: still at their revisions.
	for _, u := range unchanged {
		var rev int64
		err := q.QueryRowContext(ctx, `SELECT revision FROM dashboards WHERE id = ?`, u.ID).Scan(&rev)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil, &Failure{What: refusedStart + "one of its dashboards isn't there any more (it was deleted after you opened it). Reload the page",
				Technical: "no dashboards row for " + trunc(u.ID), Err: ErrNoDashboard}
		case err != nil:
			return nil, failure(saveFailed, "reading a stored revision", err)
		case rev != u.Revision:
			return nil, &StaleError{ID: u.ID, Stored: rev, Base: u.Revision}
		}
	}
	// What every one of them holds now, before anything is written: what may stay as it is wherever it lands, the
	// tab-level folders' stored boxes, and each tile's status result with what it is a result of.
	keep := keptChoices{links: map[string]Link{}, pictures: map[string]bool{}}
	kept := map[string]KeptBox{}
	storedLinks := map[string]*Link{}
	storedOn := map[string]string{}
	for _, w := range writes {
		t, _, err := assemble(ctx, q, w.Dashboard.ID)
		if errors.Is(err, ErrNoDashboard) {
			continue // the save says so, with its revision
		}
		if err != nil {
			return nil, failure(saveFailed, "reading the stored copy", err)
		}
		keep = keep.with(keptIn(t.Dashboard))
		for id, k := range TabFolderBoxes(t.Dashboard) {
			kept[id] = k
		}
		t.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
			storedOn[it.ID] = w.Dashboard.ID
			if it.Link != nil {
				storedLinks[it.ID] = it.Link
			}
		})
	}
	moved := map[string]*Link{} // a link tile changing dashboards, as it lands
	for _, w := range writes {
		w.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if on, ok := storedOn[it.ID]; ok && on != w.Dashboard.ID && it.Link != nil && storedLinks[it.ID] != nil {
				moved[it.ID] = it.Link
			}
		})
	}
	statuses, err := readStatuses(ctx, q, moved)
	if err != nil {
		return nil, err
	}
	for _, w := range writes {
		boxes := map[string]KeptBox{}
		for id, p := range kept {
			boxes[id] = p
		}
		for id, p := range w.CopyKept {
			boxes[id] = p
		}
		s := &saver{ctx: ctx, q: q, d: w.Dashboard, now: hopstime.NowMillis(), icons: map[string]int64{}, backgrounds: map[string]int64{},
			keep: keep, copyKept: boxes}
		if err := s.run(w.Base); err != nil {
			var stale *StaleError
			if errors.As(err, &stale) {
				stale.ID = w.Dashboard.ID
			}
			return nil, err
		}
	}
	// A moved tile's result is still its own while its addresses and check rules are as they were (R3).
	for _, st := range statuses {
		if !reflect.DeepEqual(checkTarget(storedLinks[st.id]), checkTarget(moved[st.id])) {
			continue
		}
		if _, err := q.ExecContext(ctx, `INSERT OR REPLACE INTO tile_status (item_id, checked_at, response_ms, outcome, http_code,
  failing_since_at, sent_to) VALUES (?, ?, ?, ?, ?, ?, ?)`, st.id, st.checkedAt, st.responseMS, st.outcome, st.httpCode,
			st.failingSince, st.sentTo); err != nil {
			return nil, failure(saveFailed, "keeping a moved tile's status result", err)
		}
	}
	if err := foreignKeysIntact(ctx, q, saveFailed); err != nil {
		return nil, err
	}
	out := make([]*Tree, len(writes))
	for i, w := range writes {
		t, _, err := assemble(ctx, q, w.Dashboard.ID)
		if err != nil {
			return nil, failure(saveFailed, "reading the saved dashboard back", err)
		}
		out[i] = t
	}
	if err := tx.Commit(); err != nil {
		return nil, failure(saveFailed, "committing", err)
	}
	committed = true
	return out, nil
}

// status is one tile_status row, carried across a move.
type status struct {
	id                                 string
	checkedAt                          int64
	responseMS, httpCode, failingSince sql.NullInt64
	outcome                            string
	sentTo                             sql.NullString // where a redirect sent the check on to, for the badge's words
}

// readStatuses reads the status results of the tiles in ids.
func readStatuses(ctx context.Context, q querier, ids map[string]*Link) ([]status, error) {
	var out []status
	for id := range ids {
		var s status
		err := q.QueryRowContext(ctx, `SELECT item_id, checked_at, response_ms, outcome, http_code, failing_since_at, sent_to
  FROM tile_status WHERE item_id = ?`, id).Scan(&s.id, &s.checkedAt, &s.responseMS, &s.outcome, &s.httpCode, &s.failingSince, &s.sentTo)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, failure(saveFailed, "reading a moved tile's status result", err)
		default:
			out = append(out, s)
		}
	}
	return out, nil
}
