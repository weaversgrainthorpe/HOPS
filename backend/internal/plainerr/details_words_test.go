package plainerr

import (
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Owner, 2026-12-08: "failure technical details should go" (fix round 25): no screen shows a Details fold for a
// failure any more, so no message HOPS shows may send the reader to one ("Open Details to see why", "with the
// Details", "Details say why", "see the detail"…). Each message stands alone: how much it matters, what it means, and
// what to do and where (R29); the technical side is in HOPS's log. Discovery's "Details are in Settings › Logs" points
// at the log, not at a fold, and is not matched.
var pointsAtDetails = regexp.MustCompile(`(?i)\b(open details|with the details|see (the )?details?\b|details say|details below|` +
	`details to see|detail shown here|details are below|under details|behind details|(?-i:\bin Details\b))`)

func TestNoMessagePointsAtADetailsFold(t *testing.T) {
	root := filepath.Join("..", "..")
	files := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		rel, _ := filepath.Rel(root, p)
		for _, tk := range scan(filepath.ToSlash(rel), src) {
			if tk.tok != token.STRING {
				continue
			}
			v, err := strconv.Unquote(tk.lit)
			if err != nil {
				continue
			}
			if m := pointsAtDetails.FindString(v); m != "" {
				t.Errorf("%s: sends the reader to a Details fold that no longer exists (%q): %s", tk.at, m, v)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 100 {
		t.Fatalf("read only %d Go files: the walk didn't find HOPS's source", files)
	}
	t.Logf("read %d Go files", files)
}

// The pattern itself: it finds each way a message pointed at Details, and leaves the log pointers alone.
func TestPointsAtDetailsPattern(t *testing.T) {
	for _, s := range []string{"Open Details to see why", "please report it, with the Details below, in", "Details say why",
		"; Details say what HOPS found", "please report the detail shown here", "see the detail", "Its details are below",
		"(Details say where)", "open Details to see why"} {
		if !pointsAtDetails.MatchString(s) {
			t.Errorf("not matched: %q", s)
		}
	}
	for _, s := range []string{"Details are in Settings › Logs.", "The details are in Settings › Logs",
		"Settings › Logs has the technical reason, until HOPS next restarts", "see Settings › Logs",
		"The sign-in details are too long."} {
		if pointsAtDetails.MatchString(s) {
			t.Errorf("matched a log pointer: %q", s)
		}
	}
}
