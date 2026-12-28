package plainerr

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Review R24-5 (R20 honest docs; owner, 2026-12-08: "failure technical details should go"): no guide promises a
// Details fold for a failure any more; the cause is in Settings › Logs, until HOPS next restarts. The CHANGELOG's
// released entries say what those releases did, so only its unreleased entry is read.

// docsDetailsFold is a guide's words for a Details fold: the bold label, or the review's own patterns.
var docsDetailsFold = regexp.MustCompile(`\*\*Details\*\*|\*Details\*`)

// detailsFoldsIn lists the lines of text that promise a Details fold.
func detailsFoldsIn(name, text string) []string {
	var bad []string
	for i, line := range strings.Split(text, "\n") {
		if docsDetailsFold.MatchString(line) || pointsAtDetails.MatchString(line) {
			bad = append(bad, name+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
		}
	}
	return bad
}

// unreleasedEntry is the CHANGELOG's first entry (the one being written), up to the next release's heading.
func unreleasedEntry(changelog string) string {
	first := strings.Index(changelog, "\n## [")
	if first < 0 {
		return ""
	}
	rest := changelog[first+1:]
	if !strings.Contains(rest[:strings.Index(rest, "\n")], "Unreleased") {
		return ""
	}
	if next := strings.Index(rest[1:], "\n## ["); next >= 0 {
		return rest[:next+1]
	}
	return rest
}

func TestNoGuidePromisesADetailsFold(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	read := 0
	for _, name := range []string{"README.md", "QUICKSTART.md", "USER_GUIDE.md", "DEPLOY.md", "DEPLOY-DETAILS.md", "CONTRIBUTING.md", "SECURITY.md", "CHANGELOG.md"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		read++
		text := string(b)
		if name == "CHANGELOG.md" {
			text = unreleasedEntry(text)
			if text == "" {
				continue
			}
		}
		for _, bad := range detailsFoldsIn(name, text) {
			t.Errorf("promises a Details fold that no longer exists: %s", bad)
		}
	}
	if read < 4 {
		t.Fatalf("read only %d guides: the path is wrong", read)
	}
}

// The scan finds what it is for, and leaves the log pointers alone.
func TestDetailsFoldsInCanFail(t *testing.T) {
	if got := detailsFoldsIn("x.md", "why, what to do, and **Details**; the backup's\nthe technical cause under **Details**."); len(got) != 2 {
		t.Errorf("%v", got)
	}
	if got := detailsFoldsIn("x.md", "**Settings › Logs** has the technical reason, until HOPS next restarts."); len(got) != 0 {
		t.Errorf("%v", got)
	}
	if e := unreleasedEntry("# Changelog\n\n## [3.2.0] - Unreleased — x\nnew **Details**\n## [3.1.0] - 2026-11-04\nold **Details**\n"); !strings.Contains(e, "new") || strings.Contains(e, "old") {
		t.Errorf("%q", e)
	}
}
