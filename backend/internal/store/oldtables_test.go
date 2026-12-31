package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Phase 2.2's tests: synthetic databases in each released schema (testdata/oldtables/<release>.sql, the
// CREATE TABLE text of each release word for word) filled as that release fills itself (<release>-seeds.sql,
// made from the release's own settings and seed lists) and with the rows each test adds. Each runs on ONE
// connection, as HOPS does: read the old tables, set them aside, make the new ones, write, in one transaction.

// oldNow is the upgrade's moment in the tests (2026-11-29T00:00:00Z).
const oldNow int64 = 1795910400000

// releases: each fixture and the form phase 2.4 would find it in.
var releases = []struct {
	file string
	form OldForm
}{
	{"v2.2.1", OldHOPS2}, {"v3.0.1", OldHOPS3}, {"v3.1.0", OldHOPS3},
}

var alterAdd = regexp.MustCompile(`(?s)^ALTER TABLE (\w+) ADD COLUMN (\w+) `)

// execScript runs a fixture's statements; an ALTER TABLE … ADD COLUMN runs only when the column is missing,
// as each release's addColumnIfMissing does.
func execScript(t *testing.T, db *sql.DB, script string) {
	t.Helper()
	tx, err := db.Begin() // one transaction per script: a fixture is quick to make
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}()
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
		if m := alterAdd.FindStringSubmatch(s); m != nil {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, m[1], m[2]).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				continue
			}
		}
		if _, err := tx.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func fixtureText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "oldtables", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oldDB is a database a release made: its tables, what it seeds by itself, and rows.
func oldDB(t *testing.T, release string, rows ...string) *sql.DB {
	t.Helper()
	db := openTest(t)
	execScript(t, db, fixtureText(t, release+".sql"))
	execScript(t, db, fixtureText(t, release+"-seeds.sql"))
	for _, r := range rows {
		execScript(t, db, r)
	}
	return db
}

// upgradeOld reads db's old tables, sets them aside, makes the new tables and writes, in one transaction
// on db's one connection, as phase 2.4 will. On an error it rolls back.
func upgradeOld(t *testing.T, db *sql.DB, form OldForm) (*OldConverted, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	old, err := ReadOldTables(ctx, tx, form)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	_ = rows.Close()
	for _, n := range names {
		if _, err := tx.Exec(`ALTER TABLE "` + n + `" RENAME TO "old_` + n + `"`); err != nil {
			t.Fatal(err)
		}
	}
	if err := CreateIn(ctx, tx); err != nil {
		t.Fatal(err)
	}
	out, err := old.Write(ctx, tx, oldNow)
	if err != nil {
		return nil, err
	}
	var broken int
	if err := tx.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Fatalf("%d broken keys (%v)", broken, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func mustUpgradeOld(t *testing.T, db *sql.DB, form OldForm) *OldConverted {
	t.Helper()
	out, err := upgradeOld(t, db, form)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	for _, c := range out.Changes {
		if w := c.Words(); w == "" || strings.Contains(w, "changed ("+c.Kind) {
			t.Errorf("no words for %+v: %q", c, w)
		}
	}
	return out
}

func changesOf(out *OldConverted, kind string) []Change {
	var got []Change
	for _, c := range out.Changes {
		if c.Kind == kind {
			got = append(got, c)
		}
	}
	return got
}

func changeFor(t *testing.T, out *OldConverted, kind, field string) Change {
	t.Helper()
	for _, c := range out.Changes {
		if c.Kind == kind && c.Field == field {
			return c
		}
	}
	t.Fatalf("no %s change for %s in %+v", kind, field, out.Changes)
	return Change{}
}

// rowSetting is the settings row's column, or nil when empty (the default).
func rowSetting(t *testing.T, db *sql.DB, col string) any {
	t.Helper()
	var v any
	if err := db.QueryRow(`SELECT ` + col + ` FROM settings WHERE id = 1`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

const adminRow = `INSERT INTO users (username, password_hash, must_change_password) VALUES ('admin', '$2a$10$abcdefghijklmnopqrstuv', 0)`

// Each released schema, filled as that release fills itself, converts: the admin kept, every setting at its
// default stored empty (decision 6), no copy of an untouched built-in kept, Discovery's scans cleared and
// said, the sign-ins said, and every change worded.
func TestOldTablesOfEachReleaseConvert(t *testing.T) {
	for _, r := range releases {
		t.Run(r.file, func(t *testing.T) {
			rows := []string{adminRow,
				`INSERT INTO sessions (id, user_id, expires_at) VALUES ('s1', 1, '2027-01-01 00:00:00')`,
				`INSERT INTO scans (id, cidr, intensity, state) VALUES ('scan1', '192.168.1.0/24', 'light', 'complete')`,
			}
			db := oldDB(t, r.file, rows...)
			out := mustUpgradeOld(t, db, r.form)
			var user string
			if err := db.QueryRow(`SELECT username FROM admin`).Scan(&user); err != nil || user != "admin" {
				t.Fatalf("admin %q %v", user, err)
			}
			var chosen int
			cols := []string{}
			for key, c := range settingColumns {
				if key != settings.KeyBackupCount {
					cols = append(cols, "("+c+" IS NOT NULL)")
				}
			}
			if err := db.QueryRow(`SELECT ` + strings.Join(cols, " + ") + ` FROM settings`).Scan(&chosen); err != nil || chosen != 0 {
				t.Fatalf("%d settings stored as chosen (%v); every one was at its release's default", chosen, err)
			}
			// The number of backups is what the old install kept (owner, 2026-12-05): 3.0 and 3.1's default kept 10,
			// which isn't today's default, so it is stored; HOPS 2 had no backup settings.
			if v, want := rowSetting(t, db, "backup_count"), map[bool]any{true: int64(10), false: nil}[r.form == OldHOPS3]; v != want {
				t.Fatalf("backup count %v, want %v", v, want)
			}
			if n := count(t, db, `SELECT count(*) FROM icons`) + count(t, db, `SELECT count(*) FROM icon_categories`); n != 0 {
				t.Fatalf("%d copies of untouched built-ins kept", n)
			}
			if len(changesOf(out, ChangeSettingsAtDefault)) != 1 {
				t.Fatalf("the settings at their default aren't counted: %+v", out.Changes)
			}
			if c := changesOf(out, ChangeSettingsAtDefault); numberOf(c[0].New) != 0 || strings.Contains(c[0].Words(), "you had changed") {
				t.Fatalf("no setting was changed by the admin, yet: %+v", c)
			}
			if c := changesOf(out, ChangeScansCleared); len(c) != 1 || !strings.Contains(c[0].Words(), "Settings › Discovery, click New scan") {
				t.Fatalf("scans: %+v", c)
			}
			if c := changeFor(t, out, ChangeNotCarried, "sessions"); c.Words() != "Signing in: the upgrade signed everyone out once, which is why you had to sign in again. Your "+
				"password is unchanged. Any other browser or phone that was signed in to HOPS will ask you to sign in again "+
				"too. Nothing else to do" {
				t.Fatal(c.Words())
			}
			if len(changesOf(out, ChangeOldTableMissing)) != 0 || len(changesOf(out, ChangeOldTableEmpty)) != 0 {
				t.Fatalf("%+v", out.Changes)
			}
		})
	}
}

// Task 7.30: a scan kept by a released HOPS (its warnings were never in the database, only in that HOPS's memory) leaves no
// warning about the devices the computer talked to: after the upgrade Discovery opens with no scan, without an error, and
// the report says to scan again.
func TestAScanOfAReleasedHOPSLeavesNoOldWarning(t *testing.T) {
	for _, r := range releases {
		t.Run(r.file, func(t *testing.T) {
			db := oldDB(t, r.file, adminRow,
				`INSERT INTO scans (id, cidr, intensity, state, progress_total, progress_done, started_at, finished_at, error_message)
  VALUES ('scan1', '192.168.1.0/24', 'passive', 'complete', 254, 254, '2026-01-01 10:00:00', '2026-01-01 10:00:09',
  'ARP isn''t available on this system, so devices that answer only to ARP may be missed.')`,
				`INSERT INTO scan_results (id, scan_id, host, port, detector_id, confidence, suggested_name, suggested_url)
  VALUES ('r1', 'scan1', '192.168.1.20', 80, 'passive/mdns', 'low', 'Speaker', 'http://192.168.1.20/')`)
			out := mustUpgradeOld(t, db, r.form)
			if c := changesOf(out, ChangeScansCleared); len(c) != 1 || c[0].Count != 1 {
				t.Errorf("scans cleared = %+v, want 1 said", c)
			}
			for _, c := range out.Changes {
				if strings.Contains(c.Words(), "ARP") {
					t.Errorf("the report says %q", c.Words())
				}
			}
			if s, err := ReadScan(context.Background(), db); err != nil || s != nil {
				t.Errorf("the latest scan after the upgrade = %+v, %v; want none and no error", s, err)
			}
			if n := count(t, db, `SELECT count(*) FROM scan_warnings`); n != 0 {
				t.Errorf("%d warnings after the upgrade, want none", n)
			}
		})
	}
}

// Decision 6, per release: HOPS 2 seeded an 8 MB icon limit, so 8 MB in HOPS 2 data is "not chosen" (listed
// with the old and the new value); 3.0 had already moved that default to 2 MB, so 8 MB in 3.x data is the
// admin's own and kept. A value at no release's default is chosen everywhere.
func TestOldSettingAtItsReleasesDefaultIsNotChosen(t *testing.T) {
	set := `UPDATE app_settings SET value = '8388608' WHERE key = 'upload.max_bytes_icon';
UPDATE app_settings SET value = '7' WHERE key = 'status.check_interval_minutes'`
	for _, r := range releases {
		t.Run(r.file, func(t *testing.T) {
			db := oldDB(t, r.file, adminRow, set)
			out := mustUpgradeOld(t, db, r.form)
			if v := rowSetting(t, db, "status_interval_minutes"); v != int64(7) {
				t.Fatalf("a chosen 7 minutes: %v", v)
			}
			icon := rowSetting(t, db, "upload_max_icon_bytes")
			if r.form == OldHOPS2 {
				c := changeFor(t, out, ChangeSettingDefault, "upload.max_bytes_icon")
				if icon != nil || !strings.Contains(c.Words(), `Settings: "Largest icon" was at the old default, 8 MB, so it now has HOPS 3.2.0's default, 2 MB. To change it:`) {
					t.Fatalf("%v %q", icon, c.Words())
				}
				changeFor(t, out, ChangeSettingDefault, "upload.max_bytes_background") // 50 MB → 25 MB
				// Owner, 2026-12-05: after the settings moved to new defaults, one line says the ones the admin had
				// changed were left (the check interval, 7 minutes).
				// R3.6c (owner, 2026-12-05, line 2): that is said in the one settings line, which knows other lines
				// name settings.
				if c := changesOf(out, ChangeSettingsAtDefault); len(c) != 1 || numberOf(c[0].New) != 1 || c[0].Old != true ||
					!strings.HasPrefix(c[0].Words(), "Settings: no other changes. Nothing to do") {
					t.Fatalf("the settings kept: %+v", c)
				}
				return
			}
			// No "Settings:" line moved a setting; the backups line, when the release had its 3 backup settings, reports
			// a setting change, so the settings line then says "no other changes" (owner, 2026-12-09).
			backups := len(changesOf(out, ChangeBackupNumber)) > 0
			want := "Settings: no changes. Nothing to do"
			if backups {
				want = "Settings: no other changes. Nothing to do"
			}
			if c := changesOf(out, ChangeSettingsAtDefault); len(c) != 1 || c[0].Old != backups || c[0].Words() != want {
				t.Fatalf("no setting moved to a new default (backups line %v), yet: %+v", backups, c)
			}
			if icon != int64(8388608) {
				t.Fatalf("8 MB was chosen after 3.0 moved the default: %v", icon)
			}
		})
	}
}

// "Settings you had changed yourself were left as they were" must be true (controller, 2026-12-05): a value brought
// inside today's limits was not left as it was (it has its own line), so when it is the only setting the admin had
// changed, there is no such line; one admin-set setting truly left as it was brings the line back.
func TestSettingsKeptLineCountsOnlySettingsLeftAsTheyWere(t *testing.T) {
	clamp := `UPDATE app_settings SET value = '99999' WHERE key = 'status.check_interval_minutes'`
	db := oldDB(t, "v2.2.1", adminRow, clamp)
	out := mustUpgradeOld(t, db, OldHOPS2)
	changeFor(t, out, ChangeSettingDefault, "upload.max_bytes_background") // a setting moved to a new default
	changeFor(t, out, ChangeSettingClamped, "status.check_interval_minutes")
	if c := changesOf(out, ChangeSettingsAtDefault); len(c) != 1 || numberOf(c[0].New) != 0 || strings.Contains(c[0].Words(), "you had changed") {
		t.Fatalf("the only setting the admin had changed was brought inside its limits, yet: %+v", c)
	}
	db = oldDB(t, "v2.2.1", adminRow, clamp, `UPDATE app_settings SET value = '7' WHERE key = 'status.check_timeout_seconds'`)
	out = mustUpgradeOld(t, db, OldHOPS2)
	if c := changesOf(out, ChangeSettingsAtDefault); len(c) != 1 || numberOf(c[0].New) != 1 ||
		c[0].Words() != "Settings: no other changes. Nothing to do" {
		t.Fatalf("a setting left as it was (7 seconds): %+v", c)
	}
}

// The settings line's technical side in HOPS's log is its own facts (b4w B6, a dev upgrade on 2026-12-18): the line
// "Settings: no other changes. Nothing to do" was logged with detail="was true, now 2", the line's "other lines name
// settings" mark and its count of kept settings read as a setting's old and new value. Released 3.1.0 data, with its
// own seeds (status checks on, Number of backups kept 10, keep days 0) and 2 settings the admin had changed.
func TestSettingsLineDetailIsItsOwnFacts(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `UPDATE app_settings SET value = '7' WHERE key = 'status.check_timeout_seconds';
UPDATE app_settings SET value = '3' WHERE key = 'status.check_interval_minutes'`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	c := changesOf(out, ChangeSettingsAtDefault)
	if len(c) != 1 {
		t.Fatalf("settings lines: %+v", c)
	}
	want := fmt.Sprintf("%d at a default that hasn't changed, 2 set by the admin and kept", c[0].Count)
	if d := c[0].Detail(); d != want {
		t.Errorf("the settings line's detail %q, want %q", d, want)
	}
	// The mark the upgrade sets later (markOtherSettingLines) is words only: the detail stays the line's facts.
	marked := markOtherSettingLines([]Change{c[0], {Kind: ChangeBackupNumber}})[0]
	if d := marked.Detail(); d != want || marked.Words() != "Settings: no other changes. Nothing to do" {
		t.Errorf("marked: %q, detail %q", marked.Words(), d)
	}
	// No other line's detail says "was true" or "was false": a yes/no mark is never read as a value.
	for _, ch := range out.Changes {
		if d := ch.Detail(); strings.Contains(d, "was true") || strings.Contains(d, "was false") {
			t.Errorf("%s: detail %q", ch.Kind, d)
		}
	}
}

// A value HOPS can't use is never kept quietly: a number outside today's limits is brought inside them, an
// unreadable value and a setting HOPS doesn't know are dropped, each listed; the log level is kept in small letters.
func TestOldSettingsOutOfRangeUnreadableAndUnknown(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `UPDATE app_settings SET value = '52428800' WHERE key = 'upload.max_bytes_icon';
UPDATE app_settings SET value = 'soon' WHERE key = 'status.check_timeout_seconds';
UPDATE app_settings SET value = 'WARN' WHERE key = 'log.level';
INSERT INTO app_settings (key, value) VALUES ('layout.default_mode', 'grid')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if v := rowSetting(t, db, "upload_max_icon_bytes"); v != int64(10<<20) {
		t.Fatalf("icon limit %v", v)
	}
	if c := changeFor(t, out, ChangeSettingClamped, "upload.max_bytes_icon"); !strings.Contains(c.Words(), `Settings: "Largest icon" was 50 MB, outside what HOPS 3.2.0 allows, so it is now 10 MB, and icon files bigger than that are refused when you upload one. To change it:`) {
		t.Fatal(c.Words())
	}
	if v := rowSetting(t, db, "status_timeout_seconds"); v != nil {
		t.Fatalf("timeout %v", v)
	}
	if c := changeFor(t, out, ChangeSettingDropped, "status.check_timeout_seconds"); !strings.Contains(c.Words(), `Settings: "Wait for an answer for" held a value HOPS couldn't read, so it now has HOPS's default, 10 seconds. To change it:`) {
		t.Fatal(c.Words())
	}
	if v := rowSetting(t, db, "log_level"); v != "warn" {
		t.Fatalf("log level %v", v)
	}
	if c := changeFor(t, out, ChangeSettingDropped, "layout.default_mode"); !strings.Contains(c.Words(), "Settings: your old data held a setting HOPS 3.2.0 doesn't know, so it wasn't kept") {
		t.Fatal(c.Words())
	}
}

// Trusted proxies become one row per network; the same network twice and one HOPS can't read are not kept (said).
func TestOldTrustedProxies(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `UPDATE app_settings SET value = '["192.0.2.0/24", "192.0.2.5/24", "not-a-range", "2001:db8::/32"]' WHERE key = 'proxy.trusted_cidrs'`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	wantRows(t, db, `SELECT cidr FROM trusted_proxies ORDER BY cidr`, "192.0.2.0/24", "2001:db8::/32")
	if n := len(changesOf(out, ChangeSettingDropped)); n != 2 {
		t.Fatalf("%d dropped: %+v", n, out.Changes)
	}
	for _, c := range changesOf(out, ChangeSettingDropped) {
		if c.Field != settings.KeyProxyTrustedCIDRs {
			t.Fatalf("%+v", c)
		}
	}
}

// 3.0 and 3.1's three backup settings become one, keeping what the old install actually kept (owner, 2026-12-05:
// "what it actually had", replacing Task 172's "Never keep more than" rule): "Always keep the newest", capped by
// "Never keep more than"; the number equal to the default is not chosen.
func TestOldBackupSettingsBecomeOne(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `UPDATE app_settings SET value = '250' WHERE key = 'backup.max_count';
UPDATE app_settings SET value = '20' WHERE key = 'backup.keep_count'`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if v := rowSetting(t, db, "backup_count"); v != int64(20) {
		t.Fatalf("backup count %v", v)
	}
	if c := changeFor(t, out, ChangeBackupNumber, settings.KeyBackupCount); numberOf(c.New) != 20 || c.Old != nil {
		t.Fatalf("%+v", c)
	}
	for _, c := range out.Changes {
		if c.Kind == ChangeSettingDropped && strings.HasPrefix(c.Field, "backup.") {
			t.Fatalf("an old backup setting has a line of its own: %+v", c)
		}
	}

	capped := oldDB(t, "v3.1.0", adminRow, `UPDATE app_settings SET value = '150' WHERE key = 'backup.max_count';
UPDATE app_settings SET value = '200' WHERE key = 'backup.keep_count'`)
	mustUpgradeOld(t, capped, OldHOPS3)
	if v := rowSetting(t, capped, "backup_count"); v != int64(150) {
		t.Fatalf("capped by Never keep more than: %v", v)
	}

	def := oldDB(t, "v3.0.1", adminRow)
	mustUpgradeOld(t, def, OldHOPS3)
	if v := rowSetting(t, def, "backup_count"); v != int64(10) {
		t.Fatalf("the old default kept 10: %v", v)
	}
}

// The move to one backup number is a line of the upgrade's list (owner, 2026-12-05: "Lines in the list"), with
// the number in effect; it marks the first clean-up's wait (Task 172, R3.5 MUST). Data with no older backup
// settings (HOPS 2, a fresh install) has neither.
func TestTheMoveToOneBackupNumberIsALineAndWaitsTheFirstCleanUp(t *testing.T) {
	for _, tc := range []struct {
		release   string
		form      OldForm
		set, want string
	}{
		{"v3.1.0", OldHOPS3, `UPDATE app_settings SET value = '25' WHERE key = 'backup.keep_count'`,
			"Backups: HOPS keeps your newest 25 backups, plus every one you pin, as before. HOPS 3.2.0 sets this with one " +
				"setting, where 3.1.0 had several. Nothing to do. To change it: " + backupNumberHow},
		{"v3.0.1", OldHOPS3, ``,
			"Backups: HOPS keeps your newest 10 backups, plus every one you pin, as before. HOPS 3.2.0 sets this with one " +
				"setting, where 3.0.0 or 3.0.1 had several. Nothing to do. To change it: " + backupNumberHow},
	} {
		db := oldDB(t, tc.release, adminRow, tc.set)
		out := mustUpgradeOld(t, db, tc.form)
		c := changeFor(t, out, ChangeBackupNumber, settings.KeyBackupCount)
		if w := c.Words(); w != tc.want {
			t.Errorf("%s: got\n%s\nwant\n%s", tc.release, w, tc.want)
		}
		if !out.BackupSettingsMoved {
			t.Errorf("%s: the move isn't marked for the first clean-up's wait", tc.release)
		}
	}
	none := oldDB(t, "v3.1.0", adminRow, `DELETE FROM app_settings WHERE key LIKE 'backup.%'`)
	out := mustUpgradeOld(t, none, OldHOPS3)
	for _, c := range out.Changes {
		if c.Kind == ChangeBackupNumber {
			t.Fatalf("no older backup settings, yet %+v", c)
		}
	}
	if out.BackupSettingsMoved {
		t.Fatal("no older backup settings, yet the first clean-up waits")
	}
}

// An old table that is there but can't be read is a failure naming it, never "nothing there" (R2), and
// nothing is written.
func TestOldTableUnreadableIsAFailure(t *testing.T) {
	for name, broken := range map[string]string{
		"a column missing": `ALTER TABLE icons RENAME COLUMN image_url TO picture`,
		"not a table":      `DROP TABLE icons; CREATE VIEW icons AS SELECT 1 AS id`,
	} {
		t.Run(name, func(t *testing.T) {
			db := oldDB(t, "v3.1.0", adminRow, broken)
			_, err := upgradeOld(t, db, OldHOPS3)
			var f *Failure
			if !errors.As(err, &f) || !strings.Contains(f.What, "old table of icons") || !strings.Contains(f.What, "changed nothing") {
				t.Fatalf("%v", err)
			}
			if n := count(t, db, `SELECT count(*) FROM sqlite_master WHERE name = 'admin'`); n != 0 {
				t.Fatal("something was written")
			}
		})
	}
}

// A table the release didn't have is allowed (HOPS 2 had no secrets); one the release always has, missing or
// empty, is said.
func TestOldMissingTables(t *testing.T) {
	db := oldDB(t, "v2.2.1", adminRow)
	out := mustUpgradeOld(t, db, OldHOPS2)
	if out.StatusTrackingSince != oldNow {
		t.Fatalf("tracking since %d", out.StatusTrackingSince)
	}
	gone := oldDB(t, "v3.1.0", `DROP TABLE app_settings; DELETE FROM users`)
	out = mustUpgradeOld(t, gone, OldHOPS3)
	if c := changeFor(t, out, ChangeOldTableMissing, "app_settings"); !strings.Contains(c.Words(), "Settings: your old data had no settings, so every setting has HOPS's default. To set yours:") {
		t.Fatal(c.Words())
	}
	// F1: every table a release always has is said when it is missing, by what it held.
	for form, tables := range map[string][]string{
		"v2.2.1": {"user_detectors"},
		"v3.1.0": {"user_detectors", "settings_once", "dismissed_notices"},
	} {
		var drops []string
		for _, tb := range tables {
			drops = append(drops, "DROP TABLE "+tb)
		}
		f := OldHOPS3
		if form == "v2.2.1" {
			f = OldHOPS2
		}
		out := mustUpgradeOld(t, oldDB(t, form, adminRow, strings.Join(drops, ";\n")), f)
		for _, tb := range tables {
			c := changeFor(t, out, ChangeOldTableMissing, tb)
			if strings.Contains(c.Words(), tb) {
				t.Errorf("a table's name in the words: %q", c.Words())
			}
		}
		if c := changeFor(t, out, ChangeOldTableMissing, "user_detectors"); c.Words() != "Discovery: your old data had no detectors list, so none of yours were carried. To make them "+
			"again: Settings › Discovery › Detectors, click Add detector" {
			t.Errorf("%q", c.Words())
		}
	}
	// An empty admin table is one fact, said once, by the admin's own line (batch-2 review W10).
	for _, c := range changesOf(out, ChangeOldTableEmpty) {
		if c.Field == "users" {
			t.Fatalf("the empty admin table said twice: %+v", c)
		}
	}
	// F7(d), controller 2026-11-29: phase 2.4 makes the admin "admin"/"admin" as a fresh install does; the words
	// say so and what to do. The reader sees the list only once signed in, so it says how to sign in from now on
	// (review 3.6c list, L8).
	newAdmin := "so HOPS made a new one and asked you to choose its password when you first signed in. " +
		"To sign in from now on: use the password you chose"
	if c := changesOf(out, ChangeNoAdmin); len(c) != 1 || c[0].Words() != "Signing in: your old data had no admin account HOPS could keep, "+newAdmin {
		t.Fatalf("%+v", c)
	}
	noUsers := mustUpgradeOld(t, oldDB(t, "v3.1.0", `DROP TABLE users`), OldHOPS3)
	if c := changeFor(t, noUsers, ChangeOldTableMissing, "users"); c.Words() != "Signing in: your old data had no admin account, "+newAdmin ||
		strings.Contains(c.Words(), "users") {
		t.Fatalf("%q", c.Words())
	}
	if len(changesOf(out, ChangeNoAdmin)) != 1 {
		t.Fatalf("%+v", out.Changes)
	}
}

// Built-in copies are kept only where the admin changed them (design §5.2 step 3): a renamed built-in
// category and a changed generic icon become thin rows with the changes (said); an app icon moved to another
// category likewise; untouched ones become nothing; yours become yours; an icon of yours with a picture file
// is handed on to phase 2.3 with its category.
func TestOldBuiltInCopiesKeptOnlyWhereChanged(t *testing.T) {
	name, cat, ok, err := builtinicons.BuiltInAppIcon("plex")
	if err != nil || !ok {
		t.Fatal(err)
	}
	other := "monitoring"
	if cat == other {
		other = "storage"
	}
	db := oldDB(t, "v2.2.1", adminRow,
		`UPDATE icon_categories SET name = 'Films' WHERE id = 'media'`,
		`UPDATE icons SET name = 'My robot' WHERE id = 'automation-robot'`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('plex', '`+name+`', '', '`+cat+`', '/api/icons/dashboard/plex.svg', 1)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('sonarr', 'Sonarr', '', '`+other+`', '/api/icons/dashboard/sonarr.svg', 1)`,
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine', 'Mine', 'mdi:star', 30, 0)`,
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('pic', 'Pictured', '/icons/cat.png', 31, 0)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('upload-1', 'NAS', '', 'mine', '/icons/upload-1.png', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, color, is_preset) VALUES ('u2', 'Red home', 'mdi:home', 'mine', '#AA0000', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, is_preset) VALUES ('u3', 'Home again', 'mdi:home', 'mine', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('gone-app', 'Gone App', '', 'media', '/api/icons/dashboard/gone-app.svg', 1)`,
		`INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset) VALUES ('gone-red', 'Gone Red', '', 'media', '#123', '/api/icons/dashboard/gone-red.svg', 1)`)
	out := mustUpgradeOld(t, db, OldHOPS2)
	// media holds its change; the other is a thin row only because the kept app icon uses it. The renamed robot
	// keeps the group its release seeded (HOPS's, F5), so it needs no category row.
	wantRows(t, db, `SELECT builtin_key || '=' || coalesce(name, '-') FROM icon_categories WHERE builtin_key IS NOT NULL ORDER BY builtin_key`,
		"media=Films", other+"=-")
	wantRows(t, db, `SELECT name || '@' || position FROM icon_categories WHERE builtin_key IS NULL ORDER BY position`, "Mine@0", "Pictured@1")
	var mineID int64
	if err := db.QueryRow(`SELECT id FROM icon_categories WHERE name = 'Mine'`).Scan(&mineID); err != nil {
		t.Fatal(err)
	}
	mine := YoursRef(mineID) // the icon of yours handed on names its category as it is now
	wantRows(t, db, `SELECT i.builtin_key || '=' || coalesce(i.name, '-') || '/' || coalesce(c.builtin_key, c.name, '-')
FROM icons i LEFT JOIN icon_categories c ON c.id = i.category_id ORDER BY i.builtin_key`,
		"app:sonarr=-/"+other, "mdi:home=Red home/Mine", "mdi:robot=My robot/-", "mdi:star=-/-")
	// An icon's colour, which the older HOPS showed only in its icon picker, isn't kept, and is said (Task 5.A3c).
	if c := changesOf(out, ChangeEntryFixed); len(c) != 1 || c[0].Words() != `Icons: your icon "Red home" had a colour, `+
		`which HOPS showed only in its icon picker, never on a tile, so the colour wasn't kept. Your tiles look the same. Nothing to do` {
		t.Fatalf("%+v", c)
	}
	if len(out.PictureUses) != 1 || out.PictureUses[0].Table != IconCategories || out.PictureUses[0].Address != "/icons/cat.png" {
		t.Fatalf("a category whose icon is a picture of yours is handed on: %+v", out.PictureUses)
	}
	if len(out.YourIconPictures) != 1 || out.YourIconPictures[0].Category != mine || out.YourIconPictures[0].Address != "/icons/upload-1.png" {
		t.Fatalf("%+v", out.YourIconPictures)
	}
	if n := len(changesOf(out, ChangeBuiltInKept)); n != 4 { // media, robot, sonarr, and yours on mdi:home
		t.Fatalf("%d kept: %+v", n, out.Changes)
	}
	// A built-in category is shown with HOPS's own name and icon, whatever a release let it be called, and the list
	// says so (Task 9.06, A01-6); a built-in icon renamed shows your name.
	wantShownAsHOPSHasIt(t, db, IconCategories, "media")
	if w := changeFor(t, out, ChangeBuiltInKept, IconCategories).Words(); w != `Icons: HOPS's built-in icon category "Media & streaming" `+
		`was one you had changed (you named it "Films"). HOPS 3.2.0 shows every built-in category with its own name and icon, so `+
		`this one is "Media & streaming" again. Everything in it stays in it. Nothing to do` {
		t.Fatalf("%q", w)
	}
	if l, err := newPictures(t).ListIcons(context.Background(), db, PictureListQuery{Search: "My robot", Size: 25, Page: 1}); err != nil ||
		len(l.Rows) != 1 || l.Rows[0].Entry.Ref != "mdi:robot" {
		t.Fatalf("the renamed built-in icon isn't shown by your name: %+v, %v", l, err)
	}
	// An app icon this HOPS no longer ships goes; only the one the admin had coloured is said.
	if c := changesOf(out, ChangeEntryDropped); len(c) != 1 || !strings.Contains(c[0].Words(), `Icons: your changed copy of the built-in icon "Gone Red" is of one HOPS 3.2.0 no longer has, so it wasn't kept`) {
		t.Fatalf("%+v", c)
	}
	if c := changesOf(out, ChangeEntryMerged); len(c) != 1 || !strings.Contains(c[0].Words(), `Icons: your icon "Home again" was a second copy of the built-in icon "Red home", so HOPS keeps one`) {
		t.Fatalf("%+v", c)
	}
}

// Detectors: yours and a built-in you changed are stored whole (decision 9) with their ports and signatures
// as rows; a changed built-in is given 3.1.0's fingerprint (today's rule), or none when that isn't known; a
// list HOPS can't read drops the detector, a port that isn't one is left out, each said.
func TestOldDetectors(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO user_detectors (id, name, icon, category, ports, paths, body_contains, header_keys, confidence, enabled)
VALUES ('user/nas', 'My NAS', 'mdi:nas', 'media', '[5000, 99999, 5000, 5001]', '["/"]', '["Synology", ""]', '["X-Nas"]', 'HIGH', 0)`,
		`INSERT INTO user_detectors (id, name, ports, paths, confidence) VALUES ('core/pihole', 'Pi-hole (mine)', '[32400]', '["/web"]', 'medium')`,
		`INSERT INTO user_detectors (id, name, ports, confidence) VALUES ('user/broken', 'Broken', 'not json', 'low')`)
	legacy, err := discovery.Hashes310()
	if err != nil {
		t.Fatal(err)
	}
	out := mustUpgradeOld(t, db, OldHOPS3)
	ds, err := ReadDetectors(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 {
		t.Fatalf("%+v", ds)
	}
	for _, d := range ds {
		switch d.Name {
		case "My NAS":
			if d.BuiltinKey != "" || d.Confidence != "high" || d.Enabled || len(d.Ports) != 2 || d.Icon != "mdi:nas" ||
				d.Category != "media" || d.Rules["body-contains"][0] != "Synology" || d.Rules["header-key"][0] != "X-Nas" {
				t.Fatalf("%+v", d)
			}
		case "Pi-hole (mine)":
			// Releases kept no record of what it was changed from: the copy is given 3.1.0's.
			if d.BuiltinKey != "core/pihole" || d.BasedOn != legacy["core/pihole"] {
				t.Fatalf("%+v", d)
			}
		default:
			t.Fatalf("%+v", d)
		}
	}
	if c := changeFor(t, out, ChangeEntryDropped, "user_detectors"); !strings.Contains(c.Words(), `Discovery: your detector "Broken" couldn't be read, so it wasn't kept. To make it again:`) {
		t.Fatal(c.Words())
	}
	fixed := changesOf(out, ChangeEntryFixed)
	if len(fixed) != 3 { // the confidence's capitals are HOPS's one spelling: the bad ports (two) and the empty signature
		t.Fatalf("%+v", fixed)
	}

	old := oldDB(t, "v3.1.0", adminRow, `INSERT INTO user_detectors (id, name, ports, confidence) VALUES ('core/pihole', 'Pi-hole (mine)', '[32400]', 'medium'),
  ('core/hops', 'HOPS (mine)', '[1]', 'medium')`)
	out = mustUpgradeOld(t, old, OldHOPS3)
	var base string
	if err := old.QueryRow(`SELECT based_on_fingerprint FROM detectors WHERE builtin_key = 'core/pihole'`).Scan(&base); err != nil || base != legacy["core/pihole"] {
		t.Fatalf("%q %v", base, err)
	}
	// NC3 (controller, 2026-11-29): no record of what it was changed from is NULL, "origin not known": out of
	// date, and said; never a made-up fingerprint.
	// (core/hops: a built-in 3.1.0 didn't have, so there is none for it.)
	var unknown sql.NullString
	if err := old.QueryRow(`SELECT based_on_fingerprint FROM detectors WHERE builtin_key = 'core/hops'`).Scan(&unknown); err != nil || unknown.Valid {
		t.Fatalf("%v %v", unknown, err)
	}
	if c := changeFor(t, out, ChangeEntryFixed, "user_detectors"); c.Reason != reasonBaseUnknown || !strings.Contains(c.Words(), "doesn't say which version of the built-in you changed, so it is marked out of date. To check it: Settings › Discovery › Detectors") {
		t.Fatalf("%+v %q", c, c.Words())
	}
	ds, err = ReadDetectors(context.Background(), old)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.BuiltinKey == "core/hops" && !d.OutOfDate {
			t.Fatalf("origin not known reads as up to date: %+v", d)
		}
	}
}

// A detector of yours in a category HOPS doesn't have is put in Other, and that is said.
func TestOldDetectorInACategoryHOPSDoesntHave(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO user_detectors (id, name, category, ports, confidence) VALUES ('user/nas', 'My NAS', 'my-media', '[5000]', 'high')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if c := changeFor(t, out, ChangeEntryFixed, "user_detectors"); c.Reason != reasonCategoryUnknown {
		t.Fatalf("%+v", c)
	}
}

// NC1 (owner, 2026-11-29: "Start fresh, and say so"): the old status results aren't carried, one line says so,
// and status tracking starts at the upgrade.
func TestOldStatusStartsFresh(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `INSERT INTO status_history (id, started_at) VALUES (1, '2026-01-02T03:04:05Z')`,
		`INSERT INTO status_cache (entry_id, status) VALUES ('a', 'down'), ('b', 'up')`,
		`INSERT INTO status_failing (entry_id, since, last_error, last_checked) VALUES ('a', '2026-11-01T00:00:00Z', 'HTTP 404', '2026-11-28T00:00:00Z')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if out.StatusTrackingSince != oldNow {
		t.Fatalf("tracking since %d", out.StatusTrackingSince)
	}
	c := changesOf(out, ChangeStatusFresh)
	if len(c) != 1 || !strings.HasPrefix(c[0].Words(), "Status checks: HOPS 3.2.0 starts its status checks afresh") ||
		!strings.Contains(c[0].Words(), "Settings › Dashboards › Dead links counts failures from the upgrade. Nothing to do") {
		t.Fatalf("%+v", c)
	}
	if n := count(t, db, `SELECT count(*) FROM tile_status`); n != 0 {
		t.Fatal("status results carried")
	}
	quiet := mustUpgradeOld(t, oldDB(t, "v2.2.1", adminRow), OldHOPS2)
	if len(changesOf(quiet, ChangeStatusFresh)) != 0 {
		t.Fatal("said with no status results to start again")
	}
}

// The old notices (design §9, settled here): 3.0's upload move, never dismissed, is said with what it moved;
// dismissed, it isn't; a released one-time record becomes a once_done name.
func TestOldNotices(t *testing.T) {
	moved := `INSERT INTO settings_once (id, detail) VALUES ('upload-defaults-v3', '[{"key":"upload.max_bytes_icon","from":8388608,"to":2097152}]')`
	db := oldDB(t, "v3.1.0", adminRow, moved)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if c := changeFor(t, out, ChangeNoticeDropped, uploadMoveNotice); !strings.Contains(c.Words(), `"Largest icon" 8 MB → 2 MB`) {
		t.Fatal(c.Words())
	}
	wantRows(t, db, `SELECT name FROM once_done`, "upload-defaults-v3")

	// Both limits moved: the line has both, whole (A05-4).
	both := oldDB(t, "v3.1.0", adminRow, `INSERT INTO settings_once (id, detail) VALUES ('upload-defaults-v3',
		'[{"key":"upload.max_bytes_background","from":52428800,"to":26214400},{"key":"upload.max_bytes_icon","from":8388608,"to":2097152}]')`)
	if w := changeFor(t, mustUpgradeOld(t, both, OldHOPS3), ChangeNoticeDropped, uploadMoveNotice).Words(); !strings.Contains(w,
		`("Largest background" 50 MB → 25 MB; "Largest icon" 8 MB → 2 MB)`) {
		t.Fatal(w)
	}

	seen := oldDB(t, "v3.1.0", adminRow, moved, `INSERT INTO dismissed_notices (id) VALUES ('upload-defaults-moved-v3')`)
	if out := mustUpgradeOld(t, seen, OldHOPS3); len(changesOf(out, ChangeNoticeDropped)) != 0 {
		t.Fatalf("%+v", out.Changes)
	}
}

// The one list of words has every row of the Settings page: a label for each setting with a row, and
// words for each choice of each setting with choices (the date style's are worked out on the page).
func TestSettingWordsCoverEverySetting(t *testing.T) {
	labels, choices := PageSettingLabels(), PageChoiceWords()
	for _, d := range settings.Definitions {
		if !subscribable(d.Key) {
			if _, has := labels[d.Key]; has {
				t.Errorf("%s has no row on the Settings page, yet a label for one", d.Key)
			}
			continue
		}
		if l := SettingLabel(d.Key); l == d.Key || strings.TrimSpace(l) == "" {
			t.Errorf("%s has no label", d.Key)
		}
		// Your domain is Discovery's New scan's own box (Task 9.06, A06-9): named as it is there, with no row on the page.
		if _, has := labels[d.Key]; has == (d.Key == settings.KeyDiscoveryDomain) {
			t.Errorf("%s: a label for a row on the Settings page: %v", d.Key, has)
		}
		if d.Key == settings.KeyDisplayDateStyle {
			continue
		}
		for _, c := range d.Enum {
			if strings.TrimSpace(choices[d.Key][c]) == "" {
				t.Errorf("%s: the choice %q has no words", d.Key, c)
			}
		}
	}
	for k := range labels {
		if _, ok := settings.Lookup(k); !ok {
			t.Errorf("a label for %q, which is no setting", k)
		}
	}
}

// F10 and F9: the admin account keeps its forced password change (R17); a second account is said; HOPS's secret
// keys are never carried, so the first 3.2 start makes new ones (owner, 2026-11-17: old backups hold them; DEPLOY.md
// "Everyone is signed out once"), and nothing about them is listed; a 2.0-2.1.1 "24" sign-in time stays chosen
// (controller, NC2).
func TestOldAdminSecretsAndDates(t *testing.T) {
	db := oldDB(t, "v3.1.0", `INSERT INTO users (username, password_hash, must_change_password) VALUES ('admin', 'hash-one', 1), ('bob', 'hash-two', 0)`,
		`INSERT INTO server_secrets (name, value, created_at) VALUES ('csrf_hmac', x'0102', '2026-01-02 03:04:05'), ('helper_update_hmac', x'03', 'not a date')`,
		`UPDATE app_settings SET value = '24' WHERE key = 'auth.session_lifetime_hours'`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	wantRows(t, db, `SELECT username || ' ' || must_change_password FROM admin`, "admin 1")
	if c := changeFor(t, out, ChangeEntryDropped, "users"); c.Words() != `Signing in: your old data had a second user name, "bob", but HOPS has one admin, "admin", so "bob" and its password `+
		`weren't kept. To sign in: use the password of "admin"` {
		t.Fatalf("%q", c.Words())
	}
	wantRows(t, db, `SELECT count(*) FROM server_secrets`, "0")
	for _, c := range out.Changes {
		if c.Field == "server_secrets" {
			t.Errorf("a line about HOPS's secret keys: %+v", c)
		}
	}
	// The key HOPS signs with after the upgrade (the CSRF key and the helper-update key are rows of this table) is a
	// new one: a key held in the released data, or in a backup of it, is never accepted.
	for _, name := range []string{"csrf_hmac", "helper_update_hmac"} {
		key, err := ServerSecret(context.Background(), db, name, []byte{0xfe, 0xed}, oldNow)
		if err != nil || !bytes.Equal(key, []byte{0xfe, 0xed}) {
			t.Errorf("%s after the upgrade: %x, %v", name, key, err)
		}
	}
	if v := rowSetting(t, db, "session_lifetime_hours"); v != int64(24) {
		t.Fatalf("24 hours: %v", v)
	}
}

// F10 (p21, p30) and F2: more detectors of yours than HOPS keeps are said; their dates are kept; a HOPS 2 copy of
// a built-in has no origin (out of date), said.
func TestOldDetectorsCapDatesAndHOPS2Copies(t *testing.T) {
	var rows []string
	for i := 0; i <= maxDetectorsOfYours; i++ {
		rows = append(rows, fmt.Sprintf(`INSERT INTO user_detectors (id, name, ports, confidence, created_at, updated_at)
VALUES ('user/d%d', 'D%d', '[80]', 'low', '2026-01-02 03:04:05', '2026-02-03 04:05:06')`, i, i))
	}
	rows = append(rows, `INSERT INTO user_detectors (id, name, ports, confidence) VALUES ('core/pihole', 'Pi-hole (mine)', '[80]', 'medium')`)
	db := oldDB(t, "v2.2.1", append([]string{adminRow}, rows...)...)
	out := mustUpgradeOld(t, db, OldHOPS2)
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key IS NULL`); n != maxDetectorsOfYours {
		t.Fatalf("%d of yours", n)
	}
	var too []Change
	for _, c := range changesOf(out, ChangeEntryDropped) {
		if c.Reason == reasonTooMany {
			too = append(too, c)
		}
	}
	if len(too) != 1 {
		t.Fatalf("%+v", too)
	}
	wantRows(t, db, `SELECT DISTINCT created_at || ' ' || updated_at FROM detectors WHERE builtin_key IS NULL`, "1767323045000 1770091506000")
	var base sql.NullString
	if err := db.QueryRow(`SELECT based_on_fingerprint FROM detectors WHERE builtin_key = 'core/pihole'`).Scan(&base); err != nil || base.Valid {
		t.Fatalf("a HOPS 2 copy: %v %v", base, err)
	}
	if c := changeFor(t, out, ChangeEntryFixed, "user_detectors"); c.Reason != reasonBaseUnknown {
		t.Fatalf("%+v", c)
	}
}

// F5: a seeded generic icon only recoloured keeps nothing: its colour, which 3.1 showed only in its icon picker,
// goes (Task 5.A3c, owner 2026-12-20), and is said by HOPS's own name for the icon; the release's name and group
// are HOPS's, never said to be the admin's.
func TestOldRecolouredSeededIcon(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `UPDATE icons SET color = '#AA0000' WHERE id = 'containers-generic'`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	wantRows(t, db, `SELECT builtin_key FROM icons WHERE builtin_key = 'mdi:package-variant-closed'`)
	if c := changesOf(out, ChangeBuiltInKept); len(c) != 0 {
		t.Fatalf("%+v", c)
	}
	c := changesOf(out, ChangeEntryFixed)
	if len(c) != 1 || !strings.Contains(c[0].Words(), "had a colour, which HOPS showed only in its icon picker, never on a tile") ||
		strings.Contains(c[0].Words(), "#") {
		t.Fatalf("%+v", c)
	}
}

// F7: a table HOPS can't read is said without its name (Details has it) and without pointing at a page.
func TestOldUnreadableWords(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `ALTER TABLE icons RENAME COLUMN image_url TO picture`)
	_, err := upgradeOld(t, db, OldHOPS3)
	var f *Failure
	if !errors.As(err, &f) || strings.Contains(f.What, "(icons)") || strings.Contains(f.What, "Settings") || !strings.Contains(f.Technical, "icons") {
		t.Fatalf("%+v", err)
	}
}

// A released detector names a packaged icon by its bare name ("plex", as 3.1.0's detectors did; any case): the
// upgrade stores it as the pointer "app:plex", the one way HOPS names it since the owner's ruling of 2026-12-11.
// Nothing after the upgrade reads a bare name (discovery.RouteTileIcon gives one no icon).
func TestAnOldDetectorsBareIconNameBecomesAPointer(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('user/films', 'Films', 'Plex', '[32400]', '["/web"]', 'high')`,
		`INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('user/vm', 'VMs', 'proxmox', '[8006]', '["/"]', 'high')`)
	mustUpgradeOld(t, db, OldHOPS3)
	ds, err := ReadDetectors(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range ds {
		got[d.Name] = d.Icon
	}
	if got["Films"] != "app:plex" || got["VMs"] != "app:proxmox" || len(got) != 2 {
		t.Fatalf("icons after the upgrade: %v, want Films app:plex and VMs app:proxmox", got)
	}
}
