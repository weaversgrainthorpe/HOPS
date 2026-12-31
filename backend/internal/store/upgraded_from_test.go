package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Review L1 (2026-12-09; the data rework's fundamentals, one place per fact): the release the data came from is a fact
// of the upgrade, not of each line. It is kept once, with the report (a notice_items fact, like its file's name), and
// every line that names it reads it from there: the backups line, folders closed, each folder's text colour.

// upgraded31 is a 3.1.0 install holding textColourDoc, upgraded at a start.
func upgraded31(t *testing.T) *oldInst {
	t.Helper()
	raw, err := json.Marshal(textColourDoc(t))
	if err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, "v3.1.0", "", `INSERT INTO config (id, data) VALUES (1, '`+strings.ReplaceAll(string(raw), "'", "''")+`')`)
	in.mustUpgrade()
	return in
}

func TestTheReleaseUpgradedFromIsKeptOnceWithTheReport(t *testing.T) {
	in := upgraded31(t)
	wantRows(t, in.db, `SELECT n.kind || ' ' || i.subject FROM notice_items i JOIN notices n ON n.id = i.notice_id
WHERE i.kind = '`+ItemUpgradedFrom+`'`, upgradeNoticeKind+" 3.1")
	// Never on a line: no column for it, and no line keeps it in its old or new value.
	wantRows(t, in.db, `SELECT count(*) FROM pragma_table_info('upgrade_changes') WHERE name = 'release'`, "0")
	wantRows(t, in.db, `SELECT count(*) FROM upgrade_changes WHERE kind IN ('`+ChangeTextColourShown+`', '`+
		ChangeInnerClosed+`') AND (old_value IS NOT NULL OR new_value IS NOT NULL)`, "0")
	// Each line still names it.
	for _, part := range []string{
		`the folder "Media" had a text colour saved that HOPS 3.1.0 never showed.`,
		"(HOPS 3.1.0 showed it as its folder tile anyway)",
		"where 3.1.0 had several",
	} {
		if !listed(t, in.db, part) {
			t.Errorf("no line says %q:\n%s", part, strings.Join(listing(t, in.db), "\n"))
		}
	}
	// It is never a line of its own.
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, ItemUpgradedFrom) || l == "3.1" {
			t.Errorf("the release is a line: %q", l)
		}
	}
}

// A converted older backup's restore report is raised again by its carry (writeRestoreReport), which replaces the
// report's other facts: the release stays, once, and its lines still name it.
func TestAConvertedRestoreKeepsTheReleaseItCameFrom(t *testing.T) {
	f := stageOldBackup(t)
	applied, err := ApplyRestore(context.Background(), f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	db := openLiveDB(t, f.dir)
	wantRows(t, db, `SELECT n.kind || ' ' || i.subject FROM notice_items i JOIN notices n ON n.id = i.notice_id
WHERE i.kind = '`+ItemUpgradedFrom+`'`, RestoreReportKind+" 3.1")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(restoreReportLines(t, ns), "\n")
	if !strings.Contains(all, "where 3.1.0 had several") {
		t.Errorf("the restore's backups line doesn't name 3.1:\n%s", all)
	}
	if strings.Contains(all, ItemUpgradedFrom) {
		t.Errorf("the release is a line:\n%s", all)
	}
}
