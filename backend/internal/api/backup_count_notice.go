package api

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Number of backups kept (Task 172): the notice when the saved number can't be used. (The one-time notice of
// the move from 3.0/3.1's three backup settings went with the old settings table: the upgrade to the new
// storage turns the three into the one number and lists that number. It does not say how many of the oldest
// backups the first clean-up will delete, and nothing waits a day for the admin to read it: phase 3.6 brings
// both back.)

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
