package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Phase 1.6: facts about backups live in the database (design §2.8, §4.5). Every test here is on ONE
// connection (openTest), as HOPS keeps it.

const sha3 = "3333333333333333333333333333333333333333333333333333333333333333"

// withPictureRows is a new database holding three picture file rows (no files: these tests are about rows).
func withPictureRows(t *testing.T) *sql.DB {
	t.Helper()
	db := created(t)
	mustExec(t, db, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES
  ('`+sha1+`', 'image/png', 10, 1), ('`+sha2+`', 'image/jpeg', 20, 1), ('`+sha3+`', 'image/png', 30, 1)`)
	return db
}

func TestABackupStartsPinnedByWhyItWasMade(t *testing.T) {
	// Owner (Task 198): "One mark does it 'pinned'": written when the backup is made, pinned for by-you, added,
	// before-restore, before-factory-reset, before-upgrade; not pinned for startup and before-save.
	want := map[string]bool{"startup": false, "before-save": false, "by-you": true, "added": true,
		"before-restore": true, "before-factory-reset": true, "before-upgrade": true}
	for _, r := range BackupReasons {
		if _, ok := want[r]; !ok {
			t.Fatalf("reason %q has no expected pin in this test", r)
		}
	}
	db := withPictureRows(t)
	ctx := context.Background()
	for i, r := range BackupReasons {
		b := NewBackup{FileName: "hops-backup-" + r + ".db.gz", MadeAt: int64(1000 + i), Reason: r, Bytes: 5, ContentSHA256: testContent}
		if r == "added" {
			b.AddedAt = 2000
		}
		if r == "before-upgrade" {
			b.UpgradeTo = "3.3.0"
		}
		id, err := RecordBackup(ctx, db, b, nil)
		if err != nil {
			t.Fatalf("%s: %v", r, err)
		}
		got, err := GetBackup(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Pinned != want[r] {
			t.Errorf("%s: pinned %v, want %v", r, got.Pinned, want[r])
		}
	}
}

func TestABackupsRowAndPicturesAreWrittenTogether(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	id, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-a.db.gz", MadeAt: 5, Reason: "by-you", Bytes: 9, ContentSHA256: testContent},
		[]string{sha2, sha1, sha1})
	if err != nil {
		t.Fatal(err)
	}
	got, err := BackupPictures(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{sha1, sha2}) {
		t.Fatalf("pictures %v", got)
	}

	// A picture with no row: refused, and nothing is written (no row without its pictures).
	_, err = RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-b.db.gz", MadeAt: 6, Reason: "by-you", Bytes: 9, ContentSHA256: testContent},
		[]string{sha1, "4444444444444444444444444444444444444444444444444444444444444444"})
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatalf("want a *Failure, got %v", err)
	}
	if strings.Contains(f.Plain(), "FOREIGN") || !strings.Contains(f.Plain(), "backup") {
		t.Errorf("plain words %q", f.Plain())
	}
	if n := count(t, db, `SELECT count(*) FROM backups WHERE file_name = 'hops-backup-b.db.gz'`); n != 0 {
		t.Fatalf("a backup row was left without its pictures")
	}
}

func TestABackupThatBreaksARuleIsRefusedInPlainWords(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	for name, b := range map[string]NewBackup{
		"bad name":          {FileName: "backup.db.gz", MadeAt: 1, Reason: "by-you", Bytes: 1, ContentSHA256: testContent},
		"bad reason":        {FileName: "hops-backup-x.db.gz", MadeAt: 1, Reason: "manual", Bytes: 1, ContentSHA256: testContent},
		"added, no time":    {FileName: "hops-backup-y.db.gz", MadeAt: 1, Reason: "added", Bytes: 1, ContentSHA256: testContent},
		"upgrade_to wrong":  {FileName: "hops-backup-z.db.gz", MadeAt: 1, Reason: "startup", UpgradeTo: "3.3.0", Bytes: 1, ContentSHA256: testContent},
		"empty file":        {FileName: "hops-backup-w.db.gz", MadeAt: 1, Reason: "startup", Bytes: 0, ContentSHA256: testContent},
		"no time it's made": {FileName: "hops-backup-v.db.gz", MadeAt: 0, Reason: "startup", Bytes: 1, ContentSHA256: testContent},
		"no content print":  {FileName: "hops-backup-u.db.gz", MadeAt: 1, Reason: "startup", Bytes: 1},
		"bad content print": {FileName: "hops-backup-t.db.gz", MadeAt: 1, Reason: "startup", Bytes: 1, ContentSHA256: "ABC"},
	} {
		if _, err := RecordBackup(ctx, db, b, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM backups`); n != 0 {
		t.Fatalf("%d rows written", n)
	}
}

func TestThePinIsOneValueTheButtonChanges(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	id, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-a.db.gz", MadeAt: 5, Reason: "startup", Bytes: 9, ContentSHA256: testContent}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, pin := range []bool{true, false, true} {
		if err := SetBackupPinned(ctx, db, id, pin); err != nil {
			t.Fatal(err)
		}
		b, err := GetBackup(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if b.Pinned != pin {
			t.Fatalf("pinned %v, want %v", b.Pinned, pin)
		}
	}
	if err := SetBackupPinned(ctx, db, id+99, true); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("an unknown backup: %v", err)
	}
}

func TestADamagedBackupIsMarkedAndAFreshOneIsNot(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	id, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-a.db.gz", MadeAt: 5, Reason: "startup", Bytes: 9, ContentSHA256: testContent,
		MadeWithoutCheck: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkBackupDamaged(ctx, db, id, 77, "integrity_check: page 3"); err != nil {
		t.Fatal(err)
	}
	b, err := GetBackup(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	if b.DamagedAt != 77 || b.DamageDetail != "integrity_check: page 3" || !b.MadeWithoutCheck {
		t.Fatalf("%+v", b)
	}
	if err := MarkBackupDamaged(ctx, db, id, 78, ""); err == nil {
		t.Fatal("damage with no detail accepted: the admin would see no reason")
	}
	if err := MarkBackupDamaged(ctx, db, id+5, 78, "x"); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("an unknown backup: %v", err)
	}
}

func TestBackupsListNewestFirst(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	for i, made := range []int64{30, 10, 20, 20} {
		name := "hops-backup-" + string(rune('a'+i)) + ".db.gz"
		if _, err := RecordBackup(ctx, db, NewBackup{FileName: name, MadeAt: made, Reason: "startup", Bytes: 1, ContentSHA256: testContent}, nil); err != nil {
			t.Fatal(err)
		}
	}
	list, err := ListBackups(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range list {
		got = append(got, b.FileName)
	}
	want := []string{"hops-backup-a.db.gz", "hops-backup-d.db.gz", "hops-backup-c.db.gz", "hops-backup-b.db.gz"}
	if !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

func TestRotationKeepsPinnedDamagedAndTheNewestOthers(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	add := func(name string, made int64, reason string) int64 {
		id, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-" + name + ".db.gz", MadeAt: made, Reason: reason, Bytes: 1, ContentSHA256: testContent}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	add("new1", 100, "startup")
	add("new2", 90, "before-save")
	add("pinned-old", 10, "by-you")
	dmg := add("damaged-old", 5, "startup")
	add("old1", 50, "startup")
	add("old2", 40, "before-save")
	if err := MarkBackupDamaged(ctx, db, dmg, 6, "bad"); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanRotation(ctx, db, 2)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Held {
		t.Fatal("held with a sound database")
	}
	var got []string
	for _, b := range plan.Delete {
		got = append(got, b.FileName)
	}
	if !slices.Equal(got, []string{"hops-backup-old1.db.gz", "hops-backup-old2.db.gz"}) {
		t.Fatalf("would delete %v", got)
	}

	// While the database is damaged, no backup is deleted by itself (tenet 9): held, and said.
	if err := RecordDatabaseDamage(ctx, db, 200, "start-check", "page 9"); err != nil {
		t.Fatal(err)
	}
	plan, err = PlanRotation(ctx, db, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Held || len(plan.Delete) != 0 {
		t.Fatalf("damaged database: %+v", plan)
	}
}

func TestDeletingABackupsRowLetsItsPicturesGo(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	id, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-a.db.gz", MadeAt: 5, Reason: "by-you", Bytes: 9, ContentSHA256: testContent}, []string{sha1})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteBackupRow(ctx, db, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM backup_set_pictures`) + count(t, db, `SELECT count(*) FROM backup_picture_sets`); n != 0 {
		t.Fatalf("%d picture set rows left", n)
	}
	if err := DeleteBackupRow(ctx, db, id); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("deleting it again: %v", err)
	}
}

func TestNeededPicturesAreWhatTheDataUses(t *testing.T) {
	db := withPictureRows(t)
	mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO background_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, picture_sha256, name, category_id, added_by, added_at) VALUES (1, '`+sha2+`', 'A', 1, 'upload', 1);
INSERT INTO backgrounds (id, picture_sha256, name, category_id, added_by, added_at) VALUES (1, '`+sha1+`', 'B', 1, 'upload', 1);
INSERT INTO icons (id, builtin_key, added_at) VALUES (2, 'mdi:home', 1);`)
	got, err := NeededPictures(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{sha1, sha2}) { // sha3 has a row but nothing uses it
		t.Fatalf("needed %v", got)
	}
}

func TestFilesAndRowsAreComparedNeitherHidden(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"hops-backup-both.db.gz", "hops-backup-file-only.db", ".notices.json", "readme.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"both", "row-only"} {
		if _, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-" + n + ".db.gz", MadeAt: 5, Reason: "startup", Bytes: 1, ContentSHA256: testContent}, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := CompareBackupFiles(ctx, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.FilesWithNoRow, []string{"hops-backup-file-only.db"}) {
		t.Errorf("files with no row %v", got.FilesWithNoRow)
	}
	if len(got.RowsWithNoFile) != 1 || got.RowsWithNoFile[0].FileName != "hops-backup-row-only.db.gz" {
		t.Errorf("rows with no file %+v", got.RowsWithNoFile)
	}

	// No backups folder at all: not "no backups", a state of its own.
	got, err = CompareBackupFiles(ctx, db, filepath.Join(dir, "gone"))
	if err != nil {
		t.Fatal(err)
	}
	if !got.FolderMissing || len(got.RowsWithNoFile) != 2 {
		t.Errorf("folder missing: %+v", got)
	}

	// A folder that can't be read: an error ("couldn't check"), never an empty answer.
	notDir := filepath.Join(dir, "readme.txt")
	if _, err := CompareBackupFiles(ctx, db, notDir); err == nil {
		t.Error("a folder that can't be read gave an answer")
	}
}

// mustExec runs SQL the test sets up with, failing the test if it can't.
func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

func TestAThingNamedLikeABackupThatIsntAFileIsSaid(t *testing.T) {
	db := withPictureRows(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(filepath.Join(dir, "hops-backup-folder.db.gz"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "elsewhere.db.gz"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "..", "nowhere"), filepath.Join(dir, "hops-backup-link.db.gz")); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordBackup(ctx, db, NewBackup{FileName: "hops-backup-link.db.gz", MadeAt: 5, Reason: "startup", Bytes: 1, ContentSHA256: testContent}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := CompareBackupFiles(ctx, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.NotBackupFiles, []string{"hops-backup-folder.db.gz", "hops-backup-link.db.gz"}) {
		t.Errorf("not files %v", got.NotBackupFiles)
	}
	if len(got.RowsWithNoFile) != 0 || len(got.FilesWithNoRow) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestANegativeOrZeroKeepIsAFaultNotClamped(t *testing.T) {
	db := withPictureRows(t)
	for _, keep := range []int{0, -1} {
		if _, err := PlanRotation(context.Background(), db, keep); err == nil {
			t.Errorf("keep %d accepted", keep)
		}
	}
}

// testContent is a content print (backups.content_sha256) for a row a test records by hand.
const testContent = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// BackupPictures are the fingerprints of the pictures a backup needs, in order.
func BackupPictures(ctx context.Context, db *sql.DB, id int64) ([]string, error) {
	return strings1(ctx, db, backupReadFailed, "reading the pictures backup "+fmt.Sprint(id)+" needs",
		`SELECT p.picture_sha256 FROM backups b JOIN backup_set_pictures p ON p.set_id = b.picture_set_id WHERE b.id = ?
  ORDER BY p.picture_sha256`, id)
}
