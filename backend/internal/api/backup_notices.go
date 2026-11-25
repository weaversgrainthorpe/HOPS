package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Backup problems (database.BackupManager.Problems) reach the admin as
// sticky warning notices on GET /api/config: a failed backup, old backups
// that couldn't be deleted, or a restore that couldn't be applied. They are
// not dismissible; each goes when its condition clears (the next backup,
// rotation or restore that works). They name server paths and errors, so
// they are only sent to a signed-in admin (GET /api/config is public).

// noticeBackupPrefix starts the id of every backup notice.
const noticeBackupPrefix = "backup-"

// backupNoticeTime is how a notice shows when the problem happened.
const backupNoticeTime = "2 Jan 2006 15:04:05 MST"

// backupFailedWhat says which backup failed, and what that meant.
func backupFailedWhat(trigger string) string {
	switch trigger {
	case "startup":
		return "The automatic backup taken when HOPS started failed"
	case "pre-config-update":
		return "The safety backup before a save failed (the change was saved anyway)"
	case "pre-restore":
		return "The safety backup before a restore failed, so nothing was restored"
	case "pre-factory-reset":
		return "The safety backup before a factory reset failed, so nothing was reset"
	default:
		return fmt.Sprintf("A backup (%q) failed", trigger)
	}
}

// ceilingHeldWords is THE words for a backup not made because the file
// couldn't be checked and the automatic backups are at "Never keep more than"
// (owner, Task 169): the notice, the save's warning and the dialog's refusal.
func ceilingHeldWords(e *database.CeilingHeldError) string {
	if e.CountErr != nil {
		return "HOPS couldn't check its database, and it couldn't count its backups either, so it kept every older one and made no new one, in case one of " +
			"them is the good copy. Click Check database on Settings › Backups; once a check runs cleanly, backups and clean-up carry on."
	}
	return fmt.Sprintf("it couldn't check its database, and you already have the most automatic backups your settings allow (%d). It keeps the older ones "+
		"in case one of them is the good copy. Click Check database on Settings › Backups; once a check runs cleanly, backups and clean-up carry on.", e.Max)
}

// countErrOf: a skipped-at-the-ceiling problem whose backups couldn't be counted (Count 0).
func countErrOf(p database.BackupProblem) error {
	if p.Count == 0 {
		return errors.New("count unknown")
	}
	return nil
}

// backupsPageLink is Settings › Backups, where a backup is restored and Check database is.
var backupsPageLink = &noticeLink{Href: "/settings/backups", Label: "Settings › Backups"}

// damagedNoticeText is THE words for a damaged database (Task 169): the
// notice, and a manual backup's refusal. since is when it was first found.
func damagedNoticeText(reason, since string) string {
	return fmt.Sprintf("HOPS's database is damaged (%s). Restore a recent backup: Settings › Backups, pick one from before %s, click Restore. "+
		"Until then HOPS keeps running, makes no new backups and deletes no old ones.", reason, since)
}

// damagedBackupText is the manual backup's refusal while the database is damaged.
func damagedBackupText(e *database.DamagedError) string {
	return fmt.Sprintf("No backup was made: HOPS's database is damaged (%s), and a backup of it would be damaged too. Every older backup is kept. "+
		"Restore a recent one: in the list below, pick one made before the time the red notice at the top of the page gives, and click Restore.", e.Reason)
}

// backupRefusedWhat names the backup that wasn't made.
func backupRefusedWhat(trigger string) string {
	switch trigger {
	case "startup":
		return "The automatic backup HOPS takes when it starts"
	case "pre-config-update":
		return "The backup HOPS takes before each save (the change was saved)"
	case "manual":
		return "The backup you asked for"
	}
	return fmt.Sprintf("A backup (%q)", trigger)
}

// backupProblemNotice renders one problem as a warning notice. Its text names
// when it happened in the server's clock; the notice also carries that moment
// (RFC 3339), so the page shows it in the viewer's own time and date style.
func backupProblemNotice(p database.BackupProblem) notice {
	n := backupProblemWords(p)
	return n.withMoment(p.At, p.At.Format(backupNoticeTime))
}

// backupProblemWords is the notice for one problem, in the server's clock.
func backupProblemWords(p database.BackupProblem) notice {
	at := p.At.Format(backupNoticeTime)
	var text string
	switch p.Kind {
	case database.ProblemBackupFailed:
		text = fmt.Sprintf("%s at %s: %s. There is no fresh backup until one succeeds. Check the free disk space and that HOPS "+
			"can write to its backups folder, then take one with Create Backup in Settings › Backups.", backupFailedWhat(p.Trigger), at, p.Reason)
	case database.ProblemRotationFailed:
		text = fmt.Sprintf("HOPS couldn't delete old backups at %s: %s. Old backups will keep piling up and may fill the disk. "+
			"Delete them in Settings › Backups, or check that HOPS can write to its backups folder.", at, p.Reason)
	case database.ProblemRestoreFailed:
		// A report of what happened (the stage is set aside, not retried): dismissible.
		return notice{
			ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text: fmt.Sprintf("The restore you asked for couldn't be applied when HOPS restarted (%s): %s. HOPS is still running on "+
				"the data it had before the restore. You can try the restore again from Settings › Backups.", at, p.Reason),
			Level: "warning",
		}
	case database.ProblemCeilingDeleted:
		// Not a failure, so it can be dismissed; but it must be seen.
		return notice{
			ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text: fmt.Sprintf("%s (%s). To keep more, raise \"Never keep more than\" in Settings › Global settings › Backups.",
				p.Reason, at),
			Level: "warning",
		}
	case database.ProblemRestoreRecovered, database.ProblemNoticesUnreadable:
		// Reports of what happened: dismissible.
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:  fmt.Sprintf("%s (%s).", capitalize(p.Reason), at),
			Level: "warning",
		}
	case database.ProblemRestoreImages, database.ProblemAtticIndexRebuilt:
		// A report of what a restore found: dismissible.
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:  fmt.Sprintf("%s (%s).", p.Reason, at),
			Level: "warning",
		}
	case database.ProblemAtticBlocked:
		text = fmt.Sprintf("Deleted pictures kept for older backups couldn't be cleaned up (%s): %s. Nothing was deleted; HOPS tries again after "+
			"the next backup and once a day. Delete or replace the unreadable backup in Settings › Backups.", at, p.Reason)
	case database.ProblemAtticDeleteFailed:
		text = fmt.Sprintf("HOPS couldn't clean up deleted pictures (%s): %s. It tries again after the next backup and once a day; if this stays, "+
			"check that HOPS can use its data folder (About HOPS, the i in the top bar, shows where it is).", at, p.Reason)
	case database.ProblemAtticLarge:
		text = fmt.Sprintf("%s (%s).", capitalize(p.Reason), at)
	case database.ProblemJournalLeft, database.ProblemJournalMode, database.ProblemAppIcons:
		text = fmt.Sprintf("%s (%s).", capitalize(p.Reason), at)
	case database.ProblemDatabaseDamaged:
		// Red (Task 169): HOPS keeps running, so the admin can reach the restore.
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:   damagedNoticeText(p.Reason, at),
			Level:  "error",
			Sticky: true,
			Link:   backupsPageLink,
		}
	case database.ProblemDatabaseProblems:
		return notice{
			ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text: fmt.Sprintf("HOPS found %s in its saved data when it checked its database (%s). Settings › Backups › Check database lists them, "+
				"with where each one is. Nothing was changed. Backups are still made: a backup of slightly wrong data is better than none.", p.Reason, at),
			Level:  "warning",
			Sticky: true,
			Link:   backupsPageLink,
		}
	case database.ProblemDatabaseUnchecked:
		when := "when it started"
		after := ""
		switch p.Trigger {
		case database.CheckBeforeBackup:
			when = "before a backup"
			after = " HOPS made the backup anyway."
		case database.CheckByButton:
			when = "with Check database"
		case database.CheckAfterSave:
			when = "after a save"
		}
		text := fmt.Sprintf("HOPS couldn't check its database %s (%s): %s. So it doesn't know whether it is sound.%s "+
			"Until a check of the file runs cleanly, HOPS deletes no older backup (not after a backup, nor by the daily clean-up or Clean up now), in case one of them is the good copy. "+
			"It checks again before the next backup; to check now, click Check database in Settings › Backups.", when, at, p.Reason, after)
		if !p.FileUnchecked {
			// Only HOPS's own data (or the links) wasn't checked: the file was, so
			// backups and their clean-up go on as usual (re-review R1).
			text = fmt.Sprintf("HOPS couldn't check part of its saved data %s (%s): %s. The database file itself was checked and is sound, so backups "+
				"and their clean-up go on as usual. To check again, click Check database in Settings › Backups.", when, at, p.Reason)
		}
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:   text,
			Level:  "warning",
			Sticky: true,
			Link:   backupsPageLink,
		}
	case database.ProblemBackupSkippedCeiling:
		what := "HOPS didn't make a backup"
		switch p.Trigger {
		case "startup":
			what = "HOPS didn't make its start-up backup"
		case "pre-config-update":
			what = "HOPS didn't make a backup before a save (the save went ahead)"
		}
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:   fmt.Sprintf("%s (%s): %s", what, at, ceilingHeldWords(&database.CeilingHeldError{Max: p.Count, CountErr: countErrOf(p)})),
			Level:  "warning",
			Sticky: true,
			Link:   backupsPageLink,
		}
	case database.ProblemBackupSkippedBusy:
		text = fmt.Sprintf("HOPS didn't make a backup before a save (%s): %s, so the save went ahead without one. The next save makes one.", at, p.Reason)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()), Text: text, Level: "warning", Sticky: true, Link: backupsPageLink}
	case database.ProblemMarkUnwritten:
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()), Text: fmt.Sprintf("%s (%s).", p.Reason, at), Level: "warning", Link: backupsPageLink}
	case database.ProblemOverCeiling:
		text = fmt.Sprintf("%s (%s).", p.Reason, at)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()), Text: text, Level: "warning", Sticky: true, Link: backupsPageLink}
	case database.ProblemDamagedCopyKept:
		// A report of what was done: dismissible (the copy itself stays listed on the page).
		return notice{
			ID:    fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
			Text:  fmt.Sprintf("%s (%s)", p.Reason, at),
			Level: "warning",
			Link:  backupsPageLink,
		}
	case database.ProblemBackupRefused:
		text = fmt.Sprintf("%s wasn't made (%s), because HOPS's database is damaged (%s). HOPS kept every older backup. "+
			"Restore a recent one: Settings › Backups, pick one, click Restore.", backupRefusedWhat(p.Trigger), at, p.Reason)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()), Text: text, Level: "error", Sticky: true, Link: backupsPageLink}
	case database.ProblemNoticesUnsaved:
		text = fmt.Sprintf("%s (%s). Check that HOPS can write to its backups folder.", capitalize(p.Reason), at)
	default:
		text = fmt.Sprintf("A backup problem at %s: %s.", at, p.Reason)
	}
	return notice{
		ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, p.At.Unix()),
		Text:   text,
		Level:  "warning",
		Sticky: true,
	}
}

// backupNotices are the backup notices for this request: none unless it
// comes from a signed-in admin.
func (r *Router) backupNotices(signedIn bool) []notice {
	if r.backupManager == nil || !signedIn {
		return nil
	}
	var out []notice
	for _, p := range r.backupManager.Problems() {
		out = append(out, backupProblemNotice(p))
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
// notice (backups deleted for the ceiling, a restore that couldn't be
// applied), and its kind.
func dismissibleBackupNotice(id string) (string, bool) {
	for _, kind := range []string{database.ProblemCeilingDeleted, database.ProblemRestoreFailed,
		database.ProblemRestoreRecovered, database.ProblemNoticesUnreadable, database.ProblemRestoreImages,
		database.ProblemAtticIndexRebuilt, database.ProblemDamagedCopyKept, database.ProblemMarkUnwritten} {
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
