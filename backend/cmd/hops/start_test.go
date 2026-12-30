package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// HOPS's start (start.go), in every build.

const startNow = int64(1_800_000_000_000)

// noFetch: a test never touches the network; an outside picture is "couldn't reach it".
func noFetch(context.Context, string, io.Writer) error { return io.ErrUnexpectedEOF }

// runStart runs the start in dir for running, its database closed at the test's end.
func runStart(t *testing.T, dir, running string) started {
	t.Helper()
	st, err := startIn(context.Background(), dir, running, startNow, noFetch)
	if err != nil {
		t.Fatal(err)
	}
	if st.Store != nil {
		t.Cleanup(func() { _ = st.Store.Close() })
	}
	return st
}

// safetyBackups are the backups before an upgrade in dir.
func safetyBackups(t *testing.T, dir string) []string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(dir, "backups", "*pre-upgrade-to-*.db.gz"))
	return found
}

func formOf(t *testing.T, path string) string {
	t.Helper()
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f, err := store.FindForm(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func fixtureDoc(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "configdoc", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// dashboardNames are db's dashboards' names, in order.
func dashboardNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	index, err := store.Index(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range index {
		out = append(out, d.Name)
	}
	return out
}

// dashboardsInFile: dir's hops.db holds the new form's dashboards table (a fresh install was made in it).
func dashboardsInFile(t *testing.T, dir string) bool {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'data_facts'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func dashboardsIn(t *testing.T, db *sql.DB) int {
	t.Helper()
	index, err := store.Index(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return len(index)
}

// Old data: converted to the new form, after one safety backup; the old files go (their pictures are HOPS's own
// now). A later start converts nothing and takes no second backup.
func TestStartConvertsOldData(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icons", "mine.png"), []byte("\x89PNG\r\n\x1a\nmine"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := runStart(t, dir, "3.2.0")
	if st.Unsafe != nil || st.Outcome.Failed || !st.Outcome.Reported {
		t.Fatalf("%+v %+v", st.Unsafe, st.Outcome)
	}
	if n := dashboardsIn(t, st.Store); n == 0 {
		t.Fatal("no dashboards converted")
	}
	if got := safetyBackups(t, dir); len(got) != 1 {
		t.Fatalf("safety backups %v", got)
	}
	if exists(filepath.Join(dir, "icons", "mine.png")) {
		t.Fatal("the old icons folder's file was kept")
	}
	_ = st.Store.Close()
	if formOf(t, store.LiveDBPath(dir)) != store.FormNew {
		t.Fatal("hops.db isn't in the new form")
	}
	again := runStart(t, dir, "3.2.0")
	if again.Unsafe != nil || again.Outcome.Failed || again.Outcome.Reported {
		t.Fatalf("a later start: %+v %+v", again.Unsafe, again.Outcome)
	}
	if got := safetyBackups(t, dir); len(got) != 1 {
		t.Fatalf("a later start's safety backups %v", got)
	}
}

// A fresh install: the new form made directly (store.FreshInstall), with the Sample 3.2 and Admin tools 3.2
// dashboards, the fresh admin and the release that ran; no backup (there was no data to keep).
func TestStartFreshInstall(t *testing.T) {
	dir := t.TempDir()
	st := runStart(t, dir, "3.2.0")
	if st.Unsafe != nil || st.Outcome.Failed {
		t.Fatalf("%+v %+v", st.Unsafe, st.Outcome)
	}
	if got := strings.Join(dashboardNames(t, st.Store), "|"); got != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("dashboards %q", got)
	}
	var admins int
	var last string
	if err := st.Store.QueryRow(`SELECT (SELECT count(*) FROM admin), (SELECT last_run_version FROM data_facts)`).Scan(&admins, &last); err != nil ||
		admins != 1 || last != "3.2.0" {
		t.Fatalf("admin rows %d, last run %q: %v", admins, last, err)
	}
	if got, _ := filepath.Glob(filepath.Join(dir, "backups", "*")); len(got) != 0 {
		t.Fatalf("a fresh install made backups: %v", got)
	}
}

// A data folder given only a few settings before its first start (the test harness's port): a fresh install,
// its settings kept, their old table gone.
func TestStartFreshInstallWithSettingsFirst(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlitefile.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME);
INSERT INTO app_settings (key, value) VALUES ('server.port', '18123')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st := runStart(t, dir, "3.2.0")
	if st.Unsafe != nil || st.Outcome.Failed || dashboardsIn(t, st.Store) == 0 {
		t.Fatalf("%+v %+v", st.Unsafe, st.Outcome)
	}
	s, err := store.ReadSettings(context.Background(), st.Store)
	if err != nil || s.Int(settings.KeyServerPort) != 18123 {
		t.Fatalf("the setting written first wasn't kept: %v", err)
	}
	var n int
	if err := st.Store.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'app_settings'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the old settings table is still there: %d %v", n, err)
	}
}

// A stopped try reuses its first safety backup: the next start takes no second one. The state a start
// killed after its backup leaves: the backup made, the try recorded in the old database, nothing converted.
func TestStartStoppedTryReusesItsSafetyBackup(t *testing.T) {
	dbPath := olderData(t, fixtureDoc(t, "v2_basic.v31.json"))
	dir := filepath.Dir(dbPath)
	db, err := sqlitefile.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := safetyBackupFor(db, dbPath, "3.2.0")(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ` + store.OutsideTriesTable + ` (attempt INTEGER PRIMARY KEY CHECK (attempt IN (1, 2)),
  tried_at INTEGER NOT NULL) STRICT; INSERT INTO ` + store.OutsideTriesTable + ` VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runStart(t, dir, "3.2.0")
	if sw.Outcome.Failed {
		t.Fatalf("%+v", sw.Outcome)
	}
	if got := safetyBackups(t, dir); len(got) != 1 {
		t.Fatalf("a second safety backup: %v", got)
	}
}

// On the new form, Task 199's check reads data_facts: a release change (or a record HOPS can't read) first takes
// the safety backup of the new-form data, pinned, with its row, and goes ahead only when it was made (tenet 9); a
// newer HOPS's data is refused, nothing touched; another build of the same release goes ahead and is recorded.
func TestStartNewFormVersionCheck(t *testing.T) {
	dir := t.TempDir()
	first := runStart(t, dir, "3.2.0")
	set := func(db *sql.DB, v string) {
		if _, err := db.Exec(`UPDATE data_facts SET last_run_version = ?`, v); err != nil {
			t.Fatal(err)
		}
	}
	dump := func(db *sql.DB) string {
		var b strings.Builder
		rows, err := db.Query(`SELECT id || revision FROM dashboards ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			b.WriteString(s)
		}
		return b.String()
	}
	lastRun := func(db *sql.DB) string {
		var last string
		_ = db.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&last)
		return last
	}
	before := dump(first.Store)
	db := first.Store

	// A newer HOPS's data: refused, nothing touched, no backup.
	backups := len(safetyBackups(t, dir))
	set(db, "9.0.0")
	sw := runStart(t, dir, "3.2.0")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn't change it") {
		t.Fatalf("newer: %+v", sw.Outcome)
	}
	if dump(sw.Store) != before || len(safetyBackups(t, dir)) != backups || lastRun(sw.Store) != "9.0.0" {
		t.Fatal("newer: changed the data, the record or took a backup")
	}

	// The safety backup can't be made: refused, saying so, nothing changed and the record as it was.
	set(db, "3.1.9")
	blocked := filepath.Join(dir, "backups")
	aside := filepath.Join(dir, "backups-aside")
	if err := os.MkdirAll(blocked, 0o755); err != nil { // a new install has made no backup yet
		t.Fatal(err)
	}
	if err := os.Rename(blocked, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	sw = runStart(t, dir, "3.2.0")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "that backup couldn't be made") ||
		!strings.Contains(sw.Outcome.Plain, "HOPS didn't change your data") {
		t.Fatalf("a failed safety backup: %+v", sw.Outcome)
	}
	if lastRun(sw.Store) != "3.1.9" || dump(sw.Store) != before {
		t.Fatal("a failed safety backup: the record or the data changed")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, blocked); err != nil {
		t.Fatal(err)
	}

	// A release change, and a record HOPS can't read: the safety backup is made, pinned, with its row, and HOPS
	// goes ahead and records this release.
	for _, last := range []string{"3.1.9", "nonsense"} {
		set(db, last)
		backups = len(safetyBackups(t, dir))
		sw = runStart(t, dir, "3.2.0")
		if sw.Outcome.Failed {
			t.Fatalf("%s: %+v", last, sw.Outcome)
		}
		if got := len(safetyBackups(t, dir)); got != backups+1 {
			t.Fatalf("%s: %d safety backups, want %d", last, got, backups+1)
		}
		var n int
		if err := sw.Store.QueryRow(`SELECT count(*) FROM backups WHERE reason = 'before-upgrade' AND upgrade_to = '3.2.0' AND pinned = 1`).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s: the safety backup has no pinned row (%d, %v)", last, n, err)
		}
		if lastRun(sw.Store) != "3.2.0" || dump(sw.Store) != before {
			t.Fatalf("%s: recorded %q, or the data changed", last, lastRun(sw.Store))
		}
	}
	// A start that stopped after the safety backup and before the record: the next start finds that backup holds
	// the data as it is, and makes no second one.
	set(db, "3.1.8")
	backups = len(safetyBackups(t, dir))
	for range 2 {
		if out, stop := newFormVersionCheck(t.Context(), db, dir, "3.2.0"); stop {
			t.Fatalf("%+v", out)
		}
	}
	if got := len(safetyBackups(t, dir)); got != backups+1 {
		t.Fatalf("a start that stopped before the record: %d safety backups, want %d", got, backups+1)
	}
	set(db, "3.2.0-dev.4")
	sw = runStart(t, dir, "3.2.0")
	if sw.Outcome.Failed || len(sw.Outcome.Notices) != 0 {
		t.Fatalf("%+v", sw.Outcome)
	}
	var last string
	_ = sw.Store.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&last)
	if last != "3.2.0" {
		t.Fatalf("recorded %q", last)
	}
}

// Task 9.18 (A18-1): a start on data in this HOPS's form that HOPS refuses ends there, on the "can't start" page, as for
// older data: what it says about the data ("didn't change it") stays true, as nothing after it runs (no start-up backup
// with its clean-up, no status checks that write their results).
func TestARefusedStartOnNewFormDataEndsOnThePage(t *testing.T) {
	stopped := "1. Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops; to start that service after that, type sudo systemctl start hops)"
	for name, c := range map[string]struct {
		lastRun string
		blocked bool // something that isn't a folder is where the backups go
		lead    string
		step    func(dir string) string
	}{
		"last used by a newer HOPS": {"3.2.1", false,
			"HOPS can't start: This data was last used by a newer HOPS (3.2.1), so this HOPS (3.2.0) didn't change it.",
			func(dir string) string {
				return strings.Replace(stopped, "; to start that service after that, type sudo systemctl start hops", "", 1) + ", then start the newer HOPS that last used this data folder (" + dir + ") again. Nothing in it was changed."
			}},
		"the safety backup before the upgrade couldn't be made": {"3.1.9", true,
			"HOPS can't start: This HOPS (3.2.0) is newer than the HOPS that last used this data (3.1.9), so it makes a safety " +
				"backup before using it, and that backup couldn't be made: ",
			func(string) string {
				return stopped + ". Check that HOPS is allowed to use its data folder and that the disk it is on is working, then start HOPS again."
			}},
		"nor when HOPS can't tell which HOPS last used it": {"nonsense", true,
			"HOPS can't start: HOPS couldn't tell which HOPS last used this data, so it makes a safety backup before using it, " +
				"and that backup couldn't be made: ",
			func(string) string {
				return stopped + ". Check that HOPS is allowed to use its data folder and that the disk it is on is working, then start HOPS again."
			}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			first := runStart(t, dir, "3.2.0")
			if _, err := first.Store.Exec(`UPDATE data_facts SET last_run_version = ?`, c.lastRun); err != nil {
				t.Fatal(err)
			}
			if err := first.Store.Close(); err != nil {
				t.Fatal(err)
			}
			if c.blocked {
				if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("not a folder"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := folderBytes(t, dir)
			sw := runStart(t, dir, "3.2.0")
			if sw.Unsafe == nil {
				t.Fatalf("not refused: the start goes on to use the data: %+v", sw.Outcome)
			}
			if !strings.HasPrefix(sw.Unsafe.Lead, c.lead) {
				t.Errorf("lead:\n got %q\nwant %q", sw.Unsafe.Lead, c.lead)
			}
			if c.blocked && !strings.HasSuffix(sw.Unsafe.Lead, " HOPS didn't change your data.") {
				t.Errorf("the lead doesn't say what happened to the data: %q", sw.Unsafe.Lead)
			}
			if want := c.step(dir); len(sw.Unsafe.Steps) != 1 || sw.Unsafe.Steps[0] != want {
				t.Errorf("steps:\n got %q\nwant %q", sw.Unsafe.Steps, want)
			}
			if err := sw.Store.Close(); err != nil {
				t.Fatal(err)
			}
			if after := folderBytes(t, dir); after != before {
				t.Errorf("the data folder changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// Data HOPS doesn't know: refused, nothing touched, and HOPS serves only the page that says why. A copy from an
// earlier start is never used in its place (R3; review 1, finding 5): it is removed, with its SQLite files.
func TestStartRefusesUnknownData(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlitefile.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE dashboards (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe == nil || !strings.Contains(sw.Unsafe.Lead, "HOPS can't start: ") || !strings.Contains(sw.Unsafe.Lead, "doesn't know") {
		t.Fatalf("%+v", sw.Unsafe)
	}
	var n int
	if err := sw.Store.QueryRow(`SELECT count(*) FROM sqlite_master`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the data was changed: %d tables, %v", n, err)
	}
	// The lead is plain: the technical words are in the log's line only. Data a newer HOPS wrote is never to be
	// replaced: the step says how to stop HOPS and to start that HOPS again (review 2, N7).
	if strings.Contains(sw.Unsafe.Lead, "SQL") || strings.Contains(sw.Unsafe.Lead, "preview") ||
		strings.Contains(sw.Unsafe.Steps[0], "preview") || !strings.Contains(sw.Unsafe.Steps[0], "sudo systemctl stop hops") ||
		len(sw.Unsafe.Steps) != 1 || !strings.Contains(sw.Unsafe.Steps[0], dir) ||
		!strings.Contains(sw.Unsafe.Steps[0], "start the newer HOPS") || strings.Contains(sw.Unsafe.Steps[0], "replacing") ||
		strings.Contains(sw.Unsafe.Lead, "Start the newer HOPS again") {
		t.Fatalf("%+v", sw.Unsafe)
	}
}

// What a 3.2 development build left (R22, owner 2026-12-08: never handle the unreleased 3.2 shapes): the
// old tables with a dashboards document already in this HOPS's layout. No release wrote it, so the start meets the
// "newer HOPS" refusal: the page says HOPS can't start and what to do, no safety backup is taken, and nothing in the
// data folder is changed.
func TestStartRefusesA32DevelopmentBuildsData(t *testing.T) {
	dir := released310(t, fixtureDoc(t, "v3_full_fields.json"))
	before := folderBytes(t, dir)
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe == nil {
		t.Fatalf("not refused: %+v", sw.Outcome)
	}
	const lead = "HOPS can't start: This data was last used by a HOPS this one doesn't know (perhaps a newer one), so " +
		"HOPS didn't change it."
	step := "1. Stop HOPS the way you installed it (for a service on Linux: sudo systemctl stop hops), then start the " +
		"newer HOPS that last used this data folder (" + dir + ") again. Nothing in it was changed."
	if sw.Unsafe.Lead != lead || len(sw.Unsafe.Steps) != 1 || sw.Unsafe.Steps[0] != step {
		t.Fatalf("lead %q, steps %q", sw.Unsafe.Lead, sw.Unsafe.Steps)
	}
	if got := safetyBackups(t, dir); len(got) != 0 {
		t.Fatalf("a safety backup was taken: %v", got)
	}
	if sw.Store != nil {
		_ = sw.Store.Close()
	}
	if after := folderBytes(t, dir); after != before {
		t.Fatalf("the data folder changed:\nbefore %s\nafter  %s", before, after)
	}
}

// folderBytes is every file in dir (SQLite's own side files left out: opening the database to read it may make them)
// with a fingerprint of its bytes, one per line, in name order.
func folderBytes(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, "-wal") || strings.HasSuffix(path, "-shm") ||
			strings.HasSuffix(path, "-journal") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		b.WriteString(fmt.Sprintf("%s %x\n", rel, sha256.Sum256(raw)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A damaged install that lost its tables is no fresh install: refused as the store says, never filled with
// fresh data (review 1, finding 14). Only settings written before the first start count as fresh.
func TestStartOnlySettingsFirstIsFresh(t *testing.T) {
	for _, c := range []struct {
		tables string
		fresh  bool
	}{
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME)`, true},
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME); CREATE TABLE users (id INTEGER)`, false},
		{`CREATE TABLE users (id INTEGER); CREATE TABLE icons (id TEXT)`, false},
	} {
		dir := t.TempDir()
		db, err := sqlitefile.Open(filepath.Join(dir, "hops.db"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(c.tables); err != nil {
			t.Fatal(err)
		}
		db.Close()
		sw := runStart(t, dir, "3.2.0")
		if c.fresh != (sw.Unsafe == nil && !sw.Outcome.Failed) {
			t.Fatalf("%s: %+v %+v", c.tables, sw.Unsafe, sw.Outcome)
		}
		if !c.fresh && dashboardsInFile(t, dir) {
			t.Fatalf("%s: given fresh data", c.tables)
		}
	}
}

// The upgrade's listing is kept (review 1, finding 6; shown in the upgrade's notice since phase 3.6c): stored in the new tables at the
// conversion, and still there at a later start.
func TestStartKeepsTheListing(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_messy.v31.json")))
	count := func(db *sql.DB) int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM upgrade_changes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := runStart(t, dir, "3.2.0")
	n := count(first.Store)
	if n == 0 {
		t.Fatal("nothing listed")
	}
	_ = first.Store.Close()
	if again := runStart(t, dir, "3.2.0"); count(again.Store) != n {
		t.Fatalf("the listing changed at a later start: %d → %d", n, count(again.Store))
	}
}

// `hops reset-password` changes hops.db's admin row, the one signing in reads: before the first start on older data
// it sets the password in the older form (owner, 2026-12-17), and that password still signs in once this HOPS has
// upgraded the data, as its words say; after the first start, a new temporary password signs in.
func TestResetPasswordChangesTheAdminRowSigningInReads(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	var out, errb strings.Builder
	if code := runResetPassword(dir, nil, &out, &errb); code != 0 {
		t.Fatalf("before the first start: exit %d: %s", code, errb.String())
	}
	first := temporaryPassword(t, out.String())
	sw := runStart(t, dir, "3.2.0")
	_ = sw.Store.Close()
	if _, ok := signInAt(t, dir, first); !ok {
		t.Fatal("the temporary password set before the upgrade doesn't sign in after it")
	}
	if db, err := sqlitefile.Open(store.LiveDBPath(dir)); err != nil {
		t.Fatal(err)
	} else {
		a, err := store.ReadAdmin(context.Background(), db)
		_ = db.Close()
		if err != nil || !a.MustChangePassword {
			t.Fatalf("after the upgrade, a new password isn't asked for: %+v %v", a, err)
		}
	}
	out.Reset()
	errb.Reset()
	if code := runResetPassword(dir, nil, &out, &errb); code != 0 {
		t.Fatalf("after the first start: exit %d: %s", code, errb.String())
	}
	if _, ok := signInAt(t, dir, temporaryPassword(t, out.String())); !ok {
		t.Fatal("the temporary password doesn't sign in")
	}
}

// A version with no release number: the upgrade refuses before anything, said on the start-up page.
func TestStartNeedsAReleaseNumber(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runStart(t, dir, "dev")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "doesn't know its own version") || len(safetyBackups(t, dir)) != 0 {
		t.Fatalf("%+v", sw.Outcome)
	}
	if sw.Unsafe == nil || !strings.Contains(sw.Unsafe.Lead, "doesn't know its own version") {
		t.Fatalf("older data isn't refused on the page: %+v", sw.Unsafe)
	}
	// An empty data folder: no new install is made, and the page says why.
	empty := t.TempDir()
	fresh := runStart(t, empty, "dev")
	if fresh.Unsafe == nil || !strings.Contains(fresh.Unsafe.Lead, "doesn't know its own version") || dashboardsInFile(t, empty) {
		t.Fatalf("a new install without a release number: %+v", fresh.Unsafe)
	}
}

// R3.6c fix round 2 (S9): older data's first start on the new tables adds the 3.2 Sample once, beside the
// admin's dashboards; the next start adds nothing again. A fresh install is seeded with the Sample, so nothing
// is added beside it.
func TestStartAddsTheSampleOnce(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	names := func(db *sql.DB) []string { return dashboardNames(t, db) }
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed || sw.Outcome.SampleAddProblem != nil {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	first := names(sw.Store)
	if len(first) < 3 || strings.Join(first[len(first)-2:], "|") != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("dashboards after the first start: %q", first)
	}
	_ = sw.Store.Close()
	again := runStart(t, dir, "3.2.0")
	if again.Outcome.Failed || again.Outcome.SampleAddProblem != nil || len(names(again.Store)) != len(first) {
		t.Fatalf("the second start: %+v %q", again.Outcome, names(again.Store))
	}

	fresh := runStart(t, t.TempDir(), "3.2.0")
	if got := strings.Join(names(fresh.Store), "|"); got != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("a fresh install has %q, want its one Sample 3.2 and Admin tools 3.2", got)
	}
}

// A Sample that can't be added is carried to the page (SetSampleAddProblem's notice), never only logged, and HOPS
// still starts on the converted data; the next start tries again.
func TestStartSaysWhenTheSampleCantBeAdded(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runStart(t, dir, "3.2.0")
	// As if the first start's add had failed: not added yet, and adding a dashboard fails.
	for _, q := range []string{
		`DELETE FROM dashboards WHERE name IN ('Sample 3.2', 'Admin tools 3.2')`,
		`DELETE FROM once_done WHERE name = 'sample-3.2-added'`,
		`CREATE TRIGGER refuse_dashboards BEFORE INSERT ON dashboards BEGIN SELECT RAISE(ABORT, 'disk on fire'); END`,
	} {
		if _, err := sw.Store.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = sw.Store.Close()
	again := runStart(t, dir, "3.2.0")
	if again.Outcome.Failed || again.Outcome.SampleAddProblem == nil ||
		!strings.Contains(again.Outcome.SampleAddProblem.Error(), "disk on fire") || dashboardsIn(t, again.Store) != 1 {
		t.Fatalf("%+v", again.Outcome)
	}
	if _, err := again.Store.Exec(`DROP TRIGGER refuse_dashboards`); err != nil {
		t.Fatal(err)
	}
	_ = again.Store.Close()
	if third := runStart(t, dir, "3.2.0"); third.Outcome.SampleAddProblem != nil || dashboardsIn(t, third.Store) != 3 {
		t.Fatalf("the next start: %+v", third.Outcome)
	}
}
