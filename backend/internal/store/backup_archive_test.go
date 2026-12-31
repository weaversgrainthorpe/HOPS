package store

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The download archive and Add a backup from a file (plan phase 3.6a).

var testLimits = UploadLimits{Total: 64 << 20}

func buildArchive(t *testing.T, f *backupFixture, name string) []byte {
	t.Helper()
	path, _, done, err := f.s.BuildArchive(context.Background(), name)
	if err != nil {
		t.Fatalf("BuildArchive: %v", err)
	}
	defer done()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func zipEntries(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

// rezip writes the entries as a new archive, after change has had its way with them.
func rezip(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// wantChanged: refused in the one plain sentence for a changed or damaged archive, with what exactly in the
// technical part (the log) only.
func wantChanged(t *testing.T, err error, technical string) {
	t.Helper()
	var nu *NotUsableBackup
	if !errors.As(err, &nu) || nu.Why != archiveChanged || nu.Err == nil || !strings.Contains(nu.Err.Error(), technical) {
		t.Fatalf("got %v; want the changed-or-damaged refusal, its technical part saying %q", err, technical)
	}
	if strings.Contains(nu.Why, "SHA-256") || strings.Contains(nu.Why, "manifest") || strings.Contains(nu.Why, "fingerprint") {
		t.Fatalf("jargon in the plain words: %q", nu.Why)
	}
}

func wantNotUsable(t *testing.T, err error, words string) {
	t.Helper()
	var nu *NotUsableBackup
	if !errors.As(err, &nu) || !strings.Contains(nu.Why, words) {
		t.Fatalf("got %v; want a refusal saying %q", err, words)
	}
}

func TestABackupDownloadsWithItsPicturesAndComesBackWithItsOwnTime(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("the download left files behind: %v", got)
	}
	entries := zipEntries(t, raw)
	pic := "pictures/" + f.sha + ".png"
	if len(entries) != 3 || entries["hops.db"] == nil || entries["manifest.json"] == nil || !bytes.Equal(entries[pic], pngBytes("router")) {
		t.Fatalf("archive entries: %v", keysOf(entries))
	}
	var man ArchiveManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatal(err)
	}
	if man.Format != "hops-backup-archive" || man.FormatVersion != 2 || man.Backup != b.FileName ||
		man.BackupCreatedAt != hopstime.MillisText(b.MadeAt) || len(man.Files) != 2 || len(man.Missing) != 0 || man.HOPSVersion == "" {
		t.Fatalf("manifest: %+v", man)
	}
	// HOPS forgets the picture entirely: the icon, the backup, then the sweep.
	mustExec(t, f.db, `DELETE FROM icons`)
	if _, err := f.s.Delete(ctx, b.FileName); err != nil {
		t.Fatal(err)
	}
	if got := pictureFiles(t, f.p.Dir()); len(got) != 0 {
		t.Fatalf("the picture should be gone: %v", got)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	a := added.Backup
	if a.Reason != backupAdded || !a.Pinned || a.MadeAt != b.MadeAt || a.AddedAt <= b.MadeAt || added.NoPictures ||
		added.Pictures != 1 || added.OldForm != "" {
		t.Fatalf("added: %+v (the made-at time must be the backup's own: %d)", added, b.MadeAt)
	}
	if !strings.HasSuffix(a.FileName, "_uploaded.db.gz") {
		t.Fatalf("name %q", a.FileName)
	}
	if got := pictureFiles(t, f.p.Dir()); !slices.Equal(got, []string{f.sha + ".png"}) {
		t.Fatalf("the picture didn't come back: %v", got)
	}
	pics, err := BackupPictures(ctx, f.db, a.ID)
	if err != nil || !slices.Equal(pics, []string{f.sha}) {
		t.Fatalf("the pictures of the added backup: %v, %v", pics, err)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{a.FileName}) {
		t.Fatalf("the upload left files behind: %v", got)
	}
}

func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestAFileThatIsntAUsableBackupIsRefusedSayingWhich(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	entries := func() map[string][]byte { return zipEntries(t, raw) }
	before := count(t, f.db, `SELECT count(*) FROM backups`)

	// Not a database at all.
	_, err := f.s.AddFromFile(ctx, strings.NewReader("these are my notes, not a database"), testLimits)
	wantNotUsable(t, err, "this file is not a HOPS backup")

	// A SQLite database that isn't HOPS's.
	other := filepath.Join(t.TempDir(), "other.db")
	odb, err := sql.Open("sqlite", "file:"+other)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, odb, `CREATE TABLE recipes (id INTEGER PRIMARY KEY, name TEXT)`)
	_ = odb.Close()
	otherRaw, _ := os.ReadFile(other)
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(otherRaw), testLimits)
	wantNotUsable(t, err, "this file is not a HOPS backup")

	// Damaged: a compressed file cut short.
	gz, _ := os.ReadFile(filepath.Join(f.s.Dir(), b.FileName))
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(gz[:len(gz)/2]), testLimits)
	wantNotUsable(t, err, "this compressed file is damaged")

	// The archives below hold the same database as b, which is listed: each one's own refusal is what is said (the
	// file's checks come before the duplicate check).

	// Its database changed after the manifest was written (a picture that changed is left out instead: round 29,
	// TestABackupWithABrokenPictureIsAcceptedWithoutIt).
	e := entries()
	e[archiveDBName] = append([]byte{}, e[archiveDBName]...)
	e[archiveDBName][100] ^= 0xff
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantChanged(t, err, "doesn't match its SHA-256 in the manifest")

	// A path that leaves its folder.
	e = entries()
	e["../../evil.png"] = []byte("x")
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantChanged(t, err, "leaves its folder")

	// An archive from a newer HOPS.
	e = entries()
	var man map[string]any
	if err := json.Unmarshal(e["manifest.json"], &man); err != nil {
		t.Fatal(err)
	}
	man["formatVersion"] = 3
	e["manifest.json"], _ = json.Marshal(man)
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantNotUsable(t, err, "it was made by a newer HOPS; update this HOPS first")

	// Larger than the limit.
	small := testLimits
	small.Total = 100
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(raw), small)
	wantNotUsable(t, err, "larger than")

	// Nothing was stored by any of them, and nothing left behind.
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("%d backups after the refusals, want %d", n, before)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("files left behind: %v", got)
	}
}

func TestABackupFromANewerHOPSIsRefused(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `UPDATE data_facts SET last_run_version = '99.0.0'`)
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	_, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	wantNotUsable(t, err, "it was made by a newer HOPS (99.0.0); update this HOPS first")
}

func TestABareDatabaseIsAddedAndSaidToHaveNoPictures(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	gz, err := os.ReadFile(filepath.Join(f.s.Dir(), b.FileName))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `UPDATE backups SET content_sha256 = '0000000000000000000000000000000000000000000000000000000000000000'`) // else refused as a backup HOPS already has
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(gz), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	if !added.NoPictures || added.Backup.Reason != backupAdded || added.Backup.AddedAt != added.Backup.MadeAt {
		t.Fatalf("added: %+v", added)
	}
	// The picture it needs is still in HOPS, so it is recorded as needed (and kept while this backup is).
	pics, err := BackupPictures(ctx, f.db, added.Backup.ID)
	if err != nil || !slices.Equal(pics, []string{f.sha}) {
		t.Fatalf("the backup's pictures: %v, %v", pics, err)
	}
}

func TestABackupWhoseFileIsDamagedIsMarkedWhenDownloaded(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	path := filepath.Join(f.s.Dir(), b.FileName)
	gz, _ := os.ReadFile(path)
	if err := os.WriteFile(path, gz[:len(gz)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := f.s.BuildArchive(ctx, b.FileName)
	var dmg *DamagedBackup
	if !errors.As(err, &dmg) {
		t.Fatalf("BuildArchive = %v; want DamagedBackup", err)
	}
	got, err := f.s.ByName(ctx, b.FileName)
	if err != nil || got.DamagedAt == 0 || got.DamageDetail == "" {
		t.Fatalf("the backup isn't marked damaged: %+v, %v", got, err)
	}
	if left := backupFilesIn(t, f.s.Dir()); !slices.Equal(left, []string{b.FileName}) {
		t.Fatalf("the failed download left files behind: %v", left)
	}
}

func TestAnOldBackupIsAddedScrubbedWithItsPictureNamesKept(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	// A 3.1-form database, as its backups held it, still with a password and a sign-in.
	old := filepath.Join(t.TempDir(), "old.db")
	odb, err := sql.Open("sqlite", "file:"+old)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT NOT NULL)`,
		`INSERT INTO config VALUES (1, '{"schemaVersion":3,"layoutVersion":2,"dashboards":[]}')`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, password_hash TEXT, must_change_password INTEGER)`,
		`INSERT INTO users VALUES (1, 'admin', 'old-secret-hash', 1)`,
		`CREATE TABLE sessions (token TEXT PRIMARY KEY)`,
		`INSERT INTO sessions VALUES ('signed-in')`,
		`CREATE TABLE server_secrets (name TEXT PRIMARY KEY, value BLOB)`,
		`INSERT INTO server_secrets VALUES ('csrf', x'00')`,
		`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	} {
		mustExec(t, odb, q)
	}
	_ = odb.Close()
	dbRaw, _ := os.ReadFile(old)
	icon := pngBytes("old-icon")
	man := ArchiveManifest{Format: archiveFormat, FormatVersion: 1, HOPSVersion: "3.1.0", CreatedAt: "2026-10-01T10:00:00Z",
		Backup: "hops-backup-2026-10-01_09-00-00Z_manual.db", BackupCreatedAt: "2026-10-01T09:00:00Z", Missing: []string{},
		Files: []ArchiveFile{{Path: "hops.db", Size: int64(len(dbRaw)), SHA256: fingerprint(dbRaw)},
			{Path: "icons/router.png", Size: int64(len(icon)), SHA256: fingerprint(icon)}}}
	manRaw, _ := json.Marshal(man)
	raw := rezip(t, map[string][]byte{"hops.db": dbRaw, "icons/router.png": icon, "manifest.json": manRaw})

	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if added.OldForm != string(OldHOPS3) || added.Pictures != 1 || added.NoPictures {
		t.Fatalf("added: %+v", added)
	}
	if want, _ := hopstime.ParseMillisText("2026-10-01T09:00:00.000Z"); added.Backup.MadeAt != want {
		t.Fatalf("made at %d, want the archive's own time %d", added.Backup.MadeAt, want)
	}
	pics, err := BackupPictures(ctx, f.db, added.Backup.ID)
	if err != nil || !slices.Equal(pics, []string{fingerprint(icon)}) {
		t.Fatalf("the backup's pictures: %v, %v", pics, err)
	}
	plain := filepath.Join(t.TempDir(), "plain.db")
	if err := gunzipTo(filepath.Join(f.s.Dir(), added.Backup.FileName), plain, 0); err != nil {
		t.Fatal(err)
	}
	c, err := openCopyReadOnly(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for q, want := range map[string]int{
		`SELECT count(*) FROM sessions`:                        0,
		`SELECT count(*) FROM server_secrets`:                  0,
		`SELECT count(*) FROM users WHERE password_hash != ''`: 0,
		`SELECT count(*) FROM users`:                           1,
		`SELECT count(*) FROM hops_backup_picture_names WHERE path = 'icons/router.png' AND sha256 = '` + fingerprint(icon) + `'`: 1,
	} {
		if n := count(t, c, q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
	stored, _ := os.ReadFile(plain)
	if bytes.Contains(stored, []byte("old-secret-hash")) || bytes.Contains(stored, []byte("signed-in")) {
		t.Fatal("the stored backup still holds the password or a sign-in")
	}

	// Its download, added back after the backup is deleted here (moving HOPS to a new machine, say), still says
	// which picture each old address was: the names come with the backup, never from the download's own entries.
	down := buildArchive(t, f, added.Backup.FileName)
	if _, err := f.s.Delete(ctx, added.Backup.FileName); err != nil {
		t.Fatal(err)
	}
	again, err := f.s.AddFromFile(ctx, bytes.NewReader(down), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile of the download: %v", err)
	}
	if again.OldForm != string(OldHOPS3) || again.Pictures != 1 {
		t.Fatalf("added back: %+v", again)
	}
	plain2 := filepath.Join(t.TempDir(), "plain2.db")
	if err := gunzipTo(filepath.Join(f.s.Dir(), again.Backup.FileName), plain2, 0); err != nil {
		t.Fatal(err)
	}
	c2, err := openCopyReadOnly(plain2)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if n := count(t, c2, `SELECT count(*) FROM hops_backup_picture_names WHERE path = 'icons/router.png' AND sha256 = '`+fingerprint(icon)+`'`); n != 1 {
		t.Fatalf("after the round trip the old address icons/router.png is no longer named (%d rows)", n)
	}
	if n := count(t, c2, `SELECT count(*) FROM hops_backup_picture_names`); n != 1 {
		t.Fatalf("after the round trip the names table holds %d rows, want only the old address", n)
	}
}

// Downloading a backup whose file has gone says so, and what to do: never "check the disk has room".
func TestADownloadOfABackupWhoseFileIsGoneSaysSo(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	if err := os.Remove(filepath.Join(f.s.Dir(), b.FileName)); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := f.s.BuildArchive(context.Background(), b.FileName)
	var fl *Failure
	if !errors.As(err, &fl) || !strings.Contains(fl.What, "isn't in HOPS's backups folder any more") || strings.Contains(fl.What, "room") {
		t.Fatalf("got %v; want the file-gone words", err)
	}
}

// An added backup whose file doesn't say when it was made (a bare database; a manifest time missing, unreadable
// or still to come) is listed as made when it was added, says so, and is counted as the oldest: unpinned, it is
// the first the clean-up deletes, never a newer backup in its stead.
func TestAnAddedBackupWithNoKnownTimeIsSaidAndCountedOldest(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	entries := zipEntries(t, raw)
	for _, when := range []string{"not a time", "2099-01-01T00:00:00Z", ""} {
		var man ArchiveManifest
		if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
			t.Fatal(err)
		}
		man.BackupCreatedAt = when
		e := map[string][]byte{}
		for k, v := range entries {
			e[k] = v
		}
		e["manifest.json"], _ = json.Marshal(man)
		mustExec(t, f.db, `UPDATE backups SET content_sha256 = '0000000000000000000000000000000000000000000000000000000000000000'`) // the same database each time: else refused as one HOPS has
		added, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
		if err != nil {
			t.Fatalf("%q: %v", when, err)
		}
		if !added.MadeAtUnknown || !added.Backup.MadeAtUnknown || added.Backup.MadeAt != added.Backup.AddedAt {
			t.Fatalf("%q: added %+v", when, added)
		}
		if err := f.s.SetPinned(ctx, added.Backup.FileName, false); err != nil {
			t.Fatal(err)
		}
	}
	// Three unknown-time backups, unpinned, then newer automatic ones: with three kept, the unknown ones go first.
	f.keep = 3
	var auto []string
	for range 3 {
		auto = append(auto, f.make(t, backupStartup).FileName)
	}
	list, err := ListBackups(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if x.MadeAtUnknown {
			t.Fatalf("an unknown-time backup was kept over a newer one: %+v", list)
		}
	}
	names := map[string]bool{}
	for _, x := range list {
		names[x.FileName] = true
	}
	for _, n := range auto {
		if !names[n] {
			t.Fatalf("the newer backup %s was deleted: %+v", n, list)
		}
	}
}

// Owner 2026-12-05: "Refuse, name the existing one". A file whose database a listed backup holds is refused,
// naming that backup, whatever the file's name or form (the download, or the backups folder's own .db.gz), and
// nothing is stored. The print is kept on the row when the backup is made (no backup is unpacked to compare).
func TestAddingABackupHOPSAlreadyHasIsRefusedNamingIt(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	if len(b.ContentSHA256) != 64 {
		t.Fatalf("a backup made has no content print: %q", b.ContentSHA256)
	}
	other := f.make(t, backupStartup) // the same data: the newest one holding it is named
	raw := buildArchive(t, f, b.FileName)
	gz, err := os.ReadFile(filepath.Join(f.s.Dir(), b.FileName))
	if err != nil {
		t.Fatal(err)
	}
	before := count(t, f.db, `SELECT count(*) FROM backups`)
	files := backupFilesIn(t, f.s.Dir())
	for what, file := range map[string][]byte{"the download": raw, "the .db.gz, under any name": gz} {
		_, err := f.s.AddFromFile(ctx, bytes.NewReader(file), testLimits)
		var dup *DuplicateBackup
		if !errors.As(err, &dup) || dup.Existing.FileName != other.FileName || dup.Existing.Reason != backupStartup {
			t.Fatalf("%s: got %v; want refused as a backup HOPS already has (%s)", what, err, other.FileName)
		}
		if !strings.Contains(err.Error(), hopstime.Words(time.UnixMilli(other.MadeAt))) {
			t.Fatalf("%s: the refusal doesn't name its time to the second: %v", what, err)
		}
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("%d backups after the refusals, want %d", n, before)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, files) {
		t.Fatalf("files after the refusals: %v, want %v", got, files)
	}
	// Different data is not a match.
	mustExec(t, f.db, `UPDATE settings SET date_style = 'iso'`)
	c := f.make(t, backupByYou)
	if c.ContentSHA256 == b.ContentSHA256 {
		t.Fatal("different data, same print")
	}
}

// A file HOPS can't read through to compare is refused, saying so: never added unchecked, never called a duplicate.
func TestAnAddWhoseContentCantBeReadIsRefusedSayingSo(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	mustExec(t, f.db, `DELETE FROM backups`)
	before := backupFilesIn(t, f.s.Dir())
	f.s.SetHooks(BackupHooks{ReadContent: func() error { return errors.New("disk I/O error") }})
	_, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	var fail *Failure
	var dup *DuplicateBackup
	if !errors.As(err, &fail) || errors.As(err, &dup) || !strings.Contains(fail.What, "can't tell whether it already has it, and nothing was added") {
		t.Fatalf("got %v", err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 0 {
		t.Fatalf("%d backups added", n)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, before) {
		t.Fatalf("files: %v", got)
	}
}

// A damaged download of a backup HOPS lists is refused as damaged, never as "already has it": the file's own checks
// come before the duplicate check (the controller's ruling on review N1, 2026-12-05).
func TestADamagedCopyOfAListedBackupIsRefusedAsDamaged(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	e := zipEntries(t, buildArchive(t, f, b.FileName))
	e[archiveDBName] = append([]byte{}, e[archiveDBName]...) // its database damaged (a picture's damage is left out: round 29)
	e[archiveDBName][100] ^= 0xff
	_, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantChanged(t, err, "doesn't match its SHA-256 in the manifest")
}

// A backup added with no known making time is never named by a time as if it were made then (layout review #14,
// Task 5.A3b): its download's manifest carries no making time (adding it back keeps it unknown, never the added time
// passed off as real), and the refusal of a file HOPS already has, and a clean-up that can't delete it, say when it
// was added and that HOPS couldn't tell when it was made.
func TestAnAddedBackupWithNoKnownTimeIsNeverNamedByAMadeUpTime(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	entries := zipEntries(t, buildArchive(t, f, b.FileName))
	var man ArchiveManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatal(err)
	}
	man.BackupCreatedAt = ""
	entries["manifest.json"], _ = json.Marshal(man)
	if _, err := f.s.Delete(ctx, b.FileName); err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, entries)), testLimits)
	if err != nil || !added.Backup.MadeAtUnknown {
		t.Fatalf("added %+v, %v; want a backup with no known time", added, err)
	}
	u := added.Backup
	addedWords := "added on " + hopstime.Words(time.UnixMilli(u.AddedAt)) + " (HOPS couldn't tell when it was made)"

	raw := buildArchive(t, f, u.FileName)
	var again ArchiveManifest
	if err := json.Unmarshal(zipEntries(t, raw)["manifest.json"], &again); err != nil {
		t.Fatal(err)
	}
	if again.BackupCreatedAt != "" {
		t.Errorf("its download says it was made at %q; want no making time", again.BackupCreatedAt)
	}

	_, err = f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	var dup *DuplicateBackup
	if !errors.As(err, &dup) || !strings.Contains(err.Error(), "HOPS already has this backup, "+addedWords) ||
		strings.Contains(err.Error(), "made at") {
		t.Errorf("adding it again: %v; want it named as %q", err, addedWords)
	}

	if err := f.s.SetPinned(ctx, u.FileName, false); err != nil {
		t.Fatal(err)
	}
	f.keep = 1
	f.s.SetHooks(BackupHooks{Remove: func(path string) error {
		if filepath.Base(path) == u.FileName {
			return os.ErrPermission
		}
		return os.Remove(path)
	}})
	if _, err := f.s.Make(ctx, backupStartup, ""); err != nil { // the backup is made; its clean-up can't delete u
		t.Fatal(err)
	}
	_, err = f.s.CleanupConfirmed(ctx, []string{u.FileName})
	var fail *Failure
	if !errors.As(err, &fail) || !strings.Contains(fail.What, "couldn't delete the old backup "+addedWords) {
		t.Errorf("a clean-up that can't delete it: %v; want it named as %q", err, addedWords)
	}
	if fact := f.s.Facts().Rotation; fact == nil || len(fact.Failed) != 1 || !fact.Failed[0].MadeAtUnknown {
		t.Errorf("the clean-up's fact doesn't say its time isn't known: %+v", fact)
	}
}

// IsBackupArchive knows HOPS's own backup archive, an earlier release's and a newer one's too, by its manifest; never
// another zip, a cut-off one, or something that isn't a zip.
func TestIsBackupArchive(t *testing.T) {
	zipOf := func(files map[string]string) []byte {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for name, text := range files {
			w, err := zw.Create(name)
			if err == nil {
				_, err = w.Write([]byte(text))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	backup := func(version string) []byte {
		return zipOf(map[string]string{"hops.db": "x", "manifest.json": `{"format":"hops-backup-archive","formatVersion":` + version + `}`})
	}
	for name, tc := range map[string]struct {
		data []byte
		want bool
	}{
		"this HOPS's":               {backup("2"), true},
		"an earlier HOPS's":         {backup("1"), true},
		"a newer HOPS's":            {backup("9"), true},
		"cut off":                   {backup("2")[:60], false},
		"another app's manifest":    {zipOf(map[string]string{"manifest.json": `{"format":"other"}`}), false},
		"a manifest that isn't one": {zipOf(map[string]string{"manifest.json": "not json"}), false},
		"no manifest":               {zipOf(map[string]string{"hops.db": "x"}), false},
		"not a zip":                 {[]byte(`{"format":"hops-backup-archive"}`), false},
		"empty":                     {nil, false},
	} {
		if got := IsBackupArchive(tc.data); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// Task 9.01 (A01-7): a pictures folder HOPS can't look in isn't a backup with no pictures: HOPS says it couldn't look.
func TestADownloadsPicturesHOPSCantLookForArentSaidAsMissing(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	if err := os.Rename(f.p.Dir(), f.p.Dir()+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.p.Dir(), []byte("a file where the folder was"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing, err := f.s.MissingPictures(context.Background(), b.FileName)
	var fl *Failure
	if !errors.As(err, &fl) || fl.What != picturesNotLookedAt || len(missing) != 0 {
		t.Fatalf("missing %v, %v; want it said that HOPS couldn't look", missing, err)
	}
	fl = nil
	if _, _, _, err := f.s.BuildArchive(context.Background(), b.FileName); !errors.As(err, &fl) || fl.What != picturesNotLookedAt {
		t.Fatalf("the download itself: %v; want it said that HOPS couldn't look", err)
	}
}

// Task 9.01 (A01-4): a picture whose file was changed since HOPS stored it is left out of the download, as a missing one
// is, and said the same way before it: 1 such picture never keeps the whole backup from being downloaded.
func TestADownloadLeavesOutAPictureThatWasChangedAndSaysSo(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	changed := pngBytes("router")
	changed[len(changed)-1] ^= 1 // the same size: only its fingerprint tells
	if err := os.WriteFile(filepath.Join(f.p.Dir(), f.sha+".png"), changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if missing, err := f.s.MissingPictures(ctx, b.FileName); err != nil || !slices.Equal(missing, []string{f.sha + ".png"}) {
		t.Errorf("said before the download: %v, %v; want the changed picture", missing, err)
	}
	raw := buildArchive(t, f, b.FileName)
	e := zipEntries(t, raw)
	var man ArchiveManifest
	if err := json.Unmarshal(e[archiveManifest], &man); err != nil {
		t.Fatal(err)
	}
	pic := archivePictures + f.sha + ".png"
	if len(e) != 2 || e[archiveDBName] == nil || !slices.Equal(man.Missing, []string{pic}) {
		t.Fatalf("the download holds %v, listed as left out %v; want the database, and the picture listed", keysOf(e), man.Missing)
	}
	other := newBackupFixtureWithout(t)
	added, err := other.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	wantAddedWithout(t, other, added, err, 1, f.sha)
}
