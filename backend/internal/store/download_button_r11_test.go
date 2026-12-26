package store

import (
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Review 3.6c list r10, R10-3 (R5; owner O2 applied to its sibling): every instruction to download a row of Settings ›
// Backups names the icon-only button by its look, from one constant (dbcheck.DownloadButton), never "Download" alone.
func TestDownloadInstructionsNameTheDownArrowButton(t *testing.T) {
	for name, c := range map[string]struct{ text, want string }{
		"a failed restore's copy kept": {Shown(NewNotice{Kind: "restore-failed", Subject: causeDamaged, At: 1, Items: []NoticeItem{{Subject: "x", Kind: itemCopyKept}}}).Words,
			"with " + dbcheck.DownloadButton + " and " + dbcheck.DeleteButton},
		"a damaged copy kept": {Shown(NewNotice{Kind: "damaged-copy-kept", At: 1}).Words,
			"It is on Settings › Backups: to keep it, click " + dbcheck.DownloadButton + " on its row; once you no longer need it, click " + dbcheck.DeleteButton + " there"},
		"the backups list lost": {lostOutcome("backups"),
			"To use one again, click " + dbcheck.DownloadButton + " on its row, then add the file with Add a backup from a file"},
		"an archive changed": {archiveChanged,
			"on that HOPS's Settings › Backups, click " + dbcheck.DownloadButton + " on the backup's row"},
	} {
		if !strings.Contains(c.text, c.want) || regexp.MustCompile(`(its|with|click) Download\b|Download or delete|Download the backup`).MatchString(c.text) {
			t.Errorf("%s:\n got %q\nwant it to hold %q", name, c.text, c.want)
		}
	}
}

// Task 6.1, R5-14: HOPS never checks for a new release by itself, so a check lost in a restore says how to check again.
func TestALostVersionCheckSaysHowToCheckAgain(t *testing.T) {
	w := Shown(NewNotice{Kind: "restore-facts-lost", Subject: "version-check", At: 1}).Words
	const want = "so HOPS has no record of it now. To check again, open About HOPS (ⓘ in the top bar) and click Check now."
	if !strings.Contains(w, want) || strings.Contains(w, "next check") {
		t.Errorf("got %q\nwant it to hold %q", w, want)
	}
}
