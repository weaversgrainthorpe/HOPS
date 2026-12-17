package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A fresh install made directly on the new tables: the Sample's dashboards and pictures, the fresh
// admin, HOPS's defaults and facts; the settings written before the first start (the test harness's port, time zone
// and sign-in limit) kept; no old table left; Check database finds nothing wrong.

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

func freshDirect(t *testing.T, seeds string) (string, *sql.DB) {
	t.Helper()
	dir, db := freshFolder(t, seeds)
	if err := FreshInstall(context.Background(), db, dir, "3.2.0", freshNow); err != nil {
		t.Fatalf("FreshInstall: %v (%s)", err, detailOf(err))
	}
	return dir, db
}

// A fresh install, with and without settings written first, holds what a new install needs and nothing the upgrade
// makes: the Sample's two dashboards and the built-in pictures they use, the admin, the settings row, the facts, the
// one-time records; no notice and no backup. (The built-in categories and detectors are HOPS's own lists, not rows.)
func TestFreshInstallHoldsANewInstall(t *testing.T) {
	for name, seeds := range map[string]string{"empty": "", "settings first": settingsFirstSeeds} {
		t.Run(name, func(t *testing.T) {
			_, direct := freshDirect(t, seeds)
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
	oldForm := func(t *testing.T) (string, *sql.DB) { // as HOPS 3.1.0 left it
		return freshFolder(t, fixtureText(t, "v3.1.0.sql")+";\n"+fixtureText(t, "v3.1.0-seeds.sql"))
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
			// What failed and the step said apart, for the can't-start page to say the step once (review 3.12 W10).
			var uf *UpgradeFailure
			if !errors.As(err, &uf) || uf.ToDo == "" || strings.Contains(uf.What, uf.ToDo) || uf.Plain() != err.Error() {
				t.Fatalf("%#v: not HOPS's plain words, with what failed and the step apart", err)
			}
			if dumpDB(t, db) != before {
				t.Fatal("something was changed")
			}
		})
	}
}

// Review 3.12 W10: a new install that couldn't be made says what failed and the step apart, the step in its
// can't-start form (the room advice when the disk is full).
func TestANewInstallRefusedSaysWhatAndTheStepApart(t *testing.T) {
	for _, c := range []struct {
		cause error
		todo  string
	}{
		{errors.New("disk I/O error"), "Start HOPS again; if it keeps happening, check that HOPS is allowed to use its data " +
			"folder and that the disk it is on is working"},
		{syscall.ENOSPC, "Start HOPS again; if it keeps happening, check the disk HOPS keeps its data on has room"},
	} {
		err := newInstallRefused(failure(freshInstallFailed, "the fresh install", c.cause))
		var uf *UpgradeFailure
		if !errors.As(err, &uf) || uf.Kind != UpgradeFailNewInstall ||
			uf.What != "HOPS couldn't make its database for a new install, so nothing was made" || uf.ToDo != c.todo ||
			!errors.Is(err, c.cause) {
			t.Errorf("%v: %#v", c.cause, err)
		}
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
