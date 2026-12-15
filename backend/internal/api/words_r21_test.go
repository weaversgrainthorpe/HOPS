package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r20, R20-1 (R29 4, R5, tenet 12): the two notices that point at the data folder say where About HOPS
// is the one way (the ⓘ in the top bar, or in its ☰ menu), as Settings › Backups does for the same problem, never
// "the i in the top bar". (The temporary files' notice on the tables: TestBackupsTablesTempFilesLeftAreSaidOnThePageAndAsANotice.) Each whole notice, as the page shows it (its moment filled as the browser's formatter fills it).
func TestDataFolderNoticesSayWhereAboutIs(t *testing.T) {
	at := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	const page = "7 Dec 2026, 16:00"
	shown := func(p store.BackupProblem) string {
		return strings.ReplaceAll(backupProblemNotice(p).Text, store.MomentMark, page)
	}

	attic := shown(store.BackupProblem{Kind: database.ProblemAtticDeleteFailed, At: hopstime.Stamp(at), Reason: "the disk is full"})
	t.Logf("NOTICE pictures HOPS couldn't clean up: %s", attic)
	if want := "HOPS couldn't clean up deleted pictures (7 Dec 2026, 16:00): the disk is full. It tries again after the next " +
		"backup and once a day; if this stays, check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, " +
		"shows where)."; attic != want {
		t.Errorf("pictures HOPS couldn't clean up:\n got %q\nwant %q", attic, want)
	}
}
