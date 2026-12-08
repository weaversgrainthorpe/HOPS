package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Fix round 24 (owner, 2026-12-08): "it is not up to hops to prevent or try and repair stupidity - if a backup is
// corrupt it should be declared such and not be imported". A backup archive with a picture missing from inside it, or
// holding something that isn't a real picture, is refused as damaged: nothing is stored, and one plain message says to
// use an undamaged copy. And "restore should override these limits": a picture inside a backup is never refused for
// its size; the one limit is the whole file's.

// setManifest rewrites the archive's manifest with change applied.
func setManifest(t *testing.T, e map[string][]byte, change func(m *ArchiveManifest)) {
	t.Helper()
	var m ArchiveManifest
	if err := json.Unmarshal(e[archiveManifest], &m); err != nil {
		t.Fatal(err)
	}
	change(&m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	e[archiveManifest] = raw
}

// wantRefusedAsDamaged: refused in the one plain sentence for a damaged archive, and nothing stored or left behind.
func wantRefusedAsDamaged(t *testing.T, f *backupFixture, err error, technical string, backupsBefore int, filesBefore []string) {
	t.Helper()
	wantChanged(t, err, technical)
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != backupsBefore {
		t.Errorf("%d backups after the refusal, want %d", n, backupsBefore)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, filesBefore) {
		t.Errorf("files after the refusal: %v, want %v", got, filesBefore)
	}
}

// The plain words say the file is damaged or incomplete and to use an undamaged copy, from the HOPS it came from.
func TestTheDamagedBackupWordsSayWhatToDo(t *testing.T) {
	for _, w := range []string{"damaged or incomplete", "undamaged copy", "Settings › Backups", "download it again"} {
		if !strings.Contains(archiveChanged, w) {
			t.Errorf("%q doesn't say %q", archiveChanged, w)
		}
	}
}

// A manifest that lists a picture as not in the archive (the HOPS that made it didn't have its file): damaged.
func TestABackupMadeWithoutOneOfItsPicturesIsRefusedAsDamaged(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	e := zipEntries(t, buildArchive(t, f, b.FileName))
	setManifest(t, e, func(m *ArchiveManifest) { m.Missing = append(m.Missing, "pictures/"+strings.Repeat("a", 64)+".png") })
	mustExec(t, f.db, `DELETE FROM backups`) // so the archive isn't a duplicate of a listed backup
	files := backupFilesIn(t, f.s.Dir())
	_, err := f.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	wantRefusedAsDamaged(t, f, err, "says it was made without", 0, files)
}

// A picture inside the archive that isn't a real picture (its manifest matches it): damaged, never skipped.
func TestABackupHoldingSomethingThatIsntAPictureIsRefusedAsDamaged(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	e := zipEntries(t, buildArchive(t, f, b.FileName))
	pic := "pictures/" + f.sha + ".png"
	fake := []byte("these are my notes, not a picture")
	delete(e, pic)
	name := "pictures/" + fingerprint(fake) + ".png"
	e[name] = fake
	setManifest(t, e, func(m *ArchiveManifest) {
		for i := range m.Files {
			if m.Files[i].Path == pic {
				m.Files[i] = ArchiveFile{Path: name, Size: int64(len(fake)), SHA256: fingerprint(fake)}
			}
		}
	})
	mustExec(t, f.db, `DELETE FROM backups`)
	files := backupFilesIn(t, f.s.Dir())
	_, err := f.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	wantRefusedAsDamaged(t, f, err, "isn't a picture HOPS can use", 0, files)
}

// A backup in this HOPS's form whose database uses a picture that isn't in the archive (nor in HOPS): incomplete.
func TestABackupWithoutAPictureItUsesIsRefusedAsDamaged(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	extra := pngBytes("extra")
	if _, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: extra, Name: "Extra"}); err != nil {
		t.Fatal(err)
	}
	b := f.make(t, backupByYou)
	e := zipEntries(t, buildArchive(t, f, b.FileName))
	gone := "pictures/" + fingerprint(extra) + ".png"
	if e[gone] == nil {
		t.Fatalf("the archive has no %s: the check would pass on anything", gone)
	}
	delete(e, gone)
	setManifest(t, e, func(m *ArchiveManifest) {
		m.Files = slices.DeleteFunc(m.Files, func(a ArchiveFile) bool { return a.Path == gone })
	})
	other := newBackupFixture(t) // has the router picture, not the extra one
	files := backupFilesIn(t, other.s.Dir())
	_, err := other.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantRefusedAsDamaged(t, other, err, "uses a picture the archive doesn't hold", 0, files)
}

// A picture inside a backup larger than an icon or background may be when added on its own is kept: the whole file's
// limit is the one limit.
func TestAPictureInABackupIsNeverRefusedForItsSize(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	dbRaw := oldFormDatabase(t)
	big := append(pngBytes("big"), make([]byte, 3<<20)...) // larger than both the icon and the background maximum
	if int64(len(big)) <= 2<<20 {
		t.Fatal("the picture isn't larger than the icon maximum: the check would pass on anything")
	}
	man := ArchiveManifest{Format: archiveFormat, FormatVersion: 1, HOPSVersion: "3.1.0", CreatedAt: "2026-10-01T10:00:00Z",
		Backup: "hops-backup-2026-10-01_09-00-00Z_manual.db", BackupCreatedAt: "2026-10-01T09:00:00Z", Missing: []string{},
		Files: []ArchiveFile{{Path: "hops.db", Size: int64(len(dbRaw)), SHA256: fingerprint(dbRaw)},
			{Path: "icons/big.png", Size: int64(len(big)), SHA256: fingerprint(big)}}}
	manRaw, _ := json.Marshal(man)
	raw := rezip(t, map[string][]byte{"hops.db": dbRaw, "icons/big.png": big, "manifest.json": manRaw})
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v (%s)", err, detailOf(err))
	}
	if added.Pictures != 1 {
		t.Fatalf("added: %+v; want the big picture kept", added)
	}
	if n := count(t, f.db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, fingerprint(big)); n != 1 {
		t.Fatal("the big picture isn't in HOPS")
	}
}

// oldFormDatabase is a minimal 3.1-form database's bytes, as its backups held it.
func oldFormDatabase(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT NOT NULL)`,
		`INSERT INTO config VALUES (1, '{"schemaVersion":3,"layoutVersion":2,"dashboards":[]}')`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT, password_hash TEXT, must_change_password INTEGER)`,
		`INSERT INTO users VALUES (1, 'admin', '', 0)`,
		`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	} {
		mustExec(t, db, q)
	}
	_ = db.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
