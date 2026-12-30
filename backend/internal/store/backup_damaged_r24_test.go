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

// Round 29 (owner "a", 2026-12-08, narrowing the ruling above): "a HOPS backup whose listed picture is missing,
// broken or doesn't match is ACCEPTED: those pictures become the plain icon/background, and HOPS lists which
// tiles/dashboards were affected and logs it. A backup is refused only when its data itself ... is damaged and can't be
// repaired." Adding it stores it, without those pictures; the restore's report says where they were used.

// wantAddedWithout: added and listed, with leftOut pictures left out, none of the shas in HOPS.
func wantAddedWithout(t *testing.T, f *backupFixture, added *AddedBackup, err error, leftOut int, shas ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("AddFromFile: %v (%s); want it accepted", err, detailOf(err))
	}
	if added.PicturesLeftOut != leftOut {
		t.Errorf("PicturesLeftOut %d, want %d", added.PicturesLeftOut, leftOut)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups WHERE file_name = ?`, added.Backup.FileName); n != 1 {
		t.Errorf("the backup isn't listed")
	}
	for _, sha := range shas {
		if n := count(t, f.db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, sha); n != 0 {
			t.Errorf("the left-out picture %s is in HOPS", sha[:8])
		}
	}
}

// A manifest that lists a picture as not in the archive (the HOPS that made it didn't have its file): accepted.
func TestABackupMadeWithoutOneOfItsPicturesIsAccepted(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	e := zipEntries(t, buildArchive(t, f, b.FileName))
	pic := "pictures/" + f.sha + ".png"
	delete(e, pic)
	setManifest(t, e, func(m *ArchiveManifest) {
		m.Files = slices.DeleteFunc(m.Files, func(a ArchiveFile) bool { return a.Path == pic })
		m.Missing = append(m.Missing, pic)
	})
	other := newBackupFixtureWithout(t)
	added, err := other.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	wantAddedWithout(t, other, added, err, 1, f.sha)
}

// A picture inside the archive that isn't a real picture (its manifest matches it): left out, the backup accepted.
func TestABackupHoldingSomethingThatIsntAPictureIsAcceptedWithoutIt(t *testing.T) {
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
	other := newBackupFixtureWithout(t)
	added, err := other.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	// The backup uses the router picture, which neither the archive (it holds the notes instead) nor HOPS has.
	wantAddedWithout(t, other, added, err, 1, fingerprint(fake), f.sha)
}

// A backup in this HOPS's form whose database uses a picture that isn't in the archive (nor in HOPS): accepted.
func TestABackupWithoutAPictureItUsesIsAccepted(t *testing.T) {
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
	added, err := other.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
	wantAddedWithout(t, other, added, err, 1, fingerprint(extra))
}

// A picture changed after the manifest was written (its size or fingerprint no longer match, or its name isn't its
// fingerprint): left out, the backup accepted; the other pictures come in.
func TestABackupWithABrokenPictureIsAcceptedWithoutIt(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	pic := "pictures/" + f.sha + ".png"
	for _, c := range []struct {
		name   string
		change func(e map[string][]byte)
	}{
		{"its bytes changed", func(e map[string][]byte) { e[pic] = append([]byte{}, e[pic]...); e[pic][len(e[pic])-1] ^= 0xff }},
		{"its size changed", func(e map[string][]byte) { e[pic] = append(append([]byte{}, e[pic]...), 'x') }},
		{"a manifest entry the archive doesn't hold", func(e map[string][]byte) { delete(e, pic) }},
		{"not named by its fingerprint", func(e map[string][]byte) {
			other := "pictures/" + strings.Repeat("b", 64) + ".png"
			e[other] = e[pic]
			delete(e, pic)
			setManifest(t, e, func(m *ArchiveManifest) {
				for i := range m.Files {
					if m.Files[i].Path == pic {
						m.Files[i].Path = other
					}
				}
			})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := zipEntries(t, raw)
			c.change(e)
			other := newBackupFixtureWithout(t)
			added, err := other.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
			wantAddedWithout(t, other, added, err, 1, f.sha)
		})
	}
}

// Still refused as damaged: hops.db listed but not in the archive, or changed.
func TestABackupWithoutItsDatabaseIsStillRefusedAsDamaged(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	raw := buildArchive(t, f, b.FileName)
	mustExec(t, f.db, `DELETE FROM backups`)
	files := backupFilesIn(t, f.s.Dir())
	e := zipEntries(t, raw)
	e[archiveDBName] = append([]byte{}, e[archiveDBName]...)
	e[archiveDBName][100] ^= 0xff
	_, err := f.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	wantRefusedAsDamaged(t, f, err, "doesn't match its SHA-256", 0, files)
	e = zipEntries(t, raw)
	delete(e, archiveDBName)
	_, err = f.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, e)), testLimits)
	wantRefusedAsDamaged(t, f, err, "no hops.db", 0, files)
}

// newBackupFixtureWithout is a fixture whose HOPS has no pictures at all (so a picture an archive leaves out is in
// neither).
func newBackupFixtureWithout(t *testing.T) *backupFixture {
	t.Helper()
	f := newBackupFixture(t)
	mustExec(t, f.db, `DELETE FROM icons WHERE builtin_key IS NULL`)
	mustExec(t, f.db, `DELETE FROM picture_files`)
	if err := os.Remove(filepath.Join(f.p.Dir(), f.sha+".png")); err != nil { // its file too: a backup takes it from there
		t.Fatal(err)
	}
	return f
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

// Round 29: what Add a backup from a file says of the pictures it couldn't bring, from the reader's side (R29): how
// many, what a restore does with them, and that the restore's report says where. Nothing for a backup that came whole.
func TestAddedBackupWarningSaysWhatARestoreDoesWithMissingPictures(t *testing.T) {
	for _, c := range []struct {
		a    AddedBackup
		want string
	}{
		{AddedBackup{}, ""},
		{AddedBackup{PicturesLeftOut: 1}, "1 picture it uses was missing or damaged in the file, so HOPS kept the backup without it. If you restore it, " +
			"what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where"},
		{AddedBackup{PicturesLeftOut: 3}, "3 pictures it uses were missing or damaged in the file, so HOPS kept the backup without them. If you restore it, " +
			"what used those pictures goes without them (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where"},
		{AddedBackup{NoPictures: true}, "This file holds no pictures. If you restore it, what used an icon or background HOPS " +
			"doesn't have goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where"},
	} {
		if got := AddedWarning(&c.a); got != c.want {
			t.Errorf("%+v: %q, want %q", c.a, got, c.want)
		}
	}
}

// Task 9.01 (A01-2): HOPS 3.0 and 3.1 left a picture they had more than 1 version of out of a download, in a list of its
// own in the manifest ("ambiguous"). The backup is added without it, and that is said, as for one they didn't have.
func TestAPictureAnOlderHOPSCouldntTellApartIsSaidAsLeftOut(t *testing.T) {
	f := newBackupFixture(t)
	dbRaw := oldFormDatabase(t)
	manRaw, _ := json.Marshal(ArchiveManifest{Format: archiveFormat, FormatVersion: 1, HOPSVersion: "3.1.0", CreatedAt: "2026-10-01T10:00:00Z",
		Backup: "hops-backup-2026-10-01_09-00-00_manual.db", BackupCreatedAt: "2026-10-01T09:00:00Z", Missing: []string{},
		Ambiguous: []string{"icons/router.png"}, Files: []ArchiveFile{{Path: "hops.db", Size: int64(len(dbRaw)), SHA256: fingerprint(dbRaw)}}})
	added, err := f.s.AddFromFile(context.Background(), bytes.NewReader(rezip(t, map[string][]byte{"hops.db": dbRaw, "manifest.json": manRaw})), testLimits)
	wantAddedWithout(t, f, added, err, 1)
	if w := AddedWarning(added); !strings.HasPrefix(w, "1 picture it uses was missing or damaged in the file, so HOPS kept the backup without it.") {
		t.Errorf("the warning: %q", w)
	}
}
