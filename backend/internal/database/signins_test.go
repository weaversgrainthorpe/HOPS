package database

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Task 61: backups never hold anything that can be used to sign in.

// knownSecret is a server_secrets value the tests look for in file bytes.
var knownSecret = []byte("SECRET-csrf-key-0123456789abcdef!")

// rawToken is a session token as a pre-3.2 build stored it (the id is the token).
const rawToken = "feedfacecafebeef0123456789abcdeffeedfacecafebeef0123456789abcdef"

// seedSignIns gives the database at dbPath a hashed sign-in (returned: the
// cookie value), a raw (pre-hashing) row and a server secret.
func seedSignIns(t *testing.T, db *sql.DB) string {
	t.Helper()
	r, err := auth.NewService(db).Login("admin", 24)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sessions (id, user_id, expires_at, token_hashed) VALUES (?, 1, ?, 0)", rawToken, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT OR REPLACE INTO server_secrets (name, value) VALUES ('csrf_hmac', ?)", knownSecret); err != nil {
		t.Fatal(err)
	}
	return r.SessionID
}

// assertNoSignIns checks the database file at path has no sessions and no
// server secrets, and that none of the tokens, hashes or secret bytes appear
// anywhere in its bytes.
func assertNoSignIns(t *testing.T, path string, tokens ...string) {
	t.Helper()
	path = unpacked(t, path)
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"sessions", "server_secrets"} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows, want 0", table, n)
		}
	}
	db.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, knownSecret) {
		t.Error("the server secret's bytes are in the file")
	}
	for _, tok := range tokens {
		if bytes.Contains(raw, []byte(tok)) {
			t.Error("a session token is in the file")
		}
		if bytes.Contains(raw, []byte(auth.HashSessionToken(tok))) {
			t.Error("a session token's hash is in the file")
		}
	}
	for _, side := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + side); err == nil {
			t.Errorf("%s left beside the backup", side)
		}
	}
}

func initDB(t *testing.T) (string, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return dbPath, db
}

// makePre32 turns the database at dbPath into one as an older HOPS left it:
// no token_hashed column, no notice marker, a raw-token session and a CSRF key.
func makePre32(t *testing.T, dbPath string) {
	t.Helper()
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"ALTER TABLE sessions DROP COLUMN token_hashed",
		"DELETE FROM once_markers",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := db.Exec("INSERT INTO sessions (id, user_id, expires_at) VALUES (?, 1, ?)", rawToken, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO server_secrets (name, value) VALUES ('csrf_hmac', ?)", knownSecret); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// The first 3.2 start on older data signs everyone out once: the raw session
// is gone, the server secrets are deleted (made afresh on first use) and the
// sign-in notice is armed. A second start deletes nothing new.
func TestUpgradeSignsEveryoneOutOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	makePre32(t, dbPath)

	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.NewService(db).ValidateSession(rawToken); err == nil {
		t.Fatal("a sign-in from before 3.2 still works after the upgrade")
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM sessions"); n != 0 {
		t.Fatalf("%d sessions left after the upgrade, want 0", n)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM server_secrets"); n != 0 {
		t.Fatalf("%d server secrets left after the upgrade, want 0", n)
	}
	if p, err := SignInNoticePending(db); err != nil || !p {
		t.Fatalf("the sign-in notice is not armed: %v %v", p, err)
	}
	// After the upgrade: a new (hashed) sign-in and a new secret.
	r, err := auth.NewService(db).Login("admin", 24)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO server_secrets (name, value) VALUES ('csrf_hmac', x'00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff')"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Second start: nothing new deleted, the notice still armed (nobody cleared it).
	db, err = Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := auth.NewService(db).ValidateSession(r.SessionID); err != nil {
		t.Fatalf("the second start signed out a 3.2 sign-in: %v", err)
	}
	if n := countRows(t, db, "SELECT COUNT(*) FROM server_secrets"); n != 1 {
		t.Fatalf("the second start deleted the server secrets again (%d left)", n)
	}
	if p, _ := SignInNoticePending(db); !p {
		t.Fatal("the notice was cleared by a restart, not a sign-in")
	}
}

// A row an older HOPS writes after the upgrade (downgrade, then upgrade
// again) is not hashed: it is ended at the next start, without renewing the
// secrets or arming the notice again.
func TestRawRowWrittenLaterIsEnded(t *testing.T) {
	dbPath, db := initDB(t)
	if _, err := db.Exec("INSERT INTO sessions (id, user_id, expires_at, token_hashed) VALUES (?, 1, ?, 0)", rawToken, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO server_secrets (name, value) VALUES ('csrf_hmac', ?)", knownSecret); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db2, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if n := countRows(t, db2, "SELECT COUNT(*) FROM sessions"); n != 0 {
		t.Fatal("a raw row survived a start")
	}
	if n := countRows(t, db2, "SELECT COUNT(*) FROM server_secrets"); n != 1 {
		t.Fatal("the secrets were renewed again")
	}
	if p, _ := SignInNoticePending(db2); p {
		t.Fatal("a fresh install armed the sign-in notice")
	}
}

// The notice is cleared by the first sign-in and never comes back.
func TestSignInNoticeShowsOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	makePre32(t, dbPath)
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := SignInNoticePending(db); !p {
		t.Fatal("not armed")
	}
	if err := ClearSignInNotice(db); err != nil {
		t.Fatal(err)
	}
	if p, _ := SignInNoticePending(db); p {
		t.Fatal("still pending after the first sign-in")
	}
	db.Close()
	db, err = Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if p, _ := SignInNoticePending(db); p {
		t.Fatal("a restart armed the notice again")
	}
}

// After a restore is applied, the live database's sessions and secrets are
// deleted (a stage left by an older HOPS was never scrubbed).
func TestScrubLiveSignIns(t *testing.T) {
	_, db := initDB(t)
	token := seedSignIns(t, db)
	if err := ScrubLiveSignIns(db); err != nil {
		t.Fatal(err)
	}
	if countRows(t, db, "SELECT COUNT(*) FROM sessions")+countRows(t, db, "SELECT COUNT(*) FROM server_secrets") != 0 {
		t.Fatal("sign-ins left")
	}
	if _, err := auth.NewService(db).ValidateSession(token); err == nil {
		t.Fatal("a sign-in still works")
	}
}

// Every backup HOPS makes (through the open database, or by a file copy)
// holds no sign-in and no server secret, not even as leftover bytes.
func TestBackupHoldsNoSignIns(t *testing.T) {
	dbPath, db := initDB(t)
	token := seedSignIns(t, db)
	bm := NewBackupManager(dbPath)

	path, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatalf("CreateBackupWithDB: %v", err)
	}
	assertNoSignIns(t, path, token, rawToken)
	if err := ValidateHOPSDatabase(unpacked(t, path)); err != nil {
		t.Fatalf("the scrubbed backup is not a valid HOPS database: %v", err)
	}

	// The live database keeps its sign-ins.
	if _, err := auth.NewService(db).ValidateSession(token); err != nil {
		t.Fatalf("the backup signed the live session out: %v", err)
	}

	// The file-copy path (no open connection).
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	path2, err := bm.CreateBackup("manual")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	assertNoSignIns(t, path2, token, rawToken)

	// No scrub temp is left in the backups folder.
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}
}

// A backup that can't be scrubbed is a failed backup: an error, a visible
// problem, and no file kept.
func TestBackupScrubFailureFailsTheBackup(t *testing.T) {
	dbPath, db := initDB(t)
	seedSignIns(t, db)
	bm := NewBackupManager(dbPath)

	old := scrubSignIns
	scrubSignIns = func(string) error { return errors.New("disk said no") }
	t.Cleanup(func() { scrubSignIns = old })

	if _, err := bm.CreateBackupWithDB(db, "manual"); err == nil {
		t.Fatal("the backup succeeded although it couldn't be scrubbed")
	} else if !strings.Contains(err.Error(), "sign-ins") {
		t.Errorf("error doesn't say what failed: %v", err)
	}
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("a half-scrubbed backup was kept: %v", list)
	}
	entries, _ := os.ReadDir(filepath.Join(filepath.Dir(dbPath), "backups"))
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), imageRecordSuffix) {
			t.Errorf("leftover file %s", e.Name())
		}
	}
	probs := bm.Problems()
	found := false
	for _, p := range probs {
		if p.Kind == dbcheck.ProblemBackupFailed {
			found = true
		}
	}
	if !found {
		t.Fatal("the failed scrub is not shown as a backup problem")
	}
}

// The real scrub refuses (rather than half-scrubs) a file it can't change.
func TestScrubSignInsFailsOnReadOnlyFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	dbPath, db := initDB(t)
	seedSignIns(t, db)
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(t.TempDir(), "copy.db")
	if err := copyFile(dbPath, cp); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cp, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := scrubSignIns(cp); err == nil {
		t.Fatal("scrubbing a read-only file reported success")
	}
}

// writeOldBackup puts a backup with sign-ins and secrets in the backups folder,
// as a build from before Task 61 made it.
func writeOldBackup(t *testing.T, bm *BackupManager, db *sql.DB, name string) string {
	t.Helper()
	if err := os.MkdirAll(bm.backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(bm.backupDir, name)
	if _, err := db.Exec("VACUUM INTO '" + strings.ReplaceAll(p, "'", "''") + "'"); err != nil {
		t.Fatal(err)
	}
	var n int
	odb, _ := openReadOnly(p)
	odb.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n)
	odb.Close()
	if n == 0 {
		t.Fatal("test setup: the old backup has no sessions")
	}
	return p
}

// Restoring an old backup that still holds sign-ins and secrets brings none
// of them back, and the restored database works (a new CSRF key is made on
// first use).
func TestRestoreOldBackupScrubsSignIns(t *testing.T) {
	dbPath, db := initDB(t)
	token := seedSignIns(t, db)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	writeOldBackup(t, bm, db, name)

	if err := bm.RestoreBackup(db, name, testRestoreHash); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	assertNoSignIns(t, restoreswap.PendingRestorePath(dbPath), token, rawToken)
	db.Close()

	if _, err := ApplyPendingRestore(dbPath); err != nil {
		t.Fatalf("apply: %v", err)
	}
	rdb, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	for _, table := range []string{"sessions", "server_secrets"} {
		var n int
		rdb.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n)
		if n != 0 {
			t.Errorf("after the restore %s has %d rows", table, n)
		}
	}
	for _, tok := range []string{token, rawToken} {
		if _, err := auth.NewService(rdb).ValidateSession(tok); err == nil {
			t.Error("a sign-in from before the restore still works")
		}
	}
}

// A download is built from a scrubbed copy, so even a backup made before
// Task 61 leaves HOPS without its sign-ins and secrets.
func TestDownloadArchiveHoldsNoSignIns(t *testing.T) {
	dbPath, db := initDB(t)
	token := seedSignIns(t, db)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	src := writeOldBackup(t, bm, db, name)
	before, _ := os.ReadFile(src)

	f, man, done, err := bm.BuildBackupArchive(name)
	if err != nil {
		t.Fatalf("BuildBackupArchive: %v", err)
	}
	defer done()
	fi, _ := f.Stat()
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "hops.db")
	for _, zf := range zr.File {
		if zf.Name != archiveDBName {
			continue
		}
		rc, _ := zf.Open()
		w, _ := os.Create(out)
		io.Copy(w, rc)
		w.Close()
		rc.Close()
	}
	assertNoSignIns(t, out, token, rawToken)
	if man.Files[0].Path != archiveDBName {
		t.Fatalf("manifest: %+v", man.Files)
	}
	// The backup on disk is left as it was (only the download is scrubbed).
	after, _ := os.ReadFile(src)
	if !bytes.Equal(before, after) {
		t.Error("building the download changed the backup file")
	}
	entries, _ := os.ReadDir(bm.backupDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".scrub-") {
			t.Errorf("leftover scrub temp %s", e.Name())
		}
	}
}

// An uploaded backup is stored without sign-ins or secrets.
func TestUploadedBackupHoldsNoSignIns(t *testing.T) {
	dbPath, db := initDB(t)
	token := seedSignIns(t, db)
	src := filepath.Join(t.TempDir(), "old.db")
	if _, err := db.Exec("VACUUM INTO '" + strings.ReplaceAll(src, "'", "''") + "'"); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	bm := NewBackupManager(dbPath)
	r, err := bm.StoreUpload(in, UploadCaps{Total: 1 << 30, PerImage: 1 << 20})
	if err != nil {
		t.Fatalf("StoreUpload: %v", err)
	}
	assertNoSignIns(t, filepath.Join(bm.backupDir, r.Name), token, rawToken)
}

// A protected copy made before backups left out sign-ins never stands in for
// a new one: a new, scrubbed copy is taken.
func TestCreateBackupUnlessCurrent_OldCopyWithSignInsNotReused(t *testing.T) {
	dbPath, db := initDB(t)
	token := seedSignIns(t, db)
	bm := NewBackupManager(dbPath)
	old := writeOldBackup(t, bm, db, BackupPrefix+"2026-01-01_00-00-00_"+PreLayoutUpgradeReason+BackupSuffix)
	p, existing, err := bm.CreateBackupUnlessCurrent(db, PreLayoutUpgradeReason)
	if err != nil {
		t.Fatal(err)
	}
	if existing || p == old {
		t.Fatal("the old copy holding sign-ins was reused")
	}
	assertNoSignIns(t, p, token, rawToken)
	// The new scrubbed copy is reused next time.
	p2, existing, err := bm.CreateBackupUnlessCurrent(db, PreLayoutUpgradeReason)
	if err != nil || !existing || p2 != p {
		t.Fatalf("the scrubbed copy was not reused: existing=%v err=%v", existing, err)
	}
}

// A failure to scrub the restored data is a visible notice, saying what to do.
func TestRecordSignInScrubFailureIsShown(t *testing.T) {
	dbPath, _ := initDB(t)
	bm := NewBackupManager(dbPath)
	bm.RecordSignInScrubFailure(errors.New("disk said no"))
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemRestoreRecovered && strings.Contains(p.Reason, "Settings › Password") {
			return
		}
	}
	t.Fatalf("no notice: %+v", bm.Problems())
}
