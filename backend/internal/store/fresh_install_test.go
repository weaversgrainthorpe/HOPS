package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A fresh install made directly on the new tables (phase 3.12 b1): the same data as today's fresh start, which makes
// the old form's fresh data (database.Migrate) and converts it (the batch-3 switch, cmd/hops), in every table that
// matters; the settings written before the first start (the test harness's port, time zone and sign-in limit) kept;
// no old table left; Check database finds nothing wrong.

const freshNow = int64(1_800_000_000_000)

// settingsFirstSeeds are what tests/prerelease/start-test-server.sh writes into an empty hops.db before the first start,
// and one at its default (the Normal log level, in capitals): stored as not chosen, so HOPS's default applies, as the
// conversion's decision 6 stores it.
const settingsFirstSeeds = `CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME);
INSERT INTO app_settings (key, value) VALUES ('server.port', '18123');
INSERT INTO app_settings (key, value) VALUES ('time.zone', 'Europe/London');
INSERT INTO app_settings (key, value) VALUES ('auth.login_rate_limit_per_min', '1000');
INSERT INTO app_settings (key, value) VALUES ('log.level', 'INFO');`

// freshFolder is an empty data folder and its hops.db (one connection, as HOPS keeps it), with seeds run first.
func freshFolder(t *testing.T, seeds string) (string, *sql.DB) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := openIn(t, dir)
	if seeds != "" {
		execScript(t, db, seeds)
	}
	return dir, db
}

// freshThroughConvert is the fresh start before phase 3.12 b4b (the batch-3 switch's): the old form's fresh data, then the
// start-up upgrade with its safety backup, then the Sample's add when due.
func freshThroughConvert(t *testing.T, seeds string) (string, *sql.DB) {
	t.Helper()
	dir, db := freshFolder(t, seeds)
	if err := database.Migrate(db, filepath.Join(dir, "hops.db")); err != nil {
		t.Fatal(err)
	}
	in := &oldInst{t: t, dir: dir, db: db, fetch: &fakeFetch{}}
	if _, err := Upgrade(context.Background(), db, dir, "3.2.0", in.safety, in.fetch.fetch, freshNow); err != nil {
		t.Fatalf("upgrade: %v (%s)", err, detailOf(err))
	}
	if _, err := AddSampleIfDue(context.Background(), db, dir, freshNow); err != nil {
		t.Fatal(err)
	}
	return dir, db
}

func freshDirect(t *testing.T, seeds string) (string, *sql.DB) {
	t.Helper()
	dir, db := freshFolder(t, seeds)
	if err := FreshInstall(context.Background(), db, dir, "3.2.0", freshNow); err != nil {
		t.Fatalf("FreshInstall: %v (%s)", err, detailOf(err))
	}
	return dir, db
}

// What only the conversion makes, the switch's and never a fresh install's: its listing of the fresh data it converted
// (the old form's "no settings_once table", "app_settings is empty", the release it came from) and its safety backup
// of that fresh data. The direct one raises no notice and takes no backup (checked below).
var upgradeListingTables = map[string]bool{"notices": true, "notice_items": true, "upgrade_changes": true, "backups": true}

// addedAtNow: a built-in thin row's added_at is the clock when the Sample's add made it (pictures.go), on both paths.
var addedAtNow = regexp.MustCompile(`^((?:icons|backgrounds) \[\d+ \S+(?: <nil>)+) \d+\]$`)

// comparable is dumpDB without the upgrade's listing, and with the thin rows' clock reading made one.
func comparable(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(dumpDB(t, db), "\n") {
		if table, _, ok := strings.Cut(line, " "); ok && upgradeListingTables[table] && strings.HasPrefix(line, table+" [") {
			continue
		}
		out = append(out, addedAtNow.ReplaceAllString(line, "$1 <clock>]"))
	}
	return strings.Join(out, "\n")
}

func firstDifference(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < max(len(al), len(bl)); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return "line " + strconv.Itoa(i+1) + ":\n  through the conversion: " + x + "\n  direct:                 " + y
		}
	}
	return ""
}

// Every table, row by row: the direct fresh install is today's fresh start (dashboards with the Sample, icons,
// categories, backgrounds, detectors, settings, data_facts, the admin, the one-time records, secrets, sign-ins), with and without
// settings written first. A drift in either path fails here.
func TestFreshInstallIsTodaysFreshStart(t *testing.T) {
	for name, seeds := range map[string]string{"empty": "", "settings first": settingsFirstSeeds} {
		t.Run(name, func(t *testing.T) {
			_, conv := freshThroughConvert(t, seeds)
			_, direct := freshDirect(t, seeds)
			want, got := comparable(t, conv), comparable(t, direct)
			if want != got {
				t.Fatalf("the direct fresh install differs from today's fresh start at %s", firstDifference(want, got))
			}
			// The comparison compared something: the Sample's two dashboards and the built-in pictures they use, the admin, the
			// settings row, the facts. (The built-in categories and detectors are HOPS's own lists, not rows: both paths
			// have none of yours, which the comparison holds too.)
			for query, least := range map[string]int{`SELECT count(*) FROM dashboards`: 2, `SELECT count(*) FROM items`: 20,
				`SELECT count(*) FROM icons WHERE builtin_key IS NOT NULL`: 1, `SELECT count(*) FROM backgrounds`: 1,
				`SELECT count(*) FROM background_choices`: 1, `SELECT count(*) FROM admin`: 1,
				`SELECT count(*) FROM data_facts`: 1, `SELECT count(*) FROM settings`: 1, `SELECT count(*) FROM once_done`: 1} {
				if n := count(t, direct, query); n < least {
					t.Errorf("%s: %d, want at least %d", query, n, least)
				}
			}
			if n := count(t, direct, `SELECT count(*) FROM notices`); n != 0 {
				t.Errorf("a fresh install raised %d notices; it has nothing to tell", n)
			}
			if n := count(t, direct, `SELECT count(*) FROM backups`); n != 0 {
				t.Errorf("a fresh install recorded %d backups; there was no data to keep", n)
			}
		})
	}
}

// What a fresh install is, read through the store: the Sample's dashboards, the fresh admin (admin, to change at the
// first sign-in), the release and when status tracking began, HOPS's defaults; the upgrade's later tidy already done.
func TestFreshInstallReadsAsANewInstall(t *testing.T) {
	ctx := context.Background()
	_, db := freshDirect(t, "")
	index, err := Index(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range index {
		names = append(names, d.Name)
	}
	if strings.Join(names, ",") != "Sample 3.2,Admin tools 3.2" {
		t.Fatalf("dashboards %v", names)
	}
	a, err := ReadAdmin(ctx, db)
	if err != nil || a.Username != auth.FreshAdminName || a.PasswordHash != auth.FreshAdminHash || !a.MustChangePassword {
		t.Fatalf("admin %+v %v", a, err)
	}
	f, err := ReadDataFacts(ctx, db)
	if err != nil || f.LastRunVersion != "3.2.0" || f.StatusTrackingSinceAt != freshNow {
		t.Fatalf("facts %+v %v", f, err)
	}
	s, err := ReadSettings(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range s.All() {
		if d, _ := definitionFor(v.Key); v.Value != d.Default {
			t.Errorf("%s is %q, want its default %q", v.Key, v.Value, d.Default)
		}
	}
	if _, done, err := DoneOnce(ctx, db, onceOldFilesTidied); err != nil || !done {
		t.Fatalf("the old files' tidy isn't marked done (%v): a later start would treat folders made since as old files", err)
	}
	if form, err := FindForm(ctx, db); err != nil || form != FormNew {
		t.Fatalf("form %q %v", form, err)
	}
	// The next start is any later start: nothing converted, nothing due.
	res, err := Upgrade(ctx, db, filepath.Dir(dbPathOf(t, db)), "3.2.0", nil, nil, freshNow+1)
	if err != nil || res.Converted || res.NotRecorded != nil {
		t.Fatalf("the next start: %+v %v", res, err)
	}
	if added, err := AddSampleIfDue(ctx, db, filepath.Dir(dbPathOf(t, db)), freshNow+1); err != nil || len(added) != 0 {
		t.Fatalf("the Sample added again: %v %v", added, err)
	}
}

func dbPathOf(t *testing.T, db *sql.DB) string {
	t.Helper()
	var seq int
	var name, file string
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		t.Fatal(err)
	}
	return file
}

// The settings written before the first start are kept, as if saved on Settings › Global settings, and their old table
// goes: the database holds exactly the schema's tables, nothing of the old form.
func TestFreshInstallKeepsTheSettingsWrittenFirst(t *testing.T) {
	ctx := context.Background()
	_, db := freshDirect(t, settingsFirstSeeds)
	s, err := ReadSettings(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{settings.KeyServerPort: "18123", "time.zone": "Europe/London",
		"auth.login_rate_limit_per_min": "1000"} {
		if v, ok := s.Get(key); !ok || v.Value != want {
			t.Errorf("%s: %+v, want %q", key, v, want)
		}
	}
	if port, _, err := SavedListen(ctx, db); err != nil || port != 18123 {
		t.Fatalf("HOPS would listen on %d (%v)", port, err)
	}
	tablesAreTheSchemas(t, db)
}

func TestFreshInstallLeavesNoOldTable(t *testing.T) {
	_, db := freshDirect(t, "")
	tablesAreTheSchemas(t, db)
}

func tablesAreTheSchemas(t *testing.T, db *sql.DB) {
	t.Helper()
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, tb := range tables {
		want = append(want, tb.Name)
	}
	slices.Sort(want)
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tables %v\nwant exactly the schema's %v", got, want)
	}
}

// Check database, every part, finds nothing wrong with a fresh install.
func TestFreshInstallChecksSound(t *testing.T) {
	dir, db := freshDirect(t, settingsFirstSeeds)
	p := NewPictures(filepath.Join(dir, newPicturesDir))
	s := NewBackupService(db, dir, p, func() BackupKeep { return BackupKeep{Count: 3} })
	for _, full := range []bool{false, true} {
		res := DatabaseCheck{DB: db, Pictures: p, Backups: s, Full: full, Trigger: dbcheck.CheckByButton}.Run(context.Background())
		if res.Outcome != dbcheck.CheckOK || res.Count != 0 || len(res.Unchecked) != 0 {
			t.Fatalf("full=%v: outcome %q, %d findings %+v, unchecked %v", full, res.Outcome, res.Count, res.Findings, res.Unchecked)
		}
		for _, part := range res.Parts {
			if part.State != dbcheck.PartOK {
				t.Fatalf("full=%v: part %s is %q (%s)", full, part.Part, part.State, part.Reason)
			}
		}
	}
}

// A fresh install is made only on an empty database or one holding only settings written first: anything else (old
// data, new data, a damaged install that lost its tables) is refused, nothing changed. So is a setting written first
// that HOPS can't use, and a running HOPS with no release number (as the upgrade refuses it).
func TestFreshInstallRefusesAndChangesNothing(t *testing.T) {
	ctx := context.Background()
	newForm := func(t *testing.T) (string, *sql.DB) { return freshDirect(t, "") }
	oldForm := func(t *testing.T) (string, *sql.DB) {
		dir, db := freshFolder(t, "")
		if err := database.Migrate(db, filepath.Join(dir, "hops.db")); err != nil {
			t.Fatal(err)
		}
		return dir, db
	}
	seeded := func(seeds string) func(t *testing.T) (string, *sql.DB) {
		return func(t *testing.T) (string, *sql.DB) { return freshFolder(t, seeds) }
	}
	for _, c := range []struct {
		name    string
		make    func(t *testing.T) (string, *sql.DB)
		release string
		words   string
	}{
		{"new data", newForm, "3.2.0", "already holds data"},
		{"old data", oldForm, "3.2.0", "already holds data"},
		{"lost tables", seeded(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE users (id INTEGER)`),
			"3.2.0", "already holds data"},
		{"a setting out of range", seeded(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO app_settings VALUES ('upload.max_bytes_import', '1073741824')`), "3.2.0", `"Largest import file"`},
		{"a setting HOPS doesn't know", seeded(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO app_settings VALUES ('no.such.setting', '1')`), "3.2.0", `"no.such.setting"`},
		{"no release number", seeded(""), "dev", "own version"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, db := c.make(t)
			before := dumpDB(t, db)
			err := FreshInstall(ctx, db, dir, c.release, freshNow)
			if err == nil {
				t.Fatal("made a fresh install")
			}
			if !strings.Contains(err.Error(), c.words) {
				t.Fatalf("words %q, want them to say %q", err.Error(), c.words)
			}
			var f *Failure
			var uf *UpgradeFailure
			if !errors.As(err, &f) && !errors.As(err, &uf) {
				t.Fatalf("%T: not HOPS's plain words", err)
			}
			if dumpDB(t, db) != before {
				t.Fatal("something was changed")
			}
		})
	}
}

// SettingsFirst is what start-up asks before a fresh install: only settings written before the first start (even none
// in their table) count; an empty database is FormEmpty, and anything else is never taken for a fresh install.
func TestSettingsFirstIsOnlyTheSettingsTable(t *testing.T) {
	for _, c := range []struct {
		seeds string
		want  bool
	}{
		{"", false},
		{settingsFirstSeeds, true},
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`, true},
		{`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE users (id INTEGER)`, false},
		{`CREATE TABLE users (id INTEGER)`, false},
	} {
		_, db := freshFolder(t, c.seeds)
		if got := SettingsFirst(context.Background(), db); got != c.want {
			t.Errorf("%q: %v, want %v", c.seeds, got, c.want)
		}
	}
}
