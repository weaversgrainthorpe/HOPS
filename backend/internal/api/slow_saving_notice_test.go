package api

import (
	"testing"
	"time"
)

// A start whose data folder wouldn't take SQLite's fast way of saving (WAL: a network share, say) is a sticky warning
// for the admin, in plain words with the folder and what to do (3.1's notice, its words rewritten: controller ruling
// 2026-12-16); a start that got it says nothing.
func TestASlowSavingDataFolderIsANotice(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	find := func() *notice {
		for _, n := range r.tablesNoticeList(time.Now()) {
			if n.ID == "data-folder-slow-saving" {
				return &n
			}
		}
		return nil
	}
	if n := find(); n != nil {
		t.Fatalf("a start that got WAL: %+v", n)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{SlowSavingFolder: r.config.DataDir})
	n := find()
	if n == nil {
		t.Fatal("a start without WAL: no notice")
	}
	want := "HOPS is running slower than it should: its data folder (" + r.config.DataDir + ") doesn't let it save the " +
		"quick way it normally does, which usually means the folder is on a network share, so pages can wait while HOPS " +
		"saves. Nothing is lost. To fix it: stop HOPS, move the data folder to a disk in this computer, and start HOPS " +
		"with --data and the folder's new place (for a service, in its service file; for Docker, as its volume): the " +
		"Installation & Deployment Guide's \"The data folder\" and \"Running as a system service\" sections say how."
	if !n.Sticky || n.Level != "warning" || n.Text != want {
		t.Fatalf("%+v\nwant text %q", n, want)
	}
}
