package helpers

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Task 9.95, H2: a helper's end status is taken only when it is one of the helper's own; any other is a run HOPS can't
// say worked ("failed", with the words for an end that doesn't say how), and the helper's text goes nowhere at length.

func TestAnEndStatusHOPSDoesntKnowIsAFailedRun(t *testing.T) {
	long := strings.Repeat("x", 300_000)
	// lost and no-answer are HOPS's own to say, and their reasons are shown to everyone.
	for _, status := range []string{long, "exploded", "Finished", StatusLost, StatusNoAnswer, StateRunning, ""} {
		t.Run(trunc(status, 20), func(t *testing.T) {
			rec := &recordHandler{}
			old := slog.Default()
			slog.SetDefault(slog.New(rec))
			defer slog.SetDefault(old)
			g := newRig(t)
			id := g.start(t, g.tile("t1"))
			g.runs.Accept(g.id, []ReportEvent{{RunID: id, Seq: 1, Kind: "end", End: &EndInfo{Status: status, Reason: "see /home/someone/helper.log"}}})
			for _, by := range []Caller{{}, {SignedIn: true}} {
				l := g.visible("home", by)
				evs, _, cancel, err := g.runs.Subscribe(id, by, 0)
				if err != nil || len(l) != 1 || l[0].End == nil || len(evs) != 1 {
					t.Fatalf("list %d, replay %d, %v", len(l), len(evs), err)
				}
				cancel()
				want := ""
				if by.SignedIn {
					want = "The HOPS helper said the script ended, but not how, so HOPS can't say whether it worked. Check on that computer whether it did its job."
				}
				if l[0].State != "failed" || evs[0].End.Status != "failed" || l[0].End.Reason != want || evs[0].End.Reason != want {
					t.Errorf("signed in %v: state %s, reason %q; want failed, %q", by.SignedIn, trunc(l[0].State, 40), l[0].End.Reason, want)
				}
			}
			if len(rec.recs) < 2 { // started, ended
				t.Errorf("%d log lines, want the run's start and end at least", len(rec.recs))
			}
			for _, r := range rec.recs {
				r.Attrs(func(a slog.Attr) bool {
					if n := len(a.Value.String()); n > 300 {
						t.Errorf("the log line %q has %d characters in %s", r.Message, n, a.Key)
					}
					return true
				})
			}
		})
	}
}

// The helper is a program of its own, so HOPS has its own list of the statuses: the two are the same.
func TestTheHelpersEndStatusesAreTheOnesHOPSTakes(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "helper", "internal", "runner", "runner.go"))
	if err != nil {
		t.Fatal(err)
	}
	var theirs []string
	for _, m := range regexp.MustCompile(`(?m)^\tStatus\w+\s*= "([a-z-]+)"$`).FindAllStringSubmatch(string(b), -1) {
		theirs = append(theirs, m[1])
	}
	ours := slices.Clone(helperStatuses)
	slices.Sort(ours)
	slices.Sort(theirs)
	if len(theirs) == 0 || !slices.Equal(ours, theirs) {
		t.Errorf("the helper's runner.go has the statuses %q, HOPS takes %q", theirs, ours)
	}
}
