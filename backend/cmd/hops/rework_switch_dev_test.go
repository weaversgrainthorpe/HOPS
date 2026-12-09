//go:build dev

package main

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The batch-3 switch (dev builds only; removed at phase 3.12): run with `go test -tags dev ./cmd/hops`.

const switchNow = int64(1_800_000_000_000)

// noFetch: a test never touches the network; an outside picture is "couldn't reach it".
func noFetch(context.Context, string, io.Writer) error { return io.ErrUnexpectedEOF }

func runSwitch(t *testing.T, dir, running string) switched {
	t.Helper()
	bm := database.NewBackupManager(filepath.Join(dir, oldDBName))
	bm.SetCleanupWait(farFuture())
	sw, err := reworkSwitch(context.Background(), dir, running, switchNow, bm, noFetch)
	if err != nil {
		t.Fatal(err)
	}
	if sw.Store != nil {
		t.Cleanup(func() { _ = sw.Store.Close() })
	}
	return sw
}

// safetyBackups are the backups before an upgrade in dir.
func safetyBackups(t *testing.T, dir string) []string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(dir, "backups", "*pre-upgrade-to-*.db.gz"))
	return found
}

func formOf(t *testing.T, path string) string {
	t.Helper()
	db, err := database.Open(path)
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

func dashboardsIn(t *testing.T, db *sql.DB) int {
	t.Helper()
	index, err := store.Index(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return len(index)
}

// Old data: copied for the old code, then converted; the old code's copy holds the old data, the new tables
// the same dashboards; one safety backup; the old files stay for the old code.
func TestSwitchConvertsOldData(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icons", "mine.png"), []byte("\x89PNG\r\n\x1a\nmine"), 0o644); err != nil {
		t.Fatal(err)
	}
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	if sw.OldPath != filepath.Join(dir, oldDBName) || formOf(t, sw.OldPath) != string(store.OldHOPS3) {
		t.Fatalf("the old code's copy: %s", sw.OldPath)
	}
	if n := dashboardsIn(t, sw.Store); n == 0 {
		t.Fatal("no dashboards converted")
	}
	if got := safetyBackups(t, dir); len(got) != 1 {
		t.Fatalf("safety backups %v", got)
	}
	if !exists(filepath.Join(dir, "icons", "mine.png")) {
		t.Fatal("the old code's files were removed")
	}
}

// A fresh install: old code's normal fresh data first, then copied and converted, so both start the same.
func TestSwitchFreshInstall(t *testing.T) {
	dir := t.TempDir()
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	old, err := database.Open(sw.OldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	doc, err := configdoc.Load(old)
	if err != nil {
		t.Fatal(err)
	}
	dashes, _ := doc["dashboards"].([]any)
	if n := dashboardsIn(t, sw.Store); n == 0 || n != len(dashes) {
		t.Fatalf("new %d, old %d", n, len(dashes))
	}
}

// A data folder given only a few settings before its first start (the test harness's port): a fresh install,
// its settings kept.
func TestSwitchFreshInstallWithSettingsFirst(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME);
INSERT INTO app_settings (key, value) VALUES ('server.port', '18123')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed || dashboardsIn(t, sw.Store) == 0 {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	old, err := database.Open(sw.OldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var port string
	if err := old.QueryRow(`SELECT value FROM app_settings WHERE key = 'server.port'`).Scan(&port); err != nil || port != "18123" {
		t.Fatalf("the old code's copy lost the setting: %q %v", port, err)
	}
}

// A later start on converted data copies nothing (the old code keeps what it wrote) and converts nothing.
func TestSwitchLaterStartKeepsTheOldCopy(t *testing.T) {
	dir := t.TempDir()
	first := runSwitch(t, dir, "3.2.0")
	_ = first.Store.Close()
	old, err := database.Open(first.OldPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE written_by_old_code (x)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	old, err = database.Open(sw.OldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var n int
	if err := old.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'written_by_old_code'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the old code's copy was replaced: %d %v", n, err)
	}
	if got := safetyBackups(t, dir); len(got) != 1 {
		t.Fatalf("safety backups %v", got)
	}
}

// A stopped try reuses its first safety backup: the next start takes no second one. The state a start
// killed after its backup leaves: the backup made, the try recorded in the old database, nothing converted.
func TestSwitchStoppedTryReusesItsSafetyBackup(t *testing.T) {
	dbPath := olderData(t, fixtureDoc(t, "v2_basic.v31.json"))
	dir := filepath.Dir(dbPath)
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	bm := database.NewBackupManager(filepath.Join(dir, oldDBName))
	bm.SetCleanupWait(farFuture())
	if _, _, err := bm.CreateBackupUnlessCurrent(db, upgradeReason("3.2.0")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ` + store.OutsideTriesTable + ` (attempt INTEGER PRIMARY KEY CHECK (attempt IN (1, 2)),
  tried_at INTEGER NOT NULL) STRICT; INSERT INTO ` + store.OutsideTriesTable + ` VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runSwitch(t, dir, "3.2.0")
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
func TestSwitchNewFormVersionCheck(t *testing.T) {
	dir := t.TempDir()
	first := runSwitch(t, dir, "3.2.0")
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
	sw := runSwitch(t, dir, "3.2.0")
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
	if err := os.Rename(blocked, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	sw = runSwitch(t, dir, "3.2.0")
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
		sw = runSwitch(t, dir, "3.2.0")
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
	sw = runSwitch(t, dir, "3.2.0")
	if sw.Outcome.Failed || len(sw.Outcome.Notices) != 0 {
		t.Fatalf("%+v", sw.Outcome)
	}
	var last string
	_ = sw.Store.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&last)
	if last != "3.2.0" {
		t.Fatalf("recorded %q", last)
	}
}

// Data HOPS doesn't know: refused, nothing touched, and HOPS serves only the page that says why. A copy from an
// earlier start is never used in its place (R3; review 1, finding 5): it is removed, with its SQLite files.
func TestSwitchRefusesUnknownData(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE dashboards (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe == nil || !strings.Contains(sw.Unsafe.Lead, "doesn't know") || exists(filepath.Join(dir, oldDBName)) {
		t.Fatalf("%+v", sw.Unsafe)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.WriteFile(filepath.Join(dir, oldDBName+suffix), []byte("an earlier start's"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sw = runSwitch(t, dir, "3.2.0")
	if sw.Unsafe == nil || !strings.Contains(sw.Unsafe.Lead, "doesn't know") {
		t.Fatalf("an earlier copy stood in: %+v %+v", sw.Unsafe, sw.Outcome)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if exists(filepath.Join(dir, oldDBName+suffix)) {
			t.Fatalf("the earlier %s%s is still there", oldDBName, suffix)
		}
	}
	// The lead is plain: the technical words are in the log's line only. Data a newer HOPS wrote is never to be
	// replaced: the step says to start that HOPS again (review 2, N7).
	if strings.Contains(sw.Unsafe.Lead, "SQL") || strings.Contains(sw.Unsafe.Lead, "preview build not yet moved over") ||
		len(sw.Unsafe.Steps) != 1 || !strings.Contains(sw.Unsafe.Steps[0], dir) ||
		!strings.Contains(sw.Unsafe.Steps[0], "start the newer HOPS") || strings.Contains(sw.Unsafe.Steps[0], "replacing") ||
		strings.Contains(sw.Unsafe.Lead, "Start the newer HOPS again") {
		t.Fatalf("%+v", sw.Unsafe)
	}
}

// Old data with a copy from an earlier start: that copy (and its -wal and -shm) is removed first, so the old
// code's copy is this start's (R3; review 1, finding 9).
func TestSwitchReplacesAnEarlierCopy(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	old, err := database.Open(filepath.Join(dir, oldDBName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE an_earlier_copy (x)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(filepath.Join(dir, oldDBName+suffix), []byte("an earlier start's"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if exists(filepath.Join(dir, oldDBName+suffix)) {
			t.Fatalf("the earlier %s%s is still there", oldDBName, suffix)
		}
	}
	old, err = database.Open(sw.OldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var n int
	if err := old.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'an_earlier_copy'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the earlier copy stood in: %d %v", n, err)
	}
}

// A copy that can't be made leaves no file behind, and HOPS serves only the page that says why.
func TestSwitchFailedCopyLeavesNothing(t *testing.T) {
	dbPath := olderData(t, fixtureDoc(t, "v2_basic.v31.json"))
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	where := filepath.Join(t.TempDir(), "no-such-folder", oldDBName)
	if err := copyForOldCode(context.Background(), db, where); err == nil {
		t.Fatal("the copy was made")
	}
	if exists(where) {
		t.Fatal("a part-made copy was left")
	}
}

// A damaged install that lost its tables is no fresh install: refused as the store says, never filled with
// fresh data (review 1, finding 14). Only settings written before the first start count as fresh.
func TestSwitchOnlySettingsFirstIsFresh(t *testing.T) {
	for _, c := range []struct {
		tables string
		fresh  bool
	}{
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME)`, true},
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME); CREATE TABLE users (id INTEGER)`, false},
		{`CREATE TABLE users (id INTEGER); CREATE TABLE icons (id TEXT)`, false},
	} {
		dir := t.TempDir()
		db, err := database.Open(filepath.Join(dir, "hops.db"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(c.tables); err != nil {
			t.Fatal(err)
		}
		if got := onlySettingsFirst(db); got != c.fresh {
			t.Fatalf("%s: fresh %v", c.tables, got)
		}
		db.Close()
		sw := runSwitch(t, dir, "3.2.0")
		if c.fresh != (sw.Unsafe == nil && !sw.Outcome.Failed) {
			t.Fatalf("%s: %+v %+v", c.tables, sw.Unsafe, sw.Outcome)
		}
		if !c.fresh && exists(filepath.Join(dir, oldDBName)) {
			t.Fatalf("%s: given fresh data", c.tables)
		}
	}
}

// The upgrade's listing is kept (review 1, finding 6; shown in the upgrade's notice since phase 3.6c): stored in the new tables at the
// conversion, and still there at a later start.
func TestSwitchKeepsTheListing(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_messy.v31.json")))
	count := func(db *sql.DB) int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM upgrade_changes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := runSwitch(t, dir, "3.2.0")
	n := count(first.Store)
	if n == 0 {
		t.Fatal("nothing listed")
	}
	_ = first.Store.Close()
	if again := runSwitch(t, dir, "3.2.0"); count(again.Store) != n {
		t.Fatalf("the listing changed at a later start: %d → %d", n, count(again.Store))
	}
}

// A start that converts, and a later start, point the old code at the switch's copy (cfg.DBPath: main's
// database and the router's backup manager) and make the preview look-only; a start that can't go ahead
// leaves the config alone (review 2, N3).
func TestSwitchPointsTheOldCodeAtItsCopy(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	start := func() *config.Config {
		cfg := &config.Config{DataDir: dir}
		bm := database.NewBackupManager(filepath.Join(dir, oldDBName))
		bm.SetCleanupWait(farFuture())
		sw, err := switchFor(context.Background(), cfg, "3.2.0", switchNow, bm, noFetch)
		if err != nil || sw.Unsafe != nil || sw.Outcome.Failed {
			t.Fatalf("%v %+v %+v", err, sw.Unsafe, sw.Outcome)
		}
		_ = sw.Store.Close()
		return cfg
	}
	for _, which := range []string{"converting", "later"} {
		cfg := start()
		if cfg.DBPath() != filepath.Join(dir, oldDBName) || !api.LookOnly(cfg) {
			t.Fatalf("%s start: %s, look-only %v", which, cfg.DBPath(), api.LookOnly(cfg))
		}
	}
	if err := os.Remove(filepath.Join(dir, oldDBName)); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DataDir: dir}
	sw, err := switchFor(context.Background(), cfg, "3.2.0", switchNow, database.NewBackupManager(filepath.Join(dir, oldDBName)), noFetch)
	if err != nil || sw.Unsafe == nil || cfg.DBName != "" {
		t.Fatalf("no copy: %v %+v %q", err, sw.Unsafe, cfg.DBName)
	}
	if sw.Store != nil {
		_ = sw.Store.Close()
	}
}

// No old code ever opens hops.db by name (review 1, finding 1): every old-code path to the database is
// cfg.DBPath (the switch's copy) or a backup manager's own. Only start-up's own files name it: the switch,
// the release twin, the data-folder finders and the messages that name the file.
func TestNoOldCodeNamesTheNewDatabase(t *testing.T) {
	join := regexp.MustCompile(`Join\([^)]*"hops\.db"\)`)
	allowed := map[string]bool{
		"cmd/hops/rework_switch_dev.go": true, "cmd/hops/rework_switch_release.go": true, "cmd/hops/data_dir.go": true,
		"cmd/hops/datafind.go": true, "cmd/hops/main.go": true, "internal/config/config.go": true,
	}
	var looked int
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join("..", ".."), path)
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		looked++
		if join.Match(b) && !allowed[rel] {
			t.Errorf("%s opens hops.db by name", rel)
		}
		return nil
	})
	if err != nil || looked < 100 {
		t.Fatalf("looked at %d files: %v", looked, err)
	}
}

// `hops reset-password` in a dev build changes the database the old code reads the sign-in from: the switch's
// copy once it is made, hops.db (still old data) before; converted data with no copy is refused in plain words
// (review 1, finding 13).
func TestResetPasswordUsesTheSwitchCopy(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	if p, err := resetPasswordDB(dir); err != nil || p != filepath.Join(dir, "hops.db") {
		t.Fatalf("before the switch: %s %v", p, err)
	}
	sw := runSwitch(t, dir, "3.2.0")
	_ = sw.Store.Close()
	if p, err := resetPasswordDB(dir); err != nil || p != filepath.Join(dir, oldDBName) {
		t.Fatalf("after the switch: %s %v", p, err)
	}
	if err := os.Remove(filepath.Join(dir, oldDBName)); err != nil {
		t.Fatal(err)
	}
	if _, err := resetPasswordDB(dir); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("converted, no copy: %v", err)
	}
}

// Converted data with no copy for the old code: the page says so; nothing is served.
func TestSwitchNewFormWithoutTheOldCopy(t *testing.T) {
	dir := t.TempDir()
	first := runSwitch(t, dir, "3.2.0")
	_ = first.Store.Close()
	if err := os.Remove(first.OldPath); err != nil {
		t.Fatal(err)
	}
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe == nil || !strings.Contains(sw.Unsafe.Lead, oldDBName) {
		t.Fatalf("%+v", sw.Unsafe)
	}
}

// A version with no release number: the upgrade refuses before anything, said on the start-up page.
func TestSwitchNeedsAReleaseNumber(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runSwitch(t, dir, "dev")
	if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "doesn't know its own version") || len(safetyBackups(t, dir)) != 0 {
		t.Fatalf("%+v", sw.Outcome)
	}
}

// realPNG is a whole, one-pixel PNG.
func realPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// R3.6c fix round 2 (S9): older data's first start on the new tables adds the 3.2 Sample once, beside the
// admin's dashboards; the next start adds nothing again. A fresh install is seeded with the Sample, so nothing
// is added beside it.
func TestSwitchAddsTheSampleOnce(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	names := func(db *sql.DB) []string {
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
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed || sw.Outcome.SampleAddProblem != nil {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	first := names(sw.Store)
	if len(first) < 3 || strings.Join(first[len(first)-2:], "|") != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("dashboards after the first start: %q", first)
	}
	_ = sw.Store.Close()
	again := runSwitch(t, dir, "3.2.0")
	if again.Outcome.Failed || again.Outcome.SampleAddProblem != nil || len(names(again.Store)) != len(first) {
		t.Fatalf("the second start: %+v %q", again.Outcome, names(again.Store))
	}

	fresh := runSwitch(t, t.TempDir(), "3.2.0")
	if got := strings.Join(names(fresh.Store), "|"); got != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("a fresh install has %q, want its one Sample 3.2 and Admin tools 3.2", got)
	}
}

// A Sample that can't be added is carried to the page (SetSampleAddProblem's notice), never only logged, and HOPS
// still starts on the converted data; the next start tries again.
func TestSwitchSaysWhenTheSampleCantBeAdded(t *testing.T) {
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runSwitch(t, dir, "3.2.0")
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
	again := runSwitch(t, dir, "3.2.0")
	if again.Outcome.Failed || again.Outcome.SampleAddProblem == nil ||
		!strings.Contains(again.Outcome.SampleAddProblem.Error(), "disk on fire") || dashboardsIn(t, again.Store) != 1 {
		t.Fatalf("%+v", again.Outcome)
	}
	if _, err := again.Store.Exec(`DROP TRIGGER refuse_dashboards`); err != nil {
		t.Fatal(err)
	}
	_ = again.Store.Close()
	if third := runSwitch(t, dir, "3.2.0"); third.Outcome.SampleAddProblem != nil || dashboardsIn(t, third.Store) != 3 {
		t.Fatalf("the next start: %+v", third.Outcome)
	}
}
