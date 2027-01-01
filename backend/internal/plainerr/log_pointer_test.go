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

// otherPointer is every other way of pointing at the log (review R27-3): "Settings › Logs says/has/lists/names …",
// "… is in Settings › Logs", "see HOPS's log" or "see the log", "open Settings › Logs". A line that only says where the
// reason is uses LogsHaveReason; a step is a real one, with IfItKeepsHappening (or, where Settings may not open,
// ReportWithLogFile).
var otherPointer = regexp.MustCompile(`(?i)Settings › Logs (says|has|lists|names)\b|\bis in Settings › Logs|\bsee (HOPS's |the )?logs?\b|\bopen Settings › Logs`)

// reportByHand is IfItKeepsHappening's request written out by hand instead of using it (review R27-3).
var reportByHand = regexp.MustCompile(`with what Settings › Logs shows`)

// logCommands are the commands that show HOPS's log on its computer: no page of HOPS shows them (review R27-3); the
// Logs section of Installation & Deployment: the details has them (LogFileWhere). A page can't know how its HOPS was installed.
var logCommands = regexp.MustCompile(`journalctl|docker logs`)

// installCommand is the folder of `hops install`. It is typed in a terminal on HOPS's own computer and has just made
// the service itself, so it knows the line and gives it (the owner's rule: an instruction says exactly what to type and
// where); it also runs the command to read the log. Only logCommands is let through there, nothing else.
const installCommand = "backend/internal/selfinstall/"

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
		} else if strings.Contains(line, logPointerWords) {
			if !logPointerHomes[rel] {
				bad = append(bad, "spells out LogsHaveReason instead of using it: "+at)
			}
		} else if !comment && otherPointer.MatchString(line) {
			bad = append(bad, "points at the log another way (use LogsHaveReason, or a step with IfItKeepsHappening): "+at)
		} else if !comment && reportByHand.MatchString(line) && !logPointerHomes[rel] {
			bad = append(bad, "writes IfItKeepsHappening's request out by hand: "+at)
		} else if !comment && logCommands.MatchString(line) && !strings.HasPrefix(rel, installCommand) {
			bad = append(bad, "shows a command for the log on screen (say LogFileWhere instead): "+at)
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
		// Review R27-3: the other spellings.
		{"x.ts", `"click Edit icon. Settings › Logs says why HOPS couldn't read them."`, 1},
		{"x.go", `return "… import the new file. Where each problem is in the file is in Settings › Logs"`, 1},
		{"x.go", `"Settings › Logs has what it said, until HOPS next restarts."`, 1},
		{"x.go", `Reason: reason + " (the list is in Settings › Logs)"}`, 1},
		{"x.go", `" HOPS won't try again by itself. Fix what Settings › Logs names (for example, free up disk space)"`, 1},
		{"x.go", `"HOPS couldn't check this line. See HOPS's log (Settings › Logs)."`, 1},
		{"x.go", `writeCode(w, 500, "server-error", "HOPS couldn't rename it. See HOPS's log.")`, 1},
		{"x.svelte", `<p>Sign in and open Settings › Logs, or see the log on the computer running HOPS.</p>`, 1},
		{"x.svelte", "`If it doesn't finish, please report it in ${REPORT_WHERE}, with what Settings › Logs shows (until HOPS next restarts).`", 1},
		{"x.svelte", `The full log is kept on the computer running HOPS (Linux: journalctl -u hops; Docker: docker logs hops).`, 1},
		{"frontend/src/lib/utils/reportWhere.ts", "export const IF_IT_KEEPS_HAPPENING = `if it keeps happening, please report it in ${REPORT_WHERE}, with what Settings › Logs shows (until HOPS next restarts)`;", 0},
		{"x.ts", `'Settings › Logs shows how sending is going.'`, 0},
		// The install command is typed in a terminal on HOPS's own computer and made the service itself, so it gives
		// the line to type; a page of HOPS never does, and the other ways of pointing at the log stay refused there too.
		{"backend/internal/selfinstall/run_text.go", `log := "sudo journalctl -u " + service + " -n 50"`, 0},
		{"backend/internal/selfinstall/run_text.go", `say("HOPS couldn't start. See HOPS's log.")`, 1},
		{"backend/internal/api/x.go", `return "To see why, type: sudo journalctl -u hops -n 50"`, 1},
		{"backend/internal/selfinstalled/x.go", `return "To see why, type: sudo journalctl -u hops -n 50"`, 1},
		{"x.go", `	// the cause is in Settings › Logs, never in the answer`, 0},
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

// Review R27-2 (tenet 12): the plain words for a failed connection are written once, here, and every place that says
// one (the tile badge, Check all links and Dead links, the Inside HOPS check, Discovery, syslog) uses them.
func TestNetWordsAreWrittenOnce(t *testing.T) {
	phrases := []string{"nothing is listening at that address", "cut the connection off before it answered",
		"can't reach that address from the computer it runs on", "the name couldn't be found", "the name couldn't be looked up"}
	repo := filepath.Join("..", "..", "..")
	files := 0
	err := filepath.WalkDir(filepath.Join(repo, "backend"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		rel, _ := filepath.Rel(repo, p)
		if filepath.ToSlash(rel) == "backend/internal/plainerr/plainerr.go" {
			return nil
		}
		for i, line := range strings.Split(string(b), "\n") {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "//") {
				continue
			}
			for _, ph := range phrases {
				if strings.Contains(line, ph) {
					t.Errorf("%s:%d spells out %q instead of using plainerr's words", filepath.ToSlash(rel), i+1, ph)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 300 {
		t.Fatalf("read only %d files: the walk is wrong", files)
	}
}
