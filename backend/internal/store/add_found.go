package store

import (
	"context"
	"database/sql"
	"fmt"
)

// AlreadyATile: a site Discovery's Add would add is already a tile on a dashboard. "Added" is worked out live
// from the tiles' addresses (design §2.11, R15), never from a stored mark, so the same site is never added twice.
type AlreadyATile struct {
	ItemID string // the new tile that was refused
	URL    string
}

func (e *AlreadyATile) Error() string {
	return fmt.Sprintf("the address %s is already a tile on a dashboard", trunc(e.URL))
}

// SaveDashboardAdding is SaveDashboard for Discovery's Add: the link tiles whose ids are in added are new, and,
// in the same transaction, before anything is written, each is refused (an *AlreadyATile) when its address is
// already a tile on any dashboard. Everything else is SaveDashboard's: all or nothing, the answer read back
// inside the transaction.
func SaveDashboardAdding(ctx context.Context, db *sql.DB, d *Dashboard, base int64, added map[string]bool) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, failure(saveFailed, "starting the save", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		}
	}()
	var refused error
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if refused != nil || !added[it.ID] || it.Link == nil {
			return
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM link_tiles WHERE url = ?`, it.Link.URL).Scan(&n); err != nil {
			refused = failure(saveFailed, "looking for a tile with the same address", err)
			return
		}
		if n > 0 {
			refused = &AlreadyATile{ItemID: it.ID, URL: it.Link.URL}
		}
	})
	if refused != nil {
		return nil, refused
	}
	tree, err := saveIn(ctx, tx, d, base, keptChoices{}, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, failure(saveFailed, "committing", err)
	}
	committed = true
	return tree, nil
}
