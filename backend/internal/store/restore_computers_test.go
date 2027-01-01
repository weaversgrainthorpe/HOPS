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

// pair is one paired computer: its id and its name.
type pair struct{ id, name string }

// pairedFiles are carry files with these computers in today's database and in the backup, and nothing else to report.
func pairedFiles(t *testing.T, today, backup []pair) carryFiles {
	t.Helper()
	f := newCarryFiles(t)
	for path, ps := range map[string][]pair{f.live: today, f.staged: backup} {
		db := openFile(t, path, "_pragma=foreign_keys(1)")
		mustExec(t, db, `DELETE FROM helpers; DELETE FROM db_health; DELETE FROM icons WHERE id = 2`)
		for _, p := range ps {
			if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES (?, ?, x'01', 1, 1)`, p.id, p.name); err != nil {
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
	media, pi := pair{"a", "Media"}, pair{"b", "Pi"}
	for _, c := range []struct {
		name          string
		today, backup []pair
		want          []string
		sums          string
	}{
		{"none at all", nil, nil, nil, "nothing for you to do"},
		{"the same in both", []pair{media, pi}, []pair{media, pi}, nil, "nothing for you to do"},
		{"two of one name added since", []pair{{"a", "Pi"}, {"b", "Pi"}}, nil, []string{`"Pi"` + goneWords}, "1 thing to look at"},
		{"renamed since", []pair{{"a", "New name"}}, []pair{media}, nil, "nothing for you to do"},
		{"added since", []pair{media, pi}, []pair{pi}, []string{`"Media"` + goneWords}, "1 thing to look at"},
		{"back again", []pair{pi}, []pair{media, pi}, []string{`"Media"` + backWords}, "1 thing to look at"},
		{"several of each", []pair{media, pi}, []pair{{"c", "NAS"}, {"d", "Attic"}},
			[]string{`"Media"` + goneWords, `"Pi"` + goneWords, `"Attic"` + backWords, `"NAS"` + backWords}, "4 things to look at"},
		// The same name, another pairing: neither line is true (the name is still listed, and restarting that computer
		// doesn't link it), so neither is said.
		{"added again since", []pair{{"z", "MEDIA"}, pi}, []pair{media}, []string{`"Pi"` + goneWords}, "1 thing to look at"},
		{"added again beside the old one", []pair{media, {"z", "Media"}}, []pair{media}, nil, "nothing for you to do"},
		// The one still paired has the same name as the one that came back: nothing was dropped, so the line is true.
		{"an old one back beside the one in use", []pair{{"z", "Media"}}, []pair{media, {"z", "Media"}}, []string{`"Media"` + backWords},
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

// Today's computers couldn't be read: that is said, and no change is made up.
func TestARestoreThatCouldntReadTodaysComputersSaysSo(t *testing.T) {
	f := pairedFiles(t, []pair{{"a", "Media"}}, []pair{{"b", "Pi"}})
	corruptRoot(t, f.live, "helpers")
	res := mustCarry(t, f)
	if got := lostNames(res); !slices.Equal(got, []string{"computers"}) {
		t.Fatalf("lost %v", got)
	}
	r, lines := carriedReport(t, f)
	want := `Some of HOPS's records ("computers") couldn't be read from the database HOPS had before the restore, which may be ` +
		`damaged, so they are as the restored backup had them. The restore itself went ahead`
	if !slices.Equal(lines, []string{want}) || !strings.HasSuffix(r.Words, ": 1 thing to look at") {
		t.Errorf("%q\nlines %q\nwant  %q", r.Words, lines, want)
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
