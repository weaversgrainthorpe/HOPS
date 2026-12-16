package database

import (
	"bytes"
	"database/sql"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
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
		strings.ToLower(file), formatDisplayName(file), category, dashboardImageURL(file)); err != nil {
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

func presetCats(ids ...string) map[string]iconCategoryRow {
	m := map[string]iconCategoryRow{}
	for _, id := range ids {
		m[id] = iconCategoryRow{name: id, preset: true}
	}
	return m
}

func TestAppIconRulesOrder(t *testing.T) {
	data := map[string][]string{
		"Operating systems": {"proxmox", "zz-tagged"},
		"Media servers":     {"foo-cloud", "homarr"},
		"Communication":     {"knx", "4chan"},
		"Development":       {"zz-tagged"},
	}
	all := append([]string{OtherAppsCategoryID}, keywordCategoryOrder...)
	r := newAppIconRules(data, presetCats(all...))
	cases := []struct{ file, want string }{
		{"proxmox", "virtualization"}, // 1. HOPS's own exact name beats the Dashboard Icons category (Operating systems)
		{"calibre", "storage"},        // 1. a keyword that is the whole name is exact too
		{"foo-cloud", "media"},        // 2. the mapping beats the keyword ("cloud")
		{"zz-tagged", "os"},           // 2. the first table entry that holds it (Operating systems before Development)
		{"my-vpn", "networking"},      // 3. a keyword, as a whole word
		{"nordvpnx", OtherAppsCategoryID},
		{"pinterest", OtherAppsCategoryID}, // "pi" hidden inside a word is not a match
		{"zzqq", OtherAppsCategoryID},      // 4. nothing matched: Other apps, never Development
		{"homarr", OtherAppsCategoryID},    // on the named skip list (notMappedApps): not mapped
		{"4chan", OtherAppsCategoryID},     // a misfit in Communication: skipped, nothing else places it
		{"knx", "automation"},              // a misfit with an explicit name (appNames, rule 0)
		{"questdb", "databases"},           // appNames: a name "db" can't safely find
		{"nordvpn", "networking"},          // a suffix keyword at a word's end
		{"zohomail", "communication"},
		{"freenas", "storage"},
	}
	for _, c := range cases {
		if got, ok := r.category(c.file); !ok || got != c.want {
			t.Errorf("category(%q) = %q, %v; want %q", c.file, got, ok, c.want)
		}
	}
	// A target HOPS category that isn't a built-in one here is skipped (the next rule applies).
	r2 := newAppIconRules(map[string][]string{"Media servers": {"foo-cloud"}}, presetCats("cloud", OtherAppsCategoryID))
	if got, _ := r2.category("foo-cloud"); got != "cloud" {
		t.Errorf("unmapped target: got %q, want the keyword's cloud", got)
	}
	// No Other apps to use: ok is false.
	r3 := newAppIconRules(nil, presetCats("media"))
	if got, ok := r3.category("zzqq"); ok {
		t.Errorf("no Other apps: got %q, ok", got)
	}
}

func TestKeywordIn(t *testing.T) {
	for _, c := range []struct {
		name, kw string
		want     bool
	}{
		{"arch-linux", "arch", true}, {"opensearch", "arch", false}, {"mailcow", "mail", true},
		{"pi-hole", "pi", true}, {"pinterest", "pi", false}, {"costco", "os", false}, {"eliza-os", "os", true},
		{"logitech", "log", false}, {"victoriametrics", "metric", true}, {"my_db", "db", true},
		{"thanos", "os", false}, {"tmdb", "db", false}, {"openchangelog", "log", false}, {"strapi", "pi", false},
		{"lunasea", "nas", false},
	} {
		if got := keywordIn(c.name, c.kw); got != c.want {
			t.Errorf("keywordIn(%q, %q) = %v", c.name, c.kw, got)
		}
	}
	// An app name counts at a word's start only, never inside one or the other way round.
	if c, _ := keywordGuess("plexrequests"); c != "media" {
		t.Errorf("plexrequests = %q", c)
	}
	if c, ok := keywordGuess("perplexity"); ok {
		t.Errorf("perplexity matched %q", c)
	}
	if c, ok := keywordGuess("box"); ok {
		t.Errorf("box matched %q (virtualbox the other way round)", c)
	}
	// Whole-rule results, both directions (Task 154 fix round 1).
	r := newAppIconRules(nil, presetCats(append([]string{OtherAppsCategoryID}, keywordCategoryOrder...)...))
	for name, want := range map[string]string{
		"nordvpn": "networking", "airvpn": "networking", "graylog": "monitoring", "victorialogs": "monitoring",
		"freenas": "storage", "nixos": "os", "coreos": "os", "questdb": "databases", "zohomail": "communication",
		"pinterest": OtherAppsCategoryID, "costco": OtherAppsCategoryID, "thanos": OtherAppsCategoryID,
		"tmdb": OtherAppsCategoryID, "strapi": OtherAppsCategoryID, "lunasea": OtherAppsCategoryID,
		"openchangelog": OtherAppsCategoryID,
		// Suffix keywords (vpn, nas, mail, chat, auth, dns) at a word's end, only when nothing matched outright.
		"purelymail": "communication", "fluffychat": "communication", "fusionauth": "security", "ddns-updater": "networking",
		"truenas-scale": "os",
	} {
		if got, _ := r.category(name); got != want {
			t.Errorf("category(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestOtherAppsCategorySeeded(t *testing.T) {
	db := newSchemaDB(t)
	var name, icon string
	var preset bool
	var order int
	if err := db.QueryRow(`SELECT name, icon, is_preset, order_num FROM icon_categories WHERE id = ?`, OtherAppsCategoryID).Scan(&name, &icon, &preset, &order); err != nil {
		t.Fatalf("Other apps: %v", err)
	}
	if name != "Other apps" || !preset || icon != "mdi:apps" {
		t.Errorf("Other apps = %q %q preset=%v", name, icon, preset)
	}
}

func TestOtherAppsNameClash(t *testing.T) {
	db := newSchemaDB(t)
	mustExec(t, db, `DELETE FROM icon_categories WHERE id = ?`, OtherAppsCategoryID)
	mustExec(t, db, `INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-x1', 'other APPS', '', 30, 0)`)
	if err := seedIconData(db); err != nil {
		t.Fatal(err)
	}
	// "(built-in)" is never stored: the page adds it when it shows the two side by side.
	var name string
	if err := db.QueryRow(`SELECT name FROM icon_categories WHERE id = ?`, OtherAppsCategoryID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Other apps" {
		t.Errorf("stored name = %q", name)
	}
}

func TestOtherAppsIDTakenByYours(t *testing.T) {
	db := newSchemaDB(t)
	logs := captureLogs(t)
	mustExec(t, db, `UPDATE icon_categories SET is_preset = 0, name = 'My other apps' WHERE id = ?`, OtherAppsCategoryID)
	legacyRow(t, db, "zzqq-old", "development")
	legacyRow(t, db, "zzqq-mine", "development")
	mustExec(t, db, `UPDATE icons SET category_id = ? WHERE id = 'zzqq-mine'`, OtherAppsCategoryID) // you filed it there
	notice, err := ImportDashboardIcons(db, svgFS("zzqq-old", "zzqq-new", "zzqq-mine", "plex"))
	if err != nil {
		t.Fatal(err)
	}
	// Never into your category, and a logo you put in it is never moved out.
	for id, want := range map[string]string{"zzqq-old": "development", "zzqq-new": "development", "zzqq-mine": OtherAppsCategoryID, "plex": "media"} {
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
	for id, want := range map[string]string{"zzqq": OtherAppsCategoryID, "plex": "media", "pinterest": OtherAppsCategoryID} {
		if c := iconCategory(t, db, id); c != want {
			t.Errorf("%s = %q, want %q", id, c, want)
		}
	}
	if !strings.Contains(logs.String(), "Re-sorted 2 app icons: 2 to Other apps") {
		t.Errorf("log line missing: %s", logs.String())
	}
}

func TestResortLogLineNamesEachCategory(t *testing.T) {
	cats := map[string]iconCategoryRow{"media": {name: "Media & Streaming"}, OtherAppsCategoryID: {name: "Other apps"}}
	got := resortSummary(3, map[string]int{"media": 1, OtherAppsCategoryID: 2}, cats)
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
	for id, want := range map[string]string{"zzqq": "media", "zzqq-dark": "media", "qqzz-light": OtherAppsCategoryID, "lonely-dark": OtherAppsCategoryID} {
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
			file, name, category, dashboardImageURL(file))
	}
	// The Python script's own guesses (shown by its port, pyCategorize).
	if g := pyGuesses("nordvpn"); !g["security"] {
		t.Fatalf("pyGuesses(nordvpn) = %v", g)
	}
	if g := pyGuesses("zzqq"); !g["development"] {
		t.Fatalf("pyGuesses(zzqq) = %v", g)
	}
	if got := pyFormatName("apple-tv-plus-dark"); got != "Apple TV Plus" {
		t.Fatalf("pyFormatName = %q", got)
	}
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
		"zzqq": OtherAppsCategoryID, "zzqq-dark": OtherAppsCategoryID, // the copy row follows its logo
		"apple-tv-plus": "media", "nordvpn": "networking", "pinterest": OtherAppsCategoryID,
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
	for id, want := range map[string]string{"aaqq": "development", "zzqq": "development", "newone": OtherAppsCategoryID} {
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
	if c := iconCategory(t, db, "zzqq"); c != OtherAppsCategoryID {
		t.Errorf("zzqq after retry = %q", c)
	}
}

// anyLegacyGuess is one of the categories the old importer could have given (the last A–Z).
func anyLegacyGuess(n string) string {
	var out []string
	for c := range legacyGuesses(n) {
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

// The mapping table against the real data and the seeded categories.
func TestDashboardToHOPSTable(t *testing.T) {
	data, err := dashboardCategoryData()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("icon_seeds.go")
	if err != nil {
		t.Fatal(err)
	}
	seeded := map[string]bool{}
	for _, m := range regexp.MustCompile(`\{"([a-z]+)", "[^"]+", "mdi:[^"]+", \d+\}`).FindAllStringSubmatch(string(src), -1) {
		seeded[m[1]] = true
	}
	if !seeded["media"] || !seeded["virtualization"] {
		t.Fatalf("seed ids not read: %v", seeded)
	}
	ruled := map[string]bool{}
	for _, m := range dashboardToHOPS {
		if _, ok := data[m.Upstream]; !ok {
			t.Errorf("%q is not a Dashboard Icons category", m.Upstream)
		}
		if !seeded[m.Category] || m.Category == "uploads" || m.Category == "found" {
			t.Errorf("%q → %q is not a built-in app category", m.Upstream, m.Category)
		}
		if ruled[m.Upstream] {
			t.Errorf("%q twice", m.Upstream)
		}
		ruled[m.Upstream] = true
	}
	for _, u := range unmappedDashboardCategories {
		if ruled[u] {
			t.Errorf("%q is both mapped and unmapped", u)
		}
		ruled[u] = true
	}
	var missing []string
	for c := range data {
		if !ruled[c] {
			missing = append(missing, c)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 || len(ruled) != len(data) {
		t.Errorf("rule on every Dashboard Icons category (mapped or unmapped); not ruled: %v", missing)
	}
}

// The notice reaches the admin: Initialize records it as a start-up problem (shown as a warning).
func TestInitializeShowsAppIconNotice(t *testing.T) {
	path := t.TempDir() + "/hops.db"
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE icon_categories SET is_preset = 0, name = 'Mine' WHERE id = ?`, OtherAppsCategoryID)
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
