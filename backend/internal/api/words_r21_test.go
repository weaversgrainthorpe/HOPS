package api

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r20, R20-1 (R29 4, R5, tenet 12): the two notices that point at the data folder say where About HOPS
// is the one way (the ⓘ in the top bar, or in its ☰ menu), as Settings › Backups does for the same problem, never
// "the i in the top bar". Each whole notice, as the page shows it (its moment filled as the browser's formatter fills it).
func TestDataFolderNoticesSayWhereAboutIs(t *testing.T) {
	at := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	const page = "7 Dec 2026, 16:00"
	shown := func(p database.BackupProblem) string {
		return strings.ReplaceAll(backupProblemNotice(oldManagerWire([]database.BackupProblem{p})[0]).Text, store.MomentMark, page)
	}

	attic := shown(database.BackupProblem{Kind: database.ProblemAtticDeleteFailed, At: at, Reason: "the disk is full"})
	t.Logf("NOTICE pictures HOPS couldn't clean up: %s", attic)
	if want := "HOPS couldn't clean up deleted pictures (7 Dec 2026, 16:00): the disk is full. It tries again after the next " +
		"backup and once a day; if this stays, check that HOPS can use its data folder (About HOPS, the ⓘ in the top bar, or in " +
		"its ☰ menu, shows where it is)."; attic != want {
		t.Errorf("pictures HOPS couldn't clean up:\n got %q\nwant %q", attic, want)
	}

	// The temporary files' notice, from the reason HOPS itself records when the start sweep fails.
	bm := database.NewBackupManager(filepath.Join(t.TempDir(), "hops.db"))
	bm.RecordTempFilesLeft(fmt.Errorf("remove leftover: %w", fs.ErrPermission))
	var temp *database.BackupProblem
	for _, p := range bm.Problems() {
		if p.Kind == database.ProblemTempFilesLeft {
			p := p
			temp = &p
		}
	}
	if temp == nil {
		t.Fatalf("no temporary-files problem recorded: %+v", bm.Problems())
	}
	temp.At = at
	left := shown(*temp)
	t.Logf("NOTICE temporary files HOPS couldn't remove: %s", left)
	if want := "HOPS couldn't remove the temporary files an interrupted backup, upload, download or restore left in its data folder " +
		"(HOPS isn't allowed to use a file in its data folder). They take room but change nothing; HOPS tries again when it next " +
		"starts. If this stays, check that HOPS can use its data folder; About HOPS (the ⓘ in the top bar, or in its ☰ menu) shows " +
		"where it is (7 Dec 2026, 16:00)."; left != want {
		t.Errorf("temporary files HOPS couldn't remove:\n got %q\nwant %q", left, want)
	}
}
