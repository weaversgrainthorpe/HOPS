package plainerr

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Review R24-10 (tenet 12, one wording): a message that points at HOPS's log for its technical side says so one way,
// LogsHaveReason ("Settings › Logs has the technical reason, until HOPS next restarts"), the more accurate one (R22-2's
// restart ruling). The older pointers that said the same ("Details are in Settings › Logs.", "(details in Settings ›
// Logs)") are gone, and the words are written once: in Go as the constant, in the browser as its twin LOGS_HAVE_REASON
// (lib/utils/reportWhere.ts). A next step that sends the reader there ("if it keeps happening, see Settings › Logs") is
// a step, not this statement, and stays.
//
// Review R26-4 (tenet 12, R29 7): "see Settings › Logs" is no step either: it names nothing the reader can do, and
// the lines are gone at the next restart. A message gives a real step instead (try again, reload, the place to change
// it) and, if it keeps happening, the one request for a report (IfItKeepsHappening, the browser's twin
// IF_IT_KEEPS_HAPPENING); or, where it only says where the reason is, LogsHaveReason.

// oldLogPointer is any of the older ways of pointing at the log.
var oldLogPointer = regexp.MustCompile(`(?i)details? (are |is )?in Settings › Logs`)

// seeTheLogs is the pointer that is no step (review R26-4), however it is cased or ended.
var seeTheLogs = regexp.MustCompile(`(?i)\bsee Settings › Logs\b`)

// logPointerWords are LogsHaveReason's own words, which only its definition and its browser twin may spell out.
const logPointerWords = "Settings › Logs has the technical reason"

// logPointerHomes are the two files that spell the words out.
var logPointerHomes = map[string]bool{"backend/internal/plainerr/plainerr.go": true, "frontend/src/lib/utils/reportWhere.ts": true}

// otherLogPointers lists, for one file, each line that points at the log in an older way or spells out the words
// instead of using the constant.
func otherLogPointers(rel, text string) []string {
	var bad []string
	for i, line := range strings.Split(text, "\n") {
		at := rel + ":" + strconv.Itoa(i+1) + ": " + strings.TrimSpace(line)
		t := strings.TrimSpace(line)
		comment := strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "<!--")
		if oldLogPointer.MatchString(line) {
			bad = append(bad, "an older log pointer: "+at)
		} else if !comment && seeTheLogs.MatchString(line) {
			bad = append(bad, "sends the reader to the log as a step (\"see Settings › Logs\"): "+at)
		} else if strings.Contains(line, logPointerWords) && !logPointerHomes[rel] {
			bad = append(bad, "spells out LogsHaveReason instead of using it: "+at)
		}
	}
	return bad
}

func TestEveryLogPointerIsSaidOneWay(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	files := 0
	for _, dir := range []string{"backend", filepath.Join("frontend", "src")} {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			name := d.Name()
			if d.IsDir() || strings.HasSuffix(name, "_test.go") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
				return nil
			}
			if !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".svelte") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files++
			rel, _ := filepath.Rel(repo, p)
			for _, bad := range otherLogPointers(filepath.ToSlash(rel), string(b)) {
				t.Error(bad)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 600 {
		t.Fatalf("read only %d files: the walk is wrong", files)
	}
	if got := Reason(errUnknown{}); got != LogsHaveReason {
		t.Errorf("Reason of an unknown cause = %q, want LogsHaveReason", got)
	}
}

type errUnknown struct{}

func (errUnknown) Error() string { return "something odd" }

// The scan finds what it is for, and lets the constant through.
func TestOtherLogPointersCanFail(t *testing.T) {
	for _, c := range []struct {
		rel, text string
		want      int
	}{
		{"x.go", `const a = "It failed. Details are in Settings › Logs."`, 1},
		{"x.go", `return "a read failed (details in Settings › Logs)"`, 1},
		{"x.go", `return "the details are in Settings › Logs"`, 1},
		{"x.ts", `'HOPS hit a problem. See Settings › Logs for what happened.'`, 1},
		{"x.go", `"Reload the page; if it keeps happening, see Settings › Logs."`, 1},
		{"x.go", `const SeeLogs = "See Settings › Logs."`, 1},
		{"x.go", `	// Reload the page; if it keeps happening, see Settings › Logs.`, 0},
		{"x.go", `"Reload the page; " + plainerr.IfItKeepsHappening + "."`, 0},
		{"x.svelte", `Settings › Logs has the technical reason, until HOPS next restarts.`, 1},
		{"x.go", `const a = "It failed. " + plainerr.LogsHaveReason + "."`, 0},
		{"backend/internal/plainerr/plainerr.go", `const LogsHaveReason = "Settings › Logs has the technical reason, until HOPS next restarts"`, 0},
	} {
		if got := otherLogPointers(c.rel, c.text); len(got) != c.want {
			t.Errorf("%s: got %v, want %d", c.text, got, c.want)
		}
	}
}

// The steps a message ends with (review R26-4): the one request for a report, built on ReportWithLogs.
func TestTheStepsEndInTheOneReportRequest(t *testing.T) {
	want := "if it keeps happening, please report it in " + ReportWhere + ", with what Settings › Logs shows (until HOPS next restarts)"
	if IfItKeepsHappening != want {
		t.Errorf("IfItKeepsHappening = %q, want %q", IfItKeepsHappening, want)
	}
	if TryAgain != "Try again; "+want+"." || ReloadAgain != "Reload the page; "+want+"." {
		t.Errorf("TryAgain = %q, ReloadAgain = %q", TryAgain, ReloadAgain)
	}
}
