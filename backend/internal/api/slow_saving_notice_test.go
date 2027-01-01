package api

import (
	"os"
	"path/filepath"
	"strings"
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
		"with --data and the folder's new place, on the line you start HOPS with, or in the service if you wrote one " +
		"yourself. In Docker, the steps are different. See The data folder in Installation & Deployment: the details, on HOPS's GitHub page (About HOPS links " +
		"to it)."
	if !n.Sticky || n.Level != "warning" || n.Text != want {
		t.Fatalf("%+v\nwant text %q", n, want)
	}
}

// Task 8.35: the guide that the notice names has that title, and in the section that it names, the step it is named for.
func TestTheSlowSavingNoticeNamesASectionThatSaysHow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "DEPLOY-DETAILS.md"))
	if err != nil {
		t.Fatal(err)
	}
	guide := string(b)
	if !strings.HasPrefix(guide, "# HOPS Installation & Deployment: the details\n") {
		t.Errorf("another title: %.80s", guide)
	}
	_, section, found := strings.Cut(guide, "\n## The data folder\n")
	section, _, _ = strings.Cut(section, "\n## ")
	if section = strings.Join(strings.Fields(section), " "); !found || !strings.Contains(section, "start HOPS with `--data` and its new place") ||
		!strings.Contains(section, "on the line you start HOPS with, or in the service if you wrote one yourself") {
		t.Errorf("the section doesn't say how:\n%s", section)
	}
	// Task 9.87: the notice sends Docker here too, and there the data is copied before the place is changed.
	copied, place := strings.Index(section, "cp -a /app/data/. /new/"), strings.Index(section, "line under `volumes:` in `docker-compose.yml`")
	if copied < 0 || place < copied {
		t.Errorf("the section doesn't have Docker's steps, the copy first:\n%s", section)
	}
	if text := slowSavingWords("/mnt/nas/hops"); !strings.Contains(text, "The data folder in Installation & Deployment: the details") {
		t.Errorf("the notice names another place: %s", text)
	}
}
