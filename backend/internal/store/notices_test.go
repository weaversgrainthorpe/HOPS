package store

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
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
	if a.Count != 2 || a.RaisedAt != 11 || a.Detail != "step b" {
		t.Errorf("raised twice: %+v", a)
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
	raise(NoticeItem{Subject: "a.png", Kind: ItemMissing}, NoticeItem{Subject: "b.png", Kind: ItemUnchecked, Detail: "404"})
	raise(NoticeItem{Subject: "Router", Kind: ItemMissing})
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
	if n.Known || !strings.Contains(n.Words, "a notice this HOPS doesn't recognise") || n.Detail != "raw words" ||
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
		t.Fatalf("words %q (the detail is shown only behind Details)", list[0].Words)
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
		{Subject: "a.png", Kind: ItemMissing}, {Subject: "b.png", Kind: ItemUnchecked, Detail: "permission denied"}}}); err != nil {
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
	if strings.Join(stored, ";") != "a.png|missing|;b.png|unchecked|permission denied" {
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
	if !strings.Contains(it[0].Words, "isn't in HOPS's data folder") || it[0].Detail != "a.png" {
		t.Errorf("missing: %+v", it[0])
	}
	if !strings.Contains(it[1].Words, "couldn't look for") || !strings.Contains(it[1].Detail, "b.png") ||
		!strings.Contains(it[1].Detail, "permission denied") || strings.Contains(it[1].Words, "permission denied") {
		t.Errorf("couldn't look: %+v (the raw words only behind Details)", it[1])
	}
	if !strings.Contains(it[2].Words, "doesn't recognise") || !strings.Contains(it[2].Detail, "c.png") {
		t.Errorf("unknown fact: %+v", it[2])
	}
	// Only a fact the notice's kind words is stored.
	if err := RaiseNotice(ctx, db, NewNotice{Kind: "pictures-missing", Subject: "upgrade", At: 6, Items: []NoticeItem{
		{Subject: "x.png", Kind: "made-up"}}}); err == nil {
		t.Fatal("a fact HOPS's code doesn't word was stored")
	}
}

// Phase 3.6c (owner's ruling): a restore the start couldn't apply is kept by its cause, one of a fixed list worded
// from code; a cause this HOPS doesn't know is said plainly, with Details.
func TestEveryRestoreCauseHasWords(t *testing.T) {
	for _, c := range []string{RestoreStepConvert, RestoreStepCarry, RestoreStepSwap, causeConvertNoAdmin, causeFileGone,
		causeFileUnopenable, causeRecordsRefused, causeNotHOPS, causeDamaged, causeUnreadable, causeWrongForm, causeNoAdmin,
		causeBrokenLinks} {
		if restoreCauseWords(c) == "" {
			t.Errorf("%s: no words", c)
		}
	}
	w := RestoreFailedReason(ShownNotice{Kind: "restore-failed", Subject: "newer-cause"})
	if !strings.Contains(w, `for a reason this HOPS doesn't recognise ("newer-cause"). Open Details to see why. HOPS is running on the data it had before`) {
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
	if n.Subject != RestoreStepSwap || n.AboutAt != 5 || !n.Inline || n.Info || !strings.HasPrefix(n.Detail, "swap: ") ||
		!strings.HasSuffix(n.Words, "The backup's unpacked copy is listed on Settings › Backups as the restore that failed, with Download and Delete") {
		t.Fatalf("%+v", n)
	}
}

// A sound restored database: the check at start raises nothing.
func TestCheckRestoredOnASoundDatabaseRaisesNothing(t *testing.T) {
	db := created(t)
	if err := CheckRestored(context.Background(), db, 10); err != nil {
		t.Fatal(err)
	}
	if list, err := ListNotices(context.Background(), db); err != nil || len(list) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
}

// A notice that couldn't be recorded is still worded, as it would be shown (Shown), list and all.
func TestANoticeThatCouldntBeRecordedIsWordedAsShown(t *testing.T) {
	n := Shown(NewNotice{Kind: "pictures-missing", Subject: "restore", At: 1, Items: []NoticeItem{{Subject: "/a.png", Kind: ItemMissing}}})
	if !n.Known || !strings.Contains(n.Words, "Some pictures") || len(n.Items) != 1 || n.Items[0].Words == "" || n.Items[0].Detail != "/a.png" {
		t.Fatalf("%+v", n)
	}
	if n := Shown(NewNotice{Kind: "from-a-newer-hops", At: 1}); n.Known || !strings.Contains(n.Words, "doesn't recognise") {
		t.Fatalf("%+v", n)
	}
}
