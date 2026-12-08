package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.6c: the picture sweep's facts (Swept.Failed, NotRemoved) are a notice too, with the link to where the files
// are listed with Delete; sticky (it goes when a sweep works). The banner shows on every page, so it never says
// "below", and it says what to do (review S6, B10); a sweep that couldn't run says its lead once, and its raw cause is
// in HOPS's log, never sent (S7; fix round 25, the store's TestASweepThatCouldntRunIsLoggedOnce).
func TestThePictureSweepsFactsAreANotice(t *testing.T) {
	when := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	at := when.UnixMilli()
	words := store.MomentMark // where the page puts the moment (review R1, round 3)
	why := "HOPS isn't allowed to change its pictures folder"
	files := func(n int) []store.NotRemoved {
		out := make([]store.NotRemoved, n)
		for i := range out {
			out[i] = store.NotRemoved{File: fmt.Sprintf("%d.png", i), Why: why}
		}
		return out
	}
	for _, c := range []struct {
		fact store.SweepFact
		want string
	}{
		{store.SweepFact{At: at, NotRemoved: files(1)}, "A picture file HOPS no longer needs couldn't be deleted (" + words + "): " + why +
			". Once that is put right, delete it on Settings › Backups: click Delete leftover pictures."},
		{store.SweepFact{At: at, NotRemoved: files(1234)}, "1,234 picture files HOPS no longer needs couldn't be deleted (" + words + "): " +
			why + ". Once that is put right, delete them on Settings › Backups: click Delete leftover pictures."},
		{store.SweepFact{At: at, Failed: "couldn't read the pictures table"},
			"HOPS couldn't clear out the picture files it no longer needs (" + words + "): it couldn't read or change its list " +
				"of pictures. It tries again at the next clean-up, and at the latest within a day."},
	} {
		n, ok := sweepFactNotice(store.BackupFacts{Sweep: &c.fact})
		if !ok || n.Text != c.want || !n.Sticky || n.Level != "warning" || n.Link != backupsPageLink ||
			n.At != hopstime.Stamp(when) || n.AtText != words {
			t.Fatalf("got %+v\nwant %q", n, c.want)
		}
		// Settings › Backups words its own row, above the list it points at, never with the raw cause.
		for _, p := range backupFactProblems(store.BackupFacts{Sweep: &c.fact}) {
			if p.Kind == ProblemPictureSweep && c.fact.Failed != "" &&
				(strings.Contains(p.Reason, "pictures table") || strings.Contains(p.Reason, "HOPS couldn't read")) {
				t.Fatalf("the page's row: %+v", p)
			}
		}
	}
	if _, ok := sweepFactNotice(store.BackupFacts{}); ok {
		t.Fatal("a notice with no sweep fact")
	}
}

// A stored notice says when it was raised, in its words and as its moment, so a months-old one never reads as new;
// a restore that failed also names the backup's own made-at, sent as its own moment (review S4, B1).
func TestAStoredNoticeSaysWhenItWasRaised(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
	raised := time.Date(2026, 12, 5, 9, 0, 1, 0, time.UTC)
	made := time.Date(2026, 12, 4, 8, 0, 2, 0, time.UTC)
	ctx := context.Background()
	for _, n := range []store.NewNotice{
		{Kind: "restore-failed", Subject: "older-hops", At: raised.UnixMilli(), AboutAt: made.UnixMilli(), Detail: "x"},
		{Kind: "restore-recovered", Subject: "applied", At: raised.UnixMilli()},
	} {
		if err := store.RaiseNotice(ctx, storeDB, n); err != nil {
			t.Fatal(err)
		}
	}
	var failed, recovered *notice
	ns := r.tablesNoticeList(time.Now())
	for i, n := range ns {
		switch {
		case strings.HasPrefix(n.Text, "Couldn't restore "):
			failed = &ns[i]
		case strings.HasPrefix(n.Text, "A restore was interrupted"):
			recovered = &ns[i]
		}
	}
	if failed == nil || recovered == nil {
		t.Fatalf("%+v", ns)
	}
	// The words mark where each moment goes; the page puts it there (HOPS writes no time itself: review R1, round 3).
	for _, n := range []*notice{failed, recovered} {
		if n.At != hopstime.Stamp(raised) || n.AtText != store.MomentMark || !strings.Contains(n.Text, "("+n.AtText+")") {
			t.Fatalf("the moment it was raised: %+v", n)
		}
	}
	if failed.BackupAt != hopstime.Stamp(made) || failed.BackupAtText != store.BackupMomentMark ||
		!strings.HasPrefix(failed.Text, "Couldn't restore the backup from "+failed.BackupAtText+" when HOPS restarted ("+failed.AtText+"): ") {
		t.Fatalf("the backup's moment: %+v", failed)
	}
	if recovered.BackupAt != "" {
		t.Fatalf("a moment the words don't name: %+v", recovered)
	}
}

// Two notices of one kind that couldn't be saved are each shown, under ids of their own (review S8), saying they
// couldn't be saved (S13 b), with their moment.
func TestNoticesThatCouldntBeSavedAreEachShown(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `CREATE TRIGGER no_notices BEFORE INSERT ON notices BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	now := hopstime.NowMillis()
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: "old-copy-restore", Subject: "form-unread", At: now},
		{Kind: "old-copy-restore", Subject: "old-data-not-kept", At: now}}})
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	ids := map[string]bool{}
	for _, raw := range body["notices"].([]any) {
		n := raw.(map[string]any)
		if text := fmt.Sprint(n["text"]); strings.Contains(text, "HOPS couldn't save this notice") {
			if n["sticky"] != true || n["at"] == nil || !strings.Contains(text, fmt.Sprint(n["atText"])) {
				t.Fatalf("%v", n)
			}
			ids[fmt.Sprint(n["id"])] = true
		}
	}
	if len(ids) != 2 {
		t.Fatalf("%d ids: %v", len(ids), body["notices"])
	}
}

// Review 3.6c list r3, P1: start-up's notices are handed to the router before HOPS opens its listener (so a listener
// that can't open, which ends the start, never loses them); the start-page notice, which needs the address HOPS
// listens on, is raised later (RaiseStartNotices) and shown beside them. When the store refuses both, each is shown
// for the run under an id of its own.
func TestAStartNoticeRaisedAfterTheOutcomeIsShownBesideIt(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	now := hopstime.NowMillis()
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: "upgrade-not-recorded", Detail: "disk I/O error", At: now}}})
	r.RaiseStartNotices([]store.NewNotice{{Kind: store.StartPagePortKind, Subject: "8080 all 9000 all", Detail: "why", At: now}})
	if c := countRows(t, storeDB, `SELECT count(*) FROM notices WHERE kind IN ('upgrade-not-recorded', 'start-page-port')`); c != 2 {
		t.Fatalf("%d of the two start-up notices stored", c)
	}
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	noticeWithText(t, body, "and it is in use, but it couldn't note what went wrong")
	noticeWithText(t, body, `"HOPS is updating" page answered on port 8080`)

	r2, h2, storeDB2 := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB2, `CREATE TRIGGER no_notices BEFORE INSERT ON notices BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	r2.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: store.StartPagePortKind, Subject: "8080 all 9000 all", At: now}}})
	r2.RaiseStartNotices([]store.NewNotice{{Kind: store.StartPagePortKind, Subject: "8080 all 9000 all", At: now}})
	_, body, _ = getJSON(t, h2, "/api/config?dashboard=", loginTestUser(t, h2))
	ids := map[string]bool{}
	for _, raw := range body["notices"].([]any) {
		n := raw.(map[string]any)
		if strings.Contains(fmt.Sprint(n["text"]), "HOPS couldn't save this notice") {
			ids[fmt.Sprint(n["id"])] = true
		}
	}
	if len(ids) != 2 {
		t.Fatalf("%d ids for two unsaved notices: %v", len(ids), body["notices"])
	}
}

// Review R2 (round 3; S14): damage found in the restored database that couldn't even be recorded is shown for the
// run as what it is, a failure: red and sticky, like the stored one, never an ordinary warning.
func TestAnUnsavedRestoredDamagedNoticeIsAFailure(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `CREATE TRIGGER no_notices BEFORE INSERT ON notices BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: "restored-damaged", Subject: "unrecorded",
		At: hopstime.NowMillis(), Detail: "NULL value in t.a"}, {Kind: "restore-recovered", Subject: "applied", At: hopstime.NowMillis()}}})
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", loginTestUser(t, h))
	var damaged, other map[string]any
	for _, raw := range body["notices"].([]any) {
		n := raw.(map[string]any)
		switch text := fmt.Sprint(n["text"]); {
		case strings.HasPrefix(text, "HOPS found damage in the restored database"):
			damaged = n
		case strings.HasPrefix(text, "A restore was interrupted"):
			other = n
		}
	}
	if damaged == nil || damaged["level"] != "error" || damaged["sticky"] != true ||
		!strings.Contains(fmt.Sprint(damaged["text"]), "HOPS couldn't save this notice") {
		t.Fatalf("the unsaved damage: %v", damaged)
	}
	if other == nil || other["level"] != "warning" || other["sticky"] != true {
		t.Fatalf("another unsaved notice: %v", other)
	}
}

// The old code's passes over its own icons folder and backgrounds list don't run, and say nothing, while the new
// tables hold the data (review S10): the upgrade removed those files; the pictures are the store's.
func TestTheOldPicturePassesSayNothingOnTheTablesPath(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	// An icons "folder" HOPS can't look in, and a backgrounds list with a category of yours named like the built-in.
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "icons"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	bg := `{"categories":[{"id":"mine","name":"Uploads","icon":""}],"images":[]}`
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "backgrounds.json"), []byte(bg), 0o600); err != nil {
		t.Fatal(err)
	}
	r.sweepIconLeftovers()
	r.adoptOrphanIcons()
	for _, n := range r.tablesNoticeList(time.Now()) {
		if strings.HasPrefix(n.ID, "icon-") || n.ID == noticeBgUploadsTaken || n.ID == noticeBgRename {
			t.Fatalf("an old pass's notice on the tables path: %+v", n)
		}
	}
}

// When HOPS can't read whether an upgrade's one-day wait applies, it waits a day to be safe and says so: a sticky
// notice whose cause is in HOPS's log, and Settings › Backups says it too, never the upgrade's words (review S5,
// B14); the upgrade's list doesn't claim the wait either.
func TestAnUnreadableCleanupWaitIsSaid(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	mustExecT(t, storeDB, `ALTER TABLE once_done RENAME TO once_gone`)
	r.startBackups()
	now := time.Now()
	ns := r.tablesNoticeList(now)
	var wait *notice
	for i, n := range ns {
		if strings.Contains(n.Text, "first automatic clean-up of your backups waits until") {
			t.Fatalf("the upgrade's list claims the wait: %+v", n)
		}
		for _, l := range n.Lines {
			if strings.Contains(l.Text, "first automatic clean-up of your backups waits until") {
				t.Fatalf("the upgrade's list claims the wait: %+v", l)
			}
		}
		if n.ID == "backup-cleanup-wait-unread" {
			wait = &ns[i]
		}
	}
	if wait == nil || !wait.Sticky || wait.Level != "warning" || wait.AtText == "" ||
		wait.Text != "HOPS couldn't read whether an upgrade's one-day wait before the first automatic clean-up of your backups "+
			"applies, so its automatic clean-ups wait until "+wait.AtText+" to be safe. Settings › Logs has the technical reason, until HOPS next restarts." {
		t.Fatalf("%+v", wait)
	}
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/backups", session)
	ret, _ := body["retention"].(map[string]any)
	if ret["cleanupWaitUnread"] != true || ret["cleanupWaitUntil"] == nil {
		t.Fatalf("%v", body["retention"])
	}
}

// A restored-damaged notice is a failure (red) and can't be dismissed while the damage lasts, or while HOPS couldn't
// record it; once the database's health says it is sound again it can be (review S14).
func TestARestoredDamagedNoticeIsAFailureWhileTheDamageLasts(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	if err := store.RaiseNotice(ctx, storeDB, store.NewNotice{Kind: "restored-damaged", At: hopstime.NowMillis(), Detail: "page 7"}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordDatabaseDamage(ctx, storeDB, hopstime.NowMillis(), "full-check", "page 7"); err != nil {
		t.Fatal(err)
	}
	damaged := func() notice {
		for _, n := range r.tablesNoticeList(time.Now()) {
			if strings.HasPrefix(n.Text, "HOPS found damage in the restored database") {
				return n
			}
		}
		t.Fatal("no restored-damaged notice")
		return notice{}
	}
	if n := damaged(); n.Level != "error" || !n.Sticky {
		t.Fatalf("while damaged: %+v", n)
	}
	if err := store.ClearDatabaseDamage(ctx, storeDB); err != nil {
		t.Fatal(err)
	}
	if n := damaged(); n.Level != "error" || n.Sticky {
		t.Fatalf("once sound: %+v", n)
	}
	if err := store.RaiseNotice(ctx, storeDB, store.NewNotice{Kind: "restored-damaged", Subject: "unrecorded", At: hopstime.NowMillis()}); err != nil {
		t.Fatal(err)
	}
	for _, n := range r.tablesNoticeList(time.Now()) {
		if strings.Contains(n.Text, "couldn't record it") && !n.Sticky {
			t.Fatalf("damage HOPS couldn't record: %+v", n)
		}
	}
}

// The notice that a restore's journal was left is worked out from the file each time: once the retry before the next
// restore removes it, the notice goes without a restart (review S17 c).
func TestTheJournalLeftNoticeGoesWithTheFile(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{RestoreJournalLeft: "permission denied"})
	journal := database.RestoreJournalPath(store.LiveDBPath(r.config.DataDir))
	has := func() bool {
		for _, n := range r.tablesNoticeList(time.Now()) {
			if n.ID == "restore-journal-left" {
				return true
			}
		}
		return false
	}
	if err := os.WriteFile(journal, []byte(`{"state":"applied"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Fatal("the journal is there: no notice")
	}
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("the journal has gone: the notice stays")
	}
}

// The upgrade's notice counts the lines its list shows, the worked-out one included (review B15): here the upgrade
// moved the backup settings to one number, so the list says when the first clean-up runs.
// lookAtLead is how a report's lead ends for k lines to look at (round 29: store.ReportWords).
func lookAtLead(k int) string {
	switch k {
	case 0:
		return ": nothing for you to do."
	case 1:
		return ": 1 thing to look at."
	}
	return fmt.Sprintf(": %d things to look at.", k)
}

func TestTheUpgradeNoticeCountsEveryLineItShows(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
	if _, err := store.MarkDoneOnce(context.Background(), storeDB, "first-cleanup-wait", hopstime.NowMillis()); err != nil {
		t.Fatal(err)
	}
	r.startBackups()
	for _, n := range r.tablesNoticeList(time.Now()) {
		if n.Report {
			if last := n.Lines[len(n.Lines)-1]; !strings.HasPrefix(last.Text, "Backups: the first automatic clean-up of your backups waits until") {
				t.Fatalf("no worked-out line: %+v", n.Lines)
			}
			// Round 29: the report's lead counts the lines to look at, the worked-out one among them when it is.
			look := 0
			for _, l := range n.Lines {
				if l.Group == store.LineGroupLookAt {
					look++
				}
			}
			if want := lookAtLead(look); !strings.Contains(n.Text, want) {
				t.Fatalf("%q doesn't say %q", n.Text, want)
			}
			return
		}
	}
	t.Fatal("no upgrade notice")
}

// Review L4: when the worked-out first clean-up line asks something of the reader (it will delete backups, or HOPS
// couldn't work out how many), it sits right after the stored lines to look at, before the lines that need nothing,
// and the lead counts it among them (K + 1).
func TestTheFirstCleanUpLineJoinsTheLinesToLookAt(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keep      int  // the backup number: 3 of the 5 automatic backups deletes some, 10 deletes none
		planFails bool // HOPS can't work out what the clean-up would delete
		lookAt    bool
		says      string
	}{
		{"deletes some", 3, false, true, "As things are now it deletes 2 backups, the oldest ones not pinned"},
		{"plan fails", 3, true, true, "HOPS couldn't work out how many it will delete"},
		{"deletes none", 10, false, false, "As things are now it deletes none. Nothing to do"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
			ctx := context.Background()
			if _, err := store.MarkDoneOnce(ctx, storeDB, "first-cleanup-wait", hopstime.NowMillis()); err != nil {
				t.Fatal(err)
			}
			now := hopstime.NowMillis()
			for i := range 5 {
				if _, err := store.RecordBackup(ctx, storeDB, store.NewBackup{FileName: fmt.Sprintf("hops-backup-l4-%02d.db.gz", i),
					MadeAt: now - int64(i+1)*60_000, Reason: "startup", Bytes: 1, ContentSHA256: strings.Repeat("a", 64)}, nil); err != nil {
					t.Fatal(err)
				}
			}
			r.startBackups()
			r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: tc.keep} })
			if tc.planFails {
				mustExecT(t, storeDB, `ALTER TABLE backups RENAME TO backups_gone`)
			}
			stored, err := store.ListNotices(ctx, storeDB)
			if err != nil {
				t.Fatal(err)
			}
			var k, n int
			for _, s := range stored {
				if s.Kind == store.UpgradeNoticeKind {
					k, n = s.LookAt, len(s.Items)
				}
			}
			if k == 0 || n-k == 0 {
				t.Fatalf("the fixture's list needs lines of both kinds: %d to look at of %d", k, n)
			}
			for _, w := range r.tablesNoticeList(time.Now()) {
				if !w.Report {
					continue
				}
				if len(w.Lines) != n+1 {
					t.Fatalf("%d lines, want %d", len(w.Lines), n+1)
				}
				at := -1
				for i, l := range w.Lines {
					if strings.HasPrefix(l.Text, "Backups: the first automatic clean-up of your backups waits until") {
						at = i
					}
				}
				// With the lines to look at, right after them, when it asks something; else the last line.
				wantAt, wantK, group := k, k+1, store.LineGroupLookAt
				if !tc.lookAt {
					wantAt, wantK, group = n, k, store.LineGroupNothingToDo
				}
				if at != wantAt {
					t.Fatalf("the first clean-up line is line %d, want %d (%d lines to look at): %+v", at, wantAt, k, w.Lines)
				}
				if !strings.Contains(w.Lines[at].Text, tc.says) || w.Lines[at].Group != group {
					t.Fatalf("%q (group %q) doesn't say %q in group %q", w.Lines[at].Text, w.Lines[at].Group, tc.says, group)
				}
				if lead := lookAtLead(wantK); !strings.Contains(w.Text, lead) {
					t.Fatalf("%q doesn't say %q", w.Text, lead)
				}
				// The list as the reader sees it (steps-3.6c.md "Every line, as the reader sees it").
				t.Logf("LINE first clean-up (%s) [%s]: %s", tc.name, group, w.Lines[at].Text)
				t.Logf("LEAD (%s): %s", tc.name, w.Text)
				return
			}
			t.Fatal("no upgrade notice")
		})
	}
}

// Owner, 2026-12-06 ("ok to both"): inside Show the list, the lines to look at sit under "You may want to look at" and
// the rest under "Nothing to do": each line of the upgrade's list says which group it is in (the worked-out first
// clean-up line too); a line about one backup carries that backup's time for the page to put at its mark (review L16).
func TestTheUpgradesLinesSayTheirGroup(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	if _, err := store.MarkDoneOnce(ctx, storeDB, "first-cleanup-wait", hopstime.NowMillis()); err != nil {
		t.Fatal(err)
	}
	r.startBackups()
	stored, err := store.ListNotices(ctx, storeDB)
	if err != nil {
		t.Fatal(err)
	}
	k := -1
	for _, s := range stored {
		if s.Kind == store.UpgradeNoticeKind {
			k = s.LookAt
		}
	}
	for _, w := range r.tablesNoticeList(time.Now()) {
		if !w.Report {
			if strings.HasPrefix(w.ID, "stored-") {
				for _, l := range w.Lines {
					if l.Group != "" {
						t.Fatalf("a list that isn't a report has groups: %+v", w)
					}
				}
			}
			continue
		}
		backupLine := false
		for i, l := range w.Lines {
			want := store.LineGroupNothingToDo
			if i < k {
				want = store.LineGroupLookAt
			}
			if l.Group != want {
				t.Fatalf("line %d (%q) is in %q, want %q (%d to look at)", i, l.Text, l.Group, want, k)
			}
			if strings.Contains(l.Text, store.BackupMomentMark) {
				backupLine = true
				if l.BackupAt == "" || l.BackupAtText != store.BackupMomentMark {
					t.Fatalf("a backup's line without its time: %+v", l)
				}
			}
		}
		if !backupLine {
			t.Fatalf("the fixture's list has no line about one backup: %+v", w.Lines)
		}
		return
	}
	t.Fatal("no upgrade notice")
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

// Review R5 (round 3): the first clean-up line counts the backups it would delete in the one number style.
func TestTheFirstCleanUpLineCountsInTheOneNumberStyle(t *testing.T) {
	for n, want := range map[int]string{0: ". As things are now it deletes none",
		1:    ". As things are now it deletes 1 backup, the oldest one not pinned",
		1234: ". As things are now it deletes 1,234 backups, the oldest ones not pinned"} {
		if got := firstCleanupDeletes(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
