package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
)

// tableNamed is the schema's table of that name, to change for a rebuild.
func tableNamed(t *testing.T, name string) Table {
	t.Helper()
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range tables {
		if tb.Name == name {
			tb.Cols = slices.Clone(tb.Cols)
			return tb
		}
	}
	t.Fatalf("no table %s", name)
	return Table{}
}

// withSizes is items with its size list changed (a later release adding or dropping a size).
func withSizes(t *testing.T, sizes []string) Table {
	tb := tableNamed(t, "items")
	for i, c := range tb.Cols {
		if c.Name == "size" {
			tb.Cols[i] = choice("size", "TEXT", sizes)
		}
	}
	return tb
}

// snapshot is everything a failed rebuild must leave as it was.
type snapshot struct {
	schema string
	counts map[string]int
}

func snap(t *testing.T, db *sql.DB) snapshot {
	t.Helper()
	var s snapshot
	if err := db.QueryRow(`SELECT group_concat(type || ' ' || name || ': ' || coalesce(sql, ''), char(10)) FROM (SELECT * FROM sqlite_schema ORDER BY name)`).Scan(&s.schema); err != nil {
		t.Fatal(err)
	}
	s.counts = map[string]int{}
	for name := range wantTables {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM ` + name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		s.counts[name] = n
	}
	return s
}

func foreignKeysOn(t *testing.T, db *sql.DB) bool {
	t.Helper()
	var on int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&on); err != nil {
		t.Fatal(err)
	}
	return on == 1
}

func TestRebuildAddsAChoiceAndKeepsEveryRow(t *testing.T) {
	db := seeded(t)
	db.SetMaxOpenConns(1) // the rebuild's own connection is the one checked afterwards
	before := snap(t, db)
	if err := tryValue(t, db, "items", "size", "huge"); err == nil {
		t.Fatal("'huge' is a size before the rebuild")
	}
	if err := Rebuild(context.Background(), db, withSizes(t, append(slices.Clone(Sizes), "huge"))); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	after := snap(t, db)
	for name, n := range before.counts {
		if after.counts[name] != n {
			t.Errorf("%s had %d rows, now %d", name, n, after.counts[name])
		}
	}
	if err := tryValue(t, db, "items", "size", "huge"); err != nil {
		t.Errorf("the new size is refused after the rebuild: %v", err)
	}
	if err := tryValue(t, db, "items", "size", "enormous"); err == nil || !strings.Contains(err.Error(), "items.size: one of") {
		t.Errorf("a size outside the new list is accepted (%v)", err)
	}
	// The table is the same shape: STRICT, its columns, its indexes, its keys both ways.
	if got := columnsOf(t, db, "items"); got != wantTables["items"] {
		t.Errorf("items columns after the rebuild: %s", got)
	}
	var strict int
	if err := db.QueryRow(`SELECT strict FROM pragma_table_list WHERE name = 'items'`).Scan(&strict); err != nil || strict != 1 {
		t.Errorf("items isn't STRICT after the rebuild (%d, %v)", strict, err)
	}
	// Its UNIQUE rules (and the indexes they make) are back.
	var n0 int
	_ = db.QueryRow(`SELECT count(*) FROM pragma_index_list('items') WHERE "unique" = 1`).Scan(&n0)
	if n0 != 4 { // the primary key and the three UNIQUE rules
		t.Errorf("items has %d unique indexes after the rebuild, want 4", n0)
	}
	var leftovers int
	_ = db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name LIKE '%rebuild%'`).Scan(&leftovers)
	if leftovers != 0 {
		t.Errorf("%d working tables left behind", leftovers)
	}
	if !foreignKeysOn(t, db) {
		t.Fatal("foreign keys are off after the rebuild")
	}
	// The keys still work: into items (a folder's row needs its item) and out of it (tabs → items).
	if _, err := db.Exec(`INSERT INTO folders (item_id, open) VALUES ('nope', 0)`); err == nil {
		t.Error("a folder with no item was accepted after the rebuild")
	}
	if _, err := db.Exec(`DELETE FROM tabs WHERE id = 't1'`); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM items`).Scan(&n)
	if n != 0 {
		t.Errorf("deleting the tab left %d items: the cascade into the rebuilt table is broken", n)
	}
}

func TestRebuildThatCantKeepARowChangesNothing(t *testing.T) {
	db := seeded(t)
	db.SetMaxOpenConns(1)
	before := snap(t, db)
	// The fixture's tiles are Medium: a list without it can't keep them.
	err := Rebuild(context.Background(), db, withSizes(t, []string{"small", "large"}))
	if err == nil {
		t.Fatal("a rebuild that would lose rows went through")
	}
	if !strings.Contains(err.Error(), "items") || !strings.Contains(err.Error(), "items.size: one of small, large") {
		t.Errorf("the failure doesn't name the table and the rule: %v", err)
	}
	if after := snap(t, db); after.schema != before.schema || !mapsEqual(after.counts, before.counts) {
		t.Errorf("a failed rebuild changed the database:\nbefore %v\nafter  %v", before, after)
	}
	if !foreignKeysOn(t, db) {
		t.Error("foreign keys are off after a failed rebuild")
	}
}

func TestRebuildFailingAfterTheSwapPutsTheOldTableBack(t *testing.T) {
	db := seeded(t)
	db.SetMaxOpenConns(1)
	before := snap(t, db)
	tb := withSizes(t, append(slices.Clone(Sizes), "huge"))
	// The last step (its indexes) fails, after the old table was dropped and the new one renamed.
	tb.Indexes = append(slices.Clone(tb.Indexes), `CREATE INDEX items_broken ON items(no_such_column)`)
	err := Rebuild(context.Background(), db, tb)
	if err == nil {
		t.Fatal("a rebuild whose last step fails went through")
	}
	if !strings.Contains(err.Error(), "items") {
		t.Errorf("the failure doesn't name the table: %v", err)
	}
	after := snap(t, db)
	if after.schema != before.schema || !mapsEqual(after.counts, before.counts) {
		t.Errorf("a rebuild that failed after the swap changed the database:\nbefore %v\nafter  %v", before, after)
	}
	if !foreignKeysOn(t, db) {
		t.Error("foreign keys are off after a failed rebuild")
	}
	if err := tryValue(t, db, "items", "size", "huge"); err == nil {
		t.Error("the new list is in force although the rebuild failed")
	}
}

func TestRebuildRefusesWhatItCantDo(t *testing.T) {
	db := seeded(t)
	ctx := context.Background()
	if err := Rebuild(ctx, db, Table{Name: "no_such_table", Cols: []Col{col("x", "INTEGER")}}); err == nil ||
		!strings.Contains(err.Error(), "no_such_table") {
		t.Errorf("rebuilding a table that isn't there: %v", err)
	}
	tb := tableNamed(t, "once_done")
	tb.Cols = append(tb.Cols, col("extra", "TEXT"))
	if err := Rebuild(ctx, db, tb); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("a rebuild adding a column it has no rows for: %v", err)
	}
	tb = tableNamed(t, "once_done")
	tb.Cols = tb.Cols[:1]
	if err := Rebuild(ctx, db, tb); err == nil || !strings.Contains(err.Error(), "done_at") {
		t.Errorf("a rebuild dropping a column (and its values): %v", err)
	}
}

// A rebuild that would leave a broken key (a value the old rule allowed, pointing nowhere once
// copied) is refused by the foreign-key check before the commit.
func TestRebuildChecksForeignKeysBeforeItCommits(t *testing.T) {
	db := seeded(t)
	db.SetMaxOpenConns(1)
	// Plant a broken key with the keys off (as an older HOPS might have left), then rebuild the table
	// that holds it: the rebuild must not commit a database whose keys don't hold.
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO notice_items VALUES (99, 0, 'orphan', 'missing', NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatal(err)
	}
	before := snap(t, db)
	err := Rebuild(context.Background(), db, tableNamed(t, "notice_items"))
	if err == nil || !strings.Contains(err.Error(), "notice_items") {
		t.Fatalf("a rebuild over a broken key: %v", err)
	}
	if after := snap(t, db); after.schema != before.schema || !mapsEqual(after.counts, before.counts) {
		t.Error("the refused rebuild changed the database")
	}
}

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A caller's context that ends just after the commit must not leave the pool's connection with
// foreign keys off: putting them back doesn't depend on the caller's context.
func TestRebuildPutsKeysBackWhenTheContextEndsAfterTheCommit(t *testing.T) {
	db := seeded(t)
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	afterRebuildCommit = cancel
	defer func() { afterRebuildCommit = nil }()
	if err := Rebuild(ctx, db, withSizes(t, append(slices.Clone(Sizes), "huge"))); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the test's context didn't end after the commit")
	}
	if !foreignKeysOn(t, db) {
		t.Fatal("the connection went back to the pool with foreign keys off")
	}
	if err := tryValue(t, db, "items", "size", "huge"); err != nil {
		t.Errorf("the committed rebuild was lost: %v", err)
	}
}

// If foreign keys can't be put back, the connection is thrown away (never returned to the pool with
// keys off), and the failure is said, even when another error is being returned.
func TestRebuildThatCantPutKeysBackSaysSoAndDropsTheConnection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		table  func(*testing.T) Table
		wantIn []string
	}{
		{"after a good rebuild", func(t *testing.T) Table { return withSizes(t, append(slices.Clone(Sizes), "huge")) },
			[]string{"foreign keys back on", "planted"}},
		{"after a failed one", func(t *testing.T) Table { return withSizes(t, []string{"small"}) },
			[]string{"foreign keys back on", "planted", "items.size: one of small"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := seeded(t)
			db.SetMaxOpenConns(1)
			rebuildRestoreFault = func() error { return errors.New("planted") }
			defer func() { rebuildRestoreFault = nil }()
			err := Rebuild(context.Background(), db, tc.table(t))
			if err == nil {
				t.Fatal("a rebuild that couldn't put foreign keys back said nothing")
			}
			for _, w := range tc.wantIn {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("the error doesn't say %q: %v", w, err)
				}
			}
			// The pool's only connection now is a new one, opened with keys on.
			if !foreignKeysOn(t, db) {
				t.Error("a connection with foreign keys off went back to the pool")
			}
		})
	}
}
