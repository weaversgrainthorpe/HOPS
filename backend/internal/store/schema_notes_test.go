package store

import (
	"context"
	"strings"
	"testing"
)

// The schema's notes (owner, 2026-12-15, after the two outside reviews of the DDL): each deliberate choice the
// reviews asked about carries a one-line SQL comment beside it, inside the CREATE TABLE text, so whoever reads the
// database's own schema sees why, not only the Go source's comments.

// wantNotes is each choice the two reviews settled as deliberate or handled, by "table.column" (or "table" for a
// note on the whole table), with words its note must hold. Typed out here, not read from the code, so a note dropped
// or moved fails.
var wantNotes = map[string]string{
	"tabs.name":                               `shown as "Untitled"`,
	"items.name":                              `shown as "Untitled"`,
	"items.kind":                              "written in the same save",
	"items.parent_folder_id":                  "Check database",
	"icons.category_id":                       "RESTRICT both ways",
	"icons.builtin_key":                       "never a web address",
	"icon_categories.icon_id":                 "RESTRICT both ways",
	"icon_categories":                         "one definition for all 3 category lists",
	"background_categories":                   "one definition for all 3 category lists",
	"discovery_categories":                    "one definition for all 3 category lists",
	"icon_categories.builtin_key":             "a key from HOPS's own list",
	"background_categories.builtin_key":       "a key from HOPS's own list",
	"discovery_categories.builtin_key":        "a key from HOPS's own list",
	"backup_picture_names.picture_sha256":     "lists as missing",
	"scan_left_out.reason":                    "empty-safe test",
	"tabs.icon_id":                            "no index on purpose",
	"items.icon_id":                           "no index on purpose",
	"background_categories.icon_id":           "no index on purpose",
	"scan_results.edit_icon_id":               "no index on purpose",
	"background_choices.picture_id":           "no index on purpose",
	"slideshow_pictures.picture_id":           "no index on purpose",
	"script_tiles.helper_id":                  "no index on purpose",
	"scan_results.detector_id":                "no index on purpose",
	"dashboards.path":                         `"/" is HOPS's own home`,
	"dashboards.status_checks_enabled":        "never on against the global setting",
	"trusted_proxies.cidr":                    "the setting checks each range",
	"upgrade_changes.old_value":               "written by HOPS only",
	"upgrade_changes.new_value":               "written by HOPS only",
	"background_choices.overlay_opacity":      "on a colour background too",
	"background_choices.kind":                 "refuses a slideshow with none",
	"link_tiles.check_timeout_seconds":        "1 to 120 seconds",
	"scan_results.edit_check_timeout_seconds": "1 to 120 seconds",
	"link_tile_up_codes.from_code":            "typed codes run 100 to 599",
	"scan_result_up_codes.from_code":          "typed codes run 100 to 599",
	"tile_status.http_code":                   "a code a server sent",
	"scan_results.http_code":                  "a code a server sent",
	"scan_left_out.http_code":                 "a code a server sent",
	"scan_file_entries.http_code":             "a code a server sent",
	"scan_results.id":                         "never reused",
	"scan_file_entries.reason":                "a copy keeps its group's values",
	"scan_file_entries.file_group":            "test-build",
	"removed_picture_uses.dashboard_id":       "hints for Locate",
	"removed_picture_uses.row_id":             "a hint for Locate",
	"detectors.enabled":                       "thin row",
	// Layout review #16 (Task 5.A3b): the page a found tile opens, and the pages asked for only to recognise the app.
	"detectors.url_path":  "the page a found tile opens",
	"detector_rules.kind": "only to recognise the app",
	// Layout review #11 (Task 5.A3b): a built-in's colour is the library icon's, never one use's.
	"icons.colour": "the library icon's own",
}

// notesOf is every note in the Go schema, by "table.column" or "table".
func notesOf(t *testing.T) map[string]string {
	t.Helper()
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tb := range tables {
		if tb.Note != "" {
			out[tb.Name] = tb.Note
		}
		for _, c := range tb.Cols {
			if c.Note != "" {
				out[tb.Name+"."+c.Name] = c.Note
			}
		}
	}
	return out
}

func TestEachDeliberateChoiceHasItsNote(t *testing.T) {
	notes := notesOf(t)
	for where, words := range wantNotes {
		if !strings.Contains(notes[where], words) {
			t.Errorf("%s: note %q, want one holding %q", where, notes[where], words)
		}
	}
	// A note is one short line of plain words: a line break would end the comment and run the rest as SQL, and the
	// schema-shape guard reads a rule to the end of its line.
	for where, n := range notes {
		if strings.ContainsAny(n, "\r\n") || strings.Contains(n, "CHECK") || len(n) > 120 {
			t.Errorf("%s: note %q isn't one short line (no line break, no CHECK, at most 120 characters)", where, n)
		}
	}
}

// sqlLineOf is the line of a CREATE TABLE text that makes the column (or, for "", the table's first line).
func sqlLineOf(createSQL, column string) string {
	lines := strings.Split(createSQL, "\n")
	if column == "" {
		return lines[0]
	}
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), column+" ") {
			return l
		}
	}
	return ""
}

// SQLite keeps the CREATE TABLE text as it was written, so each note is in the database's own schema, on the line of
// its column, on a fresh database and after a rebuild (how a later release changes a rule).
func TestNotesAreKeptInTheDatabasesOwnSchema(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string) int {
		n := 0
		for where, note := range notesOf(t) {
			table, column, _ := strings.Cut(where, ".")
			var text string
			if err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&text); err != nil {
				t.Fatalf("%s: reading %s's schema: %v", when, table, err)
			}
			if line := sqlLineOf(text, column); !strings.HasSuffix(line, " -- "+note) {
				t.Errorf("%s: %s's line in the database's schema is %q, want it to end with the note %q", when, where, line, note)
			}
			n++
		}
		return n
	}
	if n := check("fresh"); n < len(wantNotes) {
		t.Fatalf("read %d notes, want at least %d", n, len(wantNotes))
	}
	for _, tb := range tables {
		if tb.Name == "items" || tb.Name == "icon_categories" {
			if err := Rebuild(ctx, db, tb); err != nil {
				t.Fatalf("rebuilding %s: %v", tb.Name, err)
			}
		}
	}
	check("after a rebuild")
	// The notes are comments: every rule still holds (the whole schema's checks run on this database elsewhere).
	if _, err := db.ExecContext(ctx, `INSERT INTO trusted_proxies VALUES ('x')`); err == nil ||
		!strings.Contains(err.Error(), "trusted_proxies.cidr: 3 to 49 characters") {
		t.Errorf("a noted column's rule: got %v, want its refusal", err)
	}
}

// Every moment column (a name ending _at) says its unit in the layout (layout review #9, Task 5.A3b): HOPS writes each
// as milliseconds since 1970-01-01 UTC (hopstime.NowMillis, UnixMilli), and reads each with time.UnixMilli. No range
// rule: a Pi Zero can start with its clock in 1970, and a refused write would be worse than an odd time.
func TestEveryMomentColumnSaysItsUnit(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, tb := range tables {
		for _, c := range tb.Cols {
			if !strings.HasSuffix(c.Name, "_at") {
				continue
			}
			n++
			if !strings.Contains(c.Note, "milliseconds since 1970-01-01 UTC") {
				t.Errorf("%s.%s: note %q, want it to say milliseconds since 1970-01-01 UTC", tb.Name, c.Name, c.Note)
			}
		}
	}
	// 32 moment columns in the layout reviewed (design schema 67b51964); a count of 0 would pass over nothing.
	if n != 32 {
		t.Errorf("read %d moment columns, want 32", n)
	}
}
