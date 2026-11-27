package database

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

// PlanRetention is THE retention rule. Table tests, including
// the owner's own examples.

var now = time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)

// bk is an automatic backup made `days` days before now (i keeps names unique).
func bk(reason string, days float64, i int) BackupInfo {
	at := now.Add(-time.Duration(days * float64(24*time.Hour)))
	name := fmt.Sprintf("hops-backup-%s-%d_%s.db", at.Format("2006-01-02_15-04-05"), i, reason)
	return BackupInfo{Name: name, CreatedAt: at, Pinned: IsProtectedBackup(name)}
}

// series is n startup backups, the newest `start` days old, one every `every` days.
func series(n int, start, every float64) []BackupInfo {
	out := make([]BackupInfo, n)
	for i := range out {
		out[i] = bk("startup", start+float64(i)*every, i)
	}
	return out
}

func names(d []RetentionDeletion) []string {
	out := make([]string, len(d))
	for i, x := range d {
		out[i] = x.Name
	}
	sort.Strings(out)
	return out
}

func infoNames(b []BackupInfo) []string {
	out := make([]string, len(b))
	for i, x := range b {
		out[i] = x.Name
	}
	sort.Strings(out)
	return out
}

// mixed is n automatic (startup) backups 0..n-1 days old, plus k
// kept-until-deleted ("manual") ones older than all of them.
func mixed(n, k int) ([]BackupInfo, []BackupInfo) {
	auto := series(n, 0, 1)
	var kept []BackupInfo
	for i := 0; i < k; i++ {
		kept = append(kept, bk("manual", 500+float64(i), 1000+i))
	}
	return auto, kept
}

// Task 187 (owner, 2026-11-27: "Automatic, pinned don't count"; "It joins the
// others"): HOPS keeps every pinned backup, plus the newest N others. A pinned
// backup never counts and is never deleted; an unpinned one of any kind takes
// its turn; a damaged one never counts and is never deleted by HOPS.
func TestPlanRetention(t *testing.T) {
	s10 := series(10, 0, 1)
	s20 := series(20, 0, 1)
	a8, k5 := mixed(8, 5)
	tests := []struct {
		name        string
		backups     []BackupInfo
		count       int
		wantDeleted []BackupInfo
	}{
		{"empty", nil, 10, nil},
		{"fewer than the number: nothing goes", series(4, 0, 1), 5, nil},
		{"exactly the number: nothing goes", s10, 10, nil},
		{"over the number: the oldest go", s20, 10, s20[10:]},
		{"the default, 100: 20 backups all stay", s20, 100, nil},
		{"pinned ones don't count", append(append([]BackupInfo{}, a8...), k5...), 8, nil},
		{"pinned ones don't count, over the number", append(append([]BackupInfo{}, a8...), k5...), 5, a8[5:]},
		{"a number below 3 is read as 3", s10, 1, s10[3:]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := PlanRetention(tc.backups, RetentionPolicy{Count: tc.count})
			if g, w := names(got), infoNames(tc.wantDeleted); strings.Join(g, ",") != strings.Join(w, ",") {
				t.Fatalf("deleted\n got %v\nwant %v", g, w)
			}
			for _, d := range got {
				if d.Reason == "" {
					t.Errorf("%s has no reason", d.Name)
				}
			}
		})
	}
}

// Unpinning joins the others: an unpinned backup you made takes its turn.
func TestPlanRetentionUnpinnedTakesItsTurn(t *testing.T) {
	auto := series(3, 0, 1)
	mine := bk("manual", 10, 50)
	mine.Pinned = false
	got := PlanRetention(append(append([]BackupInfo{}, auto...), mine), RetentionPolicy{Count: 3})
	if len(got) != 1 || got[0].Name != mine.Name {
		t.Fatalf("want the unpinned manual backup (the oldest of 4 unpinned) deleted, got %v", names(got))
	}
	// Pinning a start-up backup keeps it, and it no longer counts.
	pinned := series(4, 0, 1)
	pinned[3].Pinned = true
	if got := PlanRetention(pinned, RetentionPolicy{Count: 3}); len(got) != 0 {
		t.Fatalf("a pinned start-up backup was planned for deletion: %v", names(got))
	}
}

// A damaged backup never counts and is never deleted by HOPS.
func TestPlanRetentionNeverDeletesDamaged(t *testing.T) {
	s := series(5, 0, 1)
	s[4].Damaged = true
	got := PlanRetention(s, RetentionPolicy{Count: 3})
	if len(got) != 1 || got[0].Name != s[3].Name {
		t.Fatalf("want only the oldest sound unpinned backup deleted, got %v", names(got))
	}
}

func TestPlanRetentionNeverDeletesPinned(t *testing.T) {
	var all []BackupInfo
	for i, r := range []string{PreV3MigrationReason, "manual", UploadedReason, "my-custom-reason", "something-unknown", "pre-restore", "pre-factory-reset"} {
		all = append(all, bk(r, 400+float64(i), 100+i)) // very old
	}
	all = append(all, series(8, 0, 1)...)
	got := PlanRetention(all, RetentionPolicy{Count: 3})
	for _, d := range got {
		if IsProtectedBackup(d.Name) {
			t.Fatalf("pinned backup deleted: %s", d.Name)
		}
	}
	if len(got) != 5 {
		t.Fatalf("%d deleted, want 5 (the automatic ones past the newest 3)", len(got))
	}
	// A name HOPS doesn't recognise starts pinned (the safe reading).
	if !IsProtectedBackup("hops-backup-weird.db") {
		t.Fatal("unrecognised name not pinned")
	}
	for _, r := range []string{"startup", "pre-config-update"} {
		if IsProtectedBackup(bk(r, 1, 1).Name) {
			t.Errorf("%s should start unpinned", r)
		}
	}
	for _, r := range []string{"pre-restore", "pre-factory-reset"} {
		if !IsProtectedBackup(bk(r, 1, 1).Name) {
			t.Errorf("%s must start pinned", r)
		}
	}
	if IsProtectedBackup("hops-backup-2026-01-01_00-00-00-3_startup.db") {
		t.Error("collision-suffixed startup backup not recognised")
	}
	if IsProtectedBackup("hops-backup-2026-01-01_00-00-00Z_startup.db.gz") {
		t.Error("a compressed startup backup not recognised")
	}
}

func TestPlanRetentionOrderIndependentAndPure(t *testing.T) {
	s := series(15, 0, 1)
	rev := make([]BackupInfo, len(s))
	for i := range s {
		rev[i] = s[len(s)-1-i]
	}
	a := PlanRetention(s, RetentionPolicy{Count: 5})
	b := PlanRetention(rev, RetentionPolicy{Count: 5})
	if strings.Join(names(a), ",") != strings.Join(names(b), ",") {
		t.Fatal("input order changed the plan")
	}
	if rev[0].Name != s[len(s)-1].Name {
		t.Fatal("PlanRetention reordered its input")
	}
}

func TestPlanRetentionReasons(t *testing.T) {
	got := PlanRetention(series(20, 0, 1), RetentionPolicy{Count: 8})
	for _, d := range got {
		if d.Reason != "older than your newest 8 backups that aren't pinned" {
			t.Errorf("unexpected reason %q", d.Reason)
		}
	}
	if len(got) != 12 {
		t.Fatalf("%d deleted, want 12", len(got))
	}
}
