package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The schema-shape guard (the data rework's fundamentals 4–6, design §2.0 and §7; scripts/check-tenets.sh
// runs it, scripts/lib/tenet_guards.py reads the GUARD-* lines). On the database a real fresh start makes (FreshInstall
// on an empty hops.db in an empty data folder, opened as HOPS opens it: what cmd/hops's start runs for a new install),
// every table it holds, whoever made it:
//   - every table is STRICT (the database refuses a value of the wrong type);
//   - every column ending _at is a moment: INTEGER, with no DEFAULT (HOPS's clock writes it, never SQL);
//   - every choice column has its CHECK: each column the Go schema builds from a list carries exactly
//     that list, and a TEXT column named like a choice (kind, state, reason, …_mode …) has a CHECK;
//   - no column defaults to '[]' or '{}' (a list is rows in its own table, never JSON);
//   - the live schema is the one the Go lists make: the same tables; for each, the same columns with
//     their types, NOT NULL, DEFAULTs and primary key; the same foreign keys with their ON DELETE and
//     ON UPDATE; the same indexes (named ones and those UNIQUE and PRIMARY KEY make, with their columns
//     and any WHERE); the same named rules; and, as a last catch, the same CREATE TABLE text (an
//     unnamed rule, a note's words — so the database's own text never keeps an old note — or anything else
//     not listed here; a note is never read as a rule) — so a list changed without a table rebuild
//     fails (design §8 risk 3). The Go schema's side is read from a database made from it in memory,
//     so both sides are SQLite's own reading;
//   - there is no trigger and no view (the Go schema makes none).
// And no Go file of this package writes SQL that reads the database's clock (strftime, date('now'),
// datetime('now'), julianday('now'), unixepoch('now'), CURRENT_TIMESTAMP/DATE/TIME).
//
// Phase 3.12 widened it (the owner's approval, 2026-12-15) from the tables Create makes to every table a real fresh
// start makes: a table made by any other code at a new install's start is "in the database but not in the Go schema".
// And (the owner, 2026-12-17: "Yes, add upgrades") every table of the database a real upgrade leaves from the data of
// each release (2.2.1, 3.0.1, 3.1.0: the store's own upgrade tests' old installs, through store.Upgrade), each finding
// naming the release; an upgrade that fails or doesn't convert is "couldn't check", never a pass.

// choiceNamed is a TEXT column whose name says it holds one of a fixed set of values.
var choiceNamed = regexp.MustCompile(`^(kind|state|reason|outcome|event|source|fit|transition|shape|size|pin|tape|tail|fold|` +
	`animations|intensity|confidence|choice|stopped)$|_(choice|group|kind|mode|size|state|level|style|protocol|position|` +
	`sizing|metal|listen|clicked|try|check|by|type|icon|colour|title|place)$`)

// clockSQL is SQL that reads the database's clock.
var clockSQL = regexp.MustCompile(`(?i)\bCURRENT_(TIMESTAMP|DATE|TIME)\b|\bstrftime\s*\(|\b(date|time|datetime|julianday|unixepoch)\s*\(\s*'now'`)

type liveCol struct {
	name, typ string
	dflt      sql.NullString
}

// shapeFindings is every breach in the database db, against the Go schema model.
func shapeFindings(db *sql.DB, model []Table) (findings []string, tables, cols int, err error) {
	type liveTable struct {
		sql    string
		strict bool
		cols   []liveCol
	}
	live := map[string]*liveTable{}
	var names []string
	rows, err := db.Query(`SELECT l.name, l.strict, s.sql FROM pragma_table_list l JOIN sqlite_schema s ON s.name = l.name
		WHERE l.schema = 'main' AND l.type = 'table' AND l.name NOT LIKE 'sqlite_%' ORDER BY l.name`)
	if err != nil {
		return nil, 0, 0, err
	}
	for rows.Next() {
		var name, text string
		var strict int
		if err := rows.Scan(&name, &strict, &text); err != nil {
			_ = rows.Close()
			return nil, 0, 0, err
		}
		live[name] = &liveTable{sql: text, strict: strict == 1}
		names = append(names, name)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, 0, err
	}
	// The Go schema makes no trigger and no view, so any one is a breach: a trigger is where a clock
	// read or a hidden write could live, out of sight of the tables' own text.
	others, err := triggersAndViews(db)
	if err != nil {
		return nil, 0, 0, err
	}
	for _, o := range others {
		findings = append(findings, o+": the Go schema makes no triggers or views; remove it")
	}
	for _, name := range names {
		lt := live[name]
		crows, err := db.Query(`SELECT name, type, dflt_value FROM pragma_table_xinfo(?) ORDER BY cid`, name)
		if err != nil {
			return nil, 0, 0, err
		}
		for crows.Next() {
			var c liveCol
			if err := crows.Scan(&c.name, &c.typ, &c.dflt); err != nil {
				_ = crows.Close()
				return nil, 0, 0, err
			}
			lt.cols = append(lt.cols, c)
		}
		if err := crows.Close(); err != nil {
			return nil, 0, 0, err
		}
		tables++
		cols += len(lt.cols)
		add := func(format string, a ...any) { findings = append(findings, name+": "+fmt.Sprintf(format, a...)) }
		if !lt.strict {
			add("not STRICT: the database would take a value of the wrong type")
		}
		for _, c := range lt.cols {
			if strings.HasSuffix(c.name, "_at") {
				if c.typ != "INTEGER" {
					add("%s is a moment (ends _at) but is %s, not INTEGER milliseconds", c.name, c.typ)
				}
				if c.dflt.Valid {
					add("%s is a moment with a DEFAULT (%s): HOPS's clock writes moments, never SQL", c.name, c.dflt.String)
				}
			}
			if c.dflt.Valid && (strings.Contains(c.dflt.String, "'[]'") || strings.Contains(c.dflt.String, "'{}'")) {
				add("%s defaults to %s: a list is rows in its own table, never JSON", c.name, c.dflt.String)
			}
			if c.typ == "TEXT" && choiceNamed.MatchString(c.name) && !hasCheckOn(lt.sql, c.name) {
				add("%s is named like a choice but has no CHECK rule", c.name)
			}
		}
	}
	// The live schema is the one the Go lists make (a nil model: the shape rules only, for canaries).
	if model == nil {
		return findings, tables, cols, nil
	}
	inModel := map[string]bool{}
	for _, t := range model {
		inModel[t.Name] = true
		lt, ok := live[t.Name]
		if !ok {
			findings = append(findings, t.Name+": in the Go schema but not in the database")
			continue
		}
		add := func(format string, a ...any) { findings = append(findings, t.Name+": "+fmt.Sprintf(format, a...)) }
		var want, got []string
		for _, c := range t.Cols {
			want = append(want, c.Name+" "+c.Type())
		}
		for _, c := range lt.cols {
			got = append(got, c.name+" "+c.typ)
		}
		if strings.Join(want, ", ") != strings.Join(got, ", ") {
			add("columns differ from the Go schema: database has (%s), Go has (%s)", strings.Join(got, ", "), strings.Join(want, ", "))
		}
		for _, c := range t.Cols {
			if c.Expr == "" {
				continue
			}
			named := "CONSTRAINT " + quoteName(c.CheckName(t.Name)) + " CHECK (" + c.Expr + ")"
			if !strings.Contains(lt.sql, named) {
				if c.Choices != nil {
					add("%s's CHECK isn't the Go list (%s): rebuild the table (store.Rebuild)", c.Name, strings.Join(c.Choices, ", "))
				} else {
					add("%s's rule %q isn't the one the Go schema makes: rebuild the table", c.Name, c.Rule)
				}
			}
		}
		for _, k := range t.Checks {
			if !strings.Contains(lt.sql, "CONSTRAINT "+quoteName(k.Name(t.Name))+" CHECK ("+k.Expr+")") {
				add("the rule %q isn't the one the Go schema makes: rebuild the table", k.Rule)
			}
		}
	}
	for _, name := range names {
		if !inModel[name] {
			findings = append(findings, name+": in the database but not in the Go schema")
		}
	}
	liveSQL := map[string]string{}
	for n, l := range live {
		liveSQL[n] = l.sql
	}
	more, err := factFindings(db, model, liveSQL)
	if err != nil {
		return nil, 0, 0, err
	}
	return append(findings, more...), tables, cols, nil
}

// factFindings compares each Go table's columns, keys and indexes, as SQLite reads them, with the
// database's; and then the table's whole CREATE text.
func factFindings(db *sql.DB, model []Table, liveSQL map[string]string) ([]string, error) {
	ref, err := sql.Open("sqlite", "file:schema-shape-reference?mode=memory&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("opening the reference database: %w", err)
	}
	defer ref.Close()
	ref.SetMaxOpenConns(1)
	for _, t := range model {
		for _, q := range t.DDL() {
			if _, err := ref.Exec(q); err != nil {
				return nil, fmt.Errorf("making the Go schema's %s in memory: %w", t.Name, err)
			}
		}
	}
	var out []string
	for _, t := range model {
		lsql, ok := liveSQL[t.Name]
		if !ok {
			continue // already reported: not in the database
		}
		want, err := tableFacts(ref, t.Name)
		if err != nil {
			return nil, err
		}
		got, err := tableFacts(db, t.Name)
		if err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, f := range got {
			have[f] = true
		}
		should := map[string]bool{}
		differ := false
		for _, f := range want {
			should[f] = true
			if !have[f] {
				out = append(out, t.Name+": the Go schema has "+f+"; the database doesn't: rebuild the table")
				differ = true
			}
		}
		for _, f := range got {
			if !should[f] {
				out = append(out, t.Name+": the database has "+f+"; the Go schema doesn't: rebuild the table")
				differ = true
			}
		}
		var rsql string
		if err := ref.QueryRow(`SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = ?`, t.Name).Scan(&rsql); err != nil {
			return nil, err
		}
		if !differ && body(rsql) != body(lsql) {
			out = append(out, t.Name+": its CREATE TABLE text isn't the one the Go schema makes (an unnamed rule, or a change "+
				"this guard doesn't list): rebuild the table")
		}
	}
	return out, nil
}

// body is a CREATE TABLE text from its first bracket: a renamed table (a rebuild) keeps its body but
// gets its name in quotes.
func body(createSQL string) string {
	if i := strings.Index(createSQL, "("); i >= 0 {
		return createSQL[i:]
	}
	return createSQL
}

// tableFacts is one table's columns, foreign keys and indexes as lines SQLite's pragmas give.
func tableFacts(db *sql.DB, table string) ([]string, error) {
	var out []string
	q := func(query string, scan func(*sql.Rows) error, args ...any) error {
		rows, err := db.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	err := q(`SELECT name, type, "notnull", dflt_value, pk FROM pragma_table_xinfo(?) ORDER BY cid`, func(r *sql.Rows) error {
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := r.Scan(&name, &typ, &notnull, &dflt, &pk); err != nil {
			return err
		}
		line := "column " + name + " " + typ
		if notnull == 1 {
			line += " NOT NULL"
		}
		if dflt.Valid {
			line += " DEFAULT " + dflt.String
		}
		if pk > 0 {
			line += fmt.Sprintf(" (primary key part %d)", pk)
		}
		out = append(out, line)
		return nil
	}, table)
	if err != nil {
		return nil, fmt.Errorf("reading %s's columns: %w", table, err)
	}
	keys := map[int]*[4]string{}
	var order []int
	err = q(`SELECT id, "table", "from", coalesce("to", ''), on_update, on_delete FROM pragma_foreign_key_list(?) ORDER BY id, seq`,
		func(r *sql.Rows) error {
			var id int
			var parent, from, to, onUpd, onDel string
			if err := r.Scan(&id, &parent, &from, &to, &onUpd, &onDel); err != nil {
				return err
			}
			if k, ok := keys[id]; ok {
				k[0] += ", " + from
				k[2] += ", " + to
				return nil
			}
			keys[id] = &[4]string{from, parent, to, "ON DELETE " + onDel + " ON UPDATE " + onUpd}
			order = append(order, id)
			return nil
		}, table)
	if err != nil {
		return nil, fmt.Errorf("reading %s's foreign keys: %w", table, err)
	}
	for _, id := range order {
		k := keys[id]
		out = append(out, fmt.Sprintf("foreign key (%s) → %s(%s) %s", k[0], k[1], k[2], k[3]))
	}
	type index struct {
		name, origin    string
		unique, partial int
	}
	var ixs []index
	err = q(`SELECT name, origin, "unique", partial FROM pragma_index_list(?)`, func(r *sql.Rows) error {
		var ix index
		if err := r.Scan(&ix.name, &ix.origin, &ix.unique, &ix.partial); err != nil {
			return err
		}
		ixs = append(ixs, ix)
		return nil
	}, table)
	if err != nil {
		return nil, fmt.Errorf("reading %s's indexes: %w", table, err)
	}
	for _, ix := range ixs {
		var cols []string
		err := q(`SELECT coalesce(name, '<expression>') FROM pragma_index_info(?) ORDER BY seqno`, func(r *sql.Rows) error {
			var c string
			if err := r.Scan(&c); err != nil {
				return err
			}
			cols = append(cols, c)
			return nil
		}, ix.name)
		if err != nil {
			return nil, fmt.Errorf("reading %s's index %s: %w", table, ix.name, err)
		}
		line := fmt.Sprintf("index on (%s)", strings.Join(cols, ", "))
		switch ix.origin {
		case "pk":
			line = "primary key " + line
		case "u":
			line = "UNIQUE " + line
		default: // a named CREATE INDEX: its name and whole text
			var text string
			if err := db.QueryRow(`SELECT coalesce(sql, '') FROM sqlite_schema WHERE type = 'index' AND name = ?`, ix.name).Scan(&text); err != nil {
				return nil, fmt.Errorf("reading %s's index %s: %w", table, ix.name, err)
			}
			line = fmt.Sprintf("index %s: %s", ix.name, text)
		}
		out = append(out, line)
	}
	return out, nil
}

// triggersAndViews names every trigger and view in the database ("trigger x", "view y").
func triggersAndViews(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT type, name FROM sqlite_schema WHERE type IN ('trigger', 'view') ORDER BY type, name`)
	if err != nil {
		return nil, fmt.Errorf("reading the database's triggers and views: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var typ, name string
		if err := rows.Scan(&typ, &name); err != nil {
			return nil, err
		}
		out = append(out, typ+" "+name)
	}
	return out, rows.Err()
}

// hasCheckOn: some CHECK in the table's text names the column. The schema writes each column, key
// and rule on its own line, so a rule is read to the end of its line, its note ("-- …") left out: a note
// naming a column is no rule on it.
func hasCheckOn(tableSQL, col string) bool {
	word := regexp.MustCompile(`\b` + regexp.QuoteMeta(col) + `\b`)
	for _, line := range strings.Split(tableSQL, "\n") {
		line = withoutNote(line)
		if i := strings.Index(line, "CHECK ("); i >= 0 && word.MatchString(line[i:]) {
			return true
		}
	}
	return false
}

// withoutNote is a line of SQL up to its "--" comment, if it has one: a "--" inside quotes ('-----BEGIN …',
// a quoted rule name) is part of the SQL.
func withoutNote(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '-' && i+1 < len(line) && line[i+1] == '-':
			return line[:i]
		}
	}
	return line
}

// sourceFindings is every line of Go source (comments aside) that reads the database's clock.
func sourceFindings(files map[string]string) []string {
	var out []string
	for name, text := range files {
		for n, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if clockSQL.MatchString(line) {
				out = append(out, fmt.Sprintf("%s:%d: SQL reads the database's clock; moments come from hopstime.NowMillis", name, n+1))
			}
		}
	}
	return out
}

// plantedDB is a fresh database holding the given statements.
func plantedDB(t *testing.T, stmts ...string) *sql.DB {
	t.Helper()
	db := openTest(t)
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("GUARD BROKEN: a canary's table can't be made (%s): %v", q, err)
		}
	}
	return db
}

// upgradedDB is the database HOPS leaves after upgrading the data a release left: that release's tables, filled as it
// fills itself, with an admin, its dashboards and an old data folder (oldInstall, as the store's upgrade tests make
// it), then the real start-up upgrade (store.Upgrade). An upgrade that fails, or doesn't convert, is an error: nothing
// upgraded is nothing checked.
func upgradedDB(t *testing.T, file, doc string, form OldForm) (*sql.DB, error) {
	t.Helper()
	in := oldInstall(t, file, doc)
	res, err := in.upgrade()
	if err != nil {
		return nil, fmt.Errorf("the upgrade failed: %w", err)
	}
	if !res.Converted || res.Form != string(form) {
		return nil, fmt.Errorf("the upgrade didn't convert the data (found %q, converted %v)", res.Form, res.Converted)
	}
	return in.db, nil
}

// upgradedFindings is every breach in an upgraded database, each naming the release whose data was upgraded.
func upgradedFindings(db *sql.DB, model []Table, release string) (findings []string, tables, cols int, err error) {
	found, tables, cols, err := shapeFindings(db, model)
	for _, f := range found {
		findings = append(findings, "the database upgraded from "+release+"'s data: "+f)
	}
	return findings, tables, cols, err
}

func TestGuardSchemaShape(t *testing.T) {
	// G1: every planted breach is caught, and the clean samples pass, by the same checks the real
	// schema goes through, before the real schema is trusted to them.
	look := Table{Name: "canary", Cols: []Col{col("id", "INTEGER PRIMARY KEY"), choice("look", "TEXT", []string{"a", "b", "c"})}}
	keyed := Table{Name: "canary", Cols: []Col{col("id", "INTEGER PRIMARY KEY"),
		col("parent", "INTEGER NOT NULL REFERENCES canary(id) ON DELETE CASCADE"), col("note", "TEXT DEFAULT 'x'")},
		Keys: []string{"UNIQUE (parent, note)"}, Indexes: []string{"CREATE INDEX canary_by_note ON canary(note)"}}
	keyedAs := func(parent, note, keys string, index bool) []string {
		q := []string{"CREATE TABLE canary (\n  id INTEGER PRIMARY KEY,\n  parent " + parent + ",\n  note " + note + keys + "\n) STRICT"}
		if index {
			q = append(q, "CREATE INDEX canary_by_note ON canary(note)")
		}
		return q
	}
	const okParent, okNote, okKeys = "INTEGER NOT NULL REFERENCES canary(id) ON DELETE CASCADE", "TEXT DEFAULT 'x'", ",\n  UNIQUE (parent, note)"
	lookOld := Table{Name: "canary", Cols: []Col{col("id", "INTEGER PRIMARY KEY"), choice("look", "TEXT", []string{"a", "b"})}}
	mustFlag := []struct {
		why   string
		stmts []string
		model []Table
		want  string
	}{
		{"a table that isn't STRICT", []string{`CREATE TABLE canary (id INTEGER)`}, nil, "not STRICT"},
		{"a moment as text", []string{`CREATE TABLE canary (made_at TEXT) STRICT`}, nil, "not INTEGER"},
		{"a moment with a SQL default", []string{`CREATE TABLE canary (made_at INTEGER DEFAULT 0) STRICT`}, nil, "with a DEFAULT"},
		{"a choice-named column with no CHECK", []string{`CREATE TABLE canary (state TEXT) STRICT`}, nil, "no CHECK"},
		{"a choice-named column whose CHECK is on another column",
			[]string{"CREATE TABLE canary (\n  open_mode TEXT,\n  n INTEGER CHECK (n > 0)\n) STRICT"}, nil, "no CHECK"},
		{"a choice-named column named only in another rule's note",
			[]string{"CREATE TABLE canary (\n  open_mode TEXT,\n  n INTEGER CHECK (n > 0) -- not open_mode's rule\n) STRICT"}, nil, "no CHECK"},
		{"a choice column named …_at, as text", []string{"CREATE TABLE note_tiles (\n  pin_at TEXT CHECK (pin_at IN ('left'))\n) STRICT"}, nil, "not INTEGER"},
		{"the pin's place with no CHECK", []string{`CREATE TABLE note_tiles (pin_place TEXT) STRICT`}, nil, "no CHECK"},
		{"a JSON list default", []string{`CREATE TABLE canary (tags TEXT DEFAULT '[]') STRICT`}, nil, "never JSON"},
		{"a JSON object default", []string{`CREATE TABLE canary (extra TEXT DEFAULT '{}') STRICT`}, nil, "never JSON"},
		{"a Go choice column made without its CHECK", []string{`CREATE TABLE canary (id INTEGER PRIMARY KEY, look TEXT) STRICT`},
			[]Table{look}, "isn't the Go list"},
		{"a list changed in Go with no rebuild", lookOld.DDL(), []Table{look}, "isn't the Go list"},
		{"a table the Go schema has and the database doesn't", nil, []Table{look}, "not in the database"},
		{"a column the Go schema doesn't have", []string{`CREATE TABLE canary (id INTEGER PRIMARY KEY, look TEXT CHECK (look IN ('a')), more TEXT) STRICT`},
			[]Table{look}, "columns differ"},
		{"a table the Go schema doesn't have", []string{`CREATE TABLE stray (id INTEGER) STRICT`}, []Table{}, "not in the Go schema"},
		{"a NOT NULL left out", keyedAs("INTEGER REFERENCES canary(id) ON DELETE CASCADE", okNote, okKeys, true), []Table{keyed}, "NOT NULL"},
		{"another DEFAULT", keyedAs(okParent, "TEXT DEFAULT 'y'", okKeys, true), []Table{keyed}, "DEFAULT 'x'"},
		{"a key's ON DELETE changed", keyedAs("INTEGER NOT NULL REFERENCES canary(id) ON DELETE RESTRICT", okNote, okKeys, true),
			[]Table{keyed}, "ON DELETE CASCADE"},
		{"a foreign key left out", keyedAs("INTEGER NOT NULL", okNote, okKeys, true), []Table{keyed}, "foreign key (parent)"},
		{"a UNIQUE rule left out", keyedAs(okParent, okNote, "", true), []Table{keyed}, "UNIQUE index on (parent, note)"},
		{"a named index left out", keyedAs(okParent, okNote, okKeys, false), []Table{keyed}, "canary_by_note"},
		{"an index the Go schema doesn't have", append(keyedAs(okParent, okNote, okKeys, true), "CREATE INDEX canary_extra ON canary(parent)"),
			[]Table{keyed}, "canary_extra"},
		{"an unnamed rule added", keyedAs(okParent, okNote+" CHECK (note <> '')", okKeys, true), []Table{keyed}, "CREATE TABLE text"},
		{"a trigger (where a clock read or a hidden write could live)", append(keyedAs(okParent, okNote, okKeys, true),
			"CREATE TRIGGER canary_stamp AFTER INSERT ON canary BEGIN UPDATE canary SET note = 'y' WHERE id = new.id; END"),
			nil, "trigger canary_stamp"},
		{"a view", append(keyedAs(okParent, okNote, okKeys, true), "CREATE VIEW canary_view AS SELECT id FROM canary"),
			nil, "view canary_view"},
	}
	for _, c := range mustFlag {
		got, _, _, err := shapeFindings(plantedDB(t, c.stmts...), c.model)
		if err != nil {
			t.Fatalf("GUARD BROKEN: canary %q couldn't be checked: %v", c.why, err)
		}
		if !strings.Contains(strings.Join(got, "\n"), c.want) {
			t.Fatalf("GUARD BROKEN: the planted breach %q wasn't caught (found %v)", c.why, got)
		}
	}
	mustPass := []struct {
		why   string
		stmts []string
		model []Table
	}{
		{"a table the Go schema makes", look.DDL(), []Table{look}},
		{"a table with keys and an index, as the Go schema makes it", keyed.DDL(), []Table{keyed}},
		{"the same table after a rebuild (made under a working name, then renamed)",
			append([]string{keyed.create("rebuild_canary"), "ALTER TABLE rebuild_canary RENAME TO canary"}, keyed.Indexes...), []Table{keyed}},
		{"a rule with a note, and a quoted rule holding dashes",
			[]string{"CREATE TABLE canary ( -- the table's note\n  open_mode TEXT CHECK (open_mode IN ('a')), -- its note\n" +
				"  pem TEXT CHECK (pem GLOB '-----BEGIN*'),\n  pin_place TEXT CONSTRAINT \"x--y\" CHECK (pin_place IN ('left'))\n) STRICT"},
			nil},
		{"a moment, a pin place and a notice kind done right",
			[]string{"CREATE TABLE note_tiles (\n  pin_place TEXT CHECK (pin_place IN ('left'))\n) STRICT",
				"CREATE TABLE notices (\n  kind TEXT NOT NULL CHECK (kind GLOB '[a-z]*'),\n  raised_at INTEGER NOT NULL,\n  title TEXT CHECK (length(title) > 0)\n) STRICT"},
			nil},
	}
	for _, c := range mustPass {
		got, _, _, err := shapeFindings(plantedDB(t, c.stmts...), c.model)
		if err != nil || len(got) != 0 {
			t.Fatalf("GUARD BROKEN: the clean sample %q was flagged: %v %v", c.why, got, err)
		}
	}
	for _, planted := range []string{"q := `UPDATE t SET at = CURRENT_TIMESTAMP`", "q := `SELECT strftime('%s', 'now')`",
		"q := `SELECT datetime('now')`", "q := `SELECT unixepoch( 'now')`"} {
		if len(sourceFindings(map[string]string{"canary.go": planted})) != 1 {
			t.Fatalf("GUARD BROKEN: the planted clock read %q wasn't caught", planted)
		}
	}
	if got := sourceFindings(map[string]string{"canary.go": "// never CURRENT_TIMESTAMP or datetime('now')\nx := hopstime.NowMillis()"}); len(got) != 0 {
		t.Fatalf("GUARD BROKEN: a comment naming the clock was flagged: %v", got)
	}
	// The widened check: a table another part of HOPS makes beside the Go schema's (as the one-time copy of outside
	// pictures makes its table of tries) is caught against the whole Go schema, as an extra table, never read as "couldn't check".
	full, err := Schema()
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the Go schema can't be built: %v", err)
	}
	extra := openTest(t)
	if err := Create(context.Background(), extra); err != nil {
		t.Fatalf("GUARD BROKEN: the canary's database can't be made: %v", err)
	}
	if _, err := extra.Exec(`CREATE TABLE ` + OutsideTriesTable + ` (attempt INTEGER PRIMARY KEY, tried_at INTEGER NOT NULL) STRICT`); err != nil {
		t.Fatalf("GUARD BROKEN: the canary's table can't be made: %v", err)
	}
	if got, _, _, err := shapeFindings(extra, full); err != nil || !strings.Contains(strings.Join(got, "\n"), OutsideTriesTable+": in the database but not in the Go schema") {
		t.Fatalf("GUARD BROKEN: a table made beside the Go schema's wasn't caught: %v %v", got, err)
	}
	// The upgrade's side: a database upgraded from a release's data, with a table the Go schema doesn't have and one of
	// its own tables missing a named index, is caught, each finding naming the release.
	last := upgradeReleases[len(upgradeReleases)-1]
	up, err := upgradedDB(t, last.file, last.doc, last.form)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the canary's data from %s can't be upgraded: %v", last.file, err)
	}
	var dropped string
	if err := up.QueryRow(`SELECT name FROM sqlite_schema WHERE type = 'index' AND sql IS NOT NULL ORDER BY name LIMIT 1`).Scan(&dropped); err != nil {
		t.Fatalf("GUARD BROKEN: the upgraded canary database has no named index to drop: %v", err)
	}
	if _, err := up.Exec(`CREATE TABLE canary_left (id INTEGER)`); err != nil {
		t.Fatalf("GUARD BROKEN: the canary's table can't be made: %v", err)
	}
	if _, err := up.Exec(`DROP INDEX "` + dropped + `"`); err != nil {
		t.Fatalf("GUARD BROKEN: the canary's index can't be dropped: %v", err)
	}
	upRelease := strings.TrimPrefix(last.file, "v")
	got, _, _, err := upgradedFindings(up, full, upRelease)
	if err != nil {
		t.Fatalf("GUARD BROKEN: the upgraded canary database couldn't be checked: %v", err)
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{"the database upgraded from " + upRelease + "'s data: canary_left: in the database but not in the Go schema",
		"the database upgraded from " + upRelease + "'s data: canary_left: not STRICT", "the Go schema has index " + dropped + ":"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("GUARD BROKEN: the planted breach %q in an upgraded database wasn't caught (found %v)", want, got)
		}
	}
	t.Log("GUARD-CANARY ok")

	// The real schema, on the database a real fresh start makes.
	model, err := Schema()
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the Go schema can't be built: %v", err)
	}
	dir := t.TempDir()
	db, err := sqlitefile.Open(LiveDBPath(dir))
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: a new hops.db can't be opened as HOPS opens it: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := FreshInstall(context.Background(), db, dir, "3.2.0", hopstime.NowMillis()); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: a new install can't be made in an empty data folder: %v", err)
	}
	found, tables, cols, err := shapeFindings(db, model)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the database's schema can't be read: %v", err)
	}
	if tables == 0 || len(model) == 0 {
		t.Fatalf("GUARD COULDN'T CHECK: read %d tables, the Go schema has %d: nothing read is nothing checked", tables, len(model))
	}
	// And on the database HOPS leaves after upgrading the data each release left (2.2.1, 3.0.1 and 3.1.0; the owner,
	// 2026-12-17: "Yes, add upgrades").
	var upgraded []string
	upTables, upCols := 0, 0
	for _, r := range upgradeReleases {
		release := strings.TrimPrefix(r.file, "v")
		udb, err := upgradedDB(t, r.file, r.doc, r.form)
		if err != nil {
			t.Fatalf("GUARD COULDN'T CHECK: HOPS %s's data can't be upgraded: %v", release, err)
		}
		f, n, c, err := upgradedFindings(udb, model, release)
		if err != nil {
			t.Fatalf("GUARD COULDN'T CHECK: the database upgraded from %s's data can't be read: %v", release, err)
		}
		if n == 0 {
			t.Fatalf("GUARD COULDN'T CHECK: the database upgraded from %s's data has no tables: nothing read is nothing checked", release)
		}
		found = append(found, f...)
		upTables += n
		upCols += c
		upgraded = append(upgraded, release)
	}
	sources := map[string]string{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the package's files can't be listed: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			b, err := os.ReadFile(filepath.Clean(e.Name()))
			if err != nil {
				t.Fatalf("GUARD COULDN'T CHECK: %s can't be read: %v", e.Name(), err)
			}
			sources[e.Name()] = string(b)
		}
	}
	if len(sources) == 0 {
		t.Fatal("GUARD COULDN'T CHECK: no Go files found in internal/store")
	}
	found = append(found, sourceFindings(sources)...)
	for _, f := range found {
		t.Errorf("schema-shape: %s", f)
	}
	rules := 0
	for _, tb := range model {
		rules += len(tb.Checks)
		for _, c := range tb.Cols {
			if c.Expr != "" {
				rules++
			}
		}
	}
	facts := 0
	for _, tb := range model {
		f, err := tableFacts(db, tb.Name)
		if err != nil {
			t.Fatalf("GUARD COULDN'T CHECK: %v", err)
		}
		facts += len(f)
	}
	others, err := triggersAndViews(db)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: %v", err)
	}
	t.Logf("GUARD-COVERAGE %d tables, %d columns, %d named rules, %d column/key/index facts and each table's text "+
		"of the database a real fresh start makes (every table in it), against the Go schema; and every table of the %d "+
		"databases a real upgrade leaves from the data of HOPS %s (%d tables, %d columns, each against the Go schema "+
		"the same way); %d triggers or views in the new install's (none allowed); %d Go files in internal/store",
		tables, cols, rules, facts, len(upgraded), strings.Join(upgraded, ", "), upTables, upCols, len(others), len(sources))
}
