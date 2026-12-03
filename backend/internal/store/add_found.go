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

// FoundIcon is a page's own picture (its favicon, or the one the row was given) for the new tile ItemID, made
// one of yours, added by Discovery, in the Add's own transaction.
type FoundIcon struct {
	ItemID, Name string
	Bytes        []byte
}

// FoundIconRefused: the picture for the new tile ItemID can't be one of yours (Err says why, in plain words).
type FoundIconRefused struct {
	ItemID string
	Err    error
}

func (e *FoundIconRefused) Error() string { return e.Err.Error() }
func (e *FoundIconRefused) Unwrap() error { return e.Err }

// SaveDashboardAdding is SaveDashboard for Discovery's Add, in ONE transaction, all or nothing: each page's own
// picture in icons becomes one of yours and its tile points at it; then each link tile whose id is in added (the
// new ones) is refused (an *AlreadyATile) when its address is already a tile on any dashboard; then d is saved
// as SaveDashboard saves it, the answer read back inside the transaction. A refused or failed Add leaves no
// picture behind (the door settles the files: one stays only if a committed row needs it).
func (p *Pictures) SaveDashboardAdding(ctx context.Context, db *sql.DB, d *Dashboard, base int64, added map[string]bool,
	icons []FoundIcon) (*Tree, error) {
	if d == nil {
		return nil, CheckDashboard(d)
	}
	byID := map[string]*Item{}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { byID[it.ID] = it })
	var tree *Tree
	err := p.withPicturesAs(ctx, db, saveFailed, "the tiles", func(tx *sql.Tx, add *Adder) error {
		for _, ic := range icons {
			it := byID[ic.ItemID]
			if it == nil {
				return failure(saveFailed, "pointing a new tile at its picture", fmt.Errorf("no item %s", trunc(ic.ItemID)))
			}
			a, err := add.Icon(NewPicture{Bytes: ic.Bytes, Name: TidyName(ic.Name, "Found icon"), AddedBy: AddedByDiscovery})
			if err != nil {
				return &FoundIconRefused{ItemID: ic.ItemID, Err: err}
			}
			it.Icon = a.Ref
		}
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
			return refused
		}
		var err error
		tree, err = saveIn(ctx, tx, d, base, keptChoices{}, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	return tree, nil
}
