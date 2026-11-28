package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
)

// Rebuild remakes one table in the shape t gives, keeping every row: how a later release adds a
// value to a choice list or changes a limit, since SQLite can't change a CHECK rule in place
// (design §8, risk 3). It is all or nothing: the new table is made under a working name, the rows
// copied, the old table dropped, the new one renamed and its indexes made, and every foreign key
// checked, in one transaction. If any step fails, or a row doesn't fit the new rules, or a key would
// point nowhere, nothing changes and the error names the table and the step.
//
// The new shape must have exactly the old table's columns: a rebuild changes rules, never which
// values are kept.
func Rebuild(ctx context.Context, db *sql.DB, t Table) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("rebuilding table %s: getting a connection: %w", t.Name, err)
	}

	// Dropping the old table with foreign keys on would delete the rows that point at it (ON DELETE
	// CASCADE), so keys are off for the rebuild, on this connection only, and checked before commit.
	// SQLite ignores this setting inside a transaction, so it is set before the transaction starts.
	var keysWereOn int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&keysWereOn); err != nil {
		return fmt.Errorf("rebuilding table %s: reading the foreign-key setting: %w", t.Name, err)
	}
	// From here the connection may have keys off. They are put back whatever happens, even when the
	// caller's context has ended (after the commit, say); if they can't be, the connection is thrown away,
	// never returned to the pool with keys off, and that failure is added to whatever else is returned.
	defer func() {
		var kerr error
		if rebuildRestoreFault != nil {
			kerr = rebuildRestoreFault()
		} else {
			_, kerr = conn.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf("PRAGMA foreign_keys = %d", keysWereOn))
		}
		if kerr != nil {
			if rerr := conn.Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(rerr, driver.ErrBadConn) {
				kerr = errors.Join(kerr, fmt.Errorf("closing that connection: %w", rerr))
			}
			err = errors.Join(err, fmt.Errorf("rebuilding table %s: couldn't turn foreign keys back on, so its connection was closed: %w", t.Name, kerr))
		}
		if cerr := conn.Close(); cerr != nil && kerr == nil {
			err = errors.Join(err, fmt.Errorf("rebuilding table %s: returning its connection: %w", t.Name, cerr))
		}
	}()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("rebuilding table %s: turning foreign keys off for the rebuild: %w", t.Name, err)
	}
	var off int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&off); err != nil || off != 0 {
		return fmt.Errorf("rebuilding table %s: foreign keys didn't turn off (%v), so dropping it would delete rows that point at it", t.Name, err)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("rebuilding table %s: starting: %w", t.Name, err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback() // the error being returned says which step failed; nothing changed
		}
	}()
	step := func(what, q string, args ...any) error {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("rebuilding table %s: %s: %w", t.Name, what, err)
		}
		return nil
	}

	old, err := columnNames(ctx, tx, t.Name)
	if err != nil {
		return fmt.Errorf("rebuilding table %s: reading its columns: %w", t.Name, err)
	}
	if len(old) == 0 {
		return fmt.Errorf("rebuilding table %s: there is no such table", t.Name)
	}
	var want []string
	for _, c := range t.Cols {
		want = append(want, c.Name)
	}
	if strings.Join(old, ",") != strings.Join(want, ",") {
		return fmt.Errorf("rebuilding table %s: the new shape's columns (%s) aren't the table's (%s); a rebuild keeps every value, so it can't add, drop or move one",
			t.Name, strings.Join(want, ", "), strings.Join(old, ", "))
	}

	work := "rebuild_" + t.Name
	cols := strings.Join(want, ", ")
	if err := step("making the new table", t.create(work)); err != nil {
		return err
	}
	if err := step("copying its rows into the new rules", "INSERT INTO "+work+" ("+cols+") SELECT "+cols+" FROM "+t.Name); err != nil {
		return err
	}
	if err := step("dropping the old table", "DROP TABLE "+t.Name); err != nil {
		return err
	}
	if err := step("renaming the new table", "ALTER TABLE "+work+" RENAME TO "+t.Name); err != nil {
		return err
	}
	for _, ix := range t.Indexes {
		if err := step("making its index", ix); err != nil {
			return err
		}
	}
	if err := foreignKeysHold(ctx, tx); err != nil {
		return fmt.Errorf("rebuilding table %s: %w", t.Name, err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("rebuilding table %s: saving: %w", t.Name, err)
	}
	if afterRebuildCommit != nil {
		afterRebuildCommit()
	}
	return nil
}

func columnNames(ctx context.Context, tx *sql.Tx, table string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// foreignKeysHold is nil when every foreign key in the database points at a row; otherwise it
// names the first few that don't.
func foreignKeysHold(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT "table", rowid, parent FROM pragma_foreign_key_check`)
	if err != nil {
		return fmt.Errorf("checking the foreign keys: %w", err)
	}
	defer rows.Close()
	var broken []string
	n := 0
	for rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		if err := rows.Scan(&table, &rowid, &parent); err != nil {
			return fmt.Errorf("checking the foreign keys: %w", err)
		}
		n++
		if len(broken) < 5 {
			broken = append(broken, fmt.Sprintf("%s row %d → %s", table, rowid.Int64, parent))
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("checking the foreign keys: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("%d rows point at nothing (%s)", n, strings.Join(broken, "; "))
	}
	return nil
}

// Test seams (tenet 2: nil, and doing nothing, unless a test sets them): afterRebuildCommit runs just
// after the commit; rebuildRestoreFault stands in for putting foreign keys back, to make it fail.
var (
	afterRebuildCommit  func()
	rebuildRestoreFault func() error
)
