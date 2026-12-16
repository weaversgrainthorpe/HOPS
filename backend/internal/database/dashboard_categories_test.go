package database

import (
	"bytes"
	"database/sql"
	"log/slog"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 154: the app icons' categories (presetCategory's rules), the re-sort of rows HOPS made, and
// light/dark copies following their logo.

func svgFS(names ...string) fstest.MapFS {
	m := fstest.MapFS{}
	for _, n := range names {
		m[n+".svg"] = &fstest.MapFile{Data: []byte("<svg></svg>")}
	}
	return m
}

func iconCategory(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var c string
	if err := db.QueryRow(`SELECT category_id FROM icons WHERE id = ?`, id).Scan(&c); err != nil {
		t.Fatalf("icon %s: %v", id, err)
	}
	return c
}

// legacyRow inserts a row the way the importer before Task 154 made it.
func legacyRow(t *testing.T, db *sql.DB, file, category string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 1)`,
		strings.ToLower(file), builtinicons.IconDisplayName(file), category, builtinicons.DashboardImageURL(file)); err != nil {
		t.Fatalf("legacy row %s: %v", file, err)
	}
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestOtherAppsCategorySeeded(t *testing.T) {
	db := newSchemaDB(t)
	var name, icon string
	var preset bool
	var order int
	if err := db.QueryRow(`SELECT name, icon, is_preset, order_num FROM icon_categories WHERE id = ?`, builtinicons.OtherAppsCategoryID).Scan(&name, &icon, &preset, &order); err != nil {
		t.Fatalf("Other apps: %v", err)
	}
	if name != "Other apps" || !preset || icon != "mdi:apps" {
		t.Errorf("Other apps = %q %q preset=%v", name, icon, preset)
	}
}

func TestOtherAppsNameClash(t *testing.T) {
	db := newSchemaDB(t)
	mustExec(t, db, `DELETE FROM icon_categories WHERE id = ?`, builtinicons.OtherAppsCategoryID)
	mustExec(t, db, `INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-x1', 'other APPS', '', 30, 0)`)
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	// "(built-in)" is never stored: the page adds it when it shows the two side by side.
	var name string
	if err := db.QueryRow(`SELECT name FROM icon_categories WHERE id = ?`, builtinicons.OtherAppsCategoryID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Other apps" {
		t.Errorf("stored name = %q", name)
	}
}

func TestOtherAppsIDTakenByYours(t *testing.T) {
	db := newSchemaDB(t)
	logs := captureLogs(t)
	mustExec(t, db, `UPDATE icon_categories SET is_preset = 0, name = 'My other apps' WHERE id = ?`, builtinicons.OtherAppsCategoryID)
	legacyRow(t, db, "zzqq-old", "development")
	legacyRow(t, db, "zzqq-mine", "development")
	mustExec(t, db, `UPDATE icons SET category_id = ? WHERE id = 'zzqq-mine'`, builtinicons.OtherAppsCategoryID) // you filed it there
	notice, err := ImportDashboardIcons(db, svgFS("zzqq-old", "zzqq-new", "zzqq-mine", "plex"))
	if err != nil {
		t.Fatal(err)
	}
	// Never into your category, and a logo you put in it is never moved out.
	for id, want := range map[string]string{"zzqq-old": "development", "zzqq-new": "development", "zzqq-mine": builtinicons.OtherAppsCategoryID, "plex": "media"} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q", id, c, want)
		}
	}
	// Said to the admin (a notice), not only in the log.
	if !strings.Contains(notice, `Your icon category "My other apps" uses the id HOPS needs`) || !strings.Contains(notice, "Manage categories") {
		t.Errorf("notice = %q", notice)
	}
	if !strings.Contains(logs.String(), "My other apps") {
		t.Errorf("not logged: %s", logs.String())
	}
}

func TestResortMovesUntouchedRowsAndLogs(t *testing.T) {
	db := newSchemaDB(t)
	logs := captureLogs(t)
	legacyRow(t, db, "zzqq", "development") // the old fallback
	legacyRow(t, db, "plex", "media")       // already right
	legacyRow(t, db, "pinterest", "hardware")
	if _, err := ImportDashboardIcons(db, svgFS("zzqq", "plex", "pinterest")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"zzqq": builtinicons.OtherAppsCategoryID, "plex": "media", "pinterest": builtinicons.OtherAppsCategoryID} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q", id, c, want)
		}
	}
	if !strings.Contains(logs.String(), "Re-sorted 2 app icons: 2 to Other apps") {
		t.Errorf("log line missing: %s", logs.String())
	}
}

func TestResortLogLineNamesEachCategory(t *testing.T) {
	cats := map[string]builtinicons.CategoryRow{"media": {Name: "Media & Streaming"}, builtinicons.OtherAppsCategoryID: {Name: "Other apps"}}
	got := resortSummary(3, map[string]int{"media": 1, builtinicons.OtherAppsCategoryID: 2}, cats)
	if got != "Re-sorted 3 app icons: 2 to Other apps, 1 to Media & Streaming" {
		t.Errorf("summary = %q", got)
	}
	if got := resortSummary(1, map[string]int{"media": 1}, cats); got != "Re-sorted 1 app icon: 1 to Media & Streaming" {
		t.Errorf("summary = %q", got)
	}
}

func TestResortNeverTouchesRowsYouChanged(t *testing.T) {
	db := newSchemaDB(t)
	logs := captureLogs(t)
	// HOPS 2 let you change a built-in row: a category HOPS could never have given it.
	legacyRow(t, db, "zzqq", "media")
	// Renamed, given a colour, or given an icon: yours too, whatever the category.
	legacyRow(t, db, "renamed", "development")
	mustExec(t, db, `UPDATE icons SET name = 'My app' WHERE id = 'renamed'`)
	legacyRow(t, db, "coloured", "development")
	mustExec(t, db, `UPDATE icons SET color = '#ff0000' WHERE id = 'coloured'`)
	legacyRow(t, db, "iconed", "development")
	mustExec(t, db, `UPDATE icons SET icon = 'mdi:star' WHERE id = 'iconed'`)
	// One of your own icons that happens to use a logo's id and picture.
	mustExec(t, db, `INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('yours', 'Yours', '', 'development', '/api/icons/dashboard/yours.svg', 0)`)
	if _, err := ImportDashboardIcons(db, svgFS("zzqq", "renamed", "coloured", "iconed", "yours")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"zzqq": "media", "renamed": "development", "coloured": "development", "iconed": "development", "yours": "development"} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q (left alone)", id, c, want)
		}
	}
	if !strings.Contains(logs.String(), "level=INFO") || !strings.Contains(logs.String(), "Left 4 app icons in a category you chose") {
		t.Errorf("left-alone count not logged: %s", logs.String())
	}
}

func TestResortIsIdempotent(t *testing.T) {
	db := newSchemaDB(t)
	names := []string{"zzqq", "plex", "plex-dark", "pinterest", "proxmox", "orphan-light"}
	for _, n := range []string{"zzqq", "plex", "pinterest", "proxmox"} {
		legacyRow(t, db, n, anyLegacyGuess(n))
	}
	if _, err := ImportDashboardIcons(db, svgFS(names...)); err != nil {
		t.Fatal(err)
	}
	first := allCategories(t, db)
	logs := captureLogs(t)
	if _, err := ImportDashboardIcons(db, svgFS(names...)); err != nil {
		t.Fatal(err)
	}
	if got := allCategories(t, db); !equalMaps(first, got) {
		t.Errorf("second run changed rows: %v → %v", first, got)
	}
	if logs.Len() != 0 {
		t.Errorf("second run logged: %s", logs.String())
	}
}

func TestFreshSeedEqualsUpgradedResync(t *testing.T) {
	names := []string{"zzqq", "plex", "plex-dark", "pinterest", "proxmox", "home-assistant", "calibre", "my-vpn", "orphan-light"}
	fresh := newSchemaDB(t)
	if _, err := ImportDashboardIcons(fresh, svgFS(names...)); err != nil {
		t.Fatal(err)
	}
	upgraded := newSchemaDB(t)
	// An install from before Task 154: every logo already has a row with the old guess (the old
	// importer gave no row to any -dark / -light file).
	for _, n := range names {
		if strings.HasSuffix(n, "-dark") || strings.HasSuffix(n, "-light") {
			continue
		}
		legacyRow(t, upgraded, n, anyLegacyGuess(n))
	}
	if _, err := ImportDashboardIcons(upgraded, svgFS(names...)); err != nil {
		t.Fatal(err)
	}
	if a, b := allCategories(t, fresh), allCategories(t, upgraded); !equalMaps(a, b) {
		t.Errorf("fresh %v\nupgraded %v", a, b)
	}
}

func TestCopiesFollowTheirLogo(t *testing.T) {
	db := newSchemaDB(t)
	// A copy's row follows its logo's built-in row, even one you chose.
	legacyRow(t, db, "zzqq", "development")
	mustExec(t, db, `UPDATE icons SET category_id = 'media' WHERE id = 'zzqq'`) // yours (HOPS never guesses media for it)
	legacyRow(t, db, "zzqq-dark", "development")
	// But never a row of your own at a logo's id: the copy goes where the rules put the logo.
	mustExec(t, db, `INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('qqzz', 'Mine', '', 'media', '/icons/mine.png', 0)`)
	legacyRow(t, db, "qqzz-light", "development")
	if _, err := ImportDashboardIcons(db, svgFS("zzqq", "zzqq-dark", "zzqq-light", "lonely-dark", "qqzz", "qqzz-light")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"zzqq": "media", "zzqq-dark": "media", "qqzz-light": builtinicons.OtherAppsCategoryID, "lonely-dark": builtinicons.OtherAppsCategoryID} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q", id, c, want)
		}
	}
	// A copy with no row gets none (the web page lists it with its logo).
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM icons WHERE id = 'zzqq-light'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("zzqq-light got a row (%d, %v)", n, err)
	}
}

// HOPS 0.10/0.11 filled the library with a Python script: a row for every file (copies too), its
// own names ("Plex" for plex-dark, "Apple TV Plus") and its own guesses. Those rows are HOPS's too.
func TestResortRecognisesPythonImporterRows(t *testing.T) {
	db := newSchemaDB(t)
	py := func(file, name, category string) {
		t.Helper()
		mustExec(t, db, `INSERT INTO icons (id, name, icon, category_id, color, is_preset, image_url) VALUES (?, ?, '', ?, '', 1, ?)`,
			file, name, category, builtinicons.DashboardImageURL(file))
	}
	// The Python script's own guesses and names: builtinicons TestPythonImporterGuessesAndNames.
	py("plex", "Plex", "media")
	py("plex-dark", "Plex", "media")
	py("zzqq", "Zzqq", "development")      // the Python fallback
	py("zzqq-dark", "Zzqq", "development") // its copy, the same
	py("apple-tv-plus", "Apple TV Plus", "media")
	py("nordvpn", "Nordvpn", "security")
	py("pinterest", "Pinterest", "communication") // fix_icon_categories.py's exact list
	// A Python-era row you changed: a category no HOPS importer gave it.
	py("qqzz", "Qqzz", "cameras")
	logs := captureLogs(t)
	if _, err := ImportDashboardIcons(db, svgFS("plex", "plex-dark", "zzqq", "zzqq-dark", "apple-tv-plus", "nordvpn", "pinterest", "qqzz")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"plex": "media", "plex-dark": "media",
		"zzqq": builtinicons.OtherAppsCategoryID, "zzqq-dark": builtinicons.OtherAppsCategoryID, // the copy row follows its logo
		"apple-tv-plus": "media", "nordvpn": "networking", "pinterest": builtinicons.OtherAppsCategoryID,
		"qqzz": "cameras", // yours: left alone
	} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q", id, c, want)
		}
	}
	if !strings.Contains(logs.String(), "Left 1 app icon in a category you chose") {
		t.Errorf("left-alone line missing: %s", logs.String())
	}
}

// A re-sort that fails is rolled back whole, logged as an error and returned as a notice; HOPS starts.
func TestResortFailureRollsBackAndDoesNotStopHOPS(t *testing.T) {
	db := newSchemaDB(t)
	legacyRow(t, db, "aaqq", "development")
	legacyRow(t, db, "zzqq", "development")
	// The second update fails (after the first has been made).
	mustExec(t, db, `CREATE TRIGGER fail_resort BEFORE UPDATE OF category_id ON icons WHEN NEW.id = 'zzqq' BEGIN SELECT RAISE(ABORT, 'disk on fire'); END`)
	logs := captureLogs(t)
	notice, err := ImportDashboardIcons(db, svgFS("aaqq", "zzqq", "newone"))
	if err != nil {
		t.Fatalf("a failed re-sort stopped the start: %v", err)
	}
	for id, want := range map[string]string{"aaqq": "development", "zzqq": "development", "newone": builtinicons.OtherAppsCategoryID} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q (rolled back; the import itself kept)", id, c, want)
		}
	}
	if !strings.Contains(notice, "HOPS couldn't sort its app icons into categories") || !strings.Contains(notice, "disk on fire") {
		t.Errorf("notice = %q", notice)
	}
	if !strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("not logged as an error: %s", logs.String())
	}
	// And the next start, once fixed, re-sorts.
	mustExec(t, db, `DROP TRIGGER fail_resort`)
	if notice, err := ImportDashboardIcons(db, svgFS("aaqq", "zzqq", "newone")); err != nil || notice != "" {
		t.Fatalf("retry: %q %v", notice, err)
	}
	if c := iconCategory(t, db, "zzqq"); c != builtinicons.OtherAppsCategoryID {
		t.Errorf("zzqq after retry = %q", c)
	}
}

// anyLegacyGuess is one of the categories the old importer could have given (the last A–Z).
func anyLegacyGuess(n string) string {
	var out []string
	for c := range builtinicons.LegacyGuesses(n) {
		out = append(out, c)
	}
	sort.Strings(out)
	return out[len(out)-1]
}

func allCategories(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT id, category_id FROM icons WHERE image_url LIKE '/api/icons/dashboard/%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]string{}
	for rows.Next() {
		var id, c string
		rows.Scan(&id, &c)
		m[id] = c
	}
	return m
}

func equalMaps(a, b map[string]string) bool {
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

// The notice reaches the admin: Initialize records it as a start-up problem (shown as a warning).
func TestInitializeShowsAppIconNotice(t *testing.T) {
	path := t.TempDir() + "/hops.db"
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE icon_categories SET is_preset = 0, name = 'Mine' WHERE id = ?`, builtinicons.OtherAppsCategoryID)
	db.Close()
	db, err = Initialize(path)
	if err != nil {
		t.Fatalf("HOPS didn't start: %v", err)
	}
	defer db.Close()
	found := false
	for _, p := range SharedBackupManager(path).Problems() {
		if p.Kind == dbcheck.ProblemAppIcons && strings.Contains(p.Reason, `"Mine"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("no app-icons problem recorded: %+v", SharedBackupManager(path).Problems())
	}
}
