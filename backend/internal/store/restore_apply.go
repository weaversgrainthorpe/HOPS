package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Applying a staged restore at start, before the database is opened (design §4.5 step 2; plan phase 3.6b).

// The steps a restore's apply goes through, for the admin's words when one fails.
const (
	RestoreStepConvert = "convert" // converting an older backup to this HOPS's form
	RestoreStepCarry   = "carry"   // carrying today's backups, pins and facts into it
	RestoreStepSwap    = "swap"    // putting it in place of today's database
)

// RestoreStepFailed is a step of the apply that failed; Err says why. Nothing was swapped.
type RestoreStepFailed struct {
	Step string
	Err  error
}

func (e *RestoreStepFailed) Error() string { return e.Step + ": " + e.Err.Error() }
func (e *RestoreStepFailed) Unwrap() error { return e.Err }

// RestoreApplied is what ApplyRestore did, for the admin.
type RestoreApplied struct {
	database.RestoreResult
	// Converted: the backup was in an older form, converted (Form) with Listed lines of changes.
	Converted *RestoreConversion
	// Carry is what the carry couldn't bring or found missing (nil when this start ran no carry: none staged, or one
	// completed after a stop during its swap).
	Carry *CarryResult
	// At is when it was applied (HOPS's clock, ms).
	At int64
	// BackupMadeAt is when the backup restored was made (ms), 0 when not known: a failure's words name it by it.
	BackupMadeAt int64
}

// Applied: the restored data is in place.
func (r *RestoreApplied) Applied() bool {
	return r.Outcome == database.OutcomeApplied || r.Outcome == database.OutcomeRecoveredApplied
}

// ApplyRestore applies a restore staged in dataDir (none: nothing happens) for this HOPS (release), before
// the database is opened. A failure that leaves HOPS able to run on its data is a *database.StagedNotUsable
// wrapping a *RestoreStepFailed (the staged file set aside); a *database.UnsafeStartError means HOPS must not
// start (the files can't be resolved with certainty: the page says which and what to do).
func ApplyRestore(ctx context.Context, dataDir, release string, fetch Fetch) (*RestoreApplied, error) {
	live := LiveDBPath(dataDir)
	out := &RestoreApplied{At: hopstime.NowMillis()}
	prepare := func(pending string) error {
		out.BackupMadeAt = StagedBackupMadeAt(ctx, live)
		conv, err := ConvertRestored(ctx, pending, dataDir, release, fetch, out.At)
		if err != nil {
			return &RestoreStepFailed{Step: RestoreStepConvert, Err: err}
		}
		if conv.Form != "" || conv.Earlier {
			out.Converted = conv
		}
		res, err := Carry(ctx, pending, live, filepath.Join(dataDir, newPicturesDir))
		if err != nil {
			return &RestoreStepFailed{Step: RestoreStepCarry, Err: err}
		}
		out.Carry = res
		return nil
	}
	r, err := database.RecoverAndApplyRestoreWith(live, prepare)
	out.RestoreResult = r
	if err == nil && out.Applied() {
		logRestored(ctx, live, release)
	}
	if err != nil {
		var step *RestoreStepFailed
		var unsafe *database.UnsafeStartError
		if !errors.As(err, &step) && !errors.As(err, &unsafe) {
			err = &RestoreStepFailed{Step: RestoreStepSwap, Err: err}
		}
	}
	return out, err
}

// logRestored writes the lines of an applied restore's lists to HOPS's log, once, now that the restored data is in
// place: its conversion's list, the pictures it found missing, and what its carry couldn't read, each with its
// technical side (the screen shows the
// reader's sentence alone; fix round 22). What is still to be logged is read from the restored data itself (the marks
// the carry wrote in its own transaction; review r23, R23-1), so it holds whichever start finishes the restore: one
// that stopped before the swap or during it logged nothing, and a restore that failed or rolled back has no marks in
// place. The marks are removed after the lines are logged; a stop between the two, or a removal that fails, only
// leaves the marks in the data, where nothing reads them again until another restore's carry, which writes its own.
// A read or a removal that fails is a warning naming what wasn't logged, or what was left (never silent).
func logRestored(ctx context.Context, live, release string) {
	const what = "the restore's list of changes and its missing pictures"
	uri, err := database.SQLiteFileURI(live, "mode=rw")
	if err != nil {
		slog.Warn("couldn't write "+what+" to the log", "component", "restore", "error", err)
		return
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		slog.Warn("couldn't write "+what+" to the log", "component", "restore", "error", err)
		return
	}
	defer func() { _ = db.Close() }() // only read and one delete, each checked
	db.SetMaxOpenConns(1)
	carriedAt, pending, err := DoneOnce(ctx, db, onceRestoreNotYetLogged)
	if err != nil || !pending {
		if err != nil {
			slog.Warn("couldn't write "+what+" to the log", "component", "restore", "error", err)
		}
		return
	}
	_, converted, err := DoneOnce(ctx, db, onceRestoreNotYetLoggedConverted)
	if err != nil {
		slog.Warn("couldn't write the restore's list of changes to the log", "component", "restore", "error", err)
	} else if converted {
		changes, err := readListing(ctx, db, upgradeNoticeKind, ReleaseOf(release))
		if err != nil {
			slog.Warn("couldn't write the restore's list of changes to the log", "component", "restore", "error", err)
		}
		logListed("restore", restoreListName, changes)
	}
	err = eachRow(ctx, db, `SELECT i.kind, coalesce(i.subject, ''), coalesce(i.detail, '') FROM notice_items i
JOIN notices n ON n.id = i.notice_id WHERE n.kind = 'pictures-missing' AND n.subject = 'restore' ORDER BY i.position`,
		func(s scanner) error {
			var kind, name, detail string
			if err := s.Scan(&kind, &name, &detail); err != nil {
				return err
			}
			slog.Warn("a restored icon or background's picture file is missing, or couldn't be looked for", "component", "restore",
				"kind", kind, "name", name, "detail", detail)
			return nil
		})
	if err != nil {
		slog.Warn("couldn't write the restore's missing pictures to the log", "component", "restore", "error", err)
	}
	// The carry's own notices (what it couldn't read from the database HOPS had before, and the damage that database
	// had): their technical side, raised by this restore's carry (at or after its mark), never an earlier restore's
	// notice it carried (fix round 25: no notice shows it any more).
	err = eachRow(ctx, db, `SELECT kind, coalesce(subject, ''), coalesce(detail, '') FROM notices
WHERE kind IN ('restore-facts-lost', 'damaged-before-restore') AND raised_at >= ? ORDER BY id`,
		func(s scanner) error {
			var n NewNotice
			if err := s.Scan(&n.Kind, &n.Subject, &n.Detail); err != nil {
				return err
			}
			LogNoticeDetail("restore", n)
			return nil
		}, carriedAt)
	if err != nil {
		slog.Warn("couldn't write what the restore couldn't carry to the log", "component", "restore", "error", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM once_done WHERE name IN (?, ?, ?)`, onceRestoreNotYetLogged,
		onceRestoreNotYetLoggedConverted, onceRestoreNoBackgroundsList); err != nil {
		slog.Warn("the restore's lists are in the log, but HOPS couldn't remove its own note that they were still to be "+
			"logged; nothing else is affected", "component", "restore", "error", err)
	}
}

// The causes a restore the start couldn't apply is kept by (the restore-failed notice's subject; owner's
// R3.6c ruling: a fixed list worded from code; the raw error in HOPS's log). A step's own name is the cause when
// nothing more is known.
const (
	causeConvertNoAdmin = "convert-no-admin" // the backup's admin account couldn't be kept by its conversion
	causeFileGone       = "file-gone"        // the staged file isn't there any more
	causeFileUnopenable = "file-unopenable"  // the staged file can't be opened
	causeRecordsRefused = "records-refused"  // the staged file couldn't take HOPS's own records
	causeNotHOPS        = "not-hops"         // damaged, or not a HOPS database
	causeDamaged        = "damaged"          // the staged file is damaged
	causeUnreadable     = "unreadable"       // the staged file can't be read
	causeWrongForm      = "wrong-form"       // not in the form this HOPS uses
	causeNoAdmin        = "no-admin"         // the staged file has no admin account
	causeBrokenLinks    = "broken-links"     // the staged file's links don't hold
	// causeOlderHOPS: an older HOPS (3.0, 3.1) couldn't apply a restore before this upgrade; its own words are the
	// Detail (review S3).
	causeOlderHOPS = "older-hops"
)

// restoreCauseWords are the words for a cause: why, and what to do (unknown: "", ""). The notice says why first,
// then that HOPS is still running on its data, then what to do (review S15).
func restoreCauseWords(cause string) (why, todo string) {
	const another = "Choose another backup on Settings › Backups"
	const again = "Restart HOPS from Settings › Global settings, then on Settings › Backups click " + database.RestoreButton +
		" on the backup's row again"
	switch cause {
	case RestoreStepConvert:
		return "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now",
			another + ", and please report this one in " + plainerr.ReportWhere
	case causeConvertNoAdmin:
		return "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now: " + restoreConvertNoAdmin,
			restoreAgainAsks
	case RestoreStepCarry:
		return "HOPS couldn't bring today's backups, notices and settings into it", again
	case RestoreStepSwap:
		return "HOPS couldn't put it in place of today's data", again
	case causeFileGone:
		return "the backup's file to restore isn't there any more", restoreAgain
	case causeFileUnopenable:
		return "the backup's file can't be opened", another
	case causeRecordsRefused:
		return "the backup's file couldn't take HOPS's own records, so it may come from another release of HOPS", another
	case causeNotHOPS:
		return "the backup's file is damaged or isn't a HOPS database", another
	case causeDamaged:
		return "the backup's file is damaged", another
	case causeUnreadable:
		return "the backup's file can't be read", another
	case causeWrongForm:
		return "the backup's file isn't in the form this HOPS uses", another
	case causeNoAdmin:
		return "the backup's file has no admin account", restoreAgainAsks
	case causeBrokenLinks:
		return "the backup's data has links that don't hold", another
	case causeOlderHOPS:
		return "the HOPS you had before this upgrade couldn't apply it", "Settings › Logs has what it said, until HOPS next " +
			"restarts. To try again: on Settings › Backups click " + database.RestoreButton + " on a backup's row"
	}
	return "", ""
}

// restoreCauseText is a cause's words as one sentence: why, then what to do.
func restoreCauseText(cause string) string {
	why, todo := restoreCauseWords(cause)
	if todo == "" {
		return why
	}
	return why + ". " + todo
}

// The facts a restore-failed notice's list holds: what became of the backup's unpacked copy.
const (
	itemCopyKept        = "copy-kept"          // set aside, listed on Settings › Backups
	itemCopyNotSetAside = "copy-not-set-aside" // couldn't be set aside (Detail: why)
)

// restoreFailure is the fact of a restore the start couldn't apply (ApplyRestore's error that isn't an
// *database.UnsafeStartError): its cause and what became of the backup's unpacked copy.
func restoreFailure(err error) (cause string, items []NoticeItem) {
	cause = RestoreStepSwap
	var sf *RestoreStepFailed
	if errors.As(err, &sf) {
		cause = sf.Step
	}
	var refused *Refused
	var p interface{ Plain() string }
	switch {
	case errors.As(err, &refused) && refused.Cause != "":
		cause = refused.Cause
	case cause == RestoreStepConvert && errors.As(err, &p) && p.Plain() == restoreConvertNoAdmin:
		cause = causeConvertNoAdmin
	}
	var nu *database.StagedNotUsable
	if errors.As(err, &nu) {
		switch {
		case nu.KeptAs != "":
			items = append(items, NoticeItem{Subject: nu.KeptAs, Kind: itemCopyKept})
		case nu.SetAsideErr != nil:
			items = append(items, NoticeItem{Kind: itemCopyNotSetAside, Detail: nu.SetAsideErr.Error()})
		}
	}
	return cause, items
}

// RaiseRestoreFailed records the restore the start couldn't apply as the one restore-failed notice (an earlier
// one goes: it is about an earlier try): its cause, when the backup was made (madeAt, 0: not known), and the
// technical cause, kept with it (the start logged it: restore_at_start.go).
func RaiseRestoreFailed(ctx context.Context, db *sql.DB, err error, madeAt, now int64) error {
	n := RestoreFailedNotice(err, madeAt, now)
	return inTxAs(ctx, db, noticeFailed, func(q querier) error {
		if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = 'restore-failed'`); err != nil {
			return failure(noticeFailed, "replacing the earlier restore-failed notice", err)
		}
		return raiseNotice(ctx, q, n)
	})
}

// RestoreFailedNotice is the restore-failed notice for err (RaiseRestoreFailed raises it).
func RestoreFailedNotice(err error, madeAt, now int64) NewNotice {
	cause, items := restoreFailure(err)
	return NewNotice{Kind: "restore-failed", Subject: cause, At: now, AboutAt: madeAt, Detail: RestoreFailedDetail(err), Items: items}
}

// RestoreFailedReason is a restore-failed notice's words after "Couldn't restore the backup … when HOPS
// restarted: ": the cause and what to do, that HOPS runs on its data, and what became of the unpacked copy.
// Settings › Backups frames it with the backup's time and when it happened; the notice with its own lead.
func RestoreFailedReason(n ShownNotice) string {
	why, todo := restoreCauseWords(n.Subject)
	if why == "" {
		// Raised by a newer HOPS (one that knows this cause), so this HOPS's log has nothing about it: say how to try again.
		why, todo = "HOPS couldn't apply it, for a reason this HOPS doesn't recognise"+inBrackets(quotedOrNone(n.Subject)),
			"To try again: on Settings › Backups click "+database.RestoreButton+" on a backup's row"
	}
	w := why + ". HOPS is still running on the data it had before"
	if todo != "" {
		w += ". " + todo
	}
	for _, it := range n.Items {
		w += ". " + it.Words
	}
	return w
}

// RestoreFailedDetail is the technical cause of a restore the start couldn't apply, for the log (3.6b review S5; no
// screen shows it: owner, 2026-12-08): the step, then the innermost technical text.
func RestoreFailedDetail(err error) string {
	step := RestoreStepSwap
	var sf *RestoreStepFailed
	if errors.As(err, &sf) {
		step = sf.Step
	}
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return step + ": " + d.Detail()
	}
	return step + ": " + err.Error()
}

// CheckRestored checks the restored database at the start that applied it (the 1.6 review; SQLite's quick check):
// damage found is recorded in its health (found by the check at start), so backups are refused. What it found,
// or that it couldn't check, is a notice (restored-unchecked, restored-damaged), given back (nil: the database is
// sound). err: that notice couldn't be recorded either: the caller shows the notice given back for this run, under
// its own kind (review S1: damage found is never said as "couldn't check").
func CheckRestored(ctx context.Context, db *sql.DB, now int64) (*NewNotice, error) {
	var n NewNotice
	problems, err := quickCheck(ctx, db)
	switch {
	case err != nil:
		n = NewNotice{Kind: "restored-unchecked", At: now, Detail: err.Error()}
		LogNoticeDetail("restore", n)
	case len(problems) == 0:
		return nil, nil
	default:
		detail := strings.Join(problems, "; ")
		n = NewNotice{Kind: "restored-damaged", At: now, Detail: detail}
		if err := RecordDatabaseDamage(ctx, db, now, "start-check", detail); err != nil {
			n.Subject, n.Detail = "unrecorded", detail+"; recording it: "+err.Error()
		}
		LogNoticeDetail("restore", n)
	}
	return &n, RaiseNotice(ctx, db, n)
}
