package store

import (
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Review 3.6c list r10, R10-3 (R5; owner O2 applied to its sibling): every instruction to download a row of Settings ›
// Backups names the icon-only button by its look, from one constant (database.DownloadButton), never "Download" alone.
func TestDownloadInstructionsNameTheDownArrowButton(t *testing.T) {
	for name, c := range map[string]struct{ text, want string }{
		"a failed restore's copy kept": {Shown(NewNotice{Kind: "restore-failed", Subject: causeDamaged, At: 1, Items: []NoticeItem{{Subject: "x", Kind: itemCopyKept}}}).Words,
			"with " + database.DownloadButton + " and " + database.DeleteButton},
		"a damaged copy kept": {Shown(NewNotice{Kind: "damaged-copy-kept", At: 1}).Words,
			"It is on Settings › Backups: to keep it, click " + database.DownloadButton + " on its row; once you no longer need it, click " + database.DeleteButton + " there"},
		"the backups list lost": {lostOutcome("backups"),
			"To use one again, click " + database.DownloadButton + " on its row, then add the file with Add a backup from a file"},
		"an archive changed": {archiveChanged,
			"it was changed or damaged after HOPS made it. On the HOPS that made it, click " + database.DownloadButton + " on the backup's row again"},
	} {
		if !strings.Contains(c.text, c.want) || regexp.MustCompile(`(its|with|click) Download\b|Download or delete|Download the backup`).MatchString(c.text) {
			t.Errorf("%s:\n got %q\nwant it to hold %q", name, c.text, c.want)
		}
	}
}
