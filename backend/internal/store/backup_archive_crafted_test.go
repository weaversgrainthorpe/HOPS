package store

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// zipWith writes entries (in order) with each one's own header: a crafted archive can give an entry any name or
// mode, and the same name twice.
func zipWith(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Store, CRC32: crc32.ChecksumIEEE(e.data),
			CompressedSize64: uint64(len(e.data)), UncompressedSize64: uint64(len(e.data))}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateRaw(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zipEntry struct {
	name string
	data []byte
	mode fs.FileMode
}

// withDatabase is entries with hops.db replaced by db and the manifest's line for it made to match, so the archive
// is refused for its database, never for a fingerprint that doesn't match.
func withDatabase(t *testing.T, entries map[string][]byte, db []byte) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for k, v := range entries {
		out[k] = v
	}
	var man ArchiveManifest
	if err := json.Unmarshal(entries[archiveManifest], &man); err != nil {
		t.Fatal(err)
	}
	for i := range man.Files {
		if man.Files[i].Path == archiveDBName {
			man.Files[i].Size, man.Files[i].SHA256 = int64(len(db)), fingerprint(db)
		}
	}
	out[archiveManifest], _ = json.Marshal(man)
	out[archiveDBName] = db
	return out
}

// changedDatabase is the archive's database after change has run on a copy of it.
func changedDatabase(t *testing.T, raw []byte, change string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, change)
	_ = db.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Task 5.A4b §5: crafted archives are refused before anything is kept, each in plain words (the technical part in
// the log): a path that leaves its folder, an absolute or drive path, a backslash or NUL in a name, a link, a device
// or other non-plain entry, a name twice (zip has no hard links; a second entry of one name is the nearest, and is
// refused), a picture outside the picture folders, a database that isn't HOPS's, and HOPS databases of a bad shape
// (a table gone; rows that point at nothing). Nothing is stored, nothing is left in the backups folder, and the
// live database is untouched.
func TestCraftedArchivesAreRefusedBeforeAnythingIsKept(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	good := zipEntries(t, buildArchive(t, f, b.FileName))
	pic := "pictures/" + f.sha + ".png"
	ordered := func(extra ...zipEntry) []zipEntry {
		out := []zipEntry{{archiveManifest, good[archiveManifest], 0}, {archiveDBName, good[archiveDBName], 0}, {pic, good[pic], 0}}
		return append(out, extra...)
	}
	before := count(t, f.db, `SELECT count(*) FROM backups`)
	refusedChanged := map[string][]zipEntry{
		"../ in a path":              ordered(zipEntry{"pictures/../../evil.png", []byte("x"), 0}),
		"a .. that lands on hops.db": ordered(zipEntry{"pictures/../hops.db", []byte("x"), 0}),
		"an absolute path":           ordered(zipEntry{"/etc/cron.d/evil", []byte("x"), 0}),
		"a drive path":               ordered(zipEntry{"C:/Windows/evil.png", []byte("x"), 0}),
		"a backslash":                ordered(zipEntry{`pictures\..\..\evil.png`, []byte("x"), 0}),
		"a NUL in a name":            ordered(zipEntry{"pictures/a\x00.png", []byte("x"), 0}),
		"a link":                     ordered(zipEntry{"pictures/link.png", []byte("/etc/passwd"), fs.ModeSymlink | 0o777}),
		"a link named hops.db":       {{archiveManifest, good[archiveManifest], 0}, {archiveDBName, []byte("/etc/passwd"), fs.ModeSymlink | 0o777}, {pic, good[pic], 0}},
		"a device":                   ordered(zipEntry{"pictures/dev.png", nil, fs.ModeDevice | 0o600}),
		"a named pipe":               ordered(zipEntry{"pictures/fifo.png", nil, fs.ModeNamedPipe | 0o600}),
		"hops.db twice":              ordered(zipEntry{archiveDBName, good[archiveDBName], 0}),
		"a picture twice":            ordered(zipEntry{pic, good[pic], 0}),
		"a file outside the folders": ordered(zipEntry{"config/evil.png", []byte("x"), 0}),
		"a hidden picture name":      ordered(zipEntry{"pictures/.htaccess", []byte("x"), 0}),
		"an unexpected folder":       ordered(zipEntry{"etc/", nil, fs.ModeDir | 0o755}),
	}
	for name, entries := range refusedChanged {
		_, err := f.s.AddFromFile(ctx, bytes.NewReader(zipWith(t, entries)), testLimits)
		var nu *NotUsableBackup
		if !errors.As(err, &nu) || nu.Why != archiveChanged {
			t.Errorf("%s: %v; want the changed-or-damaged refusal", name, err)
		}
	}

	// Databases: one that isn't HOPS's, and HOPS's of a bad shape, each with a manifest that matches it.
	other := filepath.Join(t.TempDir(), "other.db")
	odb, err := sql.Open("sqlite", "file:"+other)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, odb, `CREATE TABLE recipes (id INTEGER PRIMARY KEY, name TEXT)`)
	_ = odb.Close()
	otherRaw, _ := os.ReadFile(other)
	for name, c := range map[string]struct {
		db   []byte
		says string
	}{
		"not HOPS's database":   {otherRaw, notAHOPSBackup},
		"not a database at all": {[]byte("these are my notes, not a database"), "not a HOPS backup"},
		// A shape HOPS doesn't know is said as a HOPS it doesn't know, perhaps a newer one (FindForm, by design).
		"a table gone": {changedDatabase(t, good[archiveDBName], `DROP TABLE data_facts`), "made by a newer HOPS"},
		"rows that point at nothing": {changedDatabase(t, good[archiveDBName],
			`PRAGMA foreign_keys = OFF; INSERT INTO tabs (id, dashboard_id, name, position) VALUES ('orphan', 'no-such-dashboard', 'Lost', 0)`), "damaged"},
	} {
		e := withDatabase(t, good, c.db)
		_, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, e)), testLimits)
		wantNotUsable(t, err, c.says)
		t.Logf("%s: %v", name, err)
	}

	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("%d backups after the refusals, want %d", n, before)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("files left behind: %v", got)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(f.s.Dir()), "evil.png")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a crafted path wrote outside the backups folder: %v", err)
	}
}
