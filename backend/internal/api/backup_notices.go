package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Backup problems (database.BackupManager.Problems) reach the admin as
// sticky warning notices on GET /api/config: a failed backup, old backups
// that couldn't be deleted, or a restore that couldn't be applied. They are
// not dismissible; each goes when its condition clears (the next backup,
// rotation or restore that works). They name server paths and errors, so
// they are only sent to a signed-in admin (GET /api/config is public).

// noticeBackupPrefix starts the id of every backup notice.
const noticeBackupPrefix = "backup-"

// backupFailedWhat says which backup failed, and what that meant: words for
// every kind HOPS makes (Task 187), and plain words for any other.
func backupFailedWhat(trigger string) string {
	switch trigger {
	case database.StartupReason: // the same word as store.BackupStartup
		return "The automatic backup taken when HOPS started failed"
	case database.ConfigUpdateReason, store.BackupBeforeSave:
		return "The safety backup before a save failed (the change was saved anyway)"
	case database.RestoreReason, store.BackupBeforeRestore:
		return "The safety backup before a restore failed, so nothing was restored"
	case database.FactoryResetReason, store.BackupBeforeReset:
		return "The safety backup before a factory reset failed, so nothing was reset"
	case database.ManualReason, store.BackupByYou:
		return "The backup you asked for (Create backup) failed"
	case database.UploadedReason, store.BackupFromFile:
		return "Adding a backup from a file failed"
	// Every upgrade backup has one name (owner, 2026-11-28): older names on disk read the same way.
	case database.PreV3MigrationReason:
		return "The safety backup before the upgrade to HOPS 3 failed"
	case database.PreLayoutUpgradeReason:
		return "The safety backup before the upgrade to 3.2 failed"
	case store.BackupBeforeUpgrade:
		return "The safety backup before the upgrade failed"
	default:
		if v, ok := strings.CutPrefix(trigger, database.UpgradeReasonPrefix); ok && v != "" {
			return "The safety backup before the upgrade to " + v + " failed"
		}
		return "A backup failed"
	}
}

// backupsPageLink is Settings › Backups, where a backup is restored.
var backupsPageLink = &noticeLink{Href: "/settings/backups", Label: "Settings › Backups"}

// databasePageLink is Settings › Database, where Check database and its
// problem list are (Task 172).
var databasePageLink = &noticeLink{Href: "/settings/database", Label: "Settings › Database"}

// damagedNoticeText is THE words for a damaged database (Task 169): the
// notice, and a manual backup's refusal. since is when it was first found.
// What the check found is not said here (review R27-4; owner, 2026-12-08:
// "failure technical details should go"): HOPS's log has it, from where the
// damage was found, and Settings › Database lists it.
func damagedNoticeText(since string) string {
	return fmt.Sprintf("HOPS's database is damaged. Restore a recent backup: on Settings › Backups, click "+database.RestoreButton+" on the row of one from before %s. "+
		"Until then HOPS keeps running, makes no new backups and deletes no old ones. What the check found is on Settings › Database.", since)
}

// databaseProblemsText is the notice for problems the database check found in your saved data (owner's words,
// 2026-12-08), at the moment at: how many, that HOPS changed nothing and keeps making backups, and where to see them
// and what to do. Problems found during an upgrade or a restore are lines of that one's report instead (R29).
func databaseProblemsText(n int, at string) string {
	them := "the problems"
	if n == 1 {
		them = "the problem"
	}
	return fmt.Sprintf("HOPS found %s in your saved data on %s. HOPS changed nothing and keeps making backups. To see %s and "+
		"what to do: Settings › Database.", counted.Words(n, "problem", "problems"), at, them)
}

// damagedBackupText is the manual backup's refusal while the database is damaged. What the check found is not said
// here (review R26-3; owner, 2026-12-08: "failure technical details should go"): it is in HOPS's log, from where the
// damage was found, and Settings › Database lists it.
func damagedBackupText() string {
	return "No backup was made: HOPS's database is damaged, and a backup of it would be damaged too. Every older backup is kept. " +
		"Restore a recent one: in the list below, click " + database.RestoreButton + " on the row of one made before the time the red notice at the top of the page gives."
}

// backupRefusedWhat names the backup that wasn't made.
func backupRefusedWhat(trigger string) string {
	switch trigger {
	case database.StartupReason: // the same word as store.BackupStartup
		return "The automatic backup HOPS takes when it starts"
	case database.ConfigUpdateReason, store.BackupBeforeSave:
		return "The backup HOPS takes before each save (the change was saved)"
	case database.ManualReason, store.BackupByYou:
		return "The backup you asked for"
	case database.RestoreReason, store.BackupBeforeRestore:
		return "The safety backup before a restore"
	case database.FactoryResetReason, store.BackupBeforeReset:
		return "The safety backup before a factory reset"
	case database.PreV3MigrationReason:
		return "The safety backup before the upgrade to HOPS 3"
	case database.PreLayoutUpgradeReason:
		return "The safety backup before the upgrade to 3.2"
	case store.BackupBeforeUpgrade:
		return "The safety backup before the upgrade"
	}
	if v, ok := strings.CutPrefix(trigger, database.UpgradeReasonPrefix); ok && v != "" {
		return "The safety backup before the upgrade to " + v
	}
	return "A backup"
}

// backupProblemNotice renders one problem as a warning notice. Its text names
// when it happened in the HOPS time zone; the notice also carries that moment
// (RFC 3339), so the page shows it in the Date and time style.
func backupProblemNotice(p store.BackupProblem) notice {
	return withMoment(backupProblemWords(p), problemAt(p))
}

// problemAt is when p happened (HOPS wrote it with hopstime.Stamp, so it always reads back; were it not to, the
// notice keeps the moment's mark rather than a wrong moment).
func problemAt(p store.BackupProblem) time.Time {
	t, _ := hopstime.Parse(p.At)
	return t
}

// backupProblemWords is the notice for one problem, marking where its moment goes (store.MomentMark).
func backupProblemWords(p store.BackupProblem) notice {
	at := store.MomentMark
	var text string
	switch p.Kind {
	case database.ProblemUpgradeBackupFailed:
		text = upgradeFailedText(p, at, false)
	case database.ProblemBackupFailed:
		// The reason already says what to do about the failure (S14: never said twice); the notice adds only what it
		// means, and where a backup is made by hand.
		text = fmt.Sprintf("%s at %s: %s. There is no fresh backup until one succeeds: Create backup, on Settings › Backups, "+
			"makes one.", backupFailedWhat(p.Trigger), at, p.Reason)
	case database.ProblemRotationFailed:
		text = fmt.Sprintf("HOPS couldn't delete old backups at %s: %s. Old backups will keep piling up and may fill the disk. "+
			"Delete them in Settings › Backups, or check that HOPS can write to its backups folder.", at, p.Reason)
	case database.ProblemRestoreFailed:
		// A report of what happened (the stage is set aside, not retried): dismissible.
		return notice{
			ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text: fmt.Sprintf("The restore you asked for couldn't be applied when HOPS restarted (%s): %s. HOPS is still running on "+
				"the data it had before the restore. You can try the restore again from Settings › Backups.", at, p.Reason),
			Level: "warning",
		}
	case database.ProblemCeilingDeleted:
		// A 3.0/3.1 report carried across the upgrade (Task 172 review #5): dismissible.
		return notice{
			ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text: fmt.Sprintf("%s (%s). That was under the old backup settings, before HOPS kept one number, Number of backups kept.",
				capitalize(p.Reason), at),
			Level: "warning",
		}
	case database.ProblemVersionNote:
		// What HOPS couldn't read or record about the HOPS that last ran (Task 199): dismissible.
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:  fmt.Sprintf("%s (%s).", p.Reason, at),
			Level: "warning",
			Link:  backupsPageLink,
		}
	case database.ProblemRestoreRecovered, database.ProblemNoticesUnreadable:
		// Reports of what happened: dismissible.
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:  fmt.Sprintf("%s (%s).", capitalize(p.Reason), at),
			Level: "warning",
		}
	case database.ProblemRestoreImages, database.ProblemAtticIndexRebuilt, database.ProblemRestoreBackgrounds:
		// A report of what a restore found: dismissible.
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:  fmt.Sprintf("%s (%s).", p.Reason, at),
			Level: "warning",
		}
	case database.ProblemAtticBlocked:
		text = fmt.Sprintf("Deleted pictures kept for older backups couldn't be cleaned up (%s): %s. Nothing was deleted; HOPS tries again after "+
			"the next backup and once a day. Delete or replace the unreadable backup in Settings › Backups.", at, p.Reason)
	case database.ProblemAtticDeleteFailed:
		text = fmt.Sprintf("HOPS couldn't clean up deleted pictures (%s): %s. It tries again after the next backup and once a day; if this stays, "+
			"check that HOPS can use its data folder (About HOPS, %s, shows where it is).", at, p.Reason, plainerr.AboutButtonWhere)
	case database.ProblemAtticLarge:
		text = fmt.Sprintf("%s (%s).", capitalize(p.Reason), at)
	case database.ProblemJournalLeft, database.ProblemJournalMode, database.ProblemAppIcons, database.ProblemTempFilesLeft:
		text = fmt.Sprintf("%s (%s).", capitalize(p.Reason), at)
	case database.ProblemDatabaseDamaged:
		// Red (Task 169): HOPS keeps running, so the admin can reach the restore.
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:   damagedNoticeText(at),
			Level:  "error",
			Sticky: true,
			Link:   backupsPageLink,
			Links:  []noticeLink{*backupsPageLink, *databasePageLink},
		}
	case database.ProblemDatabaseProblems:
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:   databaseProblemsText(p.Count, at),
			Level:  "warning",
			Sticky: true,
			Link:   databasePageLink,
		}
	case database.ProblemDatabaseUnchecked:
		when := "when it started"
		after := ""
		switch p.Trigger {
		case database.CheckBeforeBackup:
			when = "before a backup"
			after = " HOPS made the backup anyway, and marked it in Settings › Backups as made while it couldn't check."
		case database.CheckByButton:
			when = "with Check database"
		case database.CheckAfterSave:
			when = "after a save"
		}
		text := fmt.Sprintf("HOPS couldn't check its database %s (%s): %s. So it doesn't know whether it is sound.%s "+
			"It checks again before the next backup; to check now, click Check database in Settings › Database.", when, at, p.Reason, after)
		if !p.FileUnchecked {
			// Only HOPS's own data (or the links) wasn't checked: the file was, so
			// backups and their clean-up go on as usual (re-review R1).
			text = fmt.Sprintf("HOPS couldn't check part of its saved data %s (%s): %s. The database file itself was checked and is sound. "+
				"To check again, click Check database in Settings › Database.", when, at, p.Reason)
		}
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:   text,
			Level:  "warning",
			Sticky: true,
			Link:   databasePageLink,
		}
	case database.ProblemBackupSkippedBusy:
		text = fmt.Sprintf("HOPS didn't make a backup before a save (%s): %s, so the save went ahead without one. The next save makes one.", at, p.Reason)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: text, Level: "warning", Sticky: true, Link: backupsPageLink}
	case database.ProblemMarkUnwritten:
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: fmt.Sprintf("%s (%s).", p.Reason, at), Level: "warning", Link: backupsPageLink}
	case database.ProblemOverNumber:
		// A state now (not a moment): HOPS couldn't count its backups.
		text = p.Reason
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: text, Level: "warning", Sticky: true, Link: backupsPageLink}
	case database.ProblemDamagedCopyKept:
		// A report of what was done: dismissible (the copy itself stays listed on the page).
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:  fmt.Sprintf("%s (%s)", p.Reason, at),
			Level: "warning",
			Link:  backupsPageLink,
		}
	case database.ProblemBackupRefused:
		// What the check found is in HOPS's log, not here (review R26-3).
		text = fmt.Sprintf("%s wasn't made (%s), because HOPS's database is damaged. HOPS kept every older backup. "+
			"Restore a recent one: on Settings › Backups, click "+database.RestoreButton+" on the row of the one you want.", backupRefusedWhat(p.Trigger), at)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: text, Level: "error", Sticky: true, Link: backupsPageLink}
	case database.ProblemNoticesUnsaved:
		text = fmt.Sprintf("%s (%s). Check that HOPS can write to its backups folder.", capitalize(p.Reason), at)
	default:
		text = fmt.Sprintf("A backup problem at %s: %s.", at, p.Reason)
	}
	return notice{
		ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
		Text:   text,
		Level:  "warning",
		Sticky: true,
	}
}

// upgradeFailedText is the notice for the start's safety backup before an upgrade that couldn't be made
// (Task 199): a backup made later doesn't stand for it; the next start takes it. held: the start's data
// changes waited for it (review 1, I1), and the notice says which.
func upgradeFailedText(p store.BackupProblem, at string, held bool) string {
	also := ""
	if held {
		also = ", so HOPS didn't copy in or remove pictures from other sites either; it does once a backup is made"
	}
	return fmt.Sprintf("%s (%s): %s%s. HOPS tries again each time it starts. Check the free disk space and that HOPS can write "+
		"to its backups folder, then restart HOPS (Settings › Global settings › Restart HOPS).", backupFailedWhat(p.Trigger), at, p.Reason, also)
}

// backupNotices are the backup notices for this request: none unless it
// comes from a signed-in admin.
func (r *Router) backupNotices(signedIn bool) []notice {
	if r.backupManager == nil || !signedIn {
		return nil
	}
	var out []notice
	problems := oldManagerWire(r.backupManager.Problems())
	var sweep *notice
	if r.backups != nil {
		// The backups of the tables say their own facts; of the old manager's (about its copy of the old data) only
		// what the old code still runs (oldManagerStill). The picture sweep's is worded for the banner
		// (sweepFactNotice), not as the page's row.
		facts := r.backups.Facts()
		problems = oldManagerWire(oldManagerStill(r.backupManager.Problems()))
		health, unread := r.healthProblems(context.Background())
		if unread {
			out = append(out, healthUnreadNotice())
		}
		problems = append(health, problems...)
		for _, p := range backupFactProblems(facts) {
			if p.Kind != ProblemPictureSweep {
				problems = append(problems, p)
			}
		}
		if n, ok := sweepFactNotice(facts); ok {
			sweep = &n
		}
	}
	for _, p := range problems {
		n := backupProblemNotice(p)
		if p.Kind == database.ProblemUpgradeBackupFailed && r.outsideHeld {
			n.Text = upgradeFailedText(p, store.MomentMark, true)
		}
		out = append(out, n)
	}
	if sweep != nil {
		out = append(out, *sweep)
	}
	// One backup number (Task 172): the saved number can't be read (sticky).
	if r.settings != nil {
		if n, ok := r.backupCountUnreadableNotice(); ok {
			out = append(out, n)
		}
	}
	return out
}

// adminState reports whether req carries a valid session that owes no
// password change (the same bar as the protected routes). err is set only
// when HOPS couldn't read its sign-ins (auth.ErrSessionStore): that says
// nothing about the session, so the caller answers writeSessionStoreError,
// never the signed-out view (Task 162, H2).
func (r *Router) adminState(req *http.Request) (bool, error) {
	sid := extractSessionID(req)
	if sid == "" {
		return false, nil
	}
	uid, err := r.authService.ValidateSession(sid)
	if err != nil {
		if errors.Is(err, auth.ErrSessionStore) {
			return false, err
		}
		return false, nil
	}
	must, err := r.authService.MustChangePassword(uid)
	if err != nil {
		if errors.Is(err, auth.ErrSessionStore) {
			return false, err
		}
		return false, nil
	}
	return !must, nil
}

// sessionStoreText is what a caller is told when HOPS couldn't read its
// sign-ins: not "signed out" (it may well be signed in) and not a quietly
// reduced view. Settings can't help (it needs the same check), so the way out
// is on the computer HOPS runs on.
func sessionStoreText() string {
	return "HOPS couldn't check your sign-in because it couldn't read its database, so nothing was shown or changed. " +
		"You may still be signed in. Reload the page in a minute; if this keeps happening, " + restartByHand + "."
}

// restartByHand says how to restart HOPS without its pages. One fixed
// sentence, true on every install, with nothing read from the machine
// (owner ruling, Task 162 Q1); the page's top-bar dot says the same.
const restartByHand = "restart HOPS on the computer it runs on (if it was installed as a service: sudo systemctl restart hops)"

// writeSessionStoreError logs err and answers 503 with sessionStoreText.
func writeSessionStoreError(w http.ResponseWriter, err error) {
	slog.Error("couldn't check a sign-in: the database didn't answer", "component", "auth", "error", err)
	writeJSONError(w, sessionStoreText(), http.StatusServiceUnavailable)
}

// isBackupNoticeID reports whether id names a backup notice.
func isBackupNoticeID(id string) bool { return strings.HasPrefix(id, noticeBackupPrefix) }

// dismissibleBackupNotice reports whether id names a dismissible backup
// notice (a restore that couldn't be applied, and the other reports of what
// happened), and its kind.
func dismissibleBackupNotice(id string) (string, bool) {
	for _, kind := range []string{database.ProblemCeilingDeleted, database.ProblemRestoreFailed,
		database.ProblemRestoreRecovered, database.ProblemNoticesUnreadable, database.ProblemRestoreImages, database.ProblemRestoreBackgrounds,
		database.ProblemAtticIndexRebuilt, database.ProblemDamagedCopyKept, database.ProblemMarkUnwritten, database.ProblemVersionNote} {
		if strings.HasPrefix(id, noticeBackupPrefix+kind+"-") {
			return kind, true
		}
	}
	return "", false
}

// capitalize upper-cases the first letter of a sentence (ASCII).
func capitalize(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-32) + s[1:]
}
