package store

import (
	"strings"
	"testing"
	"time"
)

// Review 3.6c list r18, R18-1 (R29 7, R5, tenet 12): the store's requests for a report say where, in the one wording.
func TestStoreReportsSayWhere(t *testing.T) {
	const where = "About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue"
	_, todo := restoreCauseWords(RestoreStepConvert)
	for _, c := range []struct{ what, got, want string }{
		{"a scan holding a value HOPS doesn't know", scanBadValue, "it holds a value HOPS doesn't know. This is a fault in HOPS: restart HOPS from Settings › Global settings, and if it keeps happening, please report it in " + where + ", with what Settings › Logs shows (until HOPS next restarts)"},
		{"a restore's conversion failed (the notice)", todo, "Choose another backup on Settings › Backups, and please report this one in " + where + ", with what Settings › Logs shows (until HOPS next restarts)"},
		{"a restore's conversion failed", restoreConvertFailed, "the backup is from an older HOPS, and HOPS couldn't convert it to the form it uses now, so nothing was restored. Choose another backup on Settings › Backups, and please report this one in " + where + ", with what Settings › Logs shows (until HOPS next restarts)"},
		{"a value HOPS has no rule for", couldntCheckWords("address"), "HOPS couldn't check its address; please report this in " + where + ", with what Settings › Logs shows (until HOPS next restarts)"},
	} {
		t.Logf("REPORT (%s): %s", c.what, c.got)
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.what, c.got, c.want)
		}
	}
}

// Review 3.6c list r19, R19-2 (R29 7, tenet 12): the whole notice for a restore HOPS couldn't convert at its start gives
// the other way out (choose another backup) before asking for a report, with or without the backup's time.
func TestRestoreThatCantConvertNoticeWhole(t *testing.T) {
	const where = "About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue"
	const rest = "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now. HOPS is still running on " +
		"the data it had before. Choose another backup on Settings › Backups, and please report this one in " +
		where + ", with what Settings › Logs shows (until HOPS next restarts). The backup's unpacked copy is kept in the list on Settings › Backups as \"Restore that failed\", with the down-arrow button (Download) and the bin button (Delete)."
	at := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC).Unix()
	made := time.Date(2025, 11, 30, 6, 0, 0, 0, time.UTC).Unix()
	kept := []NoticeItem{{Subject: "x", Kind: itemCopyKept}}
	for _, c := range []struct {
		what string
		n    NewNotice
		want string
	}{
		{"with the backup's time", NewNotice{Kind: "restore-failed", Subject: RestoreStepConvert, At: at, AboutAt: made, Items: kept},
			"Couldn't restore the backup from 30 Nov 2025, 06:00:00 when HOPS restarted (7 Dec 2026, 16:00): " + rest},
		{"with no backup time", NewNotice{Kind: "restore-failed", Subject: RestoreStepConvert, At: at, Items: kept},
			"Couldn't restore a backup when HOPS restarted (7 Dec 2026, 16:00): " + rest},
	} {
		// As the page shows it: the moment marks filled as the browser's formatter fills them (pageLine's way).
		got := strings.ReplaceAll(strings.ReplaceAll(sentenceOf(Shown(c.n).Words), BackupMomentMark, "30 Nov 2025, 06:00:00"),
			MomentMark, "7 Dec 2026, 16:00")
		t.Logf("REPORT (admin notice, a restore HOPS couldn't convert, %s): %s", c.what, got)
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.what, got, c.want)
		}
	}
}
