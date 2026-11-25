package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Task 169: the database check. A damaged file is found and stops backups
// (and the deleting of older ones); a broken link is found; a check that
// couldn't run is never "no problems".

// damagedCopy makes a HOPS database at dir/hops.db and writes junk over the
// first page of its icons table, as a disk fault would.
func damagedCopy(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "hops.db")
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	var root, pageSize int64
	if err := db.QueryRow(`SELECT rootpage FROM sqlite_master WHERE type = 'table' AND name = 'icons'`).Scan(&root); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	junk := []byte(strings.Repeat("\xab\xcd", int(pageSize/2)))
	if _, err := f.WriteAt(junk, (root-1)*pageSize); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return path
}

// openPlain opens a database without Initialize (which would read the damage).
func openPlain(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCheck_DamagedPageIsFound(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	for _, full := range []bool{false, true} {
		res := bm.CheckDatabase(context.Background(), db, full, CheckByButton)
		if res.Outcome != CheckDamaged || res.Physical != "damaged" {
			t.Fatalf("full=%v: outcome %q physical %q, want damaged: %+v", full, res.Outcome, res.Physical, res)
		}
		if res.Count == 0 || res.Findings[0].Kind != FindingDamaged || res.Findings[0].Detail == "" {
			t.Fatalf("full=%v: want a damage finding with SQLite's report under Details: %+v", full, res.Findings)
		}
		if !strings.HasPrefix(res.Findings[0].Text, "Part of the database file") {
			t.Errorf("full=%v: plain words first, got %q", full, res.Findings[0].Text)
		}
		if res.CheckedAt.Location() != time.UTC || res.StartedAt.Location() != time.UTC {
			t.Errorf("times must be UTC: %v %v", res.StartedAt, res.CheckedAt)
		}
	}
}

func TestCheck_BrokenLinkIsFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db := openDB(t, path)
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id) VALUES ('t169', 'Lost', 'mdi:help', 'no-such-category')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	bm := NewBackupManager(path)
	res := bm.CheckDatabase(context.Background(), db, false, CheckAtStart)
	if res.Outcome != CheckProblems || res.Physical != "sound" || res.Count != 1 {
		t.Fatalf("want one link problem on a sound file: %+v", res)
	}
	f := res.Findings[0]
	if f.Kind != FindingLink || !strings.Contains(f.Text, "1 icon in Settings › Icons is in a category that no longer exists") {
		t.Fatalf("link finding: %+v", f)
	}
	bm.RecordCheck(res)
	var got *BackupProblem
	for _, p := range bm.Problems() {
		if p.Kind == ProblemDatabaseProblems {
			p := p
			got = &p
		}
	}
	if got == nil || got.Count != 1 {
		t.Fatalf("want the problems notice with its count: %+v", bm.Problems())
	}
	// Nothing was fixed.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM icons WHERE id = 't169'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the check changed the data: %d %v", n, err)
	}
}

func TestCheck_SoundDatabaseIsOK(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	res := bm.CheckDatabase(context.Background(), db, true, CheckByButton)
	if res.Outcome != CheckOK || res.Count != 0 || len(res.Unchecked) != 0 {
		t.Fatalf("want ok: %+v", res)
	}
	// An in-memory database is read through itself.
	mem := openPlain(t, ":memory:")
	if _, err := mem.Exec(`CREATE TABLE users (id INTEGER); CREATE TABLE config (id INTEGER, data TEXT); CREATE TABLE app_settings (key TEXT)`); err != nil {
		t.Fatal(err)
	}
	if res := bm.CheckDatabase(context.Background(), mem, false, CheckAtStart); res.Outcome != CheckOK {
		t.Fatalf("in memory: %+v", res)
	}
}

// A check that runs out of time is "busy" (couldn't check), never ok and
// never damaged; the backup is still made, but no older backup is deleted.
func TestCheck_TimeoutIsCouldntCheck_BackupKeepsOlder(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { BackupCheckTimeout = old })
	writeOldBackups(t, bm, DefaultKeepCount+3)

	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatalf("the backup must still be made: %v", err)
	}
	last := bm.CheckStatus().Last
	if last == nil || last.Outcome != CheckBusy || len(last.Unchecked) == 0 || last.Physical == "damaged" {
		t.Fatalf("want busy (couldn't check), never ok or damaged: %+v", last)
	}
	list, _ := bm.ListBackups()
	if len(list) != DefaultKeepCount+4 {
		t.Fatalf("no older backup may be deleted after a check that couldn't run: %d backups", len(list))
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || p.Kind == ProblemDatabaseUnchecked
	}
	if !found {
		t.Fatalf("couldn't check must be a notice: %+v", bm.Problems())
	}
}

// writeOldBackups places n automatic backups (dummy files, oldest first).
func writeOldBackups(t *testing.T, bm *BackupManager, n int) {
	t.Helper()
	if err := os.MkdirAll(bm.backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		name := filepath.Join(bm.backupDir, BackupPrefix+"2026-01-01_00-00-"+padZero(i)+"_startup"+BackupSuffix)
		if err := os.WriteFile(name, []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Hour).Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(name, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
}

// A damaged database is never backed up, and no older backup is deleted on
// that run, nor by the daily cleanup or Clean up now.
func TestCheck_DamagedRefusesBackupAndKeepsOlder(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	writeOldBackups(t, bm, DefaultKeepCount+3)

	for _, reason := range []string{"startup", "pre-config-update", "manual"} {
		_, err := bm.CreateBackupWithDB(db, reason)
		var de *DamagedError
		if !errors.As(err, &de) {
			t.Fatalf("%s: want the backup refused as damaged, got %v", reason, err)
		}
	}
	list, _ := bm.ListBackups()
	if len(list) != DefaultKeepCount+3 {
		t.Fatalf("no backup made and none deleted: %d backups", len(list))
	}
	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if list, _ := bm.ListBackups(); len(list) != DefaultKeepCount+3 {
		t.Fatalf("the daily cleanup deleted backups while damaged: %d", len(list))
	}
	if _, err := bm.CleanupConfirmed([]string{list[len(list)-1].Name}); !errors.Is(err, ErrCleanupWhileDamaged) {
		t.Fatalf("Clean up now must be refused while damaged: %v", err)
	}
	kinds := map[string]BackupProblem{}
	for _, p := range bm.Problems() {
		kinds[p.Kind] = p
	}
	if _, ok := kinds[ProblemDatabaseDamaged]; !ok {
		t.Fatalf("want the damaged notice: %+v", bm.Problems())
	}
	if p, ok := kinds[ProblemBackupRefused]; !ok || p.Trigger != "manual" {
		t.Fatalf("want the refused backup said, with which one: %+v", bm.Problems())
	}
	if !bm.DatabaseDamaged() || bm.DamagedSince().IsZero() {
		t.Fatal("damage on record")
	}
	// Damaged is said as damaged, never also as "couldn't check" (review I2), and the status carries it.
	if _, ok := kinds[ProblemDatabaseUnchecked]; ok {
		t.Fatalf("a damaged file must not also be \"couldn't check\": %+v", kinds[ProblemDatabaseUnchecked])
	}
	if st := bm.CheckStatus(); st.Damaged == nil || !st.CleanupHeld || len(st.Last.Skipped) != 2 || len(st.Last.Unchecked) != 0 {
		t.Fatalf("status: %+v / last %+v", st.Damaged, st.Last)
	}

	// The damage is kept across a restart (backups/.notices.json), with when it was first found.
	since := bm.DamagedSince()
	again := NewBackupManager(path)
	if !again.DatabaseDamaged() || !again.DamagedSince().Equal(since) {
		t.Fatalf("damage not kept across a restart: %v vs %v", again.DamagedSince(), since)
	}
}

// Before a restore, a damaged database is kept aside as it is (a backup of
// it can't be made), so the restore that mends it goes ahead and nothing is
// lost; no older backup is deleted.
func TestCheck_DamagedKeptAsideBeforeRestore(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	writeOldBackups(t, bm, DefaultKeepCount+3)
	got, err := bm.CreateBackupWithDB(db, "pre-restore")
	if err != nil {
		t.Fatalf("the safety copy must not fail on the damage: %v", err)
	}
	if filepath.Dir(got) != dir || !strings.HasPrefix(filepath.Base(got), "hops.db"+DamagedCopyPrefix) {
		t.Fatalf("want the damaged file kept aside in the data folder, got %s", got)
	}
	if fi, err := os.Stat(got); err != nil || fi.Size() == 0 {
		t.Fatalf("copy kept aside: %v", err)
	}
	if list, _ := bm.ListBackups(); len(list) != DefaultKeepCount+3 {
		t.Fatalf("older backups deleted (or the copy listed as a backup): %d", len(list))
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemDamagedCopyKept && strings.Contains(p.Reason, "Damaged copy kept from") && !strings.Contains(p.Reason, filepath.Base(got)))
	}
	if !found {
		t.Fatalf("the kept copy must be said in its own notice, with where it is listed (no UTC file name): %+v", bm.Problems())
	}
	// Never hidden: listed (Settings › Backups), never deleted by a cleanup, deleted only when asked.
	copies, err := bm.ListDamagedCopies()
	if err != nil || len(copies) != 1 || copies[0].Name != filepath.Base(got) || copies[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("the damaged copy must be listed: %+v %v", copies, err)
	}
	for _, p := range bm.Problems() {
		if p.Kind == ProblemDamagedCopyKept && !strings.Contains(p.Reason, "listed in Settings › Backups as \"Damaged copy kept from\"") {
			t.Errorf("the notice must say where it is listed: %q", p.Reason)
		}
	}
	bm.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", Full: true, CheckedAt: time.Now().UTC(), Findings: []CheckFinding{}})
	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(got); err != nil {
		t.Fatal("a cleanup deleted the damaged copy")
	}
	if files, err := bm.DamagedCopyFiles("../hops.db"); err == nil || files != nil {
		t.Fatal("a name outside the pattern must be refused")
	}
	if err := bm.DeleteDamagedCopy(filepath.Base(got)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatal("Delete must delete it")
	}
	if copies, _ := bm.ListDamagedCopies(); len(copies) != 0 {
		t.Fatalf("still listed: %+v", copies)
	}
}

// Q3: damage only the full check found is kept across a restart, and the next
// start runs the full check. Q4: the last full check's time is kept and sent.
func TestRecordCheck_FullDamageAndLastFullKeptAcrossRestart(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	now := time.Now().UTC().Truncate(time.Second)
	if bm.StartNeedsFullCheck() || bm.CheckStatus().LastFullAt != "" {
		t.Fatal("nothing on record yet")
	}
	bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: now,
		Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}, Count: 1})
	again := NewBackupManager(dbPath)
	if !again.StartNeedsFullCheck() {
		t.Fatal("the next start must run the full check")
	}
	if got := again.CheckStatus().LastFullAt; got != now.Format(time.RFC3339) || !strings.HasSuffix(got, "Z") {
		t.Fatalf("last full check: %q", got)
	}
	again.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", Full: true, CheckedAt: now.Add(time.Minute), Findings: []CheckFinding{}})
	if NewBackupManager(dbPath).StartNeedsFullCheck() {
		t.Fatal("a full check that passes ends it")
	}
}

// A quick_check that passes doesn't clear damage integrity_check found.
func TestRecordCheck_QuickPassDoesNotClearFullDamage(t *testing.T) {
	bm, _ := setupBackupTest(t)
	now := time.Now().UTC()
	bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: now,
		Count: 1, Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}})
	bm.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", CheckedAt: now.Add(time.Second), Findings: []CheckFinding{}})
	if !bm.DatabaseDamaged() {
		t.Fatal("a quick check cleared what the full check found")
	}
	bm.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", Full: true, CheckedAt: now.Add(2 * time.Second), Findings: []CheckFinding{}})
	if bm.DatabaseDamaged() {
		t.Fatal("a full check that passes clears it")
	}
	// A check whose file part couldn't run leaves the damage on record.
	bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", DamagedReason: "y", CheckedAt: now, Findings: []CheckFinding{}})
	bm.RecordCheck(CheckResult{Outcome: CheckBusy, Physical: "unchecked", Unchecked: []string{"the database file: busy"}, CheckedAt: now, Findings: []CheckFinding{}})
	if !bm.DatabaseDamaged() {
		t.Fatal("couldn't check cleared the damage")
	}
}

// Only one start check or Check database runs at a time.
func TestStartCheck_OneAtATime(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	started, done := bm.StartCheck(db, true, CheckByButton)
	again, done2 := bm.StartCheck(db, true, CheckByButton)
	if !started {
		t.Fatal("the first click starts a check")
	}
	if again && done2 != done {
		// The first may already have finished; then a second may start.
		<-done2
	}
	<-done
	st := bm.CheckStatus()
	if st.Running || st.Last == nil || st.Last.Trigger != CheckByButton || !st.Last.Full {
		t.Fatalf("status after: %+v", st)
	}
	bm.StopChecks()
}

func TestClassifyCheckErr(t *testing.T) {
	ctx := context.Background()
	if classifyCheckErr(ctx, errors.New("database is locked (5) (SQLITE_BUSY)")) != failBusy {
		t.Error("locked is busy")
	}
	if classifyCheckErr(ctx, errors.New("database disk image is malformed (11)")) != failDamaged {
		t.Error("malformed is damage")
	}
	if classifyCheckErr(ctx, context.DeadlineExceeded) != failTimeout {
		t.Error("out of time is busy")
	}
	if classifyCheckErr(ctx, errors.New("other")) != failOther {
		t.Error("other")
	}
}

// The notice's advice works: a recent backup can be restored over a damaged
// database (the damaged file is kept aside, the restore is staged).
func TestCheck_RestoreOverDamagedDatabase(t *testing.T) {
	good, _ := setupBackupTest(t)
	made, err := good.CreateBackup("manual")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	if err := os.MkdirAll(bm.backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(made)
	if err := copyFile(made, filepath.Join(bm.backupDir, name)); err != nil {
		t.Fatal(err)
	}
	if err := bm.RestoreBackup(db, name); err != nil {
		t.Fatalf("restoring a good backup over a damaged database must work: %v", err)
	}
	if !bm.PendingRestore() {
		t.Fatal("the restore must be staged")
	}
}

// Review I3: damage the full check found stays in the status after a quick check passes.
func TestCheckStatus_DamageOnRecordAfterQuickPass(t *testing.T) {
	bm, _ := setupBackupTest(t)
	now := time.Now().UTC()
	bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: now,
		Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}, Count: 1})
	bm.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", DataChecked: true, CheckedAt: now.Add(time.Second), Findings: []CheckFinding{}})
	st := bm.CheckStatus()
	if st.Last.Outcome != CheckOK || st.Damaged == nil || !st.Damaged.ByFull || st.Damaged.Since != now.Format(time.RFC3339) {
		t.Fatalf("the damage on record must be in the status whatever the last check said: %+v", st.Damaged)
	}
}

// Review M1: a check that couldn't run holds every clean-up until one runs cleanly.
func TestCheck_CouldntCheckHoldsEveryCleanup(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	writeOldBackups(t, bm, DefaultKeepCount+3)
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	BackupCheckTimeout = old
	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	list, _ := bm.ListBackups()
	if len(list) != DefaultKeepCount+4 {
		t.Fatalf("the daily clean-up deleted backups after a check that couldn't run: %d", len(list))
	}
	if _, err := bm.CleanupConfirmed([]string{list[len(list)-1].Name}); !errors.Is(err, ErrCleanupWhileUnchecked) {
		t.Fatalf("Clean up now must be held too: %v", err)
	}
	// A check that runs cleanly releases it (here: no data checker is "not run in full" for the
	// data part, but the hold follows "couldn't check", which a clean file and links check clears).
	bm.RecordCheck(bm.CheckDatabase(context.Background(), db, false, CheckByButton))
	if err := bm.CleanupHeld(); err != nil {
		t.Fatalf("a clean check releases the hold: %v", err)
	}
	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if list, _ := bm.ListBackups(); len(list) != DefaultKeepCount {
		t.Fatalf("after a clean check the clean-up runs: %d", len(list))
	}
}

// Review M4: a write still in the WAL is in the copy kept aside.
func TestSetAsideDamaged_KeepsWhatIsStillInTheWAL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db := openDB(t, path)
	if _, err := db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES ('t169.wal', 'still in the WAL')`); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("the write must be in the WAL for this test: %v", err)
	}
	bm := NewBackupManager(path)
	got, err := bm.setAsideDamaged("pre-restore")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := sql.Open("sqlite", got)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	var v string
	if err := cp.QueryRow(`SELECT value FROM app_settings WHERE key = 't169.wal'`).Scan(&v); err != nil || v != "still in the WAL" {
		t.Fatalf("the copy lost the write still in the WAL: %q %v", v, err)
	}
}

// Review M5: a restore applied clears the damage on record (it was the old file's).
func TestAfterRestore_ClearsDamageOnRecord(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: time.Now().UTC(),
		Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}, Count: 1})
	again := NewBackupManager(dbPath)
	if !again.DatabaseDamaged() {
		t.Fatal("setup: damage on record")
	}
	again.AfterRestore(true)
	if again.DatabaseDamaged() || again.StartNeedsFullCheck() || NewBackupManager(dbPath).DatabaseDamaged() {
		t.Fatal("a restore applied must clear the damage on record")
	}
}

// Review M2: the download of a damaged copy is scrubbed when the damage allows; the
// key renewal is said in the kept-copy notice.
func TestScrubbedDamagedCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db := openDB(t, path)
	if _, err := db.Exec(`INSERT INTO server_secrets (name, value) VALUES ('csrf_hmac', randomblob(32))`); err != nil {
		t.Fatal(err)
	}
	bm := NewBackupManager(path)
	kept, err := bm.setAsideDamaged("pre-factory-reset") // a sound file stands in: "lightly damaged"
	if err != nil {
		t.Fatal(err)
	}
	clean, drop, err := bm.ScrubbedDamagedCopy(filepath.Base(kept))
	if err != nil {
		t.Fatalf("a scrub the file allows must work: %v", err)
	}
	defer drop()
	cdb, err := sql.Open("sqlite", clean)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := countSignIns(cdb); err != nil || n != 0 {
		t.Fatalf("the download must hold no sign-in or secret key: %d %v", n, err)
	}
	cdb.Close()
	// The raw damaged file can't be scrubbed: an error, never a "scrubbed" raw file.
	junk := path + DamagedCopyPrefix + "2026-01-01_00-00-00"
	if err := os.WriteFile(junk, []byte(strings.Repeat("junk", 2000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bm.ScrubbedDamagedCopy(filepath.Base(junk)); err == nil {
		t.Fatal("junk can't be scrubbed")
	}
	if err := RenewSecretsAndSignOut(db); err != nil {
		t.Fatal(err)
	}
	if n, _ := countSignIns(db); n != 0 {
		t.Fatalf("live keys and sign-ins must be gone: %d", n)
	}
	bm.NoteKeysRenewed("HOPS made new keys.")
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemDamagedCopyKept && strings.Contains(p.Reason, "HOPS made new keys."))
	}
	if !found {
		t.Fatal("the renewal must be said in the kept-copy notice")
	}
}

func TestCheckErrWords_Plain(t *testing.T) {
	if got := checkErrWords(&PlainCheckError{Words: "the dashboards weren't checked"}); got != "the dashboards weren't checked" {
		t.Fatal(got)
	}
}

// Re-review R1: a lasting "couldn't check HOPS's data" (here: the data check always
// fails) never holds the clean-ups; only the file part not being checked does.
func TestCheck_DataSideCouldntCheckDoesNotHoldCleanups(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetDataChecker(func(context.Context, CheckQuerier, func(CheckFinding)) error {
		return &PlainCheckError{Words: "HOPS couldn't read its list of backgrounds"}
	})
	writeOldBackups(t, bm, DefaultKeepCount+3)
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	if err := bm.CleanupHeld(); err != nil {
		t.Fatalf("a data-side couldn't-check must not hold the clean-ups: %v", err)
	}
	if list, _ := bm.ListBackups(); len(list) != DefaultKeepCount {
		t.Fatalf("the clean-up after the backup must run: %d backups", len(list))
	}
	var unchecked *BackupProblem
	for _, p := range bm.Problems() {
		if p.Kind == ProblemDatabaseUnchecked {
			p := p
			unchecked = &p
		}
	}
	if unchecked == nil || unchecked.FileUnchecked || !strings.Contains(unchecked.Reason, "list of backgrounds") {
		t.Fatalf("still said, as data-side only: %+v", unchecked)
	}
	if bm.CheckStatus().CleanupHeld {
		t.Fatal("the status must not say the clean-ups are held")
	}
}

// Re-review R3: when the damage stops even the read that holds the WAL still, the
// kept-copy notice says the copy may miss the latest changes.
func TestSetAsideDamaged_NotHeldIsSaid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := os.WriteFile(path, append([]byte("junk over page one"), make([]byte, 8192)...), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	bm := NewBackupManager(path)
	if _, err := bm.setAsideDamaged("pre-restore"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemDamagedCopyKept && strings.Contains(p.Reason, "may be missing changes made in the last moments before it"))
	}
	if !found {
		t.Fatalf("the notice must say the copy may miss the latest changes: %+v", bm.Problems())
	}
}

// Owner (Task 169): while the file couldn't be checked, nothing older is deleted, so the
// "Never keep more than" ceiling stops new automatic backups instead: below it a backup is
// made; at it, the backup is skipped, nothing is deleted, the count never passes it, and the
// notice says so. Protected backups never count.
func TestCheck_HeldNeverPassesTheCeiling(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{KeepCount: 3, MaxCount: 5} })
	writeOldBackups(t, bm, 4)
	// A protected (manual) backup never counts towards the ceiling.
	if err := os.WriteFile(filepath.Join(bm.backupDir, BackupPrefix+"2026-01-01_00-00-59_manual"+BackupSuffix), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { BackupCheckTimeout = old })
	auto := func() int {
		list, _ := bm.ListBackups()
		n := 0
		for _, b := range list {
			if !IsProtectedBackup(b.Name) {
				n++
			}
		}
		return n
	}
	// Held, below the ceiling (4 of 5): made, nothing deleted.
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatalf("below the ceiling a backup is made: %v", err)
	}
	if auto() != 5 {
		t.Fatalf("want 5 automatic backups, got %d", auto())
	}
	// Held, at the ceiling: skipped, none deleted, never past it.
	for _, reason := range []string{"pre-config-update", "startup"} {
		_, err := bm.CreateBackupWithDB(db, reason)
		var ce *CeilingHeldError
		if !errors.As(err, &ce) || ce.Max != 5 {
			t.Fatalf("%s at the ceiling must be skipped: %v", reason, err)
		}
		if err := bm.CleanupOldBackups(); err != nil {
			t.Fatal(err)
		}
		if auto() != 5 {
			t.Fatalf("%s: the count must stay at the ceiling: %d", reason, auto())
		}
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemBackupSkippedCeiling && p.Count == 5)
	}
	if !found {
		t.Fatalf("the skipped backup must be a notice: %+v", bm.Problems())
	}
	// A manual Create is protected (never counts), so it is made even at the ceiling, and marked
	// as made without a check (owner, S2).
	man, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil || !IsProtectedBackup(filepath.Base(man)) || !bm.MadeWithoutCheck(man) || auto() != 5 {
		t.Fatalf("manual at the ceiling while held: %s %v (%d automatic)", man, err, auto())
	}
	list, _ := bm.ListBackups()
	marked := false
	for _, b := range list {
		marked = marked || (b.Name == filepath.Base(man) && b.Unchecked)
	}
	if !marked {
		t.Fatal("its row must say it was made without a check")
	}
	// The safety backup before a restore or a factory reset is protected (your own action): it is
	// made at the ceiling as a normal, scrubbed, listed backup, and never counts towards it.
	for _, reason := range []string{"pre-restore", "pre-factory-reset"} {
		got, err := bm.CreateBackupWithDB(db, reason)
		if err != nil || !strings.HasSuffix(filepath.Base(got), "_"+reason+BackupSuffix) || auto() != 5 {
			t.Fatalf("%s at the ceiling: %s %v (%d automatic)", reason, got, err, auto())
		}
		if !IsProtectedBackup(filepath.Base(got)) {
			t.Fatalf("%s must be protected", reason)
		}
	}
	if copies, _ := bm.ListDamagedCopies(); len(copies) != 0 {
		t.Fatalf("no raw copy kept aside for a file that isn't damaged: %+v", copies)
	}
}

// Re-review S1: the clean-up follows this backup's own check, even when another check records
// "couldn't check" between the check and the clean-up.
func TestCreateBackup_CleanupUsesItsOwnCheck(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{KeepCount: 3, MaxCount: 5} })
	writeOldBackups(t, bm, 5)
	bm.SetFailureHooks(FailureHooks{AfterGate: func(string) {
		bm.RecordCheck(CheckResult{Outcome: CheckBusy, Physical: "unchecked", Unchecked: []string{"the database file: busy"}, CheckedAt: time.Now().UTC(), Findings: []CheckFinding{}})
	}})
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	if list, _ := bm.ListBackups(); len(list) > 5 {
		t.Fatalf("the count passed the ceiling: %d", len(list))
	}
	for _, p := range bm.Problems() {
		if p.Kind == ProblemOverCeiling {
			t.Fatalf("not over the ceiling: %+v", p)
		}
	}
}

// Re-review S1: when the clean-up is held for damage found meanwhile, the count over the
// ceiling is a notice, never only a log line.
func TestCreateBackup_OverCeilingIsSaid(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{KeepCount: 3, MaxCount: 5} })
	writeOldBackups(t, bm, 5)
	bm.SetFailureHooks(FailureHooks{AfterGate: func(string) {
		bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: time.Now().UTC(),
			Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}, Count: 1})
	}})
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemOverCeiling && p.Count == 6 && strings.Contains(p.Reason, "more than the 5"))
	}
	if !found {
		t.Fatalf("over the ceiling must be a notice: %+v", bm.Problems())
	}
}

// Re-review S1: two backups at once while the file can't be checked, with one free slot
// under the ceiling: one is made, the other skipped; the count never passes the ceiling.
func TestCreateBackup_TwoAtOnceNeverPassTheCeiling(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{KeepCount: 3, MaxCount: 5} })
	writeOldBackups(t, bm, 4)
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { BackupCheckTimeout = old })
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := bm.CreateBackupWithDB(db, "pre-config-update")
			errs <- err
		}()
	}
	var skipped int
	for i := 0; i < 2; i++ {
		var ce *CeilingHeldError
		if err := <-errs; errors.As(err, &ce) {
			skipped++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	list, _ := bm.ListBackups()
	if len(list) != 5 || skipped != 1 {
		t.Fatalf("want 5 backups and one skipped, got %d and %d skipped", len(list), skipped)
	}
}

// Re-review T1: the over-the-ceiling notice is never stale: a Delete that brings the count
// within the limit clears it; while damaged it never suggests Clean up now; a listing that
// fails says it couldn't count.
func TestOverCeiling_ClearsAfterDeleteAndWordsByReason(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{KeepCount: 3, MaxCount: 5} })
	writeOldBackups(t, bm, 5)
	bm.SetFailureHooks(FailureHooks{AfterGate: func(string) {
		bm.RecordCheck(CheckResult{Outcome: CheckDamaged, Physical: "damaged", Full: true, DamagedReason: "x", CheckedAt: time.Now().UTC(),
			Findings: []CheckFinding{{Kind: FindingDamaged, Text: "X."}}, Count: 1})
	}})
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	over := func() *BackupProblem {
		for _, p := range bm.Problems() {
			if p.Kind == ProblemOverCeiling {
				p := p
				return &p
			}
		}
		return nil
	}
	p := over()
	if p == nil || strings.Contains(p.Reason, "Clean up now or Delete") || !strings.Contains(p.Reason, "restore a recent backup") {
		t.Fatalf("while damaged the advice is Delete or restore, never Clean up now: %+v", p)
	}
	list, _ := bm.ListBackups()
	if err := bm.DeleteBackup(list[len(list)-1].Name); err != nil {
		t.Fatal(err)
	}
	if p := over(); p != nil {
		t.Fatalf("a Delete that brings the count within the limit must clear the notice: %+v", p)
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(bm.backupDir, 0o000); err != nil {
			t.Fatal(err)
		}
		bm.NoteOverCeiling()
		os.Chmod(bm.backupDir, 0o755)
		if p := over(); p == nil || !strings.Contains(p.Reason, "couldn't count its backups") {
			t.Fatalf("a listing that fails must say it couldn't count: %+v", p)
		}
	}
}

// Re-review T2: "made without a check" comes from the backup's own check; a mark that can't
// be written is a notice, and the answer still says it.
func TestCreateBackup_UncheckedFromItsOwnCheck_MarkFailureSaid(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	old, oldMark := BackupCheckTimeout, writeMark
	BackupCheckTimeout = time.Nanosecond
	writeMark = func(string) error { return os.ErrPermission }
	t.Cleanup(func() { BackupCheckTimeout, writeMark = old, oldMark })
	res, err := bm.CreateBackupResult(db, "manual")
	if err != nil || !res.Unchecked {
		t.Fatalf("the answer must say made without a check, from its own check: %+v %v", res, err)
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemMarkUnwritten && strings.Contains(p.Reason, "may hold the same damage"))
	}
	if !found {
		t.Fatalf("a mark that can't be written must be a notice: %+v", bm.Problems())
	}
	// Kept across a restart (the row stays unmarked), and dismissible.
	again := NewBackupManager(dbPath)
	kept := false
	for _, p := range again.Problems() {
		kept = kept || p.Kind == ProblemMarkUnwritten
	}
	if !kept {
		t.Fatal("the mark notice must survive a restart")
	}
	if !again.DismissProblem(ProblemMarkUnwritten) {
		t.Fatal("it must be dismissible")
	}
	for _, p := range NewBackupManager(dbPath).Problems() {
		if p.Kind == ProblemMarkUnwritten {
			t.Fatal("a dismissal must be kept across a restart")
		}
	}
}

// Re-review T3: the backup before a save waits at most SaveBackupWait for another backup;
// past it, it is skipped (the save goes ahead) and said.
func TestCreateBackup_SaveBackupDoesNotWaitForever(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	old := SaveBackupWait
	SaveBackupWait = 50 * time.Millisecond
	t.Cleanup(func() { SaveBackupWait = old })
	bm.createMu.Lock() // another backup is running
	_, err := bm.CreateBackupWithDB(db, "pre-config-update")
	bm.createMu.Unlock()
	var be *BackupBusyError
	if !errors.As(err, &be) {
		t.Fatalf("want skipped as busy: %v", err)
	}
	found := false
	for _, p := range bm.Problems() {
		found = found || (p.Kind == ProblemBackupSkippedBusy && p.Trigger == "pre-config-update")
	}
	if !found {
		t.Fatalf("the skipped backup must be a notice: %+v", bm.Problems())
	}
}

// Re-review T4: the mark travels in the download archive and comes back with an upload; a
// mark whose backup is gone is swept at start.
func TestUncheckedMark_TravelsAndOrphansAreSwept(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	res, err := bm.CreateBackupResult(db, "manual")
	BackupCheckTimeout = old
	if err != nil || !bm.MadeWithoutCheck(res.Path) {
		t.Fatalf("setup: %v", err)
	}
	f, man, cleanup, err := bm.BuildBackupArchive(filepath.Base(res.Path))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !man.MadeWithoutCheck {
		t.Fatal("the archive's manifest must carry the mark")
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	up, err := bm.StoreUpload(f, UploadCaps{Total: 64 << 20, PerImage: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if !isRegular(bm.uncheckedMarkPath(up.Name)) {
		t.Fatal("an upload must bring the mark back")
	}
	// A mark left by a backup file deleted by hand is swept at start.
	if err := os.Remove(filepath.Join(bm.backupDir, up.Name)); err != nil {
		t.Fatal(err)
	}
	if err := SweepStaleTempFiles(dbPath); err != nil {
		t.Fatal(err)
	}
	if isRegular(bm.uncheckedMarkPath(up.Name)) {
		t.Fatal("the orphaned mark must be swept")
	}
	if !isRegular(bm.uncheckedMarkPath(filepath.Base(res.Path))) {
		t.Fatal("a mark whose backup is there must be kept")
	}
}
