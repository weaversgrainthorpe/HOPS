package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The safety backup of older data before the upgrade (old_safety_backup.go), moved from the old database package with
// its tests (database's backup_test TestCreateBackupUnlessCurrent_*, signins_test
// TestCreateBackupUnlessCurrent_OldCopyWithSignInsNotReused) and a test for each of its properties.

const testUpgradeReason = "pre-upgrade-to-3.2.0"

// oldSafetyFolder is a data folder holding a 3.1.0 database (opened as the start opens it), with a dashboards document.
func oldSafetyFolder(t *testing.T) (dir, dbPath string, db *sql.DB) {
	t.Helper()
	dir = t.TempDir()
	dbPath = filepath.Join(dir, "hops.db")
	db, err := sqlitefile.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	execScript(t, db, fixtureText(t, "v3.1.0.sql"))
	execScript(t, db, fixtureText(t, "v3.1.0-seeds.sql"))
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"a":1}')`); err != nil {
		t.Fatal(err)
	}
	return dir, dbPath, db
}

// unpackedBackup is the backup at path, unpacked, opened read-only.
func unpackedBackup(t *testing.T, path string) *sql.DB {
	t.Helper()
	plain := filepath.Join(t.TempDir(), "plain.db")
	if err := gunzipTo(path, plain, 0); err != nil {
		t.Fatalf("unpacking %s: %v", path, err)
	}
	db, err := oldSafetyOpenReadOnly(plain)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func backupFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, oldBackupsDir))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func mustSafety(t *testing.T, db *sql.DB, dbPath, reason string) (string, bool) {
	t.Helper()
	p, existing, err := OldSafetyBackup(db, dbPath, reason)
	if err != nil {
		t.Fatalf("OldSafetyBackup: %v", err)
	}
	return p, existing
}

// Its name, its compression, its permissions and its pin by reason are what the upgrade reads: the data folder lists
// it as the pinned backup before the upgrade to its release, and holdsBackup finds it. Nothing temporary is left.
func TestOldSafetyBackupIsWhatTheUpgradeReads(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	p, existing := mustSafety(t, db, dbPath, backupname.UpgradeReason("3.2.0"))
	if existing {
		t.Fatal("a first backup was an existing one")
	}
	name := filepath.Base(p)
	if filepath.Dir(p) != filepath.Join(dir, oldBackupsDir) || !upgradeBackupName.MatchString(name) ||
		!strings.HasSuffix(name, "Z_pre-upgrade-to-3.2.0.db.gz") {
		t.Fatalf("backup %s isn't named as the upgrade reads it", p)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v, want 0600", fi.Mode().Perm())
	}
	raw, _ := os.ReadFile(p)
	if len(raw) < 2 || raw[0] != 0x1f || raw[1] != 0x8b {
		t.Error("the backup isn't compressed")
	}
	if got := backupFiles(t, dir); len(got) != 2 || got[0] != name || got[1] != name+oldSafetyImageRecord {
		t.Errorf("backups folder %v, want only the backup and its record", got)
	}
	df, err := ReadDataFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !df.holdsBackup(name) {
		t.Fatalf("the data folder doesn't hold %s", name)
	}
	for _, b := range df.backups {
		if b.name == name && (!b.pinned || b.reason != backupBeforeUpgrade || b.upgradeTo != "3.2.0" || b.record == nil) {
			t.Fatalf("read as %+v, want pinned, before the upgrade to 3.2.0, with its record", b)
		}
	}
}

// It is a VACUUM INTO copy: it holds what the database holds, the write-ahead log's latest changes included.
func TestOldSafetyBackupCopiesTheLatestData(t *testing.T) {
	_, dbPath, db := oldSafetyFolder(t)
	if _, err := db.Exec(`UPDATE config SET data = '{"latest":true}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		t.Fatalf("the test needs the change in the write-ahead log: %v", err)
	}
	p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	var got string
	if err := unpackedBackup(t, p).QueryRow(`SELECT data FROM config WHERE id = 1`).Scan(&got); err != nil || got != `{"latest":true}` {
		t.Fatalf("the copy's dashboards %q (%v)", got, err)
	}
}

// The sign-ins, the server's secrets, the admin's password and the unchecked addresses from a file are never in it;
// the checked ones and everything else are.
func TestOldSafetyBackupHoldsNoSignIns(t *testing.T) {
	_, dbPath, db := oldSafetyFolder(t)
	for _, s := range []string{
		`INSERT INTO users (id, username, password_hash, must_change_password) VALUES (1, 'admin', '$2a$10$hash', 1)`,
		`INSERT INTO sessions (id, user_id, expires_at) VALUES ('token', 1, '2099-01-01')`,
		`INSERT INTO server_secrets (name, value) VALUES ('csrf', x'00')`,
		`CREATE TABLE scan_file_entries (grp TEXT, name TEXT)`,
		`INSERT INTO scan_file_entries VALUES ('behind', 'a'), ('public', 'b'), ('lookup', 'c'), ('not-read', 'd'), ('found', 'e')`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	bdb := unpackedBackup(t, p)
	for q, want := range map[string]int{
		`SELECT count(*) FROM sessions`:                                                     0,
		`SELECT count(*) FROM server_secrets`:                                               0,
		`SELECT count(*) FROM users WHERE password_hash != '' OR must_change_password != 0`: 0,
		`SELECT count(*) FROM users WHERE username = 'admin'`:                               1,
		`SELECT count(*) FROM scan_file_entries`:                                            1,
		`SELECT count(*) FROM scan_file_entries WHERE grp = 'found'`:                        1,
	} {
		var n int
		if err := bdb.QueryRow(q).Scan(&n); err != nil || n != want {
			t.Errorf("%s = %d (%v), want %d", q, n, err, want)
		}
	}
	raw, _ := os.ReadFile(p)
	if bytes.Contains(raw, []byte("$2a$10$hash")) {
		t.Error("the password's hash is in the file")
	}
}

// The backgrounds list beside the database goes in; with none, the copy says there was none.
func TestOldSafetyBackupAddsTheBackgroundsList(t *testing.T) {
	for _, list := range []string{`{"backgrounds":["x"]}`, ""} {
		dir, dbPath, db := oldSafetyFolder(t)
		if list != "" {
			if err := os.WriteFile(filepath.Join(dir, "backgrounds.json"), []byte(list), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
		var present int
		var data string
		if err := unpackedBackup(t, p).QueryRow(`SELECT present, data FROM hops_backup_backgrounds WHERE id = 1`).Scan(&present, &data); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1, false: 0}[list != ""]; present != want || data != list {
			t.Errorf("list %q: present %d, data %q", list, present, data)
		}
	}
	// One that is there but can't be read fails the backup: none is kept.
	dir, dbPath, db := oldSafetyFolder(t)
	if err := os.Mkdir(filepath.Join(dir, "backgrounds.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OldSafetyBackup(db, dbPath, testUpgradeReason); err == nil || !strings.Contains(err.Error(), "backgrounds list") {
		t.Fatalf("an unreadable backgrounds list: %v", err)
	}
	if got := backupFiles(t, dir); len(got) != 0 {
		t.Fatalf("files kept after a failed backup: %v", got)
	}
}

// Its record of the pictures it uses is written beside it: each one in its folder now with its fingerprint, one that
// isn't there unresolved.
func TestOldSafetyBackupRecordsItsPictures(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icons", "here.png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE config SET data = '{"i":"/icons/here.png","b":"/backgrounds/gone.jpg","x":"/api/icons/dashboard/no.png"}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	raw, err := os.ReadFile(p + oldSafetyImageRecord)
	if err != nil {
		t.Fatal(err)
	}
	var rec oldSafetyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Version != 1 || len(rec.Images) != 1 || !isSHA256(rec.Images["icons/here.png"]) ||
		len(rec.Unresolved) != 1 || rec.Unresolved[0] != "backgrounds/gone.jpg" {
		t.Fatalf("record %+v", rec)
	}
}

// A damaged database is never backed up: refused, said as damaged, nothing written and no older backup deleted.
func TestOldSafetyBackupRefusesDamagedData(t *testing.T) {
	t.Run("missing tables", func(t *testing.T) {
		dir, dbPath, db := oldSafetyFolder(t)
		if _, err := db.Exec(`DROP TABLE app_settings`); err != nil {
			t.Fatal(err)
		}
		_, _, err := OldSafetyBackup(db, dbPath, testUpgradeReason)
		var dmg *OldDataDamaged
		if !errors.As(err, &dmg) || dmg.Reason != "part of what HOPS keeps in its database is missing" {
			t.Fatalf("got %v, want refused as damaged", err)
		}
		if got := backupFiles(t, dir); len(got) != 0 {
			t.Fatalf("files written: %v", got)
		}
	})
	t.Run("damaged pages", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "hops.db")
		db, err := sqlitefile.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		execScript(t, db, fixtureText(t, "v3.1.0.sql"))
		if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, strings.Repeat("x", 200000)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(dbPath, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteAt(bytes.Repeat([]byte{0xff}, 4096*8), 4096*2); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		old := filepath.Join(dir, oldBackupsDir, backupname.Prefix+"2026-01-01_00-00-00_startup.db")
		if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("an older backup"), 0o600); err != nil {
			t.Fatal(err)
		}
		db, err = sqlitefile.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		_, _, err = OldSafetyBackup(db, dbPath, testUpgradeReason)
		var dmg *OldDataDamaged
		if !errors.As(err, &dmg) || !strings.Contains(err.Error(), "so no backup was made and no older backup was deleted") {
			t.Fatalf("got %v, want refused as damaged", err)
		}
		if got := backupFiles(t, dir); len(got) != 1 || got[0] != filepath.Base(old) {
			t.Fatalf("backups folder after the refusal: %v", got)
		}
	})
}

// A check that couldn't run (here: out of time) still backs up, and marks the backup as made without a check.
func TestOldSafetyBackupUncheckedIsMarked(t *testing.T) {
	_, dbPath, db := oldSafetyFolder(t)
	old := oldSafetyCheckTimeout
	oldSafetyCheckTimeout = time.Nanosecond
	t.Cleanup(func() { oldSafetyCheckTimeout = old })
	p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	if _, err := os.Stat(p + oldSafetyUncheckedMark); err != nil {
		t.Fatalf("no mark: %v", err)
	}
	oldSafetyCheckTimeout = old
	if _, err := db.Exec(`UPDATE config SET data = '{"b":1}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	p2, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	if _, err := os.Stat(p2 + oldSafetyUncheckedMark); !os.IsNotExist(err) {
		t.Fatalf("a checked backup is marked: %v", err)
	}
}

// No older backup is ever deleted by it (the automatic clean-ups are held while it is made), however many there are.
func TestOldSafetyBackupHoldsTheCleanUps(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	if err := os.MkdirAll(filepath.Join(dir, oldBackupsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	var want []string
	for i := 0; i < 30; i++ {
		n := backupname.Prefix + time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC).Format("2006-01-02_15-04-05") + "_startup.db"
		if err := os.WriteFile(filepath.Join(dir, oldBackupsDir, n), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		want = append(want, n)
	}
	p, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	got := map[string]bool{}
	for _, n := range backupFiles(t, dir) {
		got[n] = true
	}
	for _, n := range want {
		if !got[n] {
			t.Errorf("older backup %s was deleted", n)
		}
	}
	if !got[filepath.Base(p)] {
		t.Error("the new backup isn't there")
	}
}

// A step that fails keeps no backup, no record and no temporary file. The mark of a backup made without a check is one
// of its steps (b6a2 ruling F2): a backup whose mark can't be written would pass as checked, so it is a failed backup.
func TestOldSafetyBackupFailedStepKeepsNothing(t *testing.T) {
	for _, step := range []string{"scrub", "compress", "mark"} {
		dir, dbPath, db := oldSafetyFolder(t)
		boom := errors.New("disk said no")
		switch step {
		case "mark":
			prevTimeout, prevMark := oldSafetyCheckTimeout, oldSafetyWriteMark
			oldSafetyCheckTimeout = time.Nanosecond // the check can't run, so the backup is made unchecked
			oldSafetyWriteMark = func(string) error { return boom }
			t.Cleanup(func() { oldSafetyCheckTimeout, oldSafetyWriteMark = prevTimeout, prevMark })
		case "scrub":
			prev := oldSafetyScrub
			oldSafetyScrub = func(string) error { return boom }
			t.Cleanup(func() { oldSafetyScrub = prev })
		case "compress":
			prev := oldSafetyGzip
			oldSafetyGzip = func(string, string) error { return boom }
			t.Cleanup(func() { oldSafetyGzip = prev })
		}
		if _, _, err := OldSafetyBackup(db, dbPath, testUpgradeReason); !errors.Is(err, boom) {
			t.Fatalf("%s: %v", step, err)
		}
		if got := backupFiles(t, dir); len(got) != 0 {
			t.Fatalf("%s: files kept: %v", step, got)
		}
		oldSafetyScrub, oldSafetyGzip = scrubOldFormFile, oldSafetyGzipFile
	}
}

// The mark that can't be written is said as a failed backup (the start refuses with its backup-failed words), and a
// mark that was partly written is not left beside nothing.
func TestOldSafetyBackupMarkFailureKeepsNoPartMark(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	prevTimeout, prevMark := oldSafetyCheckTimeout, oldSafetyWriteMark
	t.Cleanup(func() { oldSafetyCheckTimeout, oldSafetyWriteMark = prevTimeout, prevMark })
	oldSafetyCheckTimeout = time.Nanosecond
	boom := errors.New("disk full")
	oldSafetyWriteMark = func(path string) error {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return boom // written, then failed (as a full disk can)
	}
	if _, _, err := OldSafetyBackup(db, dbPath, testUpgradeReason); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the mark's failure", err)
	}
	if got := backupFiles(t, dir); len(got) != 0 {
		t.Fatalf("files kept: %v", got)
	}
}

// Ported from database's TestCreateBackupUnlessCurrent_SkipsWhenNewestCopyIsIdentical: the newest copy for the reason
// is used again while it holds the same data; changed data, or another reason, takes a new copy.
func TestOldSafetyBackupSkipsWhenNewestCopyIsIdentical(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	p1, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if existing {
		t.Fatal("first: existing")
	}
	p2, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if !existing || p2 != p1 {
		t.Fatalf("second: existing=%v p1=%s p2=%s", existing, p1, p2)
	}
	// Changed data: a new copy is taken.
	if _, err := db.Exec(`UPDATE config SET data = '{"a":2}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	p3, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if existing || p3 == p1 {
		t.Fatalf("third: existing=%v", existing)
	}
	// A different reason never matches another reason's copy.
	if _, existing := mustSafety(t, db, dbPath, "pre-v3-migration"); existing {
		t.Fatal("other reason: existing")
	}
	n := 0
	for _, f := range backupFiles(t, dir) {
		if strings.HasSuffix(f, backupname.CompressedSuffix) {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("backups = %d, want 3", n)
	}
}

// Ported from TestCreateBackupUnlessCurrent_SettingsChangeTakesNewCopy: a copy is used again only when it holds the
// same settings as well as the same dashboards.
func TestOldSafetyBackupSettingsChangeTakesNewCopy(t *testing.T) {
	_, dbPath, db := oldSafetyFolder(t)
	p1, _ := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (key, value) VALUES ('test.key', 'changed')`); err != nil {
		t.Fatal(err)
	}
	p2, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if existing || p2 == p1 {
		t.Fatalf("after a settings change: existing=%v p1=%s p2=%s, want a new copy", existing, p1, p2)
	}
}

// A05-2: after an upgrade that stopped, what the admin then adds or changes in the older HOPS besides dashboards and
// settings (icons, icon categories, detectors, backgrounds) is in the next try's copy: the earlier one, without it, is
// never used again. Nothing changed: it is.
func TestOldSafetyBackupIconsBackgroundsAndDetectorsTakeANewCopy(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	putBackgrounds := func(list string) {
		if err := os.WriteFile(filepath.Join(dir, oldSafetyBackgroundsFile), []byte(list), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	last, _ := mustSafety(t, db, dbPath, testUpgradeReason)
	for _, c := range []struct {
		what   string
		change func()
	}{
		{"an icon added", func() {
			mustExec(t, db, `INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('upload-1', 'Mine', '', 'containers', '/icons/a.png', 0)`)
		}},
		{"an icon renamed", func() { mustExec(t, db, `UPDATE icons SET name = 'Ours' WHERE id = 'upload-1'`) }},
		{"an icon category added", func() {
			mustExec(t, db, `INSERT INTO icon_categories (id, name, icon, order_num) VALUES ('mine', 'Mine', 'mdi:star', 99)`)
		}},
		{"a detector added", func() { mustExec(t, db, `INSERT INTO user_detectors (id, name) VALUES ('nas', 'NAS')`) }},
		{"the first background added", func() { putBackgrounds(`{"images":[{"id":"b"}]}`) }},
		{"another background added", func() { putBackgrounds(`{"images":[{"id":"b"},{"id":"c"}]}`) }},
	} {
		c.change()
		p, existing := mustSafety(t, db, dbPath, testUpgradeReason)
		if existing || p == last {
			t.Errorf("%s: the earlier copy, without it, was used again", c.what)
		}
		if again, existing := mustSafety(t, db, dbPath, testUpgradeReason); !existing || again != p {
			t.Errorf("%s: nothing changed since, yet another copy was made", c.what)
		}
		last = p
	}
}

// Ported from TestCreateBackupUnlessCurrent_UnreadableCopyTakesNewCopyAndWarns: a copy that can't be read is never
// trusted: a new copy is taken and the read failure is logged at WARN.
func TestOldSafetyBackupUnreadableCopyTakesNewCopyAndWarns(t *testing.T) {
	_, dbPath, db := oldSafetyFolder(t)
	p1, _ := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if err := os.WriteFile(p1, []byte("not a database, just some bytes that are long enough to look like a header"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	p2, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if existing || p2 == p1 {
		t.Fatalf("unreadable copy: existing=%v p1=%s p2=%s, want a new copy", existing, p1, p2)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), filepath.Base(p1)) {
		t.Errorf("no WARN naming the unreadable copy; log:\n%s", buf.String())
	}
}

// Ported from signins_test's TestCreateBackupUnlessCurrent_OldCopyWithSignInsNotReused: a copy made before backups
// left out sign-ins never stands in for a new one: a new, scrubbed copy is taken, and that one is used again.
func TestOldSafetyBackupOldCopyWithSignInsNotReused(t *testing.T) {
	dir, dbPath, db := oldSafetyFolder(t)
	if _, err := db.Exec(`INSERT INTO users (id, username, password_hash) VALUES (1, 'admin', ''); INSERT INTO sessions (id, user_id, expires_at) VALUES ('token', 1, '2099-01-01')`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, oldBackupsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, oldBackupsDir, backupname.Prefix+"2026-01-01_00-00-00_pre-3.2-upgrade"+backupname.Suffix)
	if _, err := db.Exec("VACUUM INTO '" + strings.ReplaceAll(old, "'", "''") + "'"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(old, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	p, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if existing || p == old {
		t.Fatal("the old copy holding sign-ins was reused")
	}
	var n int
	if err := unpackedBackup(t, p).QueryRow(`SELECT count(*) FROM sessions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the new copy holds %d sign-ins (%v)", n, err)
	}
	p2, existing := mustSafety(t, db, dbPath, "pre-3.2-upgrade")
	if !existing || p2 != p {
		t.Fatalf("the scrubbed copy was not reused: existing=%v", existing)
	}
}
