package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Backup problems (the backups' facts, store.BackupService.Facts) reach the admin as
// sticky warning notices on GET /api/config: a failed backup, old backups
// that couldn't be deleted, or a restore that couldn't be applied. They are
// not dismissible; each goes when its condition clears (the next backup,
// rotation or restore that works). They name server paths and errors, so
// they are only sent to a signed-in admin (GET /api/config is public).

// noticeBackupPrefix starts the id of every backup notice.
const noticeBackupPrefix = "backup-"

// backupFailedWhat says which backup failed, and what that meant: words for
// every kind HOPS makes (Task 187), and plain words for any other. The one before a save is made before HOPS knows
// whether the save is accepted, so nothing here says that it was saved (the save's own answer does).
func backupFailedWhat(trigger string) string {
	switch trigger {
	case store.BackupStartup:
		return "The automatic backup taken when HOPS started failed"
	case store.BackupBeforeSave:
		return "The safety backup before a save failed"
	case store.BackupBeforeRestore:
		return "The safety backup before a restore failed, so nothing was restored"
	case store.BackupBeforeReset:
		return "The safety backup before a factory reset failed, so nothing was reset"
	case store.BackupByYou:
		return "The backup you asked for (Create backup) failed"
	case store.BackupFromFile:
		return "Adding a backup from a file failed"
	default:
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
	return fmt.Sprintf("HOPS's database is damaged. Restore a recent backup: on Settings › Backups, click "+dbcheck.RestoreButton+" on the row of one from before %s. "+
		untilRestored+" What the check found is on Settings › Database.", since)
}

// untilRestored is how HOPS goes on with a damaged database.
const untilRestored = "Until then HOPS keeps running, makes no new backups and deletes no old ones."

// damagedReadText is the same for the admin whose dashboards can't be read because of it. It names no time: the read may be what
// finds the damage, and the red notice on Settings › Backups has the time once a check has found it. The browser knows it by its
// first sentence (isDatabaseDamaged, lib/utils/errors.ts).
const damagedReadText = "HOPS's database is damaged. Restore a recent backup: on Settings › Backups, click " + dbcheck.RestoreButton +
	" on the row of the one you want. " + untilRestored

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
		"Restore a recent one: in the list below, click " + dbcheck.RestoreButton + " on the row of one made before the time the red notice at the top of the page gives."
}

// backupRefusedWhat names the backup that wasn't made.
func backupRefusedWhat(trigger string) string {
	switch trigger {
	case store.BackupStartup:
		return "The automatic backup HOPS takes when it starts"
	case store.BackupBeforeSave:
		return "The backup HOPS takes before each save"
	case store.BackupByYou:
		return "The backup you asked for"
	case store.BackupBeforeRestore:
		return "The safety backup before a restore"
	case store.BackupBeforeReset:
		return "The safety backup before a factory reset"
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
	case dbcheck.ProblemBackupFailed:
		// The reason already says what to do about the failure (S14: never said twice); the notice adds only what it
		// means, and where a backup is made by hand.
		text = fmt.Sprintf("%s at %s: %s. There is no fresh backup until one succeeds: Create backup, on Settings › Backups, "+
			"makes one.", backupFailedWhat(p.Trigger), at, p.Reason)
	case dbcheck.ProblemRotationFailed:
		text = fmt.Sprintf("HOPS couldn't delete old backups at %s: %s. Old backups will keep piling up and may fill the disk. "+
			"Delete them in Settings › Backups, or check that HOPS can write to its backups folder.", at, p.Reason)
	case dbcheck.ProblemTempFilesLeft:
		text = fmt.Sprintf("%s (%s).", capitalize(p.Reason), at)
	case dbcheck.ProblemDatabaseDamaged:
		// Red (Task 169): HOPS keeps running, so the admin can reach the restore.
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:   damagedNoticeText(at),
			Level:  "error",
			Sticky: true,
			Link:   backupsPageLink,
			Links:  []noticeLink{*backupsPageLink, *databasePageLink},
		}
	case dbcheck.ProblemDatabaseProblems:
		return notice{
			ID:     fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()),
			Text:   databaseProblemsText(p.Count, at),
			Level:  "warning",
			Sticky: true,
			Link:   databasePageLink,
		}
	case dbcheck.ProblemDatabaseUnchecked:
		when := "when it started"
		after := ""
		switch p.Trigger {
		case dbcheck.CheckBeforeBackup:
			when = "before a backup"
			after = " HOPS made the backup anyway, and marked it in Settings › Backups as made while it couldn't check."
		case dbcheck.CheckByButton:
			when = "with Check database"
		case dbcheck.CheckAfterSave:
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
	case dbcheck.ProblemBackupSkippedBusy:
		text = fmt.Sprintf("HOPS didn't make a backup before a save (%s): %s. The next save makes one.", at, p.Reason)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: text, Level: "warning", Sticky: true, Link: backupsPageLink}
	case dbcheck.ProblemBackupRefused:
		// What the check found is in HOPS's log, not here (review R26-3).
		text = fmt.Sprintf("%s wasn't made (%s), because HOPS's database is damaged. HOPS kept every older backup. "+
			"Restore a recent one: on Settings › Backups, click "+dbcheck.RestoreButton+" on the row of the one you want.", backupRefusedWhat(p.Trigger), at)
		return notice{ID: fmt.Sprintf("%s%s-%d", noticeBackupPrefix, p.Kind, problemAt(p).Unix()), Text: text, Level: "error", Sticky: true, Link: backupsPageLink}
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

// backupNotices are the backup notices for this request: none unless it
// comes from a signed-in admin.
func (r *Router) backupNotices(signedIn bool) []notice {
	if !signedIn {
		return nil
	}
	var out []notice
	var sweep *notice
	// The backups' own facts; the picture sweep's is worded for the banner (sweepFactNotice), not as the page's row.
	facts := r.backups.Facts()
	problems, unread := r.healthProblems(context.Background())
	if unread {
		out = append(out, healthUnreadNotice())
	}
	for _, p := range backupFactProblems(facts) {
		if p.Kind != ProblemPictureSweep {
			problems = append(problems, p)
		}
	}
	if n, ok := sweepFactNotice(facts); ok {
		sweep = &n
	}
	for _, p := range problems {
		out = append(out, backupProblemNotice(p))
	}
	if sweep != nil {
		out = append(out, *sweep)
	}
	// One backup number (Task 172): the saved number can't be read (sticky).
	if n, ok := r.backupCountUnreadableNotice(); ok {
		out = append(out, n)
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
// sentence for each system HOPS is built for, true on every install there,
// with nothing read from the machine (owner ruling, Task 162 Q1). The page's
// top-bar dot can't know the system, so it has the lines of all 3
// (backendStatus.ts, DATABASE_UNREADABLE).
var restartByHand = restartByHandOn(runtime.GOOS)

func restartByHandOn(goos string) string {
	how := "sudo systemctl restart hops"
	switch goos {
	case "windows":
		how = `open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes), and type Restart-Service HOPSServer`
	case "darwin":
		how = "open Terminal (press Cmd+Space, type terminal and press Return), and type sudo launchctl kickstart -k system/lan.hops.server; if it asks for a password, type your Mac's: nothing shows as you type it"
	}
	return "restart HOPS on the computer it runs on (if it was installed as a service: " + how + ")"
}

// writeSessionStoreError logs err and answers 503 with sessionStoreText.
func writeSessionStoreError(w http.ResponseWriter, err error) {
	slog.Error("couldn't check a sign-in: the database didn't answer", "component", "auth", "error", err)
	writeJSONError(w, sessionStoreText(), http.StatusServiceUnavailable)
}

// capitalize upper-cases the first letter of a sentence (ASCII).
func capitalize(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-32) + s[1:]
}
