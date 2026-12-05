package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.6c: the picture sweep's facts (Swept.Failed, NotRemoved) are a notice too, worded as Settings › Backups
// words them, with the link to where the files are listed with Delete; sticky (it goes when a sweep works).
func TestThePictureSweepsFactsAreANotice(t *testing.T) {
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC).UnixMilli()
	for _, c := range []struct {
		fact store.SweepFact
		want string
	}{
		{store.SweepFact{At: at, NotRemoved: []store.NotRemoved{{File: "a.png", Why: "HOPS isn't allowed to change its pictures folder"},
			{File: "b.png", Why: "HOPS isn't allowed to change its pictures folder"}}}, "2 picture files HOPS no longer needs couldn't be deleted ("},
		{store.SweepFact{At: at, Failed: "x"}, "HOPS couldn't clear out the picture files it no longer needs ("},
	} {
		var sweep *database.BackupProblem
		for _, p := range backupFactProblems(store.BackupFacts{Sweep: &c.fact}) {
			if p.Kind == ProblemPictureSweep {
				sweep = &p
			}
		}
		if sweep == nil {
			t.Fatal("no sweep problem")
		}
		n := backupProblemNotice(*sweep)
		if !strings.HasPrefix(n.Text, c.want) || !n.Sticky || n.Level != "warning" || n.Link != backupsPageLink {
			t.Fatalf("%+v", n)
		}
	}
}

// Only the old manager's facts about what the old code still runs reach the tables path: its health (until 3.6d)
// and its own file's start-up facts; never its reports about its copy (a restore, its notices file).
func TestOnlyTheOldManagersStillFactsReachTheTablesPath(t *testing.T) {
	got := oldManagerStill([]database.BackupProblem{{Kind: database.ProblemRestoreFailed}, {Kind: database.ProblemDatabaseDamaged},
		{Kind: database.ProblemNoticesUnreadable}, {Kind: database.ProblemTempFilesLeft}, {Kind: database.ProblemVersionNote}})
	if len(got) != 2 || got[0].Kind != database.ProblemDatabaseDamaged || got[1].Kind != database.ProblemTempFilesLeft {
		t.Fatalf("%+v", got)
	}
}
