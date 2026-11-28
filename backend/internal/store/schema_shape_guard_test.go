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
)

// The schema-shape guard (the data rework's fundamentals 4–6, design §2.0 and §7; scripts/check-tenets.sh
// runs it, scripts/lib/tenet_guards.py reads the GUARD-* lines). On a fresh database made by Create:
//   - every table is STRICT (the database refuses a value of the wrong type);
//   - every column ending _at is a moment: INTEGER, with no DEFAULT (HOPS's clock writes it, never SQL);
//   - every choice column has its CHECK: each column the Go schema builds from a list carries exactly
//     that list, and a TEXT column named like a choice (kind, state, reason, …_mode …) has a CHECK;
//   - no column defaults to '[]' or '{}' (a list is rows in its own table, never JSON);
//   - the live schema is the one the Go lists make: the same tables, columns, types and named rules
//     (so a list changed without a table rebuild fails, design §8 risk 3).
// And no Go file of this package writes SQL that reads the database's clock (strftime, date('now'),
// datetime('now'), julianday('now'), unixepoch('now'), CURRENT_TIMESTAMP/DATE/TIME).
//
// Phase 1.1 covers this package only; phase 3.12 widens it to the whole database.

// choiceNamed is a TEXT column whose name says it holds one of a fixed set of values.
var choiceNamed = regexp.MustCompile(`^(kind|state|reason|outcome|event|source|fit|transition|shape|size|pin|tape|tail|fold|` +
	`animations|intensity|confidence|choice|stopped|grp)$|_(choice|kind|mode|size|state|level|style|protocol|position|` +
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
	return findings, tables, cols, nil
}

// hasCheckOn: some CHECK in the table's text names the column. The schema writes each column, key
// and rule on its own line, so a rule is read to the end of its line.
func hasCheckOn(tableSQL, col string) bool {
	word := regexp.MustCompile(`\b` + regexp.QuoteMeta(col) + `\b`)
	for _, line := range strings.Split(tableSQL, "\n") {
		if i := strings.Index(line, "CHECK ("); i >= 0 && word.MatchString(line[i:]) {
			return true
		}
	}
	return false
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

func TestGuardSchemaShape(t *testing.T) {
	// G1: every planted breach is caught, and the clean samples pass, by the same checks the real
	// schema goes through, before the real schema is trusted to them.
	look := Table{Name: "canary", Cols: []Col{col("id", "INTEGER PRIMARY KEY"), choice("look", "TEXT", []string{"a", "b", "c"})}}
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
	t.Log("GUARD-CANARY ok")

	// The real schema, on a fresh database.
	model, err := Schema()
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the Go schema can't be built: %v", err)
	}
	db := openTest(t)
	if err := Create(context.Background(), db); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the schema can't be made on a fresh database: %v", err)
	}
	found, tables, cols, err := shapeFindings(db, model)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the database's schema can't be read: %v", err)
	}
	if tables == 0 || tables != len(model) {
		t.Fatalf("GUARD COULDN'T CHECK: read %d tables, the Go schema has %d", tables, len(model))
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
	t.Logf("GUARD-COVERAGE %d tables, %d columns, %d named rules on a fresh database; %d Go files in internal/store",
		tables, cols, rules, len(sources))
}
