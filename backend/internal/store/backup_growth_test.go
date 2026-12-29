package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The backup before every save doesn't grow with backups × pictures (Task 5.A7b, owner 2026-12-21: "2 - yes, fix
// it"). A7 measured 0.9 s a save on a setup with 600 pictures and about 100 backups. The cause: every backup's copy of
// the database carried every other backup's list of pictures (backups × pictures rows), which the scrub then deleted
// again, page by page; and each save wrote its own list of every picture, into a table that grew with it.

// pictureRecordRows is how many rows record which pictures backups need: the rows of every table that points at a
// picture but the icons and backgrounds themselves (read from the schema, so it counts whatever table does it).
func pictureRecordRows(t *testing.T, f *backupFixture) int {
	t.Helper()
	refs, err := referencesTo("picture_files(sha256)")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range refs {
		if r.table == "icons" || r.table == "backgrounds" || strings.HasPrefix(r.table, "removed_") {
			continue
		}
		n += count(t, f.db, `SELECT count(*) FROM `+r.table)
	}
	return n
}

// addIcons adds n icons of the admin's to the fixture.
func addIcons(t *testing.T, f *backupFixture, prefix string, n int) {
	t.Helper()
	for i := range n {
		b := pngBytes(fmt.Sprintf("%s-%d", prefix, i))
		if _, err := f.p.AddIcon(context.Background(), f.db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: fmt.Sprintf("%s %d", prefix, i)}); err != nil {
			t.Fatal(err)
		}
	}
}

// saveBackup is the backup before a save that went ahead.
func saveBackup(t *testing.T, f *backupFixture) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.s.MakeBeforeChange(ctx, `saving "Test"`); err != nil {
		t.Fatal(err)
	}
	f.s.ChangeDone(ctx)
}

// Backups of the same pictures record those pictures once, however many backups there are.
func TestBackupsOfTheSamePicturesRecordThemOnce(t *testing.T) {
	f := newBackupFixture(t)
	f.keep = 1000
	addIcons(t, f, "Rack", 29) // 30 pictures with the fixture's own
	for range 20 {
		saveBackup(t, f)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 20 {
		t.Fatalf("%d backups, want 20", n)
	}
	if n := pictureRecordRows(t, f); n != 30 {
		t.Fatalf("the record of which pictures the backups need has %d rows, want 30 (the 30 pictures once, not once a backup)", n)
	}
	// One more picture: the next backup needs a new list; the earlier ones keep theirs.
	addIcons(t, f, "Shelf", 1)
	saveBackup(t, f)
	saveBackup(t, f)
	if n := pictureRecordRows(t, f); n != 30+31 {
		t.Fatalf("after one more picture: %d rows, want 61 (the earlier 30 once, the new 31 once)", n)
	}
}

// A backup's copy of the database never holds the rows the scrub empties: not the other backups' lists of pictures
// (backups × pictures rows), nor sign-ins and secrets. So the copy, and the scrub after it, do the same work however
// many backups there are, even when every backup needs different pictures (as when pictures are added one by one).
func TestABackupsCopyNeverHoldsWhatTheScrubEmpties(t *testing.T) {
	f := newBackupFixture(t)
	f.keep = 1000
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', 'secret-hash', 0)`)
	for i := range 6 {
		addIcons(t, f, fmt.Sprint("Step", i), 1) // each backup needs different pictures
		saveBackup(t, f)
	}
	var found []string
	f.s.SetHooks(BackupHooks{Copied: func(path string) error {
		copyDB, err := openCopyReadOnly(path)
		if err != nil {
			return err
		}
		defer copyDB.Close()
		for _, table := range scrubEmptyOrder {
			var n int
			if err := copyDB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				found = append(found, fmt.Sprintf("%s: %d rows", table, n))
			}
		}
		return nil
	}})
	saveBackup(t, f)
	if len(found) > 0 {
		t.Fatalf("the backup's copy held rows the scrub then had to delete: %v", found)
	}
}

// The backup before a save takes no longer with 100 backups than with 10 (the same 300 pictures). Timed in turns on
// both, 5 times each, the medians compared, so a busy computer slows both alike.
func TestTheBackupBeforeASaveTakesNoLongerWithMoreBackups(t *testing.T) {
	fixture := func(backups int) *backupFixture {
		f := newBackupFixture(t)
		f.keep = 1000
		// As HOPS opens its database (sqlitefile.Open): WAL, synchronous NORMAL, secure delete.
		mustExec(t, f.db, `PRAGMA journal_mode=WAL`)
		mustExec(t, f.db, `PRAGMA synchronous=1`)
		mustExec(t, f.db, `PRAGMA secure_delete=1`)
		addIcons(t, f, "Pic", 299)
		for range backups {
			saveBackup(t, f)
		}
		return f
	}
	few, many := fixture(10), fixture(100)
	var tFew, tMany []time.Duration
	for range 5 {
		for _, c := range []struct {
			f   *backupFixture
			out *[]time.Duration
		}{{few, &tFew}, {many, &tMany}} {
			start := time.Now()
			saveBackup(t, c.f)
			*c.out = append(*c.out, time.Since(start))
		}
	}
	median := func(d []time.Duration) time.Duration { s := slices.Clone(d); slices.Sort(s); return s[len(s)/2] }
	mFew, mMany := median(tFew), median(tMany)
	t.Logf("median backup before a save: %v with 10 backups, %v with 100", mFew, mMany)
	if mMany > mFew*3/2 {
		t.Fatalf("with 100 backups the backup before a save took %v, with 10 %v: it grows with the backups", mMany, mFew)
	}
}

// The copy of a big setup takes no longer than the whole copy it replaced (VACUUM INTO), which copies more: A7b's load
// run found the copy taking 230 ms where VACUUM INTO took about 90, 150 of them in the icons, as each icon copied
// looked through every tile for those pointing at it (icons × tiles). 500 icons and 3,500 tiles, each showing one.
//
// Timed in 15 turns, each turn's copy against the whole copy straight after it, and judged by the turn the copy did best
// in: a copy that looks through every tile for each icon is slow in every turn. The copy is about 1.65 × the whole copy
// on a quiet computer (it makes the empty tables first and checks every key), and other work slows it more than the
// whole copy, for longer than one turn: the medians of 5 came close to the 2 × that way, and passed it once.
func TestTheCopyOfABigSetupTakesNoLongerThanAWholeCopy(t *testing.T) {
	fixture := func(icons int) *backupFixture {
		f := newBackupFixture(t)
		ctx := context.Background()
		addIcons(t, f, "Pic", icons)
		mustExec(t, f.db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1)`)
		mustExec(t, f.db, `INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main')`)
		var ids []int64
		if err := eachRow(ctx, f.db, `SELECT id FROM icons WHERE picture_sha256 IS NOT NULL ORDER BY id`, func(sc scanner) error {
			var id int64
			err := sc.Scan(&id)
			ids = append(ids, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		tx, err := f.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range icons * 7 {
			id := fmt.Sprintf("l%d", i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, kind, tab_id, position, x, y, name, icon_choice, icon_id)
  VALUES (?, 'link', 't1', ?, 0, ?, 'Tile', 'icon', ?)`, id, i, i, ids[i%len(ids)]); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO link_tiles (item_id, kind, url) VALUES (?, 'link', 'http://nas.example.lan')`, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := fixture(500)
	var bestKept, bestWhole time.Duration
	for i := range 15 {
		kept, whole := filepath.Join(f.dir, fmt.Sprintf("kept-%d.db", i)), filepath.Join(f.dir, fmt.Sprintf("whole-%d.db", i))
		start := time.Now()
		if err := copyKept(context.Background(), f.db, kept); err != nil {
			t.Fatal(err)
		}
		tKept := time.Since(start)
		start = time.Now()
		mustExec(t, f.db, `VACUUM INTO '`+whole+`'`)
		tWhole := time.Since(start)
		if i == 0 || tKept.Seconds()/tWhole.Seconds() < bestKept.Seconds()/bestWhole.Seconds() {
			bestKept, bestWhole = tKept, tWhole
		}
		_, _ = os.Remove(kept), os.Remove(whole)
	}
	t.Logf("best turn's copy of 500 icons and 3,500 tiles: %v; a whole copy (VACUUM INTO): %v", bestKept, bestWhole)
	if bestKept > bestWhole*2 {
		t.Fatalf("the copy took %v, a whole copy %v: it grows with icons × tiles", bestKept, bestWhole)
	}
}

// The copy's keys are checked whole before it is kept: a copy whose rows point at rows it doesn't have is refused
// and said. And the connection the copy was made on has its key checks back afterwards, whether the copy was kept
// or refused, so nothing HOPS saves through it later skips them.
func TestTheCopysKeysAreCheckedAndTheConnectionKeepsItsKeyChecks(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	keysOn := func(when string) {
		t.Helper()
		if n := count(t, f.db, `PRAGMA foreign_keys`); n != 1 {
			t.Fatalf("%s: the connection's key checks are %d, want 1", when, n)
		}
		_, err := f.db.ExecContext(ctx, `INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t9', 'nowhere', 9, 'Lost')`)
		if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
			t.Fatalf("%s: a tab of no dashboard was refused with %v, want the key check", when, err)
		}
	}
	if err := copyKept(ctx, f.db, filepath.Join(f.dir, "good.db")); err != nil {
		t.Fatal(err)
	}
	keysOn("after a copy kept")

	// A row pointing at nothing, as a database written without key checks could hold.
	mustExec(t, f.db, `PRAGMA foreign_keys=OFF`)
	mustExec(t, f.db, `INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'nowhere', 0, 'Lost')`)
	mustExec(t, f.db, `PRAGMA foreign_keys=ON`)
	err := copyKept(ctx, f.db, filepath.Join(f.dir, "broken.db"))
	if err == nil || !strings.Contains(err.Error(), "checking the copy's keys: 1 rows point at rows the copy doesn't have") {
		t.Fatalf("a copy with a broken key: %v, want it refused", err)
	}
	keysOn("after a copy refused")
}

// The copy without the emptied tables' rows, once scrubbed, holds exactly what a whole copy (VACUUM INTO) holds once
// scrubbed: the same tables and indexes with the same text, the same rows in every table (ContentPrint), the same ids
// given (AUTOINCREMENT's record) and the same header values. On a database with a row in every table, and on a
// database with gaps in its AUTOINCREMENT ids.
func TestABackupsCopyHoldsWhatAWholeCopyHeldOnceScrubbed(t *testing.T) {
	dir := t.TempDir()
	live := openFile(t, filepath.Join(dir, "hops.db"), "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	if err := Create(context.Background(), live); err != nil {
		t.Fatal(err)
	}
	for _, q := range fixture {
		mustExec(t, live, q)
	}
	// A gap in the scan results' ids: the next one given is above every id ever given, in the copy too.
	mustExec(t, live, `UPDATE sqlite_sequence SET seq = 41 WHERE name = 'scan_results'`)
	mustExec(t, live, `PRAGMA user_version = 7`)
	ctx := context.Background()
	whole, kept := filepath.Join(dir, "whole.db"), filepath.Join(dir, "kept.db")
	mustExec(t, live, `VACUUM INTO '`+whole+`'`)
	if err := copyKept(ctx, live, kept); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{whole, kept} {
		if err := Scrub(ctx, p); err != nil {
			t.Fatalf("scrubbing %s: %v (%s)", filepath.Base(p), err, detailOf(err))
		}
	}
	facts := func(p string) []string {
		db := openFile(t, p, "mode=ro")
		var out []string
		print, err := ContentPrint(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, "print "+print)
		rows, err := db.Query(`SELECT type || ' ' || name || ' ' || tbl_name || ' ' || coalesce(sql, '') FROM sqlite_master
  UNION ALL SELECT 'seq ' || name || ' ' || seq FROM sqlite_sequence ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		for _, h := range []string{"page_size", "auto_vacuum", "user_version", "application_id", "encoding"} {
			var v string
			if err := db.QueryRow(`PRAGMA ` + h).Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, h+" "+v)
		}
		return out
	}
	w, k := facts(whole), facts(kept)
	if !slices.Equal(w, k) {
		t.Fatalf("the copies differ once scrubbed:\nwhole: %v\nkept:  %v", w, k)
	}
	if !slices.Contains(k, "seq scan_results 41") || !slices.Contains(k, "user_version 7") {
		t.Fatalf("the ids given or the header weren't copied: %v", k)
	}
}

// Backups that share a picture set keep its pictures until the last of them goes: Clean up now's preview counts a
// picture only when every backup needing it would go; a download warns of a missing picture of the shared set on each
// backup; deleting one keeps the set and the picture; deleting the last drops the set, and the sweep frees the picture.
func TestBackupsSharingPicturesKeepThemUntilTheLastGoes(t *testing.T) {
	f := newBackupFixture(t)
	f.keep = 1000
	ctx := context.Background()
	b1 := f.make(t, backupBeforeSave)
	b2 := f.make(t, backupBeforeSave)
	set := func(b Backup) int {
		return count(t, f.db, `SELECT picture_set_id FROM backups WHERE id = ?`, b.ID)
	}
	if set(b1) != set(b2) || count(t, f.db, `SELECT count(*) FROM backup_picture_sets`) != 1 {
		t.Fatalf("two backups of the same pictures: sets %d and %d", set(b1), set(b2))
	}
	mustExec(t, f.db, `DELETE FROM icons`) // only the backups need the picture now
	if n, _, err := f.s.PicturesOnlyFor(ctx, []Backup{b1}); err != nil || n != 0 {
		t.Fatalf("deleting one of the two: %d pictures freed (%v), want 0", n, err)
	}
	if n, _, err := f.s.PicturesOnlyFor(ctx, []Backup{b1, b2}); err != nil || n != 1 {
		t.Fatalf("deleting both: %d pictures freed (%v), want 1", n, err)
	}
	file := filepath.Join(f.p.Dir(), fileName(f.sha, "image/png"))
	hidden := file + ".aside"
	if err := os.Rename(file, hidden); err != nil {
		t.Fatal(err)
	}
	for _, b := range []Backup{b1, b2} {
		if missing, err := f.s.MissingPictures(ctx, b.FileName); err != nil || len(missing) != 1 {
			t.Fatalf("%s's missing pictures: %v %v, want the shared one", b.FileName, missing, err)
		}
	}
	if err := os.Rename(hidden, file); err != nil {
		t.Fatal(err)
	}
	if err := DeleteBackupRow(ctx, f.db, b1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.Sweep(ctx, f.db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil || count(t, f.db, `SELECT count(*) FROM backup_picture_sets`) != 1 {
		t.Fatalf("after deleting one: the picture %v, sets %d; want both kept for the other backup", err,
			count(t, f.db, `SELECT count(*) FROM backup_picture_sets`))
	}
	if pics, err := BackupPictures(ctx, f.db, b2.ID); err != nil || !slices.Equal(pics, []string{f.sha}) {
		t.Fatalf("the other backup's pictures: %v %v", pics, err)
	}
	if err := DeleteBackupRow(ctx, f.db, b2.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backup_picture_sets`) + count(t, f.db, `SELECT count(*) FROM backup_set_pictures`); n != 0 {
		t.Fatalf("after deleting the last: %d set rows left", n)
	}
	sw, err := f.p.Sweep(ctx, f.db)
	if err != nil || !slices.Contains(sw.Removed, fileName(f.sha, "image/png")) {
		t.Fatalf("the sweep: %+v %v, want the picture freed", sw, err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the picture's file: %v, want it deleted", err)
	}
}

// A picture set no backup uses (left by any path) holds nothing back: the sweep drops it and frees its pictures.
func TestASetNoBackupUsesIsDroppedByTheSweep(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO backup_picture_sets (id) VALUES (50)`)
	mustExec(t, f.db, `INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (50, ?)`, f.sha)
	mustExec(t, f.db, `DELETE FROM icons`)
	sw, err := f.p.Sweep(ctx, f.db)
	if err != nil || !slices.Contains(sw.Removed, fileName(f.sha, "image/png")) || count(t, f.db, `SELECT count(*) FROM backup_picture_sets`) != 0 {
		t.Fatalf("the sweep: %+v %v", sw, err)
	}
}
