package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Notices are facts (kind + values), never sentences; the words come from code when shown (design
// §2.9; owner item 5: "Store the fact, word it when shown"). Kinds are checked by HOPS's code, and an
// unknown kind is kept and shown, never dropped (decision 12).

func TestRaisingANoticeAgainUpdatesItsOneRow(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	for i, subject := range []string{"hops-backup-a.db.gz", "hops-backup-a.db.gz", ""} {
		if err := RaiseNotice(ctx, db, NewNotice{Kind: "restore-failed", Subject: subject, At: int64(10 + i),
			Detail: "step " + string(rune('a'+i))}); err != nil {
			t.Fatal(err)
		}
	}
	// No subject twice: still one row (SQLite's UNIQUE lets two empty subjects in; the code doesn't).
	if err := RaiseNotice(ctx, db, NewNotice{Kind: "restore-failed", At: 20}); err != nil {
		t.Fatal(err)
	}
	list, err := ListNotices(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("%d notices: %+v", len(list), list)
	}
	byS := map[string]ShownNotice{}
	for _, n := range list {
		byS[n.Subject] = n
	}
	a := byS["hops-backup-a.db.gz"]
	if a.Count != 2 || a.RaisedAt != 11 {
		t.Errorf("raised twice: %+v", a)
	}
	// The technical side is never shown (fix round 25), and for this kind never stored either: it is logged where it is
	// raised (review R24-7; rotation_logged_r26_test.go has the kinds that keep it).
	var kept sql.NullString
	if err := db.QueryRow(`SELECT detail FROM notices WHERE subject = 'hops-backup-a.db.gz'`).Scan(&kept); err != nil || kept.Valid {
		t.Errorf("kept detail %q %v", kept.String, err)
	}
	if e := byS[""]; e.Count != 2 || e.RaisedAt != 20 {
		t.Errorf("no subject, raised twice: %+v", e)
	}
	if n := count(t, db, `SELECT count(*) FROM notices`); n != 2 {
		t.Fatalf("%d rows", n)
	}
}

func TestANoticesListIsKeptInOrderAndReplacedWhenRaisedAgain(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	raise := func(items ...NoticeItem) {
		t.Helper()
		if err := RaiseNotice(ctx, db, NewNotice{Kind: "pictures-missing", Subject: "restore", At: 5, Items: items}); err != nil {
			t.Fatal(err)
		}
	}
	raise(NoticeItem{Subject: "a.png", Kind: ItemIconMissing}, NoticeItem{Subject: "b.png", Kind: ItemIconUnchecked, Detail: "404"})
	raise(NoticeItem{Subject: "Router", Kind: ItemIconMissing})
	list, err := ListNotices(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || len(list[0].Items) != 1 || list[0].Items[0].Subject != "Router" {
		t.Fatalf("%+v", list)
	}
}

func TestOnlyAKindHOPSKnowsIsRaised(t *testing.T) {
	db := created(t)
	err := RaiseNotice(context.Background(), db, NewNotice{Kind: "made-up", At: 1})
	if err == nil {
		t.Fatal("a kind HOPS's code doesn't name was stored")
	}
	if n := count(t, db, `SELECT count(*) FROM notices`); n != 0 {
		t.Fatalf("%d rows", n)
	}
}

func TestAnUnknownKindIsKeptAndShownNeverDropped(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	// As a newer HOPS would have written it.
	mustExec(t, db, `INSERT INTO notices (id, kind, subject, raised_at, count, detail) VALUES (7, 'from-the-future', 'x', 3, 1, 'raw words')`)
	mustExec(t, db, `INSERT INTO notice_items (notice_id, position, subject, kind) VALUES (7, 0, 'item', 'whatever')`)
	list, err := ListNotices(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("dropped: %+v", list)
	}
	n := list[0]
	if n.Known || !strings.Contains(n.Words, "a notice this HOPS doesn't recognise") || strings.Contains(n.Words, "raw words") ||
		len(n.Items) != 1 || n.Kind != "from-the-future" {
		t.Fatalf("%+v", n)
	}
	if err := DismissNotice(ctx, db, 7); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM notice_items`); n != 0 {
		t.Fatalf("a dismissed notice's list stayed: %d", n)
	}
	if err := DismissNotice(ctx, db, 7); !errors.Is(err, ErrNoNotice) {
		t.Fatalf("dismissed twice: %v", err)
	}
}

func TestAKnownNoticesWordsComeFromCode(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if err := RaiseNotice(ctx, db, NewNotice{Kind: "restore-failed", Subject: "hops-backup-a.db.gz", At: 4,
		Detail: "staged file unreadable"}); err != nil {
		t.Fatal(err)
	}
	// Stored: facts only. No stored text holds the sentence.
	if n := count(t, db, `SELECT count(*) FROM notices WHERE detail LIKE '%restore didn''t%' OR subject LIKE '%restore%'`); n != 0 {
		t.Fatal("a sentence was stored")
	}
	list, err := ListNotices(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !list[0].Known || !strings.Contains(list[0].Words, "hops-backup-a.db.gz") || strings.Contains(list[0].Words, "staged file unreadable") {
		t.Fatalf("words %q (the technical side is never shown)", list[0].Words)
	}
}

func TestEveryNoticeKindHasWordsAndSaysWhatItIsAbout(t *testing.T) {
	ok := regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	if len(noticeKinds) == 0 {
		t.Fatal("no kinds")
	}
	for kind, k := range noticeKinds {
		if !ok.MatchString(kind) {
			t.Errorf("%q: not a kind the notices table takes", kind)
		}
		if k.About != AboutInstall && k.About != AboutData {
			t.Errorf("%q: neither about the install nor about the data", kind)
		}
		if k.Words == nil || k.Words(ShownNotice{Kind: kind, Subject: "S", Count: 1}) == "" {
			t.Errorf("%q: no words", kind)
		}
	}
}

func TestAOneTimeEventIsDoneOnce(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	first, err := MarkDoneOnce(ctx, db, "sample-added", 10)
	if err != nil || !first {
		t.Fatalf("first: %v %v", first, err)
	}
	again, err := MarkDoneOnce(ctx, db, "sample-added", 20)
	if err != nil || again {
		t.Fatalf("again: %v %v", again, err)
	}
	at, done, err := DoneOnce(ctx, db, "sample-added")
	if err != nil || !done || at != 10 {
		t.Fatalf("done %v at %d: %v", done, at, err)
	}
	if _, done, err := DoneOnce(ctx, db, "never"); err != nil || done {
		t.Fatalf("never done: %v %v", done, err)
	}
	if _, err := MarkDoneOnce(ctx, db, "", 1); err == nil {
		t.Fatal("an event with no name")
	}
}

func TestTheDatabaseKeepsOneNoticePerKindWithNoSubject(t *testing.T) {
	db := created(t)
	mustExec(t, db, `INSERT INTO notices (kind, raised_at, count) VALUES ('restore-failed', 1, 1)`)
	if _, err := db.Exec(`INSERT INTO notices (kind, raised_at, count) VALUES ('restore-failed', 2, 1)`); err == nil {
		t.Fatal("a second notice of one kind with no subject was stored")
	}
}

func TestNoticeWordsReadWellWithNoSubject(t *testing.T) {
	for kind, k := range noticeKinds {
		w := k.Words(ShownNotice{Kind: kind, Count: 1})
		if strings.Contains(w, `""`) || strings.Contains(w, "  ") || strings.Contains(w, " .") {
			t.Errorf("%s with no subject: %q", kind, w)
		}
	}
}

func TestEveryBackupReasonHasItsWords(t *testing.T) {
	for _, r := range BackupReasons {
		if w := reasonWords(r); strings.Contains(w, "doesn't recognise") {
			t.Errorf("%s: %q", r, w)
		}
	}
}

// Batch-2 review C7: a notice's list holds facts too (a name, what is true of it, the raw detail), never a
// sentence; the words come from the notice kind's code when shown, and a fact this HOPS doesn't know is said.
func TestANoticesListHoldsFactsWordedWhenShown(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if err := RaiseNotice(ctx, db, NewNotice{Kind: "pictures-missing", Subject: "restore", At: 5, Items: []NoticeItem{
		{Subject: "a.png", Kind: ItemIconMissing}, {Subject: "b.png", Kind: ItemIconUnchecked, Detail: "permission denied"}}}); err != nil {
		t.Fatal(err)
	}
	var stored []string
	rows, err := db.Query(`SELECT subject || '|' || kind || '|' || ifnull(detail, '') FROM notice_items ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, s)
	}
	rows.Close()
	if strings.Join(stored, ";") != "a.png|icon-missing|;b.png|icon-unchecked|permission denied" {
		t.Fatalf("stored %q: facts only, no sentence", stored)
	}
	// A fact a newer HOPS wrote: kept and said, never dropped.
	mustExec(t, db, `INSERT INTO notice_items (notice_id, position, subject, kind) SELECT id, 2, 'c.png', 'from-the-future' FROM notices`)
	list, err := ListNotices(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || len(list[0].Items) != 3 {
		t.Fatalf("%+v", list)
	}
	it := list[0].Items
	// The raw words are kept with the fact (and were written to HOPS's log when it was raised), never in a line.
	if !strings.Contains(it[0].Words, "has no picture file in HOPS's data folder") || it[0].Detail != "" {
		t.Errorf("missing: %+v", it[0])
	}
	if !strings.Contains(it[1].Words, "couldn't look for") || it[1].Detail != "permission denied" ||
		strings.Contains(it[1].Words, "permission denied") {
		t.Errorf("couldn't look: %+v (the raw words never in the line)", it[1])
	}
	if !strings.Contains(it[2].Words, "doesn't recognise") {
		t.Errorf("unknown fact: %+v", it[2])
	}
	// Only a fact the notice's kind words is stored.
	if err := RaiseNotice(ctx, db, NewNotice{Kind: "pictures-missing", Subject: "upgrade", At: 6, Items: []NoticeItem{
		{Subject: "x.png", Kind: "made-up"}}}); err == nil {
		t.Fatal("a fact HOPS's code doesn't word was stored")
	}
}

// Phase 3.6c (owner's ruling): a restore the start couldn't apply is kept by its cause, one of a fixed list worded
// from code; a cause this HOPS doesn't know is said plainly, with how to try again.
func TestEveryRestoreCauseHasWords(t *testing.T) {
	for _, c := range []string{RestoreStepConvert, RestoreStepCarry, RestoreStepSwap, causeConvertNoAdmin, causeFileGone,
		causeFileUnopenable, causeRecordsRefused, causeNotHOPS, causeDamaged, causeUnreadable, causeWrongForm, causeNoAdmin,
		causeBrokenLinks, causeOlderHOPS} {
		if why, _ := restoreCauseWords(c); why == "" {
			t.Errorf("%s: no words", c)
		}
	}
	w := RestoreFailedReason(ShownNotice{Kind: "restore-failed", Subject: "newer-cause"})
	if !strings.Contains(w, `for a reason this HOPS doesn't recognise ("newer-cause"). HOPS is still running on the data it had before. To try again: on Settings › Backups click the circular-arrow button (Restore) on a backup's row`) {
		t.Fatalf("unknown cause: %q", w)
	}
}

// One restore outcome: a later failure replaces the earlier one's notice; the copy's fact is part of its words.
func TestARestoreFailedNoticeReplacesTheEarlierOne(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	first := &RestoreStepFailed{Step: RestoreStepCarry, Err: restoreRefused(causeDamaged, "quick_check: page 4")}
	if err := RaiseRestoreFailed(ctx, db, first, 0, 10); err != nil {
		t.Fatal(err)
	}
	second := &database.StagedNotUsable{Err: &RestoreStepFailed{Step: RestoreStepSwap, Err: errors.New("rename: permission denied")},
		KeptAs: "hops.db.restore-failed"}
	if err := RaiseRestoreFailed(ctx, db, second, 5, 20); err != nil {
		t.Fatal(err)
	}
	list, err := ListNotices(ctx, db)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d notices: %v", len(list), err)
	}
	n := list[0]
	if n.Subject != RestoreStepSwap || n.AboutAt != 5 || !n.Inline || n.Info || strings.Contains(n.Words, "swap: ") ||
		!strings.HasSuffix(n.Words, "The backup's unpacked copy is kept in the list on Settings › Backups as \"Restore that failed\", with the down-arrow button (Download) and the bin button (Delete)") {
		t.Fatalf("%+v", n)
	}
}

// A sound restored database: the check at start raises nothing.
func TestCheckRestoredOnASoundDatabaseRaisesNothing(t *testing.T) {
	db := created(t)
	if n, err := CheckRestored(context.Background(), db, 10); err != nil || n != nil {
		t.Fatal(n, err)
	}
	if list, err := ListNotices(context.Background(), db); err != nil || len(list) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
}

// A notice that couldn't be recorded is still worded, as it would be shown (Shown), list and all.
func TestANoticeThatCouldntBeRecordedIsWordedAsShown(t *testing.T) {
	n := Shown(NewNotice{Kind: "pictures-missing", Subject: "restore", At: 1, Items: []NoticeItem{{Subject: "/a.png", Kind: ItemIconMissing}}})
	if !n.Known || !strings.Contains(n.Words, "Some pictures") || len(n.Items) != 1 || n.Items[0].Words == "" {
		t.Fatalf("%+v", n)
	}
	if n := Shown(NewNotice{Kind: "from-a-newer-hops", At: 1}); n.Known || !strings.Contains(n.Words, "doesn't recognise") {
		t.Fatalf("%+v", n)
	}
}

// Fix round 1 (review S2, 3.6b S3): what a lost group of facts means now is said truly, and names only buttons that
// are on the page: the backups list comes back empty, and each file is listed under it with Download and Delete.
func TestRestoreFactsLostSaysWhatIsTrueAndWhatToClick(t *testing.T) {
	w := Shown(NewNotice{Kind: "restore-facts-lost", Subject: "backups", At: 1}).Words
	for _, want := range []string{"the list of backups on Settings › Backups has none of them", "click the down-arrow button (Download) on its row",
		"Add a backup from a file", "The restore itself went ahead"} {
		if !strings.Contains(w, want) {
			t.Errorf("backups: %q lacks %q", w, want)
		}
	}
	for _, not := range []string{"with Add", "as the restored backup had them"} {
		if strings.Contains(strings.ReplaceAll(w, "Add a backup from a file", ""), not) {
			t.Errorf("backups: %q says %q", w, not)
		}
	}
	// A backup holds no health record (the scrub empties it), so the restored database has none.
	h := Shown(NewNotice{Kind: "restore-facts-lost", Subject: "health", At: 1}).Words
	if strings.Contains(h, "as the restored backup had it") || !strings.Contains(h, "HOPS has no record of it now") ||
		!strings.Contains(h, "Check database on Settings › Database") {
		t.Errorf("health: %q", h)
	}
}

// Review S15: a failed restore's words lead with the cause and that HOPS is still running on its data, then what to
// do.
func TestARestoreFailedNoticeLeadsWithTheCauseThenThatHOPSRunsOn(t *testing.T) {
	// Review 3.6c list r9, R9-7: the converted backup whose admin account couldn't be kept too.
	for _, c := range []string{RestoreStepConvert, RestoreStepCarry, causeDamaged, causeNoAdmin, causeConvertNoAdmin, "newer-cause"} {
		w := RestoreFailedReason(ShownNotice{Kind: "restore-failed", Subject: c})
		runs := strings.Index(w, "HOPS is still running on the data it had before")
		if runs <= 0 {
			t.Fatalf("%s: %q", c, w)
		}
		for _, todo := range []string{"Please report", "Restart HOPS", "Choose another backup", "To try again", "Settings › Logs"} {
			if i := strings.Index(w, todo); i >= 0 && i < runs {
				t.Errorf("%s: what to do (%q) comes before the state: %q", c, todo, w)
			}
		}
	}
}

// Review B2 (R5): a notice never names a button that isn't on the page it points at. Settings › Backups has Create
// backup (never "Back up now"), and its leftover files have Download and Delete (never Add).
func TestNoNoticeNamesAButtonThatIsntThere(t *testing.T) {
	for kind, k := range noticeKinds {
		for _, s := range []string{"", "backups", "health", "S"} {
			w := k.Words(ShownNotice{Kind: kind, Subject: s, Count: 1})
			for _, gone := range []string{"Back up now", "with Add"} {
				if strings.Contains(strings.ReplaceAll(w, "Add a backup from a file", ""), gone) {
					t.Errorf("%s (%q): %q names %q", kind, s, w, gone)
				}
			}
		}
	}
	if w := reasonWords(BackupByYou); w != "Create backup" {
		t.Errorf("a backup you made: %q", w)
	}
}

// Review B4 (R4): a picture a restore found missing is named by its icon or background, never by a file name (the
// file is in HOPS's log: fix round 22), so two lines never read the same.
func TestAMissingPictureLineNamesItsIconOrBackground(t *testing.T) {
	n := Shown(NewNotice{Kind: "pictures-missing", Subject: "restore", At: 1, Items: []NoticeItem{
		{Subject: "Router", Kind: ItemIconMissing, Detail: "aa.png"},
		{Subject: "Beach", Kind: ItemBackgroundMissing, Detail: "bb.jpg"},
		{Subject: "NAS", Kind: ItemIconUnchecked, Detail: "cc.png: permission denied"},
		{Subject: "", Kind: ItemBackgroundUnchecked, Detail: "dd.png: permission denied"}}})
	want := []string{`The icon "Router" has no picture file in HOPS's data folder`, `The background "Beach" has no picture file in HOPS's data folder`,
		`HOPS couldn't look for the picture file of the icon "NAS"`, `HOPS couldn't look for the picture file of a background with no name`}
	for i, w := range want {
		if !strings.HasPrefix(n.Items[i].Words, w) {
			t.Errorf("line %d: %q, want %q", i, n.Items[i].Words, w)
		}
		if strings.Contains(n.Items[i].Words, ".png") || strings.Contains(n.Items[i].Words, "permission") {
			t.Errorf("line %d: the file name or raw words in the line: %q", i, n.Items[i].Words)
		}
	}
	if n.Items[2].Detail != "cc.png: permission denied" { // kept with the fact as raised, never shown
		t.Errorf("the raw words: %q", n.Items[2].Detail)
	}
}

// Review B15, then R3.6c (owner's approved lead, 2026-12-05): the upgrade's one notice says how long its list is and
// how many of its lines the reader may want to look at.
func TestTheUpgradeNoticeSaysHowManyChanges(t *testing.T) {
	if w := UpgradeNoticeWords("3.2.0", "", 12, 3); w != "HOPS 3.2.0 changed how it stores your data: 12 changes. 3 you may "+
		"want to look at; the rest need nothing from you" {
		t.Fatalf("%q", w)
	}
	if w := UpgradeNoticeWords("3.2.0", "", 12, 0); w != "HOPS 3.2.0 changed how it stores your data: 12 changes, none "+
		"need anything from you" {
		t.Fatalf("%q", w)
	}
	if w := UpgradeNoticeWords("", "", 1, 0); w != "HOPS changed how it stores your data: 1 change, which needs nothing from you" {
		t.Fatalf("%q", w)
	}
	// No lines at all: the lead still says nothing needs the reader (review 3.6c list, L18).
	if w := UpgradeNoticeWords("3.2.0", "", 0, 0); w != "HOPS 3.2.0 changed how it stores your data; none of it needs anything from you" {
		t.Fatalf("%q", w)
	}
	if w := UpgradeNoticeWords("3.2.0", "", 1, 1); w != "HOPS 3.2.0 changed how it stores your data: 1 change, which you may want to look at" {
		t.Fatalf("%q", w)
	}
	if w := UpgradeNoticeWords("3.2.0", "", 5, 5); w != "HOPS 3.2.0 changed how it stores your data: 5 changes. You may want to look at each of them" {
		t.Fatalf("%q", w)
	}
	// Each form as the reader sees it (steps-3.6c.md "Every line, as the reader sees it").
	for _, c := range [][2]int{{11, 4}, {6, 0}, {1, 0}, {1, 1}, {5, 5}, {0, 0}} {
		t.Logf("LEAD %d changes, %d to look at: %s.", c[0], c[1], UpgradeNoticeWords("3.2.0", MomentMark, c[0], c[1]))
	}
}

// damageForQuickCheck makes db fail SQLite's quick check (a NULL in a column marked NOT NULL), the way damage found at
// start looks, while every other table still takes writes.
func damageForQuickCheck(t *testing.T, db *sql.DB) {
	t.Helper()
	var v int
	if err := db.QueryRow(`PRAGMA schema_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `CREATE TABLE zz_damaged (a TEXT)`)
	mustExec(t, db, `INSERT INTO zz_damaged VALUES (NULL)`)
	mustExec(t, db, `PRAGMA writable_schema = ON`)
	mustExec(t, db, `UPDATE sqlite_schema SET sql = 'CREATE TABLE zz_damaged (a TEXT NOT NULL)' WHERE name = 'zz_damaged'`)
	mustExec(t, db, fmt.Sprintf(`PRAGMA schema_version = %d`, v+2))
	mustExec(t, db, `PRAGMA writable_schema = OFF`)
	if p, err := quickCheck(context.Background(), db); err != nil || len(p) == 0 {
		t.Fatalf("not damaged: %v %v", p, err)
	}
}

// Review S1: damage found at the start that applied a restore, when even its notice can't be recorded, comes back
// to the caller as THAT notice (damaged, with the check's findings and why it couldn't be recorded), never turned
// into "HOPS couldn't check".
func TestCheckRestoredGivesBackTheDamageItCouldntRecord(t *testing.T) {
	db := created(t)
	damageForQuickCheck(t, db)
	// Found and recorded: the notice is stored.
	n, err := CheckRestored(context.Background(), db, 10)
	if err != nil || n == nil || n.Kind != "restored-damaged" || !strings.Contains(n.Detail, "zz_damaged") {
		t.Fatalf("%+v %v", n, err)
	}
	h, err := ReadHealth(context.Background(), db)
	if err != nil || h.DamagedAt != 10 || h.DamagedFoundBy != "start-check" {
		t.Fatalf("health %+v %v", h, err)
	}
	// Found, and the notice can't be recorded: given back, damaged, not "couldn't check".
	mustExec(t, db, `DELETE FROM notices`)
	mustExec(t, db, `CREATE TRIGGER zz_refuse BEFORE INSERT ON notices BEGIN SELECT RAISE(ABORT, 'disk I/O error'); END`)
	n, err = CheckRestored(context.Background(), db, 20)
	if err == nil || n == nil || n.Kind != "restored-damaged" || !strings.Contains(n.Detail, "zz_damaged") {
		t.Fatalf("%+v %v", n, err)
	}
	if w := Shown(*n).Words; !strings.HasPrefix(w, "HOPS found damage in the restored database when it started") {
		t.Fatalf("%q", w)
	}
}

// Review R1 (round 3): HOPS never writes a time in a notice's words itself. A notice's words mark where its moment
// goes (MomentMark, BackupMomentMark), and the page puts the moment there through the one formatter (tenet 13), so
// no screen can show a moment HOPS wrote, or show one twice. Words made for a page that frames them with the moment
// itself (WordsWithoutMoment) carry neither the moment nor a mark.
func TestNoNoticeWritesATimeInItsWords(t *testing.T) {
	raised := time.Date(2026, 12, 5, 9, 0, 1, 0, time.UTC).UnixMilli()
	made := time.Date(2026, 12, 4, 8, 0, 2, 0, time.UTC).UnixMilli()
	written := []string{hopstime.Words(time.UnixMilli(raised)), hopstime.Words(time.UnixMilli(made)), "09:00", "08:00"}
	kinds := append(slices.Sorted(maps.Keys(noticeKinds)), "a-kind-from-a-newer-hops")
	for _, kind := range kinds {
		for _, s := range []string{"", "undone", "applied", "older-hops", "backups", "unrecorded", "S"} {
			n := Shown(NewNotice{Kind: kind, Subject: s, At: raised, AboutAt: made, Detail: "d",
				Items: []NoticeItem{{Subject: "A", Kind: itemSampleDashboard}}})
			for _, w := range written {
				if strings.Contains(n.Words, w) {
					t.Errorf("%s (%q): %q writes the time %q", kind, s, n.Words, w)
				}
			}
			if !strings.Contains(n.Words, MomentMark) {
				t.Errorf("%s (%q): %q doesn't say when it was raised", kind, s, n.Words)
			}
			plain := n.WordsWithoutMoment()
			if strings.Contains(plain, MomentMark) || strings.Contains(plain, BackupMomentMark) || strings.Contains(plain, "()") {
				t.Errorf("%s (%q): words for a page that gives the moment itself: %q", kind, s, plain)
			}
		}
	}
}
