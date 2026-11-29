package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// The start-up upgrade (design §5.2; plan phase 2.4): old data, in any released form, into the new model,
// after the safety backup, all or nothing. Upgrade runs the steps in order:
//
//  1. Find the form (design §5.1). A newer or unknown one is refused, nothing changed. The new form (a
//     data_facts row) has nothing to convert: only HOPS's own leftover temporary copies are removed (N3).
//  2. The safety backup (Task 199, injected). If it fails, nothing is converted (tenet 9: "if that backup
//     fails, the conversion is refused rather than attempted").
//  3. Read the old tables, the data folder and the dashboards document into memory.
//  4. Pictures: a pictures/ folder an earlier stopped try left is removed first (R3); the outside pictures are
//     copied in once (tenet 10), the try recorded in the old database before anything is fetched.
//  5–6. ONE transaction: the old tables go, the new ones are made, everything is written (phases 2.1–2.3),
//     the fresh-install admin when none was kept (F7d), the conversion's own check, data_facts, the
//     upgrade-changes notice with every listing line, the keys checked; commit. SQLite makes it all or
//     nothing, so a stop at any moment leaves the old database or the new one, never a mix.
//  7. After the commit: each planned copy's fingerprint is checked, then exactly what the listing lines
//     promised is removed (the backgrounds list, the old pictures folders, the attic, each carried backup's
//     record, the backup notices, the added backups' pictures); unknown files stay where they are. Anything
//     that couldn't be removed or checked is added to the listing (a notice line, never only a log). Then
//     VACUUM, skipped and said when the disk hasn't room. The one-time copies' temporary files are removed on
//     every path.
//  8. A second start finds data_facts and does nothing.
//
// Unwired: nothing in HOPS calls it yet (phase 3.1 does, from cmd/hops).

// The forms Upgrade can find, besides the old ones (OldForm).
const (
	// FormEmpty: a database with no tables at all (a fresh install): nothing to convert. Making a fresh
	// install's tables is start-up's own job (phase 3.1), not the upgrade's.
	FormEmpty = "empty"
	// FormNew: the new form (a data_facts row): nothing to convert.
	FormNew = "new"
)

// Why an upgrade failed, so the start-up page can say what will help (as configdoc's MigrationFail kinds).
const (
	// UpgradeFailNewer: the data is from a HOPS this one doesn't know (perhaps a newer one); nothing changed.
	UpgradeFailNewer = "newer"
	// UpgradeFailUnreadable: HOPS couldn't read part of its data; nothing changed.
	UpgradeFailUnreadable = "unreadable"
	// UpgradeFailBackup: the safety backup couldn't be made, so nothing was converted.
	UpgradeFailBackup = "backup"
	// UpgradeFailConvert: the conversion stopped; nothing changed, and the safety backup holds a copy.
	UpgradeFailConvert = "convert"
)

// SafetyBackup takes the pinned safety backup before the upgrade (Task 199) and answers its file's name in the
// backups folder. Upgrade calls it only when there is old data to convert.
type SafetyBackup func(ctx context.Context) (file string, err error)

// UpgradeResult is what a start's upgrade did.
type UpgradeResult struct {
	// Form is what was found: FormEmpty, FormNew, or the old form converted (an OldForm).
	Form string
	// Converted: old data was converted at this start.
	Converted bool
	// Listed is how many lines the upgrade-changes notice holds.
	Listed int
	// SpaceGivenBack: VACUUM gave the old data's space back.
	SpaceGivenBack bool
	// NotRecorded, when set, is why something that went wrong after the commit (a file that couldn't be
	// removed, a copy that didn't check, the space not given back) couldn't be added to the listing: the
	// start must say it, since no notice does. The data itself is converted and in use.
	NotRecorded error
}

// UpgradeFailure is an upgrade that didn't happen: nothing of the data changed. Its words say what failed,
// whether the safety backup holds a copy, and what to do.
type UpgradeFailure struct {
	Kind string // one of the UpgradeFail kinds
	// What is what failed, in plain words.
	What string
	// BackupHolds: the safety backup was made, so it holds a copy of the data as it was.
	BackupHolds bool
	// ToDo is what to do, in plain words.
	ToDo string
	// Release is the release being upgraded to, which names the safety backup.
	Release   string
	Technical string
	Err       error
}

// Plain is the failure for the admin: what failed, the safety backup, what to do.
func (f *UpgradeFailure) Plain() string {
	s := strings.TrimSuffix(f.What, ".")
	if f.BackupHolds {
		s += ". A copy of your data from before the upgrade is in the backup named " + backupPlace(f.Release)
	}
	if f.ToDo != "" {
		s += ". " + f.ToDo
	}
	return s
}

func (f *UpgradeFailure) Detail() string { return f.Technical }
func (f *UpgradeFailure) Error() string  { return f.Plain() }
func (f *UpgradeFailure) Unwrap() error  { return f.Err }

// backupPlace names the safety backup as Settings › Backups shows it (one name, owner 2026-11-28).
func backupPlace(release string) string {
	return `"Before the upgrade to ` + release + `" on Settings › Backups`
}

// releaseOf is a version's release number ("3.2.0" for 3.2.0-dev.12.…), or the version as it is.
func releaseOf(v string) string {
	if r := version.Release(v); r != "" {
		return r
	}
	return v
}

// The words of each failure.
const (
	upgradeNewerWhat = "This data was last used by a HOPS this one doesn't know (perhaps a newer one), so HOPS " +
		"didn't change it"
	upgradeNewerToDo   = "Start the HOPS that last used this data again"
	upgradeCorruptWhat = "HOPS couldn't read your saved dashboards: they aren't in a form any HOPS wrote, so HOPS " +
		"didn't change anything"
	upgradeCorruptToDo = "Restore a recent backup on Settings › Backups; Details say what HOPS found"
	upgradeNoDocWhat   = "HOPS couldn't find your saved dashboards in its database, so it didn't change anything"
	upgradeBackupWhat  = "HOPS couldn't make the backup before the upgrade, so it didn't change your data; the " +
		"HOPS you had before still opens it"
	upgradeBackupToDo = "Open Details to see why (often disk space, or HOPS not being allowed to write to its " +
		"backups folder), fix it, then start HOPS again"
	upgradeConvertToDo = "The HOPS you had before still opens your data. Please report the problem, with the Details"
	// upgradeWriteFailed: the one transaction couldn't be started or committed.
	upgradeWriteFailed = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS couldn't " +
		"save the converted data (check the disk HOPS keeps its data on has room)"
	upgradeBackupGone = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: the backup " +
		"HOPS made before the upgrade isn't in its backups folder"
	upgradeCheckFailed = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: the converted " +
		"data didn't hold everything the old data did"
)

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): upgradeStepForTest runs after each step
// named below (q: the transaction, inside it; nil outside); an error stops the upgrade there, as a failure or a
// stop at that moment would.
var upgradeStepForTest func(step string, q querier) error

// The steps a test can stop the upgrade after, in order.
const (
	stepFound    = "found"             // the form is known; nothing done
	stepBackedUp = "backed-up"         // the safety backup is made
	stepRead     = "read"              // everything is in memory
	stepCopied   = "copied"            // the outside pictures are copied (the try recorded)
	stepReplaced = "tables-replaced"   // inside the transaction: the old tables gone, the new ones made
	stepWritten  = "written"           // inside the transaction: everything written and checked, not committed
	stepCommit   = "committed"         // the new data is in use
	stepChecked  = "copies-checked"    // each planned copy's fingerprint checked
	stepRemoved  = "old-files-removed" // the old files removed
	stepVacuumed = "vacuumed"          // the space given back (or not)
)

func upgradeStep(step string) error { return upgradeStepIn(step, nil) }

// stoppedAt: a test stopped the upgrade after the commit, at step (nothing in HOPS stops it there).
func stoppedAt(step string) bool { return upgradeStep(step) != nil }

func upgradeStepIn(step string, q querier) error {
	if upgradeStepForTest != nil {
		return upgradeStepForTest(step, q)
	}
	return nil
}

// Upgrade converts the data in db (whose data folder is dataDir) for release, at now (HOPS's clock, ms):
// see the top of this file. A failure is an *UpgradeFailure, and nothing of the data changed.
func Upgrade(ctx context.Context, db *sql.DB, dataDir, release string, backup SafetyBackup, fetch Fetch, now int64) (*UpgradeResult, error) {
	res := &UpgradeResult{}
	form, doc, ferr := findForm(ctx, db)
	if ferr != nil {
		return res, ferr
	}
	res.Form = form
	switch form {
	case FormEmpty:
		return res, nil
	case FormNew:
		res.NotRecorded = tidyAtStart(ctx, db, filepath.Clean(dataDir), now)
		return res, nil
	}
	u := &upgrade{ctx: ctx, db: db, dir: filepath.Clean(dataDir), release: release, form: OldForm(form), doc: doc, now: now}
	if err := upgradeStep(stepFound); err != nil {
		return res, u.fail(UpgradeFailConvert, err)
	}
	return res, u.run(res, backup, fetch)
}

// upgrade is one start's conversion.
type upgrade struct {
	ctx      context.Context
	db       *sql.DB
	dir      string
	release  string
	form     OldForm
	doc      configdoc.Obj
	now      int64
	backedUp bool
	old      *OldTables
	df       *DataFolder
	outside  *OutsideCopies
	plan     []PlannedCopy
	noticeID int64
	after    []Change // what went wrong after the commit, for the listing
}

// fail is the failure of a step: its words, and whether the safety backup holds a copy.
func (u *upgrade) fail(kind string, err error) *UpgradeFailure {
	var uf *UpgradeFailure
	if errors.As(err, &uf) {
		return uf
	}
	f := &UpgradeFailure{Kind: kind, BackupHolds: u.backedUp, Release: releaseOf(u.release), Err: err, What: plainOf(err),
		Technical: technicalOf(err)}
	switch kind {
	case UpgradeFailBackup:
		f.What, f.ToDo = upgradeBackupWhat, upgradeBackupToDo
		f.Technical = err.Error()
	case UpgradeFailConvert:
		f.ToDo = upgradeConvertToDo
	}
	return f
}

// plainOf is an error's plain words (the store's errors have them); any other is said as a stop.
func plainOf(err error) string {
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		return p.Plain()
	}
	return convertFailed
}

func technicalOf(err error) string {
	var d interface{ Detail() string }
	if errors.As(err, &d) && d.Detail() != "" {
		return d.Detail()
	}
	return err.Error()
}

func (u *upgrade) run(res *UpgradeResult, backup SafetyBackup, fetch Fetch) error {
	// 2. The safety backup: no conversion without it.
	if backup == nil {
		return u.fail(UpgradeFailBackup, errors.New("no safety backup was given to the upgrade"))
	}
	file, err := backup(u.ctx)
	if err != nil {
		return u.fail(UpgradeFailBackup, err)
	}
	u.backedUp = true
	if err := upgradeStep(stepBackedUp); err != nil {
		return u.fail(UpgradeFailConvert, err)
	}

	// 3. Read everything.
	if u.old, err = ReadOldTables(u.ctx, u.db, u.form); err != nil {
		return u.fail(UpgradeFailUnreadable, err)
	}
	if u.df, err = ReadDataFolder(u.dir); err != nil {
		return u.fail(UpgradeFailUnreadable, err)
	}
	if !u.df.holdsBackup(file) {
		return u.fail(UpgradeFailConvert, failure(upgradeBackupGone, "looking for the safety backup",
			fmt.Errorf("%q isn't a backup in %s", file, oldBackupsDir)))
	}
	if err := upgradeStep(stepRead); err != nil {
		return u.fail(UpgradeFailConvert, err)
	}

	// 4. Pictures. An earlier stopped try's copies go first: nothing of a try that didn't commit stands in
	// for this one (R3). Released HOPS never wrote pictures/, so it holds only such copies.
	pictures := filepath.Join(u.dir, "pictures")
	if err := os.RemoveAll(pictures); err != nil {
		return u.fail(UpgradeFailConvert, failure(dataFolderUnreadable, "removing the pictures an earlier try left", err))
	}
	oc, err := u.dryRunOld()
	if err != nil {
		return u.fail(UpgradeFailConvert, err)
	}
	addrs, err := FindOutside(u.doc, oc, u.df)
	if err != nil {
		return u.fail(UpgradeFailConvert, err)
	}
	u.outside, err = CopyOutsideOnce(u.ctx, u.db, u.dir, addrs, fetch)
	if err != nil {
		return u.fail(UpgradeFailConvert, err)
	}
	closed := false
	closeCopies := func() error {
		if closed {
			return nil
		}
		closed = true
		return u.outside.Close()
	}
	defer func() { _ = closeCopies() }() // every path; a file left is removed by the next start (N3)
	if err := upgradeStep(stepCopied); err != nil {
		return u.fail(UpgradeFailConvert, err)
	}

	// 5–6. One transaction.
	var changes []Change
	pics := NewPictures(pictures)
	err = pics.withPicturesAs(u.ctx, u.db, upgradeWriteFailed, "the upgrade", func(tx *sql.Tx, add *Adder) error {
		var err error
		changes, err = u.write(tx, add)
		return err
	})
	if err != nil {
		if cerr := closeCopies(); cerr != nil {
			err = fmt.Errorf("%w (and %v)", err, cerr)
		}
		_ = os.RemoveAll(pictures) // this try's copies; the next try removes any left first
		return u.fail(UpgradeFailConvert, err)
	}
	res.Converted, res.Listed = true, len(changes)
	if stoppedAt(stepCommit) {
		return nil // a test's stop after the commit: the data is converted (the test sees what is left)
	}

	// 7. After the commit.
	if cerr := closeCopies(); cerr != nil {
		for _, n := range copyLeftovers(u.dir) {
			u.after = append(u.after, Change{Kind: ChangeFileNotCarried, Old: n, Reason: reasonLeftHere})
		}
	}
	tidied, err := tidyOldFiles(u.ctx, u.db, u.dir, u.plan, stoppedAt)
	u.after = append(u.after, tidied...)
	if errors.Is(err, errStopped) {
		return nil
	}
	if err != nil {
		u.after = append(u.after, Change{Kind: ChangeOldFileNotRemoved, Field: technicalOf(err)})
	}
	res.SpaceGivenBack = u.vacuum()
	if _, err := MarkDoneOnce(u.ctx, u.db, onceOldFilesTidied, u.now); err != nil {
		// The next start tidies again (it removes nothing more, lists what it can't, and gives the space back); said.
		u.after = append(u.after, Change{Kind: ChangeOldFileNotRemoved, Field: technicalOf(err)})
	}
	if stoppedAt(stepVacuumed) {
		return nil
	}
	if len(u.after) > 0 {
		if err := u.addToListing(u.after); err != nil {
			res.NotRecorded = err
		} else {
			res.Listed += len(u.after)
		}
	}
	return nil
}

// write is the one transaction's work (design §5.2 steps 5 and 6): it answers every listing line.
func (u *upgrade) write(tx *sql.Tx, add *Adder) ([]Change, error) {
	ctx := u.ctx
	if err := replaceTables(ctx, tx); err != nil {
		return nil, err
	}
	if err := upgradeStepIn(stepReplaced, tx); err != nil {
		return nil, err
	}
	oc, err := u.old.Write(ctx, tx, u.now)
	if err != nil {
		return nil, err
	}
	if err := freshAdminIfNone(ctx, tx); err != nil {
		return nil, err
	}
	fr, err := u.df.Write(ctx, tx, add, oc, u.outside)
	if err != nil {
		return nil, err
	}
	conv, _, err := ConvertAndSave(ctx, tx, add, u.doc, fr.Pictures())
	if err != nil {
		return nil, err
	}
	if u.plan, err = fr.Finish("upgrade", conv.Changes, u.now); err != nil {
		return nil, err
	}
	changes := append(append(append([]Change(nil), oc.Changes...), fr.Changes...), conv.Changes...)
	if err := checkConverted(ctx, tx, u.doc, changes); err != nil {
		return nil, err
	}
	if err := WriteDataFacts(ctx, tx, DataFacts{LastRunVersion: u.release, StatusTrackingSinceAt: oc.StatusTrackingSince}); err != nil {
		return nil, err
	}
	if u.noticeID, err = raiseListing(ctx, tx, upgradeNoticeKind, releaseOf(u.release), u.now, changes); err != nil {
		return nil, err
	}
	if err := keysSound(ctx, tx); err != nil {
		return nil, err
	}
	if err := upgradeStepIn(stepWritten, tx); err != nil {
		return nil, err
	}
	return changes, nil
}

// ---- 1. the form ---------------------------------------------------------------------------------------

// findForm is which data db holds (design §5.1) and, for an old form, its dashboards document. Reading changes
// nothing; a form HOPS doesn't know is refused.
func findForm(ctx context.Context, db *sql.DB) (string, configdoc.Obj, error) {
	unreadable := func(what string, err error) error {
		return &UpgradeFailure{Kind: UpgradeFailUnreadable, What: "HOPS couldn't read " + what + ", so it didn't change " +
			"anything", ToDo: "Open Details to see why, then restart HOPS from Settings › Global settings",
			Technical: err.Error(), Err: err}
	}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return "", nil, unreadable("its database", err)
	}
	tables := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return "", nil, unreadable("its database", err)
		}
		tables[n] = true
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return "", nil, unreadable("its database", err)
	}
	switch {
	case len(tables) == 0:
		return FormEmpty, nil, nil
	case tables["data_facts"]:
		if _, err := ReadDataFacts(ctx, db); err != nil {
			return "", nil, unreadable("which HOPS last used this data", err)
		}
		return FormNew, nil, nil
	case tables["dashboards"]:
		// New tables without their facts: no HOPS writes that (the conversion is one transaction).
		return "", nil, &UpgradeFailure{Kind: UpgradeFailNewer, What: upgradeNewerWhat, ToDo: upgradeNewerToDo,
			Technical: "a dashboards table without data_facts"}
	case !tables["config"]:
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeNoDocWhat, ToDo: upgradeCorruptToDo,
			Technical: "no config table"}
	}
	var raw string
	err = db.QueryRowContext(ctx, `SELECT data FROM config WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeNoDocWhat, ToDo: upgradeCorruptToDo,
			Technical: "no config row", Err: err}
	}
	if err != nil {
		return "", nil, unreadable("your saved dashboards", err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		if err == nil {
			err = errors.New("the stored dashboards are null")
		}
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeCorruptWhat, ToDo: upgradeCorruptToDo,
			Technical: "the stored dashboards aren't JSON: " + err.Error(), Err: err}
	}
	newer := func(detail string) error {
		return &UpgradeFailure{Kind: UpgradeFailNewer, What: upgradeNewerWhat, ToDo: upgradeNewerToDo, Technical: detail}
	}
	if !configdoc.IsV3(doc) {
		if v, has := doc["schemaVersion"]; has && v != nil && fmt.Sprint(v) != "2" {
			return "", nil, newer("schemaVersion " + trunc(fmt.Sprint(v)))
		}
		return string(OldHOPS2), doc, nil
	}
	v, ok := configdoc.LayoutVersionOf(doc)
	switch {
	case ok && v == configdoc.UpgradesFromLayoutVersion:
		return string(OldHOPS3), doc, nil
	case ok && v == configdoc.LayoutVersion:
		return string(OldHOPS32Dev), doc, nil
	}
	return "", nil, newer("layoutVersion " + trunc(fmt.Sprint(doc[configdoc.LayoutVersionKey])))
}

// ---- 4. the dry run that finds the old tables' outside pictures ----------------------------------------

// dryRunOld writes the old tables into the new ones in a transaction it then rolls back, to learn which of
// their pictures are at other websites (FindOutside), exactly as the real write will ask for them. Nothing is
// kept. A failure here stops the upgrade before anything is fetched.
func (u *upgrade) dryRunOld() (*OldConverted, error) {
	tx, err := u.db.BeginTx(u.ctx, nil)
	if err != nil {
		return nil, failure(convertFailed, "starting to read the old tables' pictures", err)
	}
	defer func() { _ = tx.Rollback() }() // nothing of the dry run is kept, ever
	if err := replaceTables(u.ctx, tx); err != nil {
		return nil, err
	}
	return u.old.Write(u.ctx, tx, u.now)
}

// ---- 6. inside the transaction -------------------------------------------------------------------------

// replaceTables, inside tx, drops every old table (including the tries table the one-time copy added),
// view and trigger, then makes the new schema. Everything the old tables held is already in memory. Keys are
// checked at the end (keysSound), so the order the old tables go in doesn't matter.
func replaceTables(ctx context.Context, tx querier) error {
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return writeFailed("holding the key checks to the end", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT type, name FROM sqlite_master WHERE type IN ('view', 'trigger', 'table')
  AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY CASE type WHEN 'view' THEN 0 WHEN 'trigger' THEN 1 ELSE 2 END, name`)
	if err != nil {
		return writeFailed("listing the old tables", err)
	}
	type obj struct{ kind, name string }
	var objs []obj
	for rows.Next() {
		var o obj
		if err := rows.Scan(&o.kind, &o.name); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return writeFailed("listing the old tables", err)
		}
		objs = append(objs, o)
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return writeFailed("listing the old tables", err)
	}
	for _, o := range objs {
		if _, err := tx.ExecContext(ctx, `DROP `+strings.ToUpper(o.kind)+` IF EXISTS `+quoteName(o.name)); err != nil {
			return writeFailed("removing the old "+o.kind+" "+o.name, err)
		}
	}
	if err := CreateIn(ctx, tx); err != nil {
		return writeFailed("making the new tables", err)
	}
	return nil
}

// freshAdminIfNone makes the fresh install's admin when the old data had none HOPS could keep (phase 2.2
// F7d): the listing already says so (ChangeNoAdmin, or the admin table missing).
func freshAdminIfNone(ctx context.Context, q querier) error {
	_, err := ReadAdmin(ctx, q)
	switch {
	case errors.Is(err, ErrNoAdmin):
		return SetAdmin(ctx, q, Admin{Username: database.FreshAdminName, PasswordHash: database.FreshAdminHash, MustChangePassword: true})
	case err != nil:
		return err
	}
	return nil
}

// keysSound checks every key in the database (PRAGMA foreign_key_check): a broken one stops the upgrade.
func keysSound(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, `SELECT "table", coalesce(rowid, 0), parent FROM pragma_foreign_key_check`)
	if err != nil {
		return writeFailed("checking the keys", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	var broken []string
	for rows.Next() {
		var t, parent string
		var id int64
		if err := rows.Scan(&t, &id, &parent); err != nil {
			return writeFailed("checking the keys", err)
		}
		if len(broken) < 5 {
			broken = append(broken, fmt.Sprintf("%s row %d points at a missing %s", t, id, parent))
		}
	}
	if err := rows.Err(); err != nil {
		return writeFailed("checking the keys", err)
	}
	if len(broken) > 0 {
		return failure(upgradeCheckFailed, "checking the keys", errors.New(strings.Join(broken, "; ")))
	}
	return nil
}

// checkConverted is the conversion's own check (design §5.2 step 5): every dashboard, tab, tile, folder and note
// of the old document has its row, unless a listing line says it was dropped; and no row is there that the
// document didn't hold.
func checkConverted(ctx context.Context, q querier, doc configdoc.Obj, changes []Change) error {
	clone, err := cloneDoc(doc)
	if err != nil {
		return err
	}
	current, _, err := CurrentForm(clone)
	if err != nil {
		return err
	}
	want := map[string]map[string]bool{"dashboards": {}, "tabs": {}, "items": {}}
	var walk func(children []any)
	walk = func(children []any) {
		for _, c := range children {
			o, _ := c.(map[string]any)
			if o == nil {
				continue
			}
			if id, _ := o["id"].(string); id != "" {
				want["items"][id] = true
			}
			if content, _ := o["content"].(map[string]any); content != nil {
				inner, _ := content["children"].([]any)
				walk(inner)
			}
		}
	}
	dashboards, _ := current["dashboards"].([]any)
	for _, d := range dashboards {
		o, _ := d.(map[string]any)
		if o == nil {
			continue
		}
		if id, _ := o["id"].(string); id != "" {
			want["dashboards"][id] = true
		}
		tabs, _ := o["tabs"].([]any)
		for _, t := range tabs {
			to, _ := t.(map[string]any)
			if to == nil {
				continue
			}
			if id, _ := to["id"].(string); id != "" {
				want["tabs"][id] = true
			}
			root, _ := to["root"].(map[string]any)
			children, _ := root["children"].([]any)
			walk(children)
		}
	}
	dropped := map[string]bool{}
	for _, c := range changes {
		if c.Kind == ChangeScriptNoComputer && c.ID != "" {
			dropped[c.ID] = true
		}
	}
	var problems []string
	for _, table := range []string{"dashboards", "tabs", "items"} {
		have := map[string]bool{}
		rows, err := q.QueryContext(ctx, `SELECT id FROM `+table)
		if err != nil {
			return writeFailed("checking the converted "+table, err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close() // already failing; the error returned says why
				return writeFailed("checking the converted "+table, err)
			}
			have[id] = true
		}
		_ = rows.Close() // read-only; an error reading is returned by rows.Err below
		if err := rows.Err(); err != nil {
			return writeFailed("checking the converted "+table, err)
		}
		for _, id := range sortedKeys(want[table]) {
			if !have[id] && !dropped[id] {
				problems = append(problems, table+" "+trunc(id)+" has no row")
			}
		}
		for _, id := range sortedKeys(have) {
			if !want[table][id] {
				problems = append(problems, table+" "+trunc(id)+" wasn't in the old data")
			}
		}
	}
	if len(problems) > 0 {
		if len(problems) > 10 {
			problems = append(problems[:10], fmt.Sprintf("and %d more", len(problems)-10))
		}
		return failure(upgradeCheckFailed, "checking the converted data", errors.New(strings.Join(problems, "; ")))
	}
	return nil
}

// ---- 7. after the commit -------------------------------------------------------------------------------

// errStopped: a test stopped the tidy partway (upgradeStepForTest).
var errStopped = errors.New("stopped by a test")

// tidyOldFiles removes the old data folder's files exactly as the listing lines promised (design §5.2 step 7;
// the 2.3 contract): the backgrounds list, the old pictures folders, the attic, the backup notices, the
// pictures that came with added backups (each whole), and the record of each backup HOPS now lists. Unknown
// files stay where they are. It runs after the commit, and again at each start on the new form while any of
// those files is still there (a start stopped after the commit), so it works from the database and the files,
// not from memory: an old picture file whose fingerprint HOPS now keeps is removed only once HOPS's own copy
// (pictures/<sha256>.<ext>) is checked to hold exactly those bytes; one whose copy is missing or different is
// kept where it is and listed. Every planned copy (plan) is one such file, so each is checked; a planned copy
// whose old file changed since is checked by its fingerprint too. It answers every problem as a listing line.
func tidyOldFiles(ctx context.Context, q querier, dir string, plan []PlannedCopy, stop func(step string) bool) ([]Change, error) {
	var out []Change
	keep := map[string]bool{}
	checked := map[string]string{} // a fingerprint → "" when its copy is sound, else why not
	check := func(sha string) (string, error) {
		if why, ok := checked[sha]; ok {
			return why, nil
		}
		var media string
		err := q.QueryRowContext(ctx, `SELECT media_type FROM picture_files WHERE sha256 = ?`, sha).Scan(&media)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			checked[sha] = "-" // HOPS keeps no such picture: the file was listed as not kept
			return "-", nil
		case err != nil:
			return "", err
		}
		why := ""
		got, err := fileSHA256(filepath.Join(dir, "pictures", fileName(sha, media)))
		switch {
		case err != nil:
			why = err.Error()
		case got != sha:
			why = "its copy is different"
		}
		checked[sha] = why
		return why, nil
	}
	unchecked := func(rel, to, why string) {
		if !keep[rel] {
			keep[rel] = true
			out = append(out, Change{Kind: ChangeCopyUnchecked, Old: rel, New: to, Field: why})
		}
	}
	for _, c := range plan {
		why, err := check(c.SHA256)
		if err != nil {
			return out, failure(convertFailed, "checking HOPS's copies of the old pictures", err)
		}
		if why != "" && why != "-" {
			unchecked(c.From, c.To, why)
		}
	}
	for _, folder := range []string{oldIconsDir, oldBackgroundsDir, oldAtticDir, oldBackupsDir + "/" + oldStagedImages} {
		err := filepath.WalkDir(filepath.Join(dir, folder), func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || !d.Type().IsRegular() {
				return nil // removeTree meets it again, and lists what it can't remove
			}
			rel, _ := filepath.Rel(dir, p)
			rel = filepath.ToSlash(rel)
			sha, err := fileSHA256(p)
			if err != nil {
				unchecked(rel, "", "HOPS couldn't read it to check its copy: "+err.Error()) // kept, and listed
				return nil
			}
			why, err := check(sha)
			if err != nil {
				return err
			}
			if why != "" && why != "-" {
				unchecked(rel, "pictures/"+sha, why)
			}
			return nil
		})
		if err != nil {
			return out, failure(convertFailed, "checking HOPS's copies of the old pictures", err)
		}
	}
	if stop != nil && stop(stepChecked) {
		return out, errStopped
	}
	roots := []string{oldBackgroundsList, oldIconsDir, oldBackgroundsDir, oldAtticDir,
		oldBackupsDir + "/" + oldNoticesFile, oldBackupsDir + "/" + oldStagedImages}
	rows, err := q.QueryContext(ctx, `SELECT file_name FROM backups ORDER BY file_name`)
	if err != nil {
		return out, failure(convertFailed, "reading the backups list", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return out, failure(convertFailed, "reading the backups list", err)
		}
		roots = append(roots, oldBackupsDir+"/"+name+oldImageRecord)
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return out, failure(convertFailed, "reading the backups list", err)
	}
	for _, rel := range roots {
		for _, nr := range removeTree(dir, rel, keep) {
			out = append(out, Change{Kind: ChangeOldFileNotRemoved, Old: nr.rel, Field: nr.why})
		}
	}
	if stop != nil && stop(stepRemoved) {
		return out, errStopped
	}
	return out, nil
}

// oldFilesThere: any of the old data folder's files the upgrade removes is still there.
func oldFilesThere(dir string) bool {
	for _, rel := range []string{oldBackgroundsList, oldIconsDir, oldBackgroundsDir, oldAtticDir,
		oldBackupsDir + "/" + oldNoticesFile, oldBackupsDir + "/" + oldStagedImages} {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			return true
		}
	}
	m, _ := filepath.Glob(filepath.Join(dir, oldBackupsDir, "*"+oldImageRecord)) // the pattern is fixed: no bad-pattern error
	return len(m) > 0
}

type notRemoved struct{ rel, why string }

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): removeForTest stands in for os.Remove
// in removeTree, so a test can make one removal fail whoever runs it (folder permissions don't stop root).
var removeForTest func(path string) error

func removeOne(path string) error {
	if removeForTest != nil {
		return removeForTest(path)
	}
	return os.Remove(path)
}

// removeTree removes rel (a file, or a folder and all it holds) in dir, except the files in keep (paths in
// dir, forward slashes) and the folders holding them. It answers each file or folder it couldn't remove (a
// folder only when its own removal failed, not because it holds a kept or unremovable file).
func removeTree(dir, rel string, keep map[string]bool) []notRemoved {
	root := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Lstat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return []notRemoved{{rel, err.Error()}}
	case !info.IsDir():
		if keep[rel] {
			return nil
		}
		if err := removeOne(root); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return []notRemoved{{rel, err.Error()}}
		}
		return nil
	}
	var out []notRemoved
	var dirs []string
	blocked := map[string]bool{} // folders that keep something
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		r, _ := filepath.Rel(dir, p)
		r = filepath.ToSlash(r)
		if err != nil {
			out = append(out, notRemoved{r, err.Error()})
			markUp(blocked, r)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, r)
			return nil
		}
		if keep[r] {
			markUp(blocked, r)
			return nil
		}
		if err := removeOne(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, notRemoved{r, err.Error()})
			markUp(blocked, r)
		}
		return nil
	})
	if walkErr != nil {
		out = append(out, notRemoved{rel, walkErr.Error()})
		return out
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) }) // deepest first
	for _, d := range dirs {
		if blocked[d] {
			continue
		}
		if err := removeOne(filepath.Join(dir, filepath.FromSlash(d))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, notRemoved{d, err.Error()})
			markUp(blocked, d)
		}
	}
	return out
}

// markUp marks every folder above rel as holding something that stays.
func markUp(blocked map[string]bool, rel string) {
	for p := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel))); p != "." && p != "/" && p != ""; p = filepath.ToSlash(filepath.Dir(filepath.FromSlash(p))) {
		blocked[p] = true
	}
}

// Test seam (tenet 2: nil unless a test sets it): vacuumForTest stands in for VACUUM.
var vacuumForTest func() error

// vacuum gives the old data's space back. A disk without room for it (or any other failure: VACUUM changes
// nothing when it fails) is listed; HOPS works as normal either way.
func (u *upgrade) vacuum() bool {
	ok, line := giveSpaceBack(u.ctx, u.db)
	if line != nil {
		u.after = append(u.after, *line)
	}
	return ok
}

// giveSpaceBack runs VACUUM; when it fails (a disk without room for it, or anything else: VACUUM changes nothing
// when it fails) it answers the listing line that says so.
func giveSpaceBack(ctx context.Context, db *sql.DB) (bool, *Change) {
	var err error
	if vacuumForTest != nil {
		err = vacuumForTest()
	} else {
		_, err = db.ExecContext(ctx, `VACUUM`)
	}
	if err == nil {
		return true, nil
	}
	reason := reasonVacuumFailed
	if diskFull(err) {
		reason = reasonDiskFull
	}
	return false, &Change{Kind: ChangeSpaceNotGivenBack, Reason: reason, Field: err.Error()}
}

// diskFull: err is SQLite's "database or disk is full" (SQLITE_FULL).
func diskFull(err error) bool {
	var c interface{ Code() int }
	if errors.As(err, &c) && c.Code()&0xff == 13 {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "disk is full")
}

// addToListing adds what went wrong after the commit to the upgrade-changes notice's list, after its lines.
func (u *upgrade) addToListing(changes []Change) error {
	return inTxAs(u.ctx, u.db, noticeFailed, func(q querier) error {
		var next int
		if err := q.QueryRowContext(u.ctx, `SELECT coalesce(max(seq) + 1, 0) FROM upgrade_changes WHERE notice_id = ?`,
			u.noticeID).Scan(&next); err != nil {
			return failure(noticeFailed, "reading the upgrade's list", err)
		}
		return writeChanges(u.ctx, q, u.noticeID, next, changes)
	})
}

// ---- the new form: HOPS's own leftovers (N3) -----------------------------------------------------------

// copyLeftovers are the one-time copy's temporary files in dir (by name).
func copyLeftovers(dir string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, outsideTempPrefix+"*")) // the pattern is fixed: no bad-pattern error
	out := make([]string, len(found))
	for i, p := range found {
		out[i] = filepath.Base(p)
	}
	sort.Strings(out)
	return out
}

// onceOldFilesTidied: the upgrade's removal of the old files has run to its end (once_done).
const onceOldFilesTidied = "upgrade-old-files-tidied"

// tidyAtStart is a start on the new form (review 2, N3): it removes the one-time copy's temporary files a
// stopped start left, and, when a start stopped after the commit, finishes removing the old files and gives
// the space back (VACUUM). Anything it
// can't remove or check is said in a notice, each file with what to do. It answers an error only when that
// notice, or HOPS's record that the old files' tidy is done, can't be read or written.
func tidyAtStart(ctx context.Context, db *sql.DB, dir string, now int64) error {
	var changes []Change
	for _, n := range copyLeftovers(dir) {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			changes = append(changes, Change{Kind: ChangeFileNotCarried, Old: n, Reason: reasonLeftHere, Field: err.Error()})
		}
	}
	// The old files: only while the upgrade's own tidy hasn't finished (a start stopped after the commit), so a
	// folder of the same name made long after is never touched.
	_, tidied, err := DoneOnce(ctx, db, onceOldFilesTidied)
	if err != nil {
		return err
	}
	if !tidied {
		if oldFilesThere(dir) {
			got, err := tidyOldFiles(ctx, db, dir, nil, nil)
			changes = append(changes, got...)
			if err != nil {
				changes = append(changes, Change{Kind: ChangeOldFileNotRemoved, Field: technicalOf(err)})
			}
		}
		// The space the old data took, given back as the upgrade would have (the same disk-room rule).
		if _, line := giveSpaceBack(ctx, db); line != nil {
			changes = append(changes, *line)
		}
		if _, err := MarkDoneOnce(ctx, db, onceOldFilesTidied, now); err != nil {
			return err
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return inTxAs(ctx, db, noticeFailed, func(q querier) error {
		_, err := raiseListing(ctx, q, filesNotRemovedKind, "", now, changes)
		return err
	})
}

// holdsBackup: the backups folder holds file as a backup HOPS read (not an empty file).
func (df *DataFolder) holdsBackup(file string) bool {
	for _, b := range df.backups {
		if b.name == file && b.size > 0 {
			return true
		}
	}
	return false
}

// fileSHA256 is a file's fingerprint, read as it streams (never whole in memory).
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- a picture file in the data folder HOPS is given
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read only; a read error is returned below
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
