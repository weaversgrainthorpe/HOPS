package api

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// oldInstallFor is dir's hops.db as the HOPS that stored doc left it after its first start: that release's tables
// word for word and what it seeds by itself (the store's fixtures, testdata/oldtables), the admin it made (admin,
// with the password "admin" to change at the first sign-in), and doc as its dashboards. A HOPS 2 document is in
// 2.2.1's tables, a 3.0/3.1 one in 3.1.0's; one in this HOPS's layout is no release's (upgradedFrom puts it on the
// tables itself: currentLayoutInstall). Its settings rows are left out, so the upgraded install runs on HOPS's defaults and a test
// sets only the ones it is about (testLiveSettings): carrying an older release's settings over (3.1's three backup
// settings moved to Number of backups kept, and the first clean-up's wait after that move) is the store's upgrade,
// tested there (TestOldTablesOfEachReleaseConvert) and in TestBackupsTablesFirstCleanUpWaitsADayOnlyAfterTheMove.
func oldInstallFor(t *testing.T, dir, doc string) *sql.DB {
	t.Helper()
	var parsed configdoc.Obj
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("test set-up: the document isn't JSON: %v", err)
	}
	release := "v2.2.1"
	if configdoc.IsV3(parsed) {
		release = "v3.1.0"
		if v, ok := configdoc.LayoutVersionOf(parsed); !ok || v != configdoc.UpgradesFromLayoutVersion {
			t.Fatalf("test set-up: no release stored a document at layout %v", parsed[configdoc.LayoutVersionKey])
		}
	}
	return oldInstallOf(t, dir, doc, release)
}

// oldInstallOf is oldInstallFor on the tables of the given release (v2.2.1, v3.0.1 or v3.1.0).
func oldInstallOf(t *testing.T, dir, doc, release string) *sql.DB {
	t.Helper()
	db, err := sqlitefile.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, name := range []string{release + ".sql", release + "-seeds.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "store", "testdata", "oldtables", name))
		if err != nil {
			t.Fatal(err)
		}
		runOldFixture(t, db, noSettingsRows.ReplaceAllString(string(b), ""))
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, must_change_password) VALUES (?, ?, 1)`,
		auth.FreshAdminName, auth.FreshAdminHash); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, doc); err != nil {
		t.Fatal(err)
	}
	return db
}

// noSettingsRows matches a seeds file's settings rows (each one statement on its own line).
var noSettingsRows = regexp.MustCompile(`(?m)^INSERT INTO app_settings .*;\n`)

var oldAddColumn = regexp.MustCompile(`(?s)^ALTER TABLE (\w+) ADD COLUMN (\w+) `)

// runOldFixture runs a fixture's statements as the store's tests do: an ALTER TABLE … ADD COLUMN only when the column
// is missing, as each release's addColumnIfMissing does.
func runOldFixture(t *testing.T, db *sql.DB, script string) {
	t.Helper()
	for _, stmt := range strings.Split(script, ";\n") {
		var lines []string
		for _, l := range strings.Split(stmt, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "--") {
				lines = append(lines, l)
			}
		}
		s := strings.TrimSpace(strings.Join(lines, "\n"))
		if s == "" {
			continue
		}
		if m := oldAddColumn.FindStringSubmatch(s); m != nil {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, m[1], m[2]).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				continue
			}
		}
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}
