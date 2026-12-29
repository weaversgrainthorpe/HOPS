package helpers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 8.40 (owner, 2026-12-29: "yes - tell the viewer something may still be running"): when a stop, by a click or by
// the time limit, couldn't end everything a script started, a signed-out viewer is told so in one fixed sentence.
// Nothing of the helper's own reason reaches them (R17); the signed-in admin keeps it whole.

const (
	viewerTold = "Some of what the script started may still be running. The admin of this HOPS sees why on this tile when signed in."

	helperLog = "the HOPS helper's log, /home/someone/.config/hops-helper/helper.log on that computer, says why."
	// The helper's reasons for a stopped or timed-out end, as its runner words them, in its order.
	helperLeft = "Some of the script's processes couldn't be stopped, so they may still be running on that computer. Check that " +
		"computer and stop them there; " + helperLog
	helperTidy = "The HOPS helper couldn't finish tidying up after this run, so a program the script left open on that computer " +
		"may close when the helper next stops or restarts; " + helperLog
	helperNote = "The HOPS helper couldn't clear its own note of this run. There's nothing to do: it checks the note again the " +
		"next time it starts; " + helperLog
)

// endsShown is a run's end with this status and reason as by is shown it everywhere: live, replayed and in the
// dashboard's list of runs.
func endsShown(t *testing.T, status, reason string, by Caller) []*EndInfo {
	t.Helper()
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	_, live, cancelLive, err := g.runs.Subscribe(id, by, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelLive()
	g.runs.Accept(g.id, []ReportEvent{{RunID: id, Seq: 1, Kind: "end", End: &EndInfo{Status: status, DurationMs: 5, Reason: reason}}})
	var out []*EndInfo
	for e := range live {
		out = append(out, e.End)
	}
	again, _, cancel, err := g.runs.Subscribe(id, by, 0)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	for _, e := range again {
		out = append(out, e.End)
	}
	for _, ri := range g.runs.Visible("home", by) {
		out = append(out, ri.End)
	}
	if len(out) != 3 {
		t.Fatalf("%d ends, want 3", len(out))
	}
	for _, e := range out {
		if e == nil || e.Status != status {
			t.Fatalf("end %+v, want status %s", e, status)
		}
	}
	return out
}

func TestAViewerIsToldWhenAStopLeftSomethingRunning(t *testing.T) {
	for _, c := range []struct{ name, status, reason, viewer string }{
		{"stopped, everything ended", "stopped", "", ""},
		{"stopped, something left", "stopped", helperLeft, viewerTold},
		{"time limit, everything ended", "timed-out", "", ""},
		{"time limit, something left", "timed-out", helperLeft, viewerTold},
		{"stopped, something left and the helper's own tidying failed", "stopped", helperLeft + " " + helperTidy + " " + helperNote, viewerTold},
		// The helper's own housekeeping isn't something left running: the viewer is told nothing, as before.
		{"stopped, only the helper's tidying failed", "stopped", helperTidy, ""},
		{"stopped, only the helper's note is left", "stopped", helperNote, ""},
		{"time limit, only the helper's note is left", "timed-out", helperNote, ""},
		// Only a stop is told this way: any other end is as before, whatever its reason begins with.
		{"failed", "failed", helperLeft, ""},
		{"finished", "finished", helperLeft, ""},
		{"missing action", "missing-action", helperLeft, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, e := range endsShown(t, c.status, c.reason, Caller{}) {
				if e.Reason != c.viewer {
					t.Errorf("the viewer is told %q, want %q", e.Reason, c.viewer)
				}
			}
			for _, e := range endsShown(t, c.status, c.reason, Caller{SignedIn: true}) {
				if e.Reason != c.reason {
					t.Errorf("the admin is told %q, want the helper's %q", e.Reason, c.reason)
				}
			}
		})
	}
}

// The helper is a program of its own, so it has its own copy of the words that begin that reason: the two are the same,
// and the helper's reason still begins with them.
func TestTheHelperBeginsItsLeftRunningReasonAsHOPSExpects(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "helper", "internal", "runner", "runner.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"const leftRunningWords = \"Some of the script's processes couldn't be stopped\"", "end.Reason = leftRunningWords + \""} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the helper's runner.go has no %q, so HOPS can't tell a viewer that a stop left something running", want)
		}
	}
	if !strings.HasPrefix(helperLeft, "Some of the script's processes couldn't be stopped") {
		t.Error("this test's own reason doesn't begin with those words")
	}
}
