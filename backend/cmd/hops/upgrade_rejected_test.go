package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The owner's rule (2026-12-08): an upgrade that can't be made is rejected; the data is left as it was, and the HOPS
// the admin had before still opens it. Such a start ends on the "can't start" page, in the upgrade's own words (review R26-1: never "HOPS couldn't read its settings", which is what main said when it went on
// to open the settings of data still in its older form).

// pageText is everything the "can't start" page shows for u.
func pageText(u *safemode.UnsafeStartError) string {
	return u.Lead + " " + u.What + " " + strings.Join(u.Steps, " ")
}

// Older (3.1) data whose upgrade fails (here: the safety backup before it can't be made, as something that isn't a
// folder is where the backups go): the start is refused on the page, in the upgrade's words, and the data is still in
// its older form.
func TestAFailedUpgradeOfOlderDataShowsTheUpgradesOwnWords(t *testing.T) {
	dbPath := olderData(t, fixtureDoc(t, "v2_basic.v31.json"))
	dir := filepath.Dir(dbPath)
	if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe == nil {
		t.Fatalf("not refused: the start goes on to open the settings of unconverted data: %+v", sw.Outcome)
	}
	shown := pageText(sw.Unsafe)
	for _, want := range []string{"HOPS couldn't make the backup before the upgrade", "put that right, then start HOPS again"} {
		if !strings.Contains(shown, want) {
			t.Errorf("the page lacks the upgrade's words %q: %q", want, shown)
		}
	}
	for _, never := range []string{"couldn't read its settings", "Settings ›", "Restore"} {
		if strings.Contains(shown, never) {
			t.Errorf("the page says %q: %q", never, shown)
		}
	}
	if f := formOf(t, dbPath); f == "" || f == "new" {
		t.Fatalf("the data was changed: form %q", f)
	}
}

// Task 8.62: older (3.1) data in a database that is really damaged (one of its pages is overwritten): the page says that
// it is damaged and what to do, never that the disk may be full, and the start changes nothing.
func TestAnUpgradeOfADamagedDatabaseSaysSoOnThePage(t *testing.T) {
	const hops2, hops3 = "/blob/v2.2.1/DEPLOY.md#database-issues", "/blob/v3.1.0/DEPLOY.md#database-problems"
	for name, c := range map[string]struct{ doc, guide, notGuide string }{
		"HOPS 2": {"v2_basic.json", hops2, hops3},
		"HOPS 3": {"v2_basic.v31.json", hops3, hops2},
	} {
		t.Run(name, func(t *testing.T) {
			dbPath := olderData(t, fixtureDoc(t, c.doc))
			db, err := sqlitefile.Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			var page, size int64
			if err := db.QueryRow(`SELECT rootpage FROM sqlite_master WHERE type = 'table' AND name = 'icons'`).Scan(&page); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(dbPath, os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteAt(bytes.Repeat([]byte{0xff}, int(size)), (page-1)*size); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			sw := runStart(t, filepath.Dir(dbPath), "3.2.0")
			if sw.Unsafe == nil {
				t.Fatalf("not refused: %+v", sw.Outcome)
			}
			if want := "HOPS can't start: Your HOPS database is damaged, so HOPS couldn't make the backup before the upgrade and didn't change your data."; sw.Unsafe.Lead != want {
				t.Errorf("lead:\n got %q\nwant %q", sw.Unsafe.Lead, want)
			}
			shown := pageText(sw.Unsafe)
			for _, want := range []string{"Start the HOPS you had before again, and restore a recent backup in it.", "Then upgrade again.", c.guide} {
				if !strings.Contains(shown, want) {
					t.Errorf("the page lacks %q: %q", want, shown)
				}
			}
			if strings.Contains(shown, c.notGuide) {
				t.Errorf("the page names the guide of another HOPS (%s): %q", c.notGuide, shown)
			}
			if strings.Contains(shown, "full disk") {
				t.Errorf("the page blames the disk: %q", shown)
			}
			if f := formOf(t, dbPath); f == "" || f == "new" {
				t.Fatalf("the data was changed: form %q", f)
			}
		})
	}
}

// Dashboards in no form any HOPS wrote: rejected on the "can't start" page, where nothing is served: its words never
// send the admin to a Settings page or to Restore; they say the HOPS the admin had before still opens the data, and
// ask for a report with where HOPS's log is (owner, 2026-12-08).
func TestTheRejectionOfUnknownDataSaysWhatToDo(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlitefile.Open(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT); INSERT INTO config VALUES (1, 'not json')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe == nil {
		t.Fatalf("not refused: %+v", sw.Outcome)
	}
	shown := pageText(sw.Unsafe)
	if strings.Contains(shown, "Settings ›") || strings.Contains(shown, "Restore") {
		t.Fatalf("the page points at what it can't do: %q", shown)
	}
	for _, want := range []string{"HOPS couldn't read your saved dashboards", "Start the HOPS you had before again: it still opens your data.",
		"Please report it at https://github.com/weaversgrainthorpe/HOPS/issues, with HOPS's log: the Installation & Deployment Guide, Logs, says where it is."} {
		if !strings.Contains(shown, want) {
			t.Errorf("the page lacks %q: %q", want, shown)
		}
	}
	if n := strings.Count(strings.ToLower(shown), "report"); n != 1 {
		t.Errorf("asks for a report %d times: %q", n, shown)
	}
}
