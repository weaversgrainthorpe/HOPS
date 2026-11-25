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
	return BackupInfo{
		Name:      fmt.Sprintf("hops-backup-%s-%d_%s.db", at.Format("2006-01-02_15-04-05"), i, reason),
		CreatedAt: at,
	}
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

// Task 172: ONE number that counts every backup. While there are more, the
// oldest automatic one goes; kept-until-deleted ones never; the newest
// automatic one (the backup just made) always stays.
func TestPlanRetention(t *testing.T) {
	s10 := series(10, 0, 1)
	s20 := series(20, 0, 1)
	a8, k5 := mixed(8, 5)
	a3, k3 := mixed(3, 3)
	a2, k4 := mixed(2, 4)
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
		{"the owner's default, 100: 20 backups all stay", s20, 100, nil},
		{"kept-until-deleted ones count too", append(append([]BackupInfo{}, a8...), k5...), 10, a8[5:]},
		{"kept-until-deleted alone at the number: the newest automatic one stays", append(append([]BackupInfo{}, a3...), k3...), 3, a3[1:]},
		{"kept-until-deleted alone over the number: only older automatic ones go", append(append([]BackupInfo{}, a2...), k4...), 3, a2[1:]},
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

// The owner's example (NF8): number 5, a new backup over it: the oldest
// automatic one goes; kept-until-deleted ones stay.
func TestPlanRetention_OwnersExample(t *testing.T) {
	auto := series(4, 0, 1) // the newest is the one just made
	all := append(append([]BackupInfo{}, auto...), bk("manual", 2.5, 50), bk(UploadedReason, 10, 51))
	got := PlanRetention(all, RetentionPolicy{Count: 5})
	if len(got) != 1 || got[0].Name != auto[3].Name {
		t.Fatalf("want only the oldest automatic backup deleted, got %v", names(got))
	}
}

func TestKeptOverNumber(t *testing.T) {
	a2, k4 := mixed(2, 4)
	if n := KeptOverNumber(append(append([]BackupInfo{}, a2...), k4...), RetentionPolicy{Count: 3}); n != 5 {
		t.Fatalf("4 kept + the newest automatic over 3: got %d left over, want 5", n)
	}
	if n := KeptOverNumber(series(20, 0, 1), RetentionPolicy{Count: 3}); n != 0 {
		t.Fatalf("automatic backups only: the clean-up brings them within the number, got %d", n)
	}
}

func TestPlanRetentionNeverDeletesProtected(t *testing.T) {
	var all []BackupInfo
	for i, r := range []string{PreV3MigrationReason, "manual", UploadedReason, "my-custom-reason", "something-unknown", "pre-restore", "pre-factory-reset"} {
		all = append(all, bk(r, 400+float64(i), 100+i)) // very old
	}
	all = append(all, series(8, 0, 1)...)
	got := PlanRetention(all, RetentionPolicy{Count: 3})
	for _, d := range got {
		if IsProtectedBackup(d.Name) {
			t.Fatalf("protected backup deleted: %s", d.Name)
		}
	}
	if len(got) != 7 {
		t.Fatalf("%d deleted, want 7 (every automatic one but the newest)", len(got))
	}
	// A name HOPS doesn't recognise is protected (the safe reading).
	if !IsProtectedBackup("hops-backup-weird.db") {
		t.Fatal("unrecognised name not protected")
	}
	for _, r := range []string{"startup", "pre-config-update"} {
		if IsProtectedBackup(bk(r, 1, 1).Name) {
			t.Errorf("%s should be auto-deletable", r)
		}
	}
	// The safety backups taken when you click Restore or Factory reset are your own action: kept (Task 169).
	for _, r := range []string{"pre-restore", "pre-factory-reset"} {
		if !IsProtectedBackup(bk(r, 1, 1).Name) {
			t.Errorf("%s must be protected", r)
		}
	}
	if IsProtectedBackup("hops-backup-2026-01-01_00-00-00-3_startup.db") {
		t.Error("collision-suffixed startup backup not recognised")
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
		if d.Reason != "one of the oldest automatic backups; HOPS keeps 8 backups in all" {
			t.Errorf("unexpected reason %q", d.Reason)
		}
	}
	if len(got) != 12 {
		t.Fatalf("%d deleted, want 12", len(got))
	}
}
