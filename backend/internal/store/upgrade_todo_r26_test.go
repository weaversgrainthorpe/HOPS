package store

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Fix round 26 (review R24-3, R24-1): every upgrade failure ends with what to do.

// Every failure a step of the upgrade can end in says what to do: the kinds fail() words, for any error a step gives.
func TestEveryUpgradeFailureSaysWhatToDo(t *testing.T) {
	u := &upgrade{release: "3.2.0"}
	for _, kind := range []string{UpgradeFailUnreadable, UpgradeFailBackup, UpgradeFailConvert} {
		for _, err := range []error{errors.New("disk I/O error"), failure("HOPS couldn't read its old table of icons, so it changed nothing and keeps your data as it was", "reading icons", errors.New("x"))} {
			f := u.fail(kind, err)
			if f.ToDo == "" || !strings.HasSuffix(f.Plain(), f.ToDo) {
				t.Errorf("%s (%v): no step to take: %q", kind, err, f.Plain())
			}
		}
	}
}

// Every failure upgrade.go words itself (an &UpgradeFailure{…} literal) gives its ToDo.
func TestEveryUpgradeFailureLiteralHasItsToDo(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "upgrade.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "UpgradeFailure" {
			return true
		}
		seen++
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "ToDo" {
					return true
				}
			}
		}
		// fail() fills in its ToDo by kind (the test above).
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Kind" {
					if v, ok := kv.Value.(*ast.Ident); ok && v.Name == "kind" {
						return true
					}
				}
			}
		}
		t.Errorf("%s: an UpgradeFailure with no ToDo", fset.Position(lit.Pos()))
		return true
	})
	if seen < 5 {
		t.Fatalf("only %d UpgradeFailure literals found: the test read nothing it could check", seen)
	}
}

// A rejected upgrade (owner, 2026-12-08: "if they cannot be fixed the import (upgrade) is rejected"; no
// Restore-while-failed): dashboards in no form any HOPS wrote, none at all, or data the conversion can't take, all say
// one thing: the data is unchanged, and the HOPS the admin had before still opens it; and they ask for a report, which
// the page words once, with where HOPS's log is (review R26-7: never a second request inside the step).
func TestARejectedUpgradeSaysTheOlderHOPSStillOpensTheData(t *testing.T) {
	refused := func(setup string) *UpgradeFailure {
		t.Helper()
		db := openTest(t)
		if _, err := db.Exec(setup); err != nil {
			t.Fatal(err)
		}
		_, err := FindForm(context.Background(), db)
		var uf *UpgradeFailure
		if !errors.As(err, &uf) {
			t.Fatalf("%s: %v", setup, err)
		}
		return uf
	}
	u := &upgrade{release: "3.2.0"}
	for name, uf := range map[string]*UpgradeFailure{
		"not json":  refused(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT); INSERT INTO config VALUES (1, 'not json')`),
		"no row":    refused(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT)`),
		"no config": refused(`CREATE TABLE icons (id TEXT)`),
		"convert":   u.fail(UpgradeFailConvert, errors.New("a tile with no kind")),
	} {
		plain := uf.Plain()
		if !strings.HasSuffix(plain, "Start the HOPS you had before again: it still opens your data") {
			t.Errorf("%s: %q doesn't say the HOPS you had before still opens your data", name, plain)
		}
		for _, never := range []string{"Restore", "Settings ›", "report", dbcheck.RestoreButton} {
			if strings.Contains(uf.ToDo, never) {
				t.Errorf("%s: the step %q has %q", name, uf.ToDo, never)
			}
		}
		if !uf.AsksForReport() {
			t.Errorf("%s: no report asked for: %q", name, plain)
		}
	}
}

// Review 3.6e F8: a store failure met inside the upgrade (a notice, the report or HOPS's own records it couldn't write,
// upgrade_changes.go via writeChanges) reaches the can't-start page, which has no Settings, no top bar and no About
// HOPS. Its words keep only what couldn't be done, after what the upgrade did, with the data-folder check in its
// can't-start form (the room advice when the disk is full); the page's step says what to do.
func TestAStoreFailureInsideTheUpgradeIsSaidForTheCantStartPage(t *testing.T) {
	u := &upgrade{release: "3.2.0", backedUp: true}
	for _, c := range []struct {
		what string
		err  error
		want string
	}{
		{noticeFailed, errors.New("disk I/O error"), "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS " +
			"couldn't record a notice for the admin (" + "check that HOPS is allowed to use its data folder and that the disk it is on is working)"},
		{reportFailed, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, "The upgrade stopped and changed nothing, so HOPS keeps " +
			"your data as it was: HOPS couldn't record the report of the upgrade or the restore (check the disk HOPS keeps its data on has room)"},
		{factsWriteFailed, errors.New("x"), "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS " +
			"couldn't write its own records (check that HOPS is allowed to use its data folder and that the disk it is on is working)"},
	} {
		f := u.fail(UpgradeFailConvert, failure(c.what, "a step", c.err))
		if want := c.want + ". " + copyInBackups; f.What != want {
			t.Errorf("%q:\n got %q\nwant %q", c.what, f.What, want)
		}
		for _, bad := range []string{"Settings", "About HOPS", "top bar", "Restart HOPS"} {
			if strings.Contains(f.What, bad) {
				t.Errorf("%q: the can't-start page has no %s: %q", c.what, bad, f.What)
			}
		}
	}
	// A failure worded as a whole sentence of its own keeps its words.
	whole := "HOPS couldn't read its old table of icons, so it changed nothing and keeps your data as it was"
	if f := u.fail(UpgradeFailConvert, failure(whole, "reading icons", errors.New("x"))); f.What != whole+". "+copyInBackups {
		t.Errorf("a whole sentence: %q", f.What)
	}
}

// Task 8.62: a safety backup refused because the old database is damaged says that, never "often a full disk"; the
// step is what the released 3.0.0 to 3.1.0 can do with a damaged database: restore a backup, or, as such
// a HOPS may not start or may refuse the restore (it can't copy the damaged data first), the by-hand steps of its own
// guide. Every other cause keeps its words.
func TestAnUpgradeOfADamagedDatabaseSaysItIsDamaged(t *testing.T) {
	const (
		damagedWhat = "Your HOPS database is damaged, so HOPS couldn't make the backup before the upgrade and didn't change your data"
		damagedToDo = "Start the HOPS you had before again, and restore a recent backup in it. If that HOPS doesn't start or refuses " +
			"to restore, put a backup back by hand. The steps for both are under Database problems in its guide (\"https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems\"). " +
			"Then upgrade again"
		otherWhat = "HOPS couldn't make the backup before the upgrade, so it didn't change your data; the HOPS you had before still opens it"
		otherToDo = "The cause is often a full disk, or HOPS not being allowed to write to its backups folder: put that right, then start HOPS again"
	)
	u := &upgrade{release: "3.2.0"}
	dmg := &OldDataDamaged{Reason: "part of the database file can't be read correctly"}
	for name, c := range map[string]struct {
		err        error
		what, todo string
	}{
		"damaged":          {dmg, damagedWhat, damagedToDo},
		"damaged, wrapped": {fmt.Errorf("before the upgrade: %w", dmg), damagedWhat, damagedToDo},
		"a full disk":      {&os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, otherWhat, otherToDo},
		"not allowed":      {&os.PathError{Op: "mkdir", Path: "x", Err: syscall.EACCES}, otherWhat, otherToDo},
		"anything else":    {errors.New("disk I/O error"), otherWhat, otherToDo},
	} {
		f := u.fail(UpgradeFailBackup, c.err)
		if f.What != c.what || f.ToDo != c.todo {
			t.Errorf("%s:\n got %q\n     %q\nwant %q\n     %q", name, f.What, f.ToDo, c.what, c.todo)
		}
		if f.Kind != UpgradeFailBackup || f.Detail() != c.err.Error() || f.AsksForReport() {
			t.Errorf("%s: kind %q, detail %q, asks for a report: %v", name, f.Kind, f.Detail(), f.AsksForReport())
		}
	}
}

// Task 8.62, fix round 1: a damaged database's step names the guide of the HOPS that made the data. HOPS 2's guide has
// no "Database problems": its by-hand steps are under Database issues, and nothing there says where Restore is, so the
// step does. A form HOPS doesn't know gets HOPS 3's words, never an empty step.
func TestTheDamagedDatabaseStepNamesTheGuideOfTheHOPSBefore(t *testing.T) {
	const (
		what  = "Your HOPS database is damaged, so HOPS couldn't make the backup before the upgrade and didn't change your data"
		hops2 = "Start the HOPS you had before again, and restore a recent backup in it. To do that, click Backups in its Admin Panel. If " +
			"that HOPS doesn't start or can't restore one, put a backup back by hand: the steps are under Database issues in " +
			"its guide (\"https://github.com/weaversgrainthorpe/HOPS/blob/v2.2.1/DEPLOY.md#database-issues\"). Then upgrade again"
		hops3 = "Start the HOPS you had before again, and restore a recent backup in it. If that HOPS doesn't start or refuses " +
			"to restore, put a backup back by hand. The steps for both are under Database problems in its guide " +
			"(\"https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems\"). Then upgrade again"
		otherToDo = "The cause is often a full disk, or HOPS not being allowed to write to its backups folder: put that right, then start HOPS again"
	)
	for form, todo := range map[OldForm]string{OldHOPS2: hops2, OldHOPS3: hops3, "": hops3, "4.x": hops3} {
		u := &upgrade{release: "3.2.0", form: form}
		f := u.fail(UpgradeFailBackup, fmt.Errorf("before the upgrade: %w", &OldDataDamaged{Reason: "x"}))
		if f.What != what || f.ToDo != todo {
			t.Errorf("form %q:\n got %q\n     %q\nwant %q\n     %q", form, f.What, f.ToDo, what, todo)
		}
		// Any other cause keeps its words, whichever HOPS made the data.
		if f := u.fail(UpgradeFailBackup, errors.New("disk I/O error")); f.ToDo != otherToDo {
			t.Errorf("form %q, another cause: %q", form, f.ToDo)
		}
	}
}

// Task 8.74: the check before the backup ran out of time, so it couldn't say that the database is damaged, and making the backup then
// failed on that damage: what is said is the same as when the check finds it, never that the disk may be full.
func TestABackupThatFailsOnTheDamageSaysTheDatabaseIsDamaged(t *testing.T) {
	inTime := oldSafetyCheckTimeout
	oldSafetyCheckTimeout = time.Nanosecond
	t.Cleanup(func() { oldSafetyCheckTimeout = inTime })
	for _, c := range []struct{ release, doc, todo string }{
		{"v2.2.1", "configdoc/testdata/v2_basic.json", upgradeDamagedToDoHOPS2},
		{"v3.1.0", "configdoc/testdata/v2_basic.v31.json", upgradeDamagedToDo},
	} {
		t.Run(c.release, func(t *testing.T) {
			in := oldInstall(t, c.release, c.doc)
			closeDB(t, in.db)
			path := in.path("hops.db")
			corruptRoot(t, path, "users") // not read before the backup is made
			before, kept := fileSum(t, path), backupFiles(t, in.dir)
			db := openFile(t, path, "")
			_, err := Upgrade(context.Background(), db, in.dir, "3.2.0", func(context.Context) (string, error) {
				made, _, err := OldSafetyBackup(db, path, testUpgradeReason)
				return made, err
			}, in.fetch.fetch, oldNow)
			var checked *OldDataDamaged
			var f *UpgradeFailure
			if !errors.As(err, &f) || f.Kind != UpgradeFailBackup || errors.As(err, &checked) || !strings.Contains(f.Detail(), "failed to write backup") {
				t.Fatalf("not a backup that failed while it was made: %#v", err)
			}
			if f.What != upgradeDamagedWhat || f.ToDo != c.todo {
				t.Errorf("\n got %q\n     %q\nwant %q\n     %q", f.What, f.ToDo, upgradeDamagedWhat, c.todo)
			}
			closeDB(t, db)
			if now := backupFiles(t, in.dir); fileSum(t, path) != before || !slices.Equal(now, kept) {
				t.Errorf("the database was changed, or the backups folder was: %q, was %q", now, kept)
			}
		})
	}
}

// What a database that can't be read is said to be, and what to do, for each reader (Task 8.74).
const (
	readDamagedWhat  = "Your HOPS database is damaged, so HOPS couldn't read all of it and didn't change anything"
	readDamagedOlder = "Start the HOPS you had before again, and restore a recent backup in it (in HOPS 2, click Backups in its Admin Panel " +
		"to do that). If that HOPS doesn't start or can't restore one, put a backup back by hand. The steps are in its guide: for HOPS 3, " +
		"under Database problems (\"https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems\"); for HOPS 2, under " +
		"Database issues (\"https://github.com/weaversgrainthorpe/HOPS/blob/v2.2.1/DEPLOY.md#database-issues\"). Then upgrade again"
	readDamagedThis = "Put a backup back by hand: the steps are under Put a backup back by hand, in Installation & Deployment: the details, " +
		"at \"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#put-a-backup-back-by-hand\""
	readDamagedAny = "Have you just upgraded HOPS? " + readDamagedOlder + ". If you haven't upgraded it, put a backup back by hand: the steps " +
		"are under Put a backup back by hand, in Installation & Deployment: the details, at " +
		"\"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#put-a-backup-back-by-hand\""
	tryOnceMore = "Start HOPS again to try once more. If it happens again, check that HOPS is allowed to use its data folder and that the " +
		"disk it is on is working"
)

// overwritePage overwrites one page of the database file at path, as a failing disk does.
func overwritePage(t *testing.T, path string, page func(file []byte, size int) int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	size := int(binary.BigEndian.Uint16(b[16:]))
	at := (page(b, size) - 1) * size
	copy(b[at:at+size], bytes.Repeat([]byte{0xff}, size))
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// lastSchemaPage is the last page of the list of tables, which doesn't fit in the file's first page.
func lastSchemaPage(t *testing.T) func([]byte, int) int {
	return func(b []byte, _ int) int {
		if b[100] != 5 { // an interior page: the list goes on in others
			t.Fatalf("the list of tables is all in the first page (kind %d)", b[100])
		}
		return int(binary.BigEndian.Uint32(b[108:]))
	}
}

// Task 8.74: a database so damaged that HOPS can't tell what it holds, or can't read its dashboards, is said to be damaged, never
// that the disk or the rights may be to blame, and the step is one its reader can take: the older HOPS for an older HOPS's data, a
// backup put back by hand for this HOPS's own.
func TestADatabaseTooDamagedToUpgradeIsSaidToBeDamaged(t *testing.T) {
	this := func(t *testing.T) string {
		dir := t.TempDir()
		db := openIn(t, dir)
		if err := FreshInstall(context.Background(), db, dir, "3.2.0", freshNow); err != nil {
			t.Fatal(err)
		}
		closeDB(t, db)
		return filepath.Join(dir, "hops.db")
	}
	older := func(t *testing.T) string {
		in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
		closeDB(t, in.db)
		return in.path("hops.db")
	}
	for name, c := range map[string]struct {
		file func(t *testing.T) string
		harm func(t *testing.T, path string)
		todo string
	}{
		"an older HOPS's dashboards": {older, func(t *testing.T, path string) { corruptRoot(t, path, "config") }, readDamagedOlder},
		"this HOPS's own record":     {this, func(t *testing.T, path string) { corruptRoot(t, path, "data_facts") }, readDamagedThis},
		"an older HOPS's tables":     {older, func(t *testing.T, path string) { overwritePage(t, path, lastSchemaPage(t)) }, readDamagedAny},
		"this HOPS's tables":         {this, func(t *testing.T, path string) { overwritePage(t, path, lastSchemaPage(t)) }, readDamagedAny},
	} {
		t.Run(name, func(t *testing.T) {
			path := c.file(t)
			c.harm(t, path)
			before := fileSum(t, path)
			db := openFile(t, path, "")
			_, ferr := FindForm(context.Background(), db)
			_, uerr := Upgrade(context.Background(), db, filepath.Dir(path), "3.2.0", nil, nil, oldNow)
			for call, err := range map[string]error{"FindForm": ferr, "Upgrade": uerr} {
				var f *UpgradeFailure
				if !errors.As(err, &f) {
					t.Fatalf("%s: %v", call, err)
				}
				if f.What != readDamagedWhat || f.ToDo != c.todo {
					t.Errorf("%s:\n got %q\n     %q\nwant %q\n     %q", call, f.What, f.ToDo, readDamagedWhat, c.todo)
				}
				if f.Kind != UpgradeFailUnreadable || f.AsksForReport() || !dbcheck.MeansDamage(f) || f.Detail() == "" {
					t.Errorf("%s: %+v", call, f)
				}
			}
			closeDB(t, db)
			if fileSum(t, path) != before {
				t.Error("the database was changed")
			}
		})
	}
}

// Task 8.74: only an error that means damage is said to be damage; every other cause keeps its words, at each place that reads.
func TestOnlyDamageIsSaidToBeDamage(t *testing.T) {
	junk := filepath.Join(t.TempDir(), "hops.db")
	if err := os.WriteFile(junk, bytes.Repeat([]byte("not a database"), 400), 0o600); err != nil {
		t.Fatal(err)
	}
	_, damage := openFile(t, junk, "").Exec(`SELECT name FROM sqlite_master`) // SQLite's own error
	if damage == nil {
		t.Fatal("a file that isn't a database was read")
	}
	causes := map[string]struct {
		err     error
		damaged bool
	}{
		"damaged":          {damage, true},
		"damaged, wrapped": {fmt.Errorf("reading: %w", damage), true},
		"busy":             {errors.New("database is locked (5) (SQLITE_BUSY)"), false},
		"too slow":         {fmt.Errorf("reading: %w", context.DeadlineExceeded), false},
		"not allowed":      {&os.PathError{Op: "open", Path: "x", Err: syscall.EACCES}, false},
		"the disk":         {errors.New("disk I/O error (10)"), false},
	}
	for name, c := range causes {
		f := unreadableData("HOPS couldn't read its database", DamagedToDoThisHOPS, c.err)
		what, todo := "HOPS couldn't read its database, so it didn't change anything", tryOnceMore
		if c.damaged {
			what, todo = readDamagedWhat, readDamagedThis
		}
		if f.Kind != UpgradeFailUnreadable || f.What != what || f.ToDo != todo || f.Technical != c.err.Error() || f.Err != c.err {
			t.Errorf("finding the form, %s: %+v", name, f)
		}

		// Reading the old tables, once the form is known: a failure of the store, with the cause inside it.
		const table = "HOPS couldn't read its old table of icons, so it changed nothing and keeps your data as it was"
		for form, guide := range map[OldForm]string{OldHOPS2: upgradeDamagedToDoHOPS2, OldHOPS3: upgradeDamagedToDo} {
			f := (&upgrade{release: "3.2.0", form: form}).fail(UpgradeFailUnreadable, failure(table, "reading icons", c.err))
			what, todo := table, tryOnceMore+". The HOPS you had before still opens your data"
			if c.damaged {
				what, todo = readDamagedWhat, guide
			}
			if f.What != what || f.ToDo != todo || f.Technical != "reading icons: "+c.err.Error() {
				t.Errorf("reading the tables of %s, %s: %+v", form, name, f)
			}
		}
	}
}
