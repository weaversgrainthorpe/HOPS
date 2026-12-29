package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 8.39: a start that makes a new HOPS beside backups from before says so to the signed-in admin (owner, 2026-12-29).

const startedAsNewLead = "HOPS started as a new HOPS (" + MomentMark + "), with only its Sample dashboards: its data folder held "

func startedAsNewWordsOf(subject string) ShownNotice {
	return Shown(NewNotice{Kind: "started-as-new", Subject: subject, At: 1764568800000})
}

func TestTheStartedAsNewNoticeSaysWhatWasFoundAndWhatToClick(t *testing.T) {
	const below = `on Settings › Backups, at the bottom, below "Files in the backups folder that aren't in the list above", click ` +
		`the down-arrow button (Download) on `
	const then = `. Then click Add a backup from a file, at the top of that page, and choose the file you downloaded. Then click ` +
		`the circular-arrow button (Restore) on its row in the list`
	const nothing = "If you meant to start again, there is nothing to do. If you expected your own dashboards, "
	several := func(n string) string {
		return startedAsNewLead + n + "backups from before, but no dashboards. " + nothing + "restore one of them: " + below +
			"the row of the one you want" + then
	}
	for subject, want := range map[string]string{
		"1":    startedAsNewLead + "1 backup from before, but no dashboards. " + nothing + "restore it: " + below + "its row" + then,
		"3":    several("3 "),
		"1234": several("1,234 "),
		"":     several(""),
		"-2":   several(""),
		"no-look": startedAsNewLead + "no dashboards. HOPS couldn't look in the backups folder there, so it doesn't know whether it holds backups from before. " +
			"Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where). If you expected your own dashboards, then " +
			"see whether there is a backup to restore: " + below + "the row of the one you want" + then,
	} {
		n := startedAsNewWordsOf(subject)
		if !n.Known || n.Info || n.About != AboutInstall {
			t.Fatalf("%q: %+v", subject, n)
		}
		if n.Words != want {
			t.Errorf("%q:\ngot\n%s\nwant\n%s", subject, n.Words, want)
		}
	}
}

// Every place and button the notice names is on Settings › Backups, in the page's own words.
func TestTheStartedAsNewNoticeNamesWhatThePageShows(t *testing.T) {
	src := filepath.Join("..", "..", "..", "frontend", "src", "lib")
	read := func(parts ...string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(append([]string{src}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	page, buttons := read("components", "admin", "BackupsPanel.svelte"), read("utils", "backupRetention.ts")
	words := startedAsNewWordsOf("3").Words
	for _, name := range []struct{ said, in, source string }{
		{"Files in the backups folder that aren't in the list above", page, "Files in the backups folder that aren't in the list above"},
		{"Add a backup from a file", page, `label="Add a backup from a file"`},
		{"the down-arrow button (Download)", buttons, "DOWNLOAD_BUTTON = 'the down-arrow button (Download)'"},
		{"the circular-arrow button (Restore)", buttons, "RESTORE_BUTTON = 'the circular-arrow button (Restore)'"},
	} {
		if !strings.Contains(words, name.said) || !strings.Contains(name.in, name.source) {
			t.Errorf("%q: in the notice %v, on the page %v", name.said, strings.Contains(words, name.said), strings.Contains(name.in, name.source))
		}
	}
}

// A restore ends it: the notice was about the data the restore replaced, so it is never carried into the restored data.
func TestTheStartedAsNewNoticeNeverSurvivesARestore(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "")
	mustExec(t, live, `INSERT INTO notices (kind, subject, raised_at, count) VALUES ('started-as-new', '3', 80, 1)`)
	closeDB(t, live)
	mustCarry(t, f)
	db := openFile(t, f.staged, "")
	wantRows(t, db, `SELECT count(*) FROM notices WHERE kind = 'started-as-new'`, "0")
}

// A factory reset ends it too: the admin chose to start again. Its safety backup doesn't hold the notice either, so
// restoring that one never brings it back.
func TestAFactoryResetEndsTheStartedAsNewNotice(t *testing.T) {
	f := resetFixture(t)
	mustExec(t, f.db, `INSERT INTO notices (kind, subject, raised_at, count) VALUES ('started-as-new', '3', 80, 1), ('restore-recovered', 'applied', 81, 1)`)
	done, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, f.db, `SELECT kind FROM notices`, "restore-recovered") // only that one: the others aren't about what was reset
	plain := filepath.Join(t.TempDir(), "plain.db")
	if err := gunzipTo(filepath.Join(f.s.Dir(), done.SafetyBackup), plain, 0); err != nil {
		t.Fatal(err)
	}
	made := openFile(t, plain, "")
	wantRows(t, made, `SELECT count(*) FROM notices WHERE kind = 'started-as-new'`, "0")
}
