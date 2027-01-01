package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Task 9.64 (owner, 2027-01-01): a restore's report names each computer paired with the HOPS helper that the restore
// dropped or brought back, as a helper stops for good once HOPS no longer knows it. Pairings are compared by their id.

const (
	goneWords = ` isn't in HOPS any more: you added it after this backup was made. To use it again, add it in Settings › HOPS helpers`
	backWords = ` is back in Settings › HOPS helpers. If it shows as Offline, restart that computer. If you don't want it, remove it there`
)

// againWords keep its remote script tiles: HOPS removes no computer a tile uses, and adding it over its helper is refused.
func againWords(name string) string {
	return `"` + name + `" was added again after this backup was made, so it can't connect to HOPS now. To fix it and keep its ` +
		`tiles: in Settings › HOPS helpers, click Manage › Uninstall the helper from ` + name + `, run the command it shows on ` +
		`that computer, then add the computer again. In edit mode, choose the "` + name + `" without "(offline)" as the Computer ` +
		`in each of its tiles, and save. Then remove the old one in Settings › HOPS helpers`
}

// pair is one paired computer: its id, its name, its secret (as HOPS keeps it) and when it was paired.
type pair struct {
	id, name, secret string
	at               int64
}

// pairedFiles are carry files with these computers in today's database and in the backup, and nothing else to report.
func pairedFiles(t *testing.T, today, backup []pair) carryFiles {
	t.Helper()
	f := newCarryFiles(t)
	for path, ps := range map[string][]pair{f.live: today, f.staged: backup} {
		db := openFile(t, path, "_pragma=foreign_keys(1)")
		mustExec(t, db, `DELETE FROM helpers; DELETE FROM db_health; DELETE FROM icons WHERE id = 2`)
		for _, p := range ps {
			if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES (?, ?, ?, 1, ?)`, p.id, p.name,
				[]byte("hash-"+p.secret), p.at+1); err != nil {
				t.Fatal(err)
			}
		}
		closeDB(t, db)
	}
	return f
}

// carriedReport is the one restore report in the staged file, as the admin sees it.
func carriedReport(t *testing.T, f carryFiles) (ShownNotice, []string) {
	t.Helper()
	db := openFile(t, f.staged, "")
	defer closeDB(t, db)
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, RestoreReportKind)
	if n != 1 {
		t.Fatalf("%d restore reports, want 1", n)
	}
	lines := []string{}
	for _, it := range r.Items {
		if !it.LookAt {
			t.Errorf("%q isn't under You may want to look at", it.Words)
		}
		if topic, under := LineTopic(it.Kind, it.Words); topic != "Settings" && it.Kind != "restore-facts-lost" || under != it.Words {
			t.Errorf("%q is under %q as %q", it.Words, topic, under)
		}
		lines = append(lines, it.Words)
	}
	return r, lines
}

func TestARestoresReportNamesEachComputerThatChanged(t *testing.T) {
	media, pi := pair{"a", "Media", "", 0}, pair{"b", "Pi", "", 0}
	again := pair{"a", "Media", "2", 5} // the same pairing's id, paired again later with a new secret
	newer := pair{"z", "MEDIA", "", 5}  // another pairing of the same name, later
	for _, c := range []struct {
		name          string
		today, backup []pair
		want          []string
		sums          string
	}{
		{"none at all", nil, nil, nil, "nothing for you to do"},
		{"the same in both", []pair{media, pi}, []pair{media, pi}, nil, "nothing for you to do"},
		{"two of one name added since", []pair{{"a", "Pi", "", 0}, {"b", "Pi", "", 0}}, nil, []string{`"Pi"` + goneWords}, "1 thing to look at"},
		{"renamed since", []pair{{"a", "New name", "", 0}}, []pair{media}, nil, "nothing for you to do"},
		{"added since", []pair{media, pi}, []pair{pi}, []string{`"Media"` + goneWords}, "1 thing to look at"},
		{"back again", []pair{pi}, []pair{media, pi}, []string{`"Media"` + backWords}, "1 thing to look at"},
		{"several of each", []pair{media, pi}, []pair{{"c", "NAS", "", 0}, {"d", "Attic", "", 0}},
			[]string{`"Media"` + goneWords, `"Pi"` + goneWords, `"Attic"` + backWords, `"NAS"` + backWords}, "4 things to look at"},
		// Added again since: the name is still listed, and restarting that computer doesn't link it.
		{"added again since", []pair{newer, pi}, []pair{media}, []string{`"Pi"` + goneWords, againWords("Media")}, "2 things to look at"},
		{"added again beside the old one", []pair{media, newer}, []pair{media}, []string{againWords("Media")}, "1 thing to look at"},
		{"paired again under its id", []pair{again}, []pair{media}, []string{againWords("Media")}, "1 thing to look at"},
		{"paired again and renamed", []pair{{"a", "New name", "2", 5}}, []pair{media}, []string{againWords("Media")}, "1 thing to look at"},
		// Undoing that restore: the later pairing, which the computer still has, comes back.
		{"undone", []pair{media}, []pair{newer}, []string{`"MEDIA"` + backWords}, "1 thing to look at"},
		{"undone, the old one beside it", []pair{media}, []pair{media, newer}, []string{`"MEDIA"` + backWords}, "1 thing to look at"},
		{"undone, the same id", []pair{media}, []pair{again}, []string{`"Media"` + backWords}, "1 thing to look at"},
		// Undone after the computer was added once more, as the first report said to: it has the latest pairing.
		{"undone after adding it again", []pair{{"y", "Media", "", 9}}, []pair{newer}, []string{againWords("MEDIA")}, "1 thing to look at"},
		// The one still paired has the same name as the one that came back: nothing was dropped, so the line is true.
		{"an old one back beside the one in use", []pair{newer}, []pair{media, newer}, []string{`"Media"` + backWords},
			"1 thing to look at"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := pairedFiles(t, c.today, c.backup)
			for range 2 { // a second carry, after a stop before the swap, says the same
				mustCarry(t, f)
				r, lines := carriedReport(t, f)
				if !slices.Equal(lines, c.want) {
					t.Errorf("lines\n got  %q\n want %q", lines, c.want)
				}
				if !strings.HasSuffix(r.Words, ": "+c.sums) {
					t.Errorf("words %q, want them to end %q", r.Words, c.sums)
				}
			}
		})
	}
}

// Today's computers couldn't be read: that is said, and no change is made up; also when the backup has none, as the ones
// paired before the restore are then gone. Other facts that couldn't be read keep their own line.
func TestARestoreThatCouldntReadTodaysComputersSaysSo(t *testing.T) {
	const want = `HOPS couldn't read which computers were paired before the restore, so it can't say which changed. Look at ` +
		`Settings › HOPS helpers: add any that is missing, and restart any that shows as Offline`
	for name, backup := range map[string][]pair{"one in the backup": {{"b", "Pi", "", 0}}, "none in the backup": nil} {
		t.Run(name, func(t *testing.T) {
			f := pairedFiles(t, []pair{{"a", "Media", "", 0}}, backup)
			corruptRoot(t, f.live, "helpers")
			if res := mustCarry(t, f); len(res.Lost) != 0 {
				t.Errorf("lost %v", lostNames(res))
			}
			r, lines := carriedReport(t, f)
			if !slices.Equal(lines, []string{want}) || !strings.HasSuffix(r.Words, ": 1 thing to look at") {
				t.Errorf("%q\nlines %q\nwant  %q", r.Words, lines, want)
			}
			db := openFile(t, f.staged, "")
			defer closeDB(t, db)
			wantRows(t, db, reportLinesCount+`'`+ItemComputersUnread+`' AND i.detail <> ''`, "1") // why, for HOPS's log
		})
	}
}

// The whole way, as HOPS does it at its start: a backup made before the computer was added, then the one from before
// that restore, which brings the computer back.
func TestAComputerDroppedByARestoreAndBroughtBackByTheNextIsNamedEachTime(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	mustExec(t, f.db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('a', 'Media', x'01', 1, 1)`)
	st, err := f.s.StageRestore(ctx, b.FileName, newHash)
	if err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	if got := shownLines(t, live, RestoreReportKind); got != `"Media"`+goneWords {
		t.Errorf("after the first restore: %q", got)
	}
	s := NewBackupService(live, f.dir, f.p, func() BackupKeep { return BackupKeep{Count: 3} })
	if _, err := s.StageRestore(ctx, st.SafetyBackup, newHash); err != nil {
		t.Fatal(err)
	}
	closeDB(t, live)
	if applied, err := ApplyRestore(ctx, f.dir, "3.2.0", unreached); err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	if got := shownLines(t, openLiveDB(t, f.dir), RestoreReportKind); got != `"Media"`+backWords {
		t.Errorf("after the second restore: %q", got)
	}
}

// A restore the start couldn't apply changed no computer, so it names none.
func TestARestoreThatFailedNamesNoComputer(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	mustExec(t, f.db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('a', 'Media', x'01', 1, 1)`)
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	pdb := openRW(t, f.s.PendingRestorePath())
	mustExec(t, pdb, `DELETE FROM admin`)
	closeDB(t, pdb)
	var step *RestoreStepFailed
	if _, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); !errors.As(err, &step) {
		t.Fatalf("the restore didn't fail: %v", err)
	}
	live := openLiveDB(t, f.dir)
	wantRows(t, live, `SELECT name FROM helpers`, "Media")
	wantRows(t, live, `SELECT count(*) FROM notice_items WHERE kind LIKE 'computer-%'`, "0")
}
