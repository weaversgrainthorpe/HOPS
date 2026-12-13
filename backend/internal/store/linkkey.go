package store

import (
	"context"

	"github.com/weaversgrainthorpe/HOPS/internal/linkkey"
)

// tileLinkKeys is the key (linkkey.Key) of every tile's address, on any dashboard.
func tileLinkKeys(ctx context.Context, q querier) (map[string]bool, error) {
	keys := map[string]bool{}
	err := eachRow(ctx, q, `SELECT url FROM link_tiles WHERE url IS NOT NULL`, func(sc scanner) error {
		var u string
		if err := sc.Scan(&u); err != nil {
			return err
		}
		if k := linkkey.Key(u); k != "" {
			keys[k] = true
		}
		return nil
	})
	return keys, err
}

// isTileAddress reports whether a tile has address (by linkkey.Key): a row with that address is Added.
func isTileAddress(keys map[string]bool, address string) bool {
	k := linkkey.Key(address)
	return k != "" && keys[k]
}
