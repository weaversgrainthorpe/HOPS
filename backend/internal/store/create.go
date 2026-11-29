package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Create makes every table of the schema in an empty database, all in one transaction: if any
// statement fails (a table is already there, say), nothing is made, and the error names the table.
// The tests use it; the start-up upgrade makes the tables inside its own transaction (CreateIn).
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
	if err = makeTables(ctx, tx, tables); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("saving the new tables: %w", err)
	}
	return nil
}

// CreateIn makes every table of the schema inside q, a transaction the caller owns: the start-up upgrade
// (phase 2.4) makes them in its one transaction, after the old tables are read and set aside.
func CreateIn(ctx context.Context, q querier) error {
	tables, err := Schema()
	if err != nil {
		return fmt.Errorf("building the schema: %w", err)
	}
	return makeTables(ctx, q, tables)
}

func makeTables(ctx context.Context, q querier, tables []Table) error {
	for _, t := range tables {
		for _, s := range append(t.DDL(), t.Seed...) {
			if _, err := q.ExecContext(ctx, s); err != nil {
				return fmt.Errorf("making table %s: %w", t.Name, err)
			}
		}
	}
	return nil
}
