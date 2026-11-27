package api

import (
	"fmt"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// One backup number (Task 172): the one-time notice after the upgrade, and
// the notice when the saved number can't be read.

// noticeBackupCountMoved announces the move from 3.0/3.1's three backup
// settings to Number of backups kept. Dismissible; shown until dismissed.
const noticeBackupCountMoved = "one-backup-number-v1"

// firstCleanupWait is how long after the move the first automatic clean-up
// waits, so the notice saying what it will delete is seen before it runs.
const firstCleanupWait = 24 * time.Hour

// firstCleanupAfterMove is when the automatic clean-ups may delete again
// after the move (zero: no wait, on a new install).
func firstCleanupAfterMove(m settings.BackupCountMove) time.Time {
	if !m.Upgraded {
		return time.Time{}
	}
	return m.At.Add(firstCleanupWait)
}

// globalBackupsLink is Settings › Global settings › Backups, where the number is set.
var globalBackupsLink = &noticeLink{Href: "/settings/global#backups", Label: "Settings › Global settings › Backups"}

// backupCountMovedNotice is the one-time notice, or false on a new install.
// How many backups the first clean-up would delete is read now, from the
// backups and the number as they are, so it is never stale.
func (r *Router) backupCountMovedNotice() (notice, bool) {
	m := r.settings.BackupCountMove()
	if !m.Upgraded || r.backupManager == nil {
		return notice{}, false
	}
	n := r.backupManager.Retention().Count
	text := fmt.Sprintf("Backups: HOPS now keeps one number, Number of backups kept (%d), instead of the three backup settings it had: "+
		"it keeps every backup you pin, plus your newest %d others. Change it in Settings › Global settings › Backups.", n, n)
	if m.Unmapped {
		text += fmt.Sprintf(" HOPS couldn't read your old \"Never keep more than\", so it uses %d.", n)
	}
	out := notice{ID: noticeBackupCountMoved, Level: "warning", Link: globalBackupsLink,
		Links: []noticeLink{*globalBackupsLink, *backupsPageLink}}
	wait := r.backupManager.CleanupWait()
	plan, err := r.backupManager.PlanCleanup()
	switch {
	case err != nil:
		text += " HOPS couldn't count its backups just now, so it can't say whether the first clean-up will delete any; see Settings › Backups."
	case len(plan) > 0 && !wait.IsZero():
		at := hopstime.Words(wait)
		text += fmt.Sprintf(" With this number, the first clean-up will delete your %s; each backup HOPS makes before then adds one more. "+
			"HOPS waits until %s before it: to keep them, pin them in Settings › Backups, raise Number of backups kept, or download them there first.", oldestAutomatic(len(plan)), at)
		out = out.withMoment(wait, at)
	case len(plan) > 0:
		text += fmt.Sprintf(" The next clean-up will delete your %s; Settings › Backups › Clean up now shows which.", oldestAutomatic(len(plan)))
	}
	out.Text = text
	return out, true
}

// oldestAutomatic names how many of the oldest automatic backups go.
func oldestAutomatic(n int) string {
	if n == 1 {
		return "oldest automatic backup"
	}
	return fmt.Sprintf("%d oldest automatic backups", n)
}

// backupCountUnreadableNotice: the saved number couldn't be used, so HOPS
// uses the default (never silently, §5).
func (r *Router) backupCountUnreadableNotice() (notice, bool) {
	if !r.settings.BackupCountUnreadable() {
		return notice{}, false
	}
	return notice{
		ID: "backup-count-unreadable",
		Text: fmt.Sprintf("Couldn't read Number of backups kept, so HOPS uses %d. Set it again in Settings › Global settings › Backups.",
			database.DefaultKeptBackups),
		Level:  "warning",
		Sticky: true,
		Link:   globalBackupsLink,
	}, true
}
