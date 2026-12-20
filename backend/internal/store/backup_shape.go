package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// notHOPSShape is the admin's words for a backup whose database holds things HOPS never makes in its own (pen test
// F1, Task 5.A5b): a trigger, a view, a table or index of its own, or one of HOPS's tables with other rules. A backup
// HOPS made never has them, so the file was changed after HOPS made it, and what was added could act when it is
// used (sign someone in, change the password typed at the restore). What exactly differs is technical: the log only.
const notHOPSShape = "it holds parts that HOPS never makes, so it was changed after HOPS made it and could do harm if " +
	"it were used. Use a backup HOPS made itself: for example, download it again from the HOPS it came from (on that " +
	"HOPS's Settings › Backups, click " + dbcheck.DownloadButton + " on the backup's row) and add that file"

// schemaEntry is one row of sqlite_schema: what it is (table, index, trigger, view), its name, the table it belongs
// to and its SQL text (none for the indexes SQLite makes for a table's own keys).
type schemaEntry struct {
	kind, name, table string
	text              sql.NullString
}

func (e schemaEntry) key() string { return e.kind + " " + e.name }

// readSchema is every entry of q's main.sqlite_schema, by kind and name.
func readSchema(ctx context.Context, q querier) (map[string]schemaEntry, error) {
	rows, err := q.QueryContext(ctx, `SELECT type, name, tbl_name, sql FROM main.sqlite_schema`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read only; rows.Err below says whether the read was whole
	out := map[string]schemaEntry{}
	for rows.Next() {
		var e schemaEntry
		if err := rows.Scan(&e.kind, &e.name, &e.table, &e.text); err != nil {
			return nil, err
		}
		out[e.key()] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// freshSchema is the sqlite_schema a fresh database of this HOPS has: Schema() made in an empty one in memory.
func freshSchema(ctx context.Context) (map[string]schemaEntry, error) {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }() // in memory, only read after it is made
	db.SetMaxOpenConns(1)
	if err := Create(ctx, db); err != nil {
		return nil, err
	}
	return readSchema(ctx, db)
}

// checkOwnShape refuses (a *NotUsableBackup) a backup's database q that holds anything HOPS never makes. In this
// HOPS's form (FormNew), its whole sqlite_schema must be exactly a fresh database's: every table, index, trigger and
// view, with the same table and the same SQL text, nothing extra and nothing missing. An older form is copied row by
// row into a fresh schema at its restore, and its tables differ by release; but no released HOPS made a trigger or a
// view, and one would act before that copy (the restore writes the new password into the old users table first), so
// those are refused. It only reads. A failure to read is answered as it is (the caller says couldn't check).
func checkOwnShape(ctx context.Context, q querier, form string) error {
	got, err := readSchema(ctx, q)
	if err != nil {
		return err
	}
	var diffs []string
	if form != FormNew {
		for _, e := range got {
			if e.kind == "trigger" || e.kind == "view" {
				diffs = append(diffs, "a "+e.kind+" "+e.name+" on "+e.table)
			}
		}
	} else {
		want, err := freshSchema(ctx)
		if err != nil {
			return failure(addFromFileFailed, "making HOPS's own schema to compare with", err)
		}
		for k, e := range got {
			w, ok := want[k]
			switch {
			case !ok:
				diffs = append(diffs, "an extra "+k+" on "+e.table)
			case w.table != e.table || w.text != e.text:
				diffs = append(diffs, "a different "+k)
			}
		}
		for k := range want {
			if _, ok := got[k]; !ok {
				diffs = append(diffs, "no "+k)
			}
		}
	}
	if len(diffs) == 0 {
		return nil
	}
	sort.Strings(diffs)
	return &NotUsableBackup{Why: notHOPSShape, Err: errors.New(fmt.Sprintf("its database differs from HOPS's own: %s",
		strings.Join(diffs, "; ")))}
}
