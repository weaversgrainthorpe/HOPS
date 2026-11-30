//go:build dev

package main

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// On the new form, Task 199's check reads data_facts: a release change refuses the start (this build can't
// take a safety backup of converted data yet, Q2), a newer HOPS's data is refused, nothing touched either way;
// another build of the same release goes ahead and is recorded.
func TestSwitchNewFormVersionCheck(t *testing.T) {
	dir := t.TempDir()
	first := runSwitch(t, dir, "3.2.0")
	set := func(v string) {
		if _, err := first.Store.Exec(`UPDATE data_facts SET last_run_version = ?`, v); err != nil {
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
	before := dump(first.Store)
	backups := len(safetyBackups(t, dir))
	for _, c := range []struct{ last, want string }{
		{"3.1.0", "this preview build can't take a safety backup of converted data yet. HOPS didn't change your data"},
		{"9.0.0", "This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn't change it"},
		{"nonsense", "couldn't tell which HOPS last used this data"},
	} {
		set(c.last)
		sw := runSwitch(t, dir, "3.2.0")
		if !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, c.want) {
			t.Fatalf("%s: %+v", c.last, sw.Outcome)
		}
		if dump(sw.Store) != before || len(safetyBackups(t, dir)) != backups {
			t.Fatalf("%s: changed the data or took a backup", c.last)
		}
		var last string
		_ = sw.Store.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&last)
		if last != c.last {
			t.Fatalf("%s: the record became %q", c.last, last)
		}
		_ = sw.Store.Close()
	}
	set("3.2.0-dev.4")
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Outcome.Failed || len(sw.Outcome.Notices) != 0 {
		t.Fatalf("%+v", sw.Outcome)
	}
	var last string
	_ = sw.Store.QueryRow(`SELECT last_run_version FROM data_facts`).Scan(&last)
	if last != "3.2.0" {
		t.Fatalf("recorded %q", last)
	}
}

// Data HOPS doesn't know: refused, nothing touched; with no copy for the old code, HOPS serves only the page
// that says why.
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
	// With a copy from an earlier start, the old code goes on, and the start-up page says it.
	if err := os.WriteFile(filepath.Join(dir, oldDBName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	sw = runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || !sw.Outcome.Failed || !strings.Contains(sw.Outcome.Plain, "doesn't know") {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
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
