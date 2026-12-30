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
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
// HOPS runs it as it starts (cmd/hops, upgradeAtStart).

// The forms Upgrade can find, besides the old ones (OldForm).
const (
	// FormEmpty: a database with no tables at all (a fresh install): nothing to convert. Making a fresh
	// install's tables is start-up's own job (phase 3.1), not the upgrade's.
	FormEmpty = "empty"
	// FormNew: the new form (a data_facts row): nothing to convert.
	FormNew = "new"
)

// Why an upgrade failed, so the start-up page can say what will help.
const (
	// UpgradeFailNewer: the data is from a HOPS this one doesn't know (perhaps a newer one); nothing changed.
	UpgradeFailNewer = "newer"
	// UpgradeFailUnreadable: HOPS couldn't read part of its data; nothing changed.
	UpgradeFailUnreadable = "unreadable"
	// UpgradeFailBackup: the safety backup couldn't be made, so nothing was converted.
	UpgradeFailBackup = "backup"
	// UpgradeFailConvert: the conversion stopped; nothing changed, and the safety backup holds a copy.
	UpgradeFailConvert = "convert"
	// UpgradeFailVersion: this HOPS was given no release number, so nothing was done.
	UpgradeFailVersion = "version"
	// UpgradeFailNewInstall: a new install couldn't be made, so nothing was made.
	UpgradeFailNewInstall = "new-install"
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
	// TidyNotRecorded: HOPS's record that the old files' tidy is done couldn't be written (the next start
	// tidies again, removing nothing more); for the log.
	TidyNotRecorded error
	// NewerData: the new-form data was last used by a newer release; nothing was touched (Task 199's version
	// check, at start-up, decides what to say).
	NewerData bool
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

// AsksForReport: the upgrade was rejected (owner, 2026-12-08), so the page asks for a report, once, with the address to
// report it at and where HOPS's log is (review R26-7: the step itself never asks too).
func (f *UpgradeFailure) AsksForReport() bool {
	return f.ToDo == UpgradeRejectedToDo
}

// backupPlace names the safety backup as Settings › Backups shows it (one name, owner 2026-11-28).
func backupPlace(release string) string {
	return `"Before the upgrade to ` + release + `" on Settings › Backups`
}

// ReleaseOf is a version's release number ("3.2.0" for 3.2.0-dev.12.…), or the version as it is: the one rule, here
// and for the HOPS 2 settings an upgrade lists (api; review 3.6c list r3, P10).
func ReleaseOf(v string) string {
	if r := version.Release(v); r != "" {
		return r
	}
	return v
}

// The words of each failure.
const (
	upgradeNewerWhat = "This data was last used by a HOPS this one doesn't know (perhaps a newer one), so HOPS " +
		"didn't change it"
	upgradeNewerToDo = "Start the HOPS that last used this data again"
	// upgradeCorruptWhat: why they can't be read is in the log (Technical); saying no HOPS wrote them would contradict
	// UpgradeRejectedToDo (review R27-5).
	upgradeCorruptWhat = "HOPS couldn't read your saved dashboards, so it didn't change anything"
	// UpgradeRejectedToDo: an upgrade that can't be made is rejected, leaving the data as it was, and the HOPS the admin
	// had before still opens it (owner, 2026-12-08: "if they cannot be fixed the import (upgrade) is rejected"; no
	// Restore-while-failed). The page then asks for a report, once (AsksForReport).
	UpgradeRejectedToDo = "Start the HOPS you had before again: it still opens your data"
	upgradeNoDocWhat    = "HOPS couldn't find your saved dashboards in its database, so it didn't change anything"
	upgradeBackupWhat   = "HOPS couldn't make the backup before the upgrade, so it didn't change your data; the " +
		"HOPS you had before still opens it"
	upgradeBackupToDo = "The cause is often a full disk, or HOPS not being allowed to write to its backups folder: put " +
		"that right, " + plainerr.ThenStartAgain
	// upgradeDamagedWhat and upgradeDamagedToDo: the check before the backup (*OldDataDamaged), or making the backup, found the
	// old database damaged. HOPS 3.0.0 to 3.1.0 may still open such a database and restore a backup, but it copies the damaged
	// data first, and refuses the restore when it can't; or it doesn't start. Its own guide has the steps for both, and where
	// Restore is: this page sends nobody to Restore on Settings › Backups, which this HOPS refuses while an upgrade failed.
	// upgradeDamagedToDoHOPS2: the same for data of HOPS 2 (OldHOPS2), whose guide has other headings: only the by-hand steps
	// are under its Database issues, so where Restore is is said here. HOPS 2 copies the backup over the database unchecked.
	upgradeDamagedWhat = "Your HOPS database is damaged, so HOPS couldn't make the backup before the upgrade and didn't " +
		"change your data"
	upgradeDamagedToDo = "Start the HOPS you had before again, and restore a recent backup in it. If that HOPS doesn't start or " +
		"refuses to restore, put a backup back by hand. The steps for both are under Database problems in its guide " +
		"(https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems). Then upgrade again"
	upgradeDamagedToDoHOPS2 = "Start the HOPS you had before again, and restore a recent backup in it. To do that, click Backups " +
		"in its Admin Panel. If that HOPS doesn't start or can't restore one, put a backup back by hand: the steps are under " +
		"Database issues in its guide (https://github.com/weaversgrainthorpe/HOPS/blob/v2.2.1/DEPLOY.md#database-issues). Then upgrade again"
	// DamagedToDoOlderHOPS: the same where HOPS can't tell which older HOPS made the data, HOPS 2 or HOPS 3: true for each.
	DamagedToDoOlderHOPS = "Start the HOPS you had before again, and restore a recent backup in it (in HOPS 2, click Backups in its " +
		"Admin Panel to do that). If that HOPS doesn't start or can't restore one, put a backup back by hand. The steps are in its " +
		"guide: for HOPS 3, under Database problems (https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems); " +
		"for HOPS 2, under Database issues (https://github.com/weaversgrainthorpe/HOPS/blob/v2.2.1/DEPLOY.md#database-issues). Then upgrade again"
	// BackByHandUnder is where the guide has the steps to put a backup back when HOPS doesn't open, on every system.
	BackByHandUnder = "under Put a backup back by hand, in Installation & Deployment: the details, at " +
		"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#put-a-backup-back-by-hand"
	// upgradeDamagedReadWhat: the old database, or this HOPS's own, is so damaged that it couldn't be read. What to do is
	// DamagedToDoThisHOPS for this HOPS's own data: its own backups are the way back, never an older HOPS (the can't-start page
	// has the steps themselves: refusedStart in cmd/hops); and upgradeDamagedToDoAnyHOPS where even the list of tables can't be
	// read, so HOPS can't tell which HOPS made the data.
	upgradeDamagedReadWhat    = "Your HOPS database is damaged, so HOPS couldn't read all of it and didn't change anything"
	DamagedToDoThisHOPS       = "Put a backup back by hand: the steps are " + BackByHandUnder
	upgradeDamagedToDoAnyHOPS = "Have you just upgraded HOPS? " + DamagedToDoOlderHOPS + ". If you haven't upgraded it, put a backup back " +
		"by hand: the steps are " + BackByHandUnder
	upgradeVersionWhat = "This HOPS doesn't know its own version, so it didn't change your data" // the version: in HOPS's log
	upgradeVersionToDo = "Install a release of HOPS (from https://github.com/weaversgrainthorpe/HOPS/releases), then start it again"
	// upgradeUnreadableToDo: HOPS couldn't read part of its own data. Said on the can't-start page, where Settings isn't
	// open, so it never points at a Settings page (fix round 25).
	upgradeUnreadableToDo = "Start HOPS again to try once more. If it happens again, " + plainerr.DataFolderCheckAtStart
	// upgradeOldUnreadableToDo: HOPS couldn't read part of the old data it was upgrading (review R24-3): nothing changed,
	// so the HOPS the admin had before still opens it.
	upgradeOldUnreadableToDo = upgradeUnreadableToDo + ". The HOPS you had before still opens your data"
	// dataFactsUnreadable: this HOPS's own data, whose record of the HOPS that last used it couldn't be read.
	dataFactsUnreadable   = "HOPS couldn't read which HOPS last used this data"
	upgradeBackupGoneToDo = "Start HOPS again: it makes the backup again. If this keeps happening, " +
		plainerr.DataFolderCheckAtStart
	// upgradeWriteFailed: the one transaction couldn't be started or committed.
	upgradeWriteFailed = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS couldn't " +
		"save the converted data (" + plainerr.DataFolderCheckAtStart + ")"
	upgradeBackupGone = "HOPS made the backup before the upgrade, but it isn't in its backups folder (or it is " +
		"empty), so HOPS didn't change your data"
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
	stepSaved    = "saved"             // inside the transaction: everything written, not yet checked
	stepWritten  = "written"           // inside the transaction: everything written and checked, not committed
	stepCommit   = "committed"         // the new data is in use
	stepChecked  = "copies-checked"    // each planned copy's fingerprint checked
	stepRemoved  = "old-files-removed" // the old files removed
	stepVacuumed = "vacuumed"          // the space given back (or not)
	stepResumed  = "resume-tidied"     // a later start: the old files and the space dealt with, not yet recorded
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
	// The release number first, before any backup or change (plan 3.1, "From 2.4"): it names the safety backup
	// and is written as the release that last ran on the data.
	if version.Release(release) == "" {
		return res, &UpgradeFailure{Kind: UpgradeFailVersion, What: upgradeVersionWhat,
			ToDo: upgradeVersionToDo, Technical: fmt.Sprintf("version %q has no release number", release)}
	}
	form, doc, ferr := findForm(ctx, db)
	if ferr != nil {
		return res, ferr
	}
	res.Form = form
	switch form {
	case FormEmpty:
		return res, nil
	case FormNew:
		// Newer data is checked first, before any file is touched: an older HOPS never tidies a newer one's folder.
		f, err := ReadDataFacts(ctx, db)
		if err != nil {
			return res, unreadableData(dataFactsUnreadable, DamagedToDoThisHOPS, err)
		}
		if c, err := version.CompareRelease(f.LastRunVersion, release); err == nil && c > 0 {
			res.NewerData = true
			return res, nil
		}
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
	// sizes: each older backup cleaned after the commit, its file's new size, written with the listing's lines.
	sizes map[string]int64
	// carried: the older HOPS's notices the write raised, logged once after the commit (FolderConverted.Carried).
	carried []NewNotice
	// restore: an older backup converted in its staged file at a restore (restore_convert.go): its pictures are
	// already HOPS's own (df comes from the names inside the copy), and its admin is the Restore dialog's.
	restore bool
}

// fail is the failure of a step: its words, and whether the safety backup holds a copy.
func (u *upgrade) fail(kind string, err error) *UpgradeFailure {
	var uf *UpgradeFailure
	if errors.As(err, &uf) {
		return uf
	}
	f := &UpgradeFailure{Kind: kind, BackupHolds: u.backedUp, Release: ReleaseOf(u.release), Err: err, What: plainOf(err),
		Technical: technicalOf(err)}
	if w, ok := atStartWhat(kind, err); ok {
		f.What = w
	}
	switch kind {
	case UpgradeFailBackup:
		f.What, f.ToDo = upgradeBackupWhat, upgradeBackupToDo
		// Damaged: found by the check before the backup or, when that ran out of time, by making the backup.
		var damaged *OldDataDamaged
		if errors.As(err, &damaged) || dbcheck.MeansDamage(err) {
			f.What, f.ToDo = upgradeDamagedWhat, u.damagedToDo()
		}
		f.Technical = err.Error()
	case UpgradeFailConvert:
		f.ToDo = UpgradeRejectedToDo
	case UpgradeFailUnreadable:
		f.ToDo = upgradeOldUnreadableToDo
		if dbcheck.MeansDamage(err) {
			f.What, f.ToDo = upgradeDamagedReadWhat, u.damagedToDo()
		}
	}
	return f
}

// damagedToDo is what to do when the old database is damaged, for the HOPS that made it.
func (u *upgrade) damagedToDo() string {
	if u.form == OldHOPS2 {
		return upgradeDamagedToDoHOPS2
	}
	return upgradeDamagedToDo
}

// atStartWhat is a store failure met inside the upgrade, said for the can't-start page (review 3.6e F8, fixes G5): the
// store's words end with what to do while HOPS is open ("Restart HOPS from Settings › Global settings", "About HOPS, the
// ⓘ in the top bar"), which that page has none of, so only what couldn't be done is kept (up to its first ", ", ": " or
// ". ", so "nothing was changed" isn't said twice), after what the upgrade did, in the reader's words ("couldn't save a
// picture from your old data", never "the picture" no one added). A cause on the disk or in the data folder gets the
// data-folder check in its can't-start form (the room advice when the disk is full); a fault in HOPS itself
// (errFaultInHOPS) says so instead, as nothing there is the admin's to put right, and the page's step asks for a
// report. False for any other error, and for a failure whose words are a whole sentence of their own (convertFailed).
func atStartWhat(kind string, err error) (string, bool) {
	var fl *Failure
	if !errors.As(err, &fl) {
		return "", false
	}
	lead := fl.What
	for _, sep := range []string{". ", ", ", ": "} {
		lead, _, _ = strings.Cut(lead, sep)
	}
	lead = strings.TrimSuffix(lead, ".")
	if !strings.HasPrefix(lead, "couldn't ") {
		return "", false
	}
	if w, ok := atStartLeads[lead]; ok {
		lead = w
	}
	w := "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS " +
		strings.Replace(lead, "HOPS's own", "its own", 1)
	switch {
	case errors.Is(err, errFaultInHOPS):
		w += ". " + faultInHOPS
	case kind == UpgradeFailConvert:
		w += " (" + plainerr.DataFolderCheckAtStartFor(err) + ")"
	}
	return w, true
}

// atStartLeads: a store failure's lead said as what the upgrade was doing (review 3.6e fixes G5).
var atStartLeads = map[string]string{
	"couldn't add the picture": "couldn't save a picture from your old data",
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
		// Said as it is: no copy is claimed (review 1, #3).
		return &UpgradeFailure{Kind: UpgradeFailBackup, What: upgradeBackupGone, ToDo: upgradeBackupGoneToDo,
			Release: ReleaseOf(u.release), Technical: fmt.Sprintf("%q isn't a backup in %s, or is empty", file, oldBackupsDir)}
	}
	u.backedUp = true // only now: the backup is there, so the words may say it holds a copy
	if err := upgradeStep(stepRead); err != nil {
		return u.fail(UpgradeFailConvert, err)
	}

	// 4. Pictures. pictures/ is never removed (review 1, #1, controller): each file the door writes is named by
	// its fingerprint, so a copy an earlier try left whose bytes match its name is used again (it can't be
	// stale), the door writes a damaged one again, and any other file there is the admin's, listed (2.3) and left.
	pictures := filepath.Join(u.dir, newPicturesDir)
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
	// The backups: each read once from a work copy, its print taken (upgrade_backups.go); nothing is written into the
	// files here (a released HOPS's own lose their sign-ins after the commit: cleanOlderBackups).
	if err := prepareBackups(u.ctx, u.dir, u.df, u.now); err != nil {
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
		return u.fail(UpgradeFailConvert, err) // this try's copies stay, each under its own fingerprint: used again
	}
	res.Converted, res.Listed = true, len(changes)
	logListed("upgrade", upgradeListName, changes) // committed: the change is made
	if !u.restore {                                // a restore's conversion has no older notices to carry (only a data folder holds them)
		for _, n := range u.carried {
			LogNoticeDetail("upgrade", n)
		}
	}
	if stoppedAt(stepCommit) {
		return nil // a test's stop after the commit: the data is converted (the test sees what is left)
	}

	// 7. After the commit.
	if cerr := closeCopies(); cerr != nil {
		for _, n := range copyLeftovers(u.dir) {
			u.after = append(u.after, Change{Kind: ChangeCopyNotRemoved, Old: n, Reason: reasonThisStart, Cause: cerr.Error()})
		}
	}
	u.after = append(u.after, removeEarlierCopies(u.ctx, u.db, u.dir, u.df.earlierCopies)...)
	tidied, err := tidyOldFiles(u.ctx, u.db, u.dir, u.df, u.plan, stoppedAt)
	u.after = append(u.after, tidied...)
	if errors.Is(err, errStopped) {
		return nil
	}
	if err != nil {
		u.after = append(u.after, Change{Kind: ChangeOldFileNotRemoved, Cause: technicalOf(err)})
	}
	if !u.restore { // a restore's backup brings no backups folder of its own
		cleaned, sizes := cleanOlderBackups(u.ctx, u.dir, olderBackupsOf(u.df))
		u.after, u.sizes = append(u.after, cleaned...), sizes
	}
	res.SpaceGivenBack = u.vacuum()
	// The record that the tidy is done. If it can't be written, the next start tidies again (nothing more to
	// remove) and gives the space back again: nothing is lost, so nothing to tell the admin (review 1, #9).
	_, markErr := MarkDoneOnce(u.ctx, u.db, onceOldFilesTidied, u.now)
	res.TidyNotRecorded = markErr
	if stoppedAt(stepVacuumed) {
		return nil
	}
	if len(u.after) > 0 {
		logListed("upgrade", upgradeListName, u.after) // done, whether or not the list can take them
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
	if oc.BackupSettingsMoved {
		// The three backup settings became one: the first automatic clean-up waits a day (Task 172), so the
		// upgrade's list can say what it will delete before it does. A restored 3.0/3.1 backup waits again.
		if _, err := MarkDoneOnce(ctx, tx, onceFirstCleanupWait, u.now); err != nil {
			return nil, err
		}
	}
	// The 3.2 Sample is due for data a released HOPS made: added at once after this transaction (sample_add.go).
	if err := markSampleDue(ctx, tx, u.now); err != nil {
		return nil, err
	}
	if u.restore {
		if _, err := MarkDoneOnce(ctx, tx, onceRestoreConverted, u.now); err != nil {
			return nil, err
		}
		// Kept with the conversion, so a stop before the carry still says it at the next start (3.6b review S8).
		if u.df != nil && u.df.bgList == nil {
			if _, err := MarkDoneOnce(ctx, tx, onceRestoreNoBackgroundsList, u.now); err != nil {
				return nil, err
			}
		}
		// A restored backup's admin is the one its Restore dialog gave (StageRestore): never "admin"/"admin" (C5).
		if _, err := ReadAdmin(ctx, tx); err != nil {
			return nil, failure(restoreConvertNoAdmin, "keeping the restored backup's admin account", err)
		}
	} else if err := freshAdminIfNone(ctx, tx); err != nil {
		return nil, err
	}
	fr, err := u.df.Write(ctx, tx, add, oc, u.outside)
	if err != nil {
		return nil, err
	}
	u.carried = fr.Carried
	// Never two categories with one name: a category of yours carried with a built-in's name, or with another of
	// yours, is renamed for the release it came from, and listed (R3.6c round 2).
	var renamed []Change
	for _, list := range CategoryLists {
		cs, err := uniqueCategoryNames(ctx, tx, list, oc.Release)
		if err != nil {
			return nil, err
		}
		renamed = append(renamed, cs...)
	}
	conv, _, err := ConvertAndSave(ctx, tx, add, u.doc, fr.Pictures())
	if err != nil {
		return nil, err
	}
	event := "upgrade"
	if u.restore {
		event = "restore"
	}
	if u.plan, err = fr.Finish(event, conv.Changes, u.now); err != nil {
		return nil, err
	}
	changes := append(append(append(append([]Change(nil), oc.Changes...), fr.Changes...), renamed...), conv.Changes...)
	changes = markOtherSettingLines(fromRelease(outlineLines(changes, oc.Release), oc.Release))
	if !u.restore {
		changes = styleSheetKept(changes, ReleaseOf(u.release))
	}
	if err := upgradeStepIn(stepSaved, tx); err != nil {
		return nil, err
	}
	if err := checkConverted(ctx, tx, u.doc); err != nil {
		return nil, err
	}
	if err := WriteDataFacts(ctx, tx, DataFacts{LastRunVersion: u.release, StatusTrackingSinceAt: oc.StatusTrackingSince}); err != nil {
		return nil, err
	}
	// Its report (round 29: one report): the listing, and what the conversion raised besides (the pictures it couldn't
	// keep). A restore's conversion is that restore's report, which its carry finishes (writeRestoreReport).
	kind, subject := upgradeNoticeKind, ReleaseOf(u.release)
	if u.restore {
		kind, subject = RestoreReportKind, ""
	}
	if u.noticeID, err = raiseListing(ctx, tx, kind, subject, u.now, changes); err != nil {
		return nil, err
	}
	if oc.Release != "" { // the release the data came from, once, for every line that names it (review L1)
		if err := setReportFact(ctx, tx, u.noticeID, ItemUpgradedFrom, oc.Release); err != nil {
			return nil, err
		}
	}
	if !u.restore {
		// Its "Some pictures couldn't be kept" goes: the listing's own lines name each picture and place (R29-10, for
		// the upgrade too: controller, 2026-12-08); the Removed pictures list keeps them.
		del, err := tx.ExecContext(ctx, `DELETE FROM notices WHERE kind = 'pictures-removed' AND subject = 'upgrade' AND raised_at = ?`,
			u.now)
		if err != nil {
			return nil, failure(reportFailed, "replacing the upgrade's removed-pictures notice", err)
		}
		removed, err := deletedAny(del)
		if err != nil {
			return nil, failure(reportFailed, "replacing the upgrade's removed-pictures notice", err)
		}
		if removed { // the report links to the list instead (Task 195)
			if err := setReportFact(ctx, tx, u.noticeID, ItemPicturesRemoved, ""); err != nil {
				return nil, err
			}
		}
		if err := foldIntoReport(ctx, tx, u.noticeID, "1"); err != nil { // the conversion has just raised each
			return nil, err
		}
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

// unreadableData is the failure of reading the data for err: what HOPS couldn't read, or that the database is damaged when err
// means that, with damagedToDo as what to do.
func unreadableData(what, damagedToDo string, err error) *UpgradeFailure {
	f := &UpgradeFailure{Kind: UpgradeFailUnreadable, What: what + ", so it didn't change anything", ToDo: upgradeUnreadableToDo,
		Technical: technicalOf(err), Err: err}
	if dbcheck.MeansDamage(err) {
		f.What, f.ToDo = upgradeDamagedReadWhat, damagedToDo
	}
	return f
}

// FindForm is which data db holds (FormEmpty, FormNew, or an OldForm), read without changing anything: start-up
// asks it first (cmd/hops start.go: a new install, the upgrade of older data, or the version check). A form HOPS
// doesn't know is an *UpgradeFailure.
func FindForm(ctx context.Context, db *sql.DB) (string, error) {
	form, _, err := findForm(ctx, db)
	return form, err
}

// findForm is which data db holds (design §5.1) and, for an old form, its dashboards document. Reading changes
// nothing; a form HOPS doesn't know is refused.
func findForm(ctx context.Context, db *sql.DB) (string, configdoc.Obj, error) {
	const itsDatabase = "HOPS couldn't read its database"
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return "", nil, unreadableData(itsDatabase, upgradeDamagedToDoAnyHOPS, err)
	}
	tables := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return "", nil, unreadableData(itsDatabase, upgradeDamagedToDoAnyHOPS, err)
		}
		tables[n] = true
	}
	_ = rows.Close() // read-only; an error reading is returned by rows.Err below
	if err := rows.Err(); err != nil {
		return "", nil, unreadableData(itsDatabase, upgradeDamagedToDoAnyHOPS, err)
	}
	switch {
	case len(tables) == 0:
		return FormEmpty, nil, nil
	case tables["data_facts"]:
		if _, err := ReadDataFacts(ctx, db); err != nil {
			return "", nil, unreadableData(dataFactsUnreadable, DamagedToDoThisHOPS, err)
		}
		return FormNew, nil, nil
	case tables["dashboards"]:
		// New tables without their facts: no HOPS writes that (the conversion is one transaction).
		return "", nil, &UpgradeFailure{Kind: UpgradeFailNewer, What: upgradeNewerWhat, ToDo: upgradeNewerToDo,
			Technical: "a dashboards table without data_facts"}
	case !tables["config"]:
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeNoDocWhat, ToDo: UpgradeRejectedToDo,
			Technical: "no config table"}
	}
	var raw string
	err = db.QueryRowContext(ctx, `SELECT data FROM config WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeNoDocWhat, ToDo: UpgradeRejectedToDo,
			Technical: "no config row", Err: err}
	}
	if err != nil {
		return "", nil, unreadableData("HOPS couldn't read your saved dashboards", DamagedToDoOlderHOPS, err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		if err == nil {
			err = errors.New("the stored dashboards are null")
		}
		return "", nil, &UpgradeFailure{Kind: UpgradeFailUnreadable, What: upgradeCorruptWhat, ToDo: UpgradeRejectedToDo,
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
	}
	// Any other layout, this HOPS's own included (what a 3.2 development build left: no release wrote it, R22), is
	// from a HOPS this one doesn't know.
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
		return SetAdmin(ctx, q, Admin{Username: auth.FreshAdminName, PasswordHash: auth.FreshAdminHash, MustChangePassword: true})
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
// of the old document has its row (no released HOPS had anything the conversion leaves out: remote script tiles are new
// in
// 3.2), and no row is there that the document didn't hold.
func checkConverted(ctx context.Context, q querier, doc configdoc.Obj) error {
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
			if !have[id] {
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

// removeEarlierCopies removes, after the commit, each copy an earlier try left in pictures/ (names, as 2.3 read
// them) that no picture HOPS keeps is stored as: HOPS's own leftover, never the admin's (batch-2 review r2, N2;
// R3). One HOPS keeps (the door wrote it again if it was damaged) stays. Each it can't check or remove is listed.
func removeEarlierCopies(ctx context.Context, q querier, dir string, names []string) []Change {
	var out []Change
	for _, name := range names {
		rel := newPicturesDir + "/" + name
		sha, _, _ := strings.Cut(name, ".")
		var media string
		err := q.QueryRowContext(ctx, `SELECT media_type FROM picture_files WHERE sha256 = ?`, sha).Scan(&media)
		switch {
		case err == nil && fileName(sha, media) == name:
			continue // a picture HOPS keeps, under its own name
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			out = append(out, Change{Kind: ChangeOldFileNotRemoved, Old: rel, Cause: "checking whether HOPS keeps it: " + err.Error()})
			continue
		}
		if err := removeOne(filepath.Join(dir, newPicturesDir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, Change{Kind: ChangeOldFileNotRemoved, Old: rel, Cause: err.Error()})
		}
	}
	return out
}

// earlierCopiesIn names the files in dir's pictures/ named as HOPS names its copies, for a later start resuming
// the tidy (2.3's read is gone by then); none when there is no pictures/ folder.
func earlierCopiesIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, newPicturesDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, failure(dataFolderUnreadable, "reading "+newPicturesDir, err)
	}
	var names []string
	for _, e := range entries {
		if isEarlierCopy(e) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// errStopped: a test stopped the tidy partway (upgradeStepForTest).
var errStopped = errors.New("stopped by a test")

// tidyOldFiles removes the old data folder's files exactly as the listing lines promised (design §5.2 step 7;
// the 2.3 contract): the backgrounds list, the old pictures folders, the attic, the backup notices, the
// pictures that came with added backups (each whole), and the record of each backup HOPS read. Unknown files
// stay where they are. It runs after the commit (read is what 2.3 read), and again at a later start while the
// upgrade's own tidy hasn't finished (read is nil: a start stopped after the commit).
//
// No picture HOPS keeps is ever lost to it: an old picture file whose fingerprint HOPS keeps is removed only once
// HOPS's own copy (pictures/<sha256>.<ext>) is checked to hold exactly those bytes, and every planned copy is
// checked so. A file HOPS doesn't keep is removed only when it is the file 2.3 read (so its line said it wasn't
// kept); one that appeared or changed since (review 1, #12), or, at a later start, one HOPS can't be sure of, is
// kept and listed. It answers every problem as a listing line.
func tidyOldFiles(ctx context.Context, q querier, dir string, read *DataFolder, plan []PlannedCopy, stop func(step string) bool) ([]Change, error) {
	var out []Change
	keep := map[string]bool{}
	type verdict struct{ reason, cause string } // reason "" when its copy is sound; "-" when HOPS keeps no such picture
	checked := map[string]verdict{}
	check := func(sha string) (verdict, error) {
		if v, ok := checked[sha]; ok {
			return v, nil
		}
		var media string
		err := q.QueryRowContext(ctx, `SELECT media_type FROM picture_files WHERE sha256 = ?`, sha).Scan(&media)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			checked[sha] = verdict{reason: "-"}
			return checked[sha], nil
		case err != nil:
			return verdict{}, err
		}
		v := verdict{}
		got, err := fileSHA256(filepath.Join(dir, newPicturesDir, fileName(sha, media)))
		switch {
		case err != nil:
			v = verdict{reasonCopyMissing, err.Error()}
		case got != sha:
			v = verdict{reasonCopyDamaged, "its bytes aren't the picture's"}
		}
		checked[sha] = v
		return v, nil
	}
	kept := func(rel, to, reason, cause string) {
		if !keep[rel] {
			keep[rel] = true
			out = append(out, Change{Kind: ChangeCopyUnchecked, Old: rel, New: to, Reason: reason, Cause: cause})
		}
	}
	for _, c := range plan {
		v, err := check(c.SHA256)
		if err != nil {
			return out, failure(convertFailed, "checking HOPS's copies of the old pictures", err)
		}
		if v.reason != "" && v.reason != "-" {
			kept(c.From, c.To, v.reason, v.cause)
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
			was, wasSeen := "", false
			if read != nil {
				was, wasSeen = read.seen[rel]
				if !wasSeen {
					kept(rel, "", reasonAppearedSince, "it wasn't there when HOPS read the folder")
					return nil
				}
			}
			sha, err := fileSHA256(p)
			if err != nil {
				kept(rel, "", reasonOldUnreadable, err.Error())
				return nil
			}
			if wasSeen && was != "" && sha != was {
				kept(rel, "", reasonChangedSince, "its bytes changed after HOPS read them")
				return nil
			}
			v, err := check(sha)
			if err != nil {
				return err
			}
			switch {
			case v.reason == "-" && read == nil && rel != oldAtticDir+"/"+oldAtticIndex && !isOwnTemp(path.Dir(rel), d.Name()):
				// A file HOPS keeps no picture of, met by a later start (a picture or not): 2.3 may have listed it as
				// not kept, or it may have come after; HOPS can't tell, so it is kept and listed (review r2, N4). Only
				// HOPS's own list of deleted pictures, and a released HOPS's own temporary file (ownTemps), go unsaid.
				kept(rel, "", reasonUnsure, "HOPS keeps no picture with these bytes")
			case v.reason != "" && v.reason != "-":
				kept(rel, newPicturesDir+"/"+sha, v.reason, v.cause)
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
	records, err := backupRecords(ctx, q, dir, read)
	if err != nil {
		return out, err
	}
	for _, rel := range append(roots, records...) {
		for _, nr := range removeTree(dir, rel, keep) {
			out = append(out, Change{Kind: ChangeOldFileNotRemoved, Old: nr.rel, Cause: nr.why})
		}
	}
	if stop != nil && stop(stepRemoved) {
		return out, errStopped
	}
	return out, nil
}

// backupRecords are the old records (<backup>.images.json) to remove: of every backup file 2.3 read, recorded or
// not (an empty one too: review 1, #17); at a later start, of every backup HOPS lists, and of every backup file
// still in the folder. A record with no backup file is unknown, listed by 2.3, and left.
func backupRecords(ctx context.Context, q querier, dir string, read *DataFolder) ([]string, error) {
	names := map[string]bool{}
	if read != nil {
		for _, b := range read.backups {
			names[b.name] = true
		}
	} else {
		rows, err := q.QueryContext(ctx, `SELECT file_name FROM backups`)
		if err != nil {
			return nil, failure(convertFailed, "reading the backups list", err)
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				_ = rows.Close() // already failing; the error returned says why
				return nil, failure(convertFailed, "reading the backups list", err)
			}
			names[n] = true
		}
		_ = rows.Close() // read-only; an error reading is returned by rows.Err below
		if err := rows.Err(); err != nil {
			return nil, failure(convertFailed, "reading the backups list", err)
		}
		found, _ := filepath.Glob(filepath.Join(dir, oldBackupsDir, "*"+oldImageRecord)) // the pattern is fixed: no bad-pattern error
		for _, p := range found {
			b := strings.TrimSuffix(filepath.Base(p), oldImageRecord)
			if _, err := os.Lstat(filepath.Join(dir, oldBackupsDir, b)); err == nil {
				names[b] = true
			}
		}
	}
	var out []string
	for _, n := range sortedKeys(names) {
		out = append(out, oldBackupsDir+"/"+n+oldImageRecord)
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
	return false, &Change{Kind: ChangeSpaceNotGivenBack, Reason: reason, Cause: err.Error()}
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
		if err := setBackupSizes(u.ctx, q, u.sizes); err != nil {
			return err
		}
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
	var sizes map[string]int64
	for _, n := range copyLeftovers(dir) {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			changes = append(changes, Change{Kind: ChangeCopyNotRemoved, Old: n, Reason: reasonEarlierStop, Cause: err.Error()})
		}
	}
	// The old files: only while the upgrade's own tidy hasn't finished (a start stopped after the commit), so a
	// folder of the same name made long after is never touched.
	_, tidied, err := DoneOnce(ctx, db, onceOldFilesTidied)
	if err != nil {
		return err
	}
	if !tidied {
		// In the first start's order (review r2, N2): an earlier try's unused copies, the old files, the space.
		names, err := earlierCopiesIn(dir)
		if err != nil {
			changes = append(changes, Change{Kind: ChangeOldFileNotRemoved, Old: newPicturesDir, Cause: technicalOf(err)})
		}
		changes = append(changes, removeEarlierCopies(ctx, db, dir, names)...)
		if oldFilesThere(dir) {
			got, err := tidyOldFiles(ctx, db, dir, nil, nil, nil)
			changes = append(changes, got...)
			if err != nil {
				changes = append(changes, Change{Kind: ChangeOldFileNotRemoved, Cause: technicalOf(err)})
			}
		}
		// The older backups' sign-ins, as the upgrade cleans them; only a backup that couldn't be cleaned is said here.
		list, err := olderBackupsListed(ctx, db)
		if err != nil {
			return err
		}
		lines, cleaned := cleanOlderBackups(ctx, dir, list)
		for _, l := range lines {
			if l.Kind == ChangeBackupNotCleaned {
				changes = append(changes, l)
			}
		}
		sizes = cleaned
		// The space the old data took, given back as the upgrade would have (the same disk-room rule).
		if _, line := giveSpaceBack(ctx, db); line != nil {
			changes = append(changes, *line)
		}
		if stoppedAt(stepResumed) {
			return nil // a test's stop before the record: the next start does it all again
		}
		if _, err := MarkDoneOnce(ctx, db, onceOldFilesTidied, now); err != nil {
			return err
		}
	}
	if len(changes) == 0 && len(sizes) == 0 {
		return nil
	}
	if len(changes) > 0 {
		logListed("tidy-up", tidyUpListName, changes) // done, whether or not the list can take them
	}
	return inTxAs(ctx, db, noticeFailed, func(q querier) error {
		if err := setBackupSizes(ctx, q, sizes); err != nil || len(changes) == 0 {
			return err
		}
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

// fromRelease gives every line, in memory, the release the old data came from (OldConverted.Release; "" when HOPS
// can't tell: "your older HOPS"; review L14), as readChanges does from the report's one ItemUpgradedFrom fact, so a
// line logged before it is stored says the same (review L1: the release is never stored on a line).
func fromRelease(changes []Change, release string) []Change {
	for i := range changes {
		changes[i].Release = release
	}
	return changes
}

// outlineLines keeps the text-colour lines about outline folders only when the data is 3.0's (review L3: 3.0 drew no
// outline's text colour, so 3.2 shows one it never did; 3.1 drew Light and Dark on an outline as chosen, so it looks
// the same, and a release HOPS can't tell gets no line it can't be sure of).
func outlineLines(changes []Change, release string) []Change {
	out := changes[:0]
	for _, c := range changes {
		if c.outline {
			if release != release30 {
				continue
			}
			c.outline = false
		}
		out = append(out, c)
	}
	return out
}

// styleSheetKept gives HOPS 2's Custom CSS line the release whose "Before the upgrade to" backup still holds the style
// sheet (New), so the line says where it is (review 3.6c list fixes, M4; a restore's line says the restored backup).
func styleSheetKept(changes []Change, release string) []Change {
	for i, c := range changes {
		if c.Kind == ChangeV2Setting && c.Field == v2CustomCSSKey && c.New == nil {
			changes[i].New = release
		}
	}
	return changes
}

// settingLineKinds are the lines that report a setting change: each "Settings:" line that says what became of a
// setting, and the backups line, which says what became of Number of backups kept (owner, 2026-12-09).
var settingLineKinds = map[string]bool{ChangeSettingDefault: true, ChangeSettingClamped: true, ChangeSettingDropped: true,
	ChangeV2Setting: true, ChangeBackupNumber: true}

// markOtherSettingLines: the one settings line says "no other changes" only when the list has another line reporting
// a setting change (owner, 2026-12-09), wherever that line came from (the old tables, or HOPS 2's own settings in the
// document).
func markOtherSettingLines(changes []Change) []Change {
	others := false
	for _, c := range changes {
		others = others || settingLineKinds[c.Kind]
	}
	for i, c := range changes {
		if c.Kind == ChangeSettingsAtDefault {
			changes[i].Old = others
		}
	}
	return changes
}
