package store

import (
	"context"
	"strings"
	"testing"
)

// Controller, 2026-12-06: lines that would read exactly the same (two tiles named "Untitled" in one folder, both
// with no address: the real messy fixture has them) are one line that names them all, each one's Details kept,
// and the lead counts the lines as shown.
func TestLinesThatReadTheSameAreOne(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_messy.v31.json")
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var n ShownNotice
	for _, x := range ns {
		if x.Kind == UpgradeNoticeKind {
			n = x
		}
	}
	seen := map[string]bool{}
	lookAt := 0
	for _, it := range n.Items {
		if seen[it.Words] {
			t.Errorf("two lines read the same: %q", it.Words)
		}
		seen[it.Words] = true
		if it.LookAt {
			lookAt++
		}
	}
	if lookAt != n.LookAt {
		t.Errorf("the lead counts %d to look at, the list shows %d", n.LookAt, lookAt)
	}
	const want = `Dashboard "Messy", tab "Mixed": each of the 2 tiles named "Untitled" in the folder "OutOfOrder" has no ` +
		`address, so clicking it opens nothing; each was kept as it was. To give each an address: open the dashboard, click ` +
		`the pencil in the top bar, then each tile's pencil, and fill in Address` // the step counts them (review 3.6c list r3, P5; r4, R4-6); the body too (r5, R5-3)
	var line NoticeItem
	for _, it := range n.Items {
		if it.Words == want {
			line = it
		}
	}
	if line.Words == "" {
		t.Fatalf("no line for both: %q", listing(t, in.db))
	}
	if strings.Count(line.Detail, "field url") != 2 {
		t.Errorf("each one's Details aren't kept: %q", line.Detail)
	}
}

// A line that names no tile or folder says how many it stands for, in the line itself (review 3.6c list fixes, M2).
func TestLinesThatReadTheSameWithNoThingNamed(t *testing.T) {
	c := Change{Kind: ChangeFileNotCarried, Field: "backups", Old: "x.txt"}
	items := alikeAsOne([]Change{c, {Kind: ChangeFileNotCarried, Field: "backups", Old: "y.txt"}})
	if len(items) != 1 || items[0].Words != "HOPS's data folder: 2 files in the backups folder aren't ones HOPS knows, so "+
		"HOPS doesn't use them; HOPS left them where they are (Details name them). Nothing to do" ||
		!strings.Contains(items[0].Detail, "x.txt") || !strings.Contains(items[0].Detail, "y.txt") {
		t.Fatalf("%+v", items)
	}
	// Lines about two backups name each by its time: never one line.
	b := Change{Kind: ChangeBackupUnreadable, Old: "a.db.gz", At: 1}
	if items := alikeAsOne([]Change{b, {Kind: ChangeBackupUnreadable, Old: "b.db.gz", At: 2}}); len(items) != 2 {
		t.Fatalf("%+v", items)
	}
}
