package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Create makes every table of the schema in an empty database, all in one transaction: if any
// statement fails (a table is already there, say), nothing is made, and the error names the table.
// Nothing calls it yet (phase 1.1); the start-up upgrade will (phase 2.4).
func Create(ctx context.Context, db *sql.DB) (err error) {
	tables, err := Schema()
	if err != nil {
		return fmt.Errorf("building the schema: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting to make the tables: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback() // the error being returned says what failed; nothing was made
		}
	}()
	for _, t := range tables {
		for _, q := range append(t.DDL(), t.Seed...) {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("making table %s: %w", t.Name, err)
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("saving the new tables: %w", err)
	}
	return nil
}
