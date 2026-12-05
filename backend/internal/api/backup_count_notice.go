package api

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Number of backups kept (Task 172): the notice when the saved number can't be used. (The move from 3.0/3.1's
// three backup settings is a line of the upgrade's list (store.ChangeBackupNumber); the first automatic clean-up
// after it waits a day (store.FirstCleanupWaitUntil), and while it waits the list says until when and how many of
// the oldest backups it will delete (firstCleanupLines; phase 3.6c).)

// globalBackupsLink is Settings › Global settings › Backups, where the number is set.
var globalBackupsLink = &noticeLink{Href: "/settings/global#backups", Label: "Settings › Global settings › Backups"}

// backupCountUnreadableNotice: the saved number couldn't be used, so HOPS
// uses the default (never silently, §5).
func (r *Router) backupCountUnreadableNotice() (notice, bool) {
	if !settingUnusable(r.settings, settings.KeyBackupCount) {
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
