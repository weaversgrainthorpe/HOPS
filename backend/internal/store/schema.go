package store

import (
	"strconv"
	"strings"
)

// A Table is one CREATE TABLE of design §2, as Go values: its columns, the rules that join columns,
// its keys and its indexes. Every table is STRICT (the database refuses a value of the wrong type).
type Table struct {
	Name    string
	Note    string // a deliberate choice the whole table makes, as a comment on its first line (noted)
	Cols    []Col
	Checks  []Check  // rules over more than one column
	Keys    []string // table keys: PRIMARY KEY (…), UNIQUE (…), FOREIGN KEY (…) REFERENCES …
	Indexes []string // whole CREATE INDEX statements
	Seed    []string // statements run once, after the table is made (the settings row)
}

// A Col is one column. Decl is its type and plain constraints ("TEXT NOT NULL", "INTEGER
// REFERENCES icons(id) ON DELETE RESTRICT"); its rule, if it has one, is a named CHECK.
type Col struct {
	Name    string
	Decl    string
	Choices []string // a choice column: the list its CHECK is built from
	Rule    string   // the rule in words, for the CHECK's name: "<table>.<column>: <rule>"
	Expr    string   // the rule as SQL
	Note    string   // a deliberate choice, as a comment beside the column (noted)
	kind    ruleKind
	lo, hi  float64
}

// A Check is a rule over more than one column, named "<table>: <rule>".
type Check struct{ Rule, Expr string }

// The kinds of column rule, so tests can make a bad value for each without one written by hand.
type ruleKind int

const (
	ruleNone ruleKind = iota
	ruleChoice
	ruleYesNo
	ruleColour
	ruleRange
	ruleAtLeast
	ruleLength
	ruleNotEmpty
	ruleNotBlank
	ruleOneRow
	ruleCustom
)

// CheckName is the CHECK's name, which SQLite puts in its refusal ("CHECK constraint failed:
// items.size: one of small, …"), so a refused value says which column and which rule (R2).
func (c Col) CheckName(table string) string { return table + "." + c.Name + ": " + c.Rule }

// Name is the CHECK's name: "<table>: <rule>".
func (k Check) Name(table string) string { return table + ": " + k.Rule }

// DDL is the table's CREATE TABLE and CREATE INDEX statements.
func (t Table) DDL() []string { return append([]string{t.create(t.Name)}, t.Indexes...) }

// create is the CREATE TABLE text under the given name (a table changed later is made under a
// working name first, then renamed); the rules keep the table's own name.
//
// A note is written after its line's comma, as an SQL comment ("-- …"), which SQLite keeps in the schema as written,
// so the database's own text says why (owner, 2026-12-15). A comment is no rule: it changes nothing SQLite checks.
func (t Table) create(as string) string {
	var lines, notes []string
	for _, c := range t.Cols {
		l := c.Name + " " + c.Decl
		if c.Expr != "" {
			l += " CONSTRAINT " + quoteName(c.CheckName(t.Name)) + " CHECK (" + c.Expr + ")"
		}
		lines = append(lines, l)
		notes = append(notes, c.Note)
	}
	for _, k := range t.Keys {
		lines = append(lines, k)
		notes = append(notes, "")
	}
	for _, k := range t.Checks {
		lines = append(lines, "CONSTRAINT "+quoteName(k.Name(t.Name))+" CHECK ("+k.Expr+")")
		notes = append(notes, "")
	}
	var b strings.Builder
	b.WriteString("CREATE TABLE " + as + " (" + comment(t.Note))
	for i, l := range lines {
		b.WriteString("\n  " + l)
		if i < len(lines)-1 {
			b.WriteString(",")
		}
		b.WriteString(comment(notes[i]))
	}
	b.WriteString("\n) STRICT")
	return b.String()
}

// comment is a note as an SQL comment to the end of its line, or nothing. A line break would end the comment and run
// the rest as SQL, so it is made a space (the notes test refuses one anyway).
func comment(note string) string {
	if note == "" {
		return ""
	}
	return " -- " + strings.NewReplacer("\r", " ", "\n", " ").Replace(note)
}

// noted is c with its note.
func noted(c Col, note string) Col {
	c.Note = note
	return c
}

func quoteName(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// sqlList is a list value as SQL text: 'a', 'b'.
func sqlList(list []string) string {
	q := make([]string, len(list))
	for i, v := range list {
		q[i] = "'" + strings.ReplaceAll(v, "'", "''") + "'"
	}
	return strings.Join(q, ", ")
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// The column makers. Each builds the column's rule from Go values, so a list or limit is written
// once.

func col(name, decl string) Col { return Col{Name: name, Decl: decl} }

func choice(name, decl string, list []string) Col {
	return Col{Name: name, Decl: decl, Choices: list, kind: ruleChoice,
		Rule: "one of " + strings.Join(list, ", "), Expr: name + " IN (" + sqlList(list) + ")"}
}

func yesNo(name, decl string) Col {
	return Col{Name: name, Decl: decl, kind: ruleYesNo, Rule: "0 or 1", Expr: name + " IN (0, 1)"}
}

// colour is #rgb or #rrggbb, lower case (design §2.0).
func colour(name string) Col {
	return Col{Name: name, Decl: "TEXT", kind: ruleColour, Rule: "a colour, #rgb or #rrggbb in lower case",
		Expr: name + " GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR " + name + " GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'"}
}

func between(name, decl string, lo, hi float64) Col {
	return Col{Name: name, Decl: decl, kind: ruleRange, lo: lo, hi: hi,
		Rule: "from " + num(lo) + " to " + num(hi), Expr: name + " BETWEEN " + num(lo) + " AND " + num(hi)}
}

func opacity(name string) Col { return between(name, "REAL", 0, 1) }

func atLeast(name, decl string, lo float64) Col {
	return Col{Name: name, Decl: decl, kind: ruleAtLeast, lo: lo, Rule: "at least " + num(lo), Expr: name + " >= " + num(lo)}
}

func length(name, decl string, lo, hi int) Col {
	return Col{Name: name, Decl: decl, kind: ruleLength, lo: float64(lo), hi: float64(hi),
		Rule: strconv.Itoa(lo) + " to " + strconv.Itoa(hi) + " characters",
		Expr: "length(" + name + ") BETWEEN " + strconv.Itoa(lo) + " AND " + strconv.Itoa(hi)}
}

// notEmpty and notBlank follow one rule (schema review #5d): a value HOPS reads from elsewhere (a machine's name, an
// address, a server's text) is kept as sent, only never empty; a name the admin types must not be blank either.
func notEmpty(name, decl string) Col {
	return Col{Name: name, Decl: decl, kind: ruleNotEmpty, Rule: "not empty", Expr: "length(" + name + ") > 0"}
}

func notBlank(name, decl string) Col {
	return Col{Name: name, Decl: decl, kind: ruleNotBlank, Rule: "not blank", Expr: "length(trim(" + name + ")) > 0"}
}

// oneRow is the id of a table that holds one row only.
func oneRow() Col {
	return Col{Name: "id", Decl: "INTEGER PRIMARY KEY", kind: ruleOneRow, Rule: "one row only, id 1", Expr: "id = 1"}
}

// momentNote is the unit of every moment column, a name ending _at (layout review #9): HOPS writes each with
// hopstime.NowMillis or UnixMilli and reads it with time.UnixMilli. No range rule: a Pi Zero can start with its clock
// in 1970, and a refused write would be worse than an odd time.
const momentNote = "milliseconds since 1970-01-01 UTC"

// moment is a moment column, with its unit as its note.
func moment(name, decl string) Col { return noted(col(name, decl), momentNote) }

func custom(name, decl, rule, expr string) Col {
	return Col{Name: name, Decl: decl, kind: ruleCustom, Rule: rule, Expr: expr}
}

// always is a per-kind table's kind column: always its own kind, so its key into items is (id, kind).
func always(kind string) Col {
	c := choice("kind", "TEXT NOT NULL DEFAULT '"+kind+"'", []string{kind})
	return c
}
