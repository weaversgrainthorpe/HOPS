package helpers

import (
	"strings"
	"testing"
)

// A run's end reason, as the helper words it, can name the computer's HOPS actions folder (with the account's name
// in its path) and the helper's log file. A signed-out viewer is given what happened in their words, without either;
// the admin, signed in, keeps the helper's whole reason (Task 5.A5b, pen test B6). HOPS's own reasons (lost,
// offline) name only the tile's computer, which the viewer already sees, so they stay.
func TestASignedOutViewerSeesNoFolderOrLogPathInARunsEnd(t *testing.T) {
	const folder = "/home/someone/hops-actions"
	const logPath = "/home/someone/.config/hops-helper/helper.log"
	for _, c := range []struct {
		name, status, reason string
		viewerKeeps          bool
	}{
		{"could not start", "could-not-start", "The HOPS actions folder " + folder + " can be changed by other users. " +
			"The HOPS helper's log, " + logPath + " on that computer, says why.", false},
		{"missing action", "missing-action", "say-hello.sh is no longer in the HOPS actions folder (" + folder + ").", false},
		{"failed", "failed", "The HOPS helper couldn't tell how the script ended. The HOPS helper's log, " + logPath +
			" on that computer, says why.", false},
		{"stopped", "stopped", "Some of the script's processes couldn't be stopped; the HOPS helper's log, " + logPath +
			" on that computer, says why.", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, show := range []bool{false, true} {
				g := newRig(t)
				tile := g.tile("t1")
				tile.ShowOutput = show
				id := g.start(t, tile)
				anon, admin := Caller{SignedIn: false}, Caller{SignedIn: true}
				_, liveAnon, cancelAnon, err := g.runs.Subscribe(id, anon, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer cancelAnon()
				_, liveAdmin, cancelAdmin, err := g.runs.Subscribe(id, admin, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer cancelAdmin()
				g.runs.Accept(g.id, []ReportEvent{{RunID: id, Seq: 1, Kind: "end",
					End: &EndInfo{Status: c.status, DurationMs: 5, Reason: c.reason}}})

				var anonEnds, adminEnds []*EndInfo
				for e := range liveAnon {
					anonEnds = append(anonEnds, e.End)
				}
				for e := range liveAdmin {
					adminEnds = append(adminEnds, e.End)
				}
				evs, _, cancel, err := g.runs.Subscribe(id, anon, 0)
				if err != nil {
					t.Fatal(err)
				}
				cancel()
				for _, e := range evs {
					anonEnds = append(anonEnds, e.End)
				}
				for _, ri := range g.runs.Visible("home", anon) {
					anonEnds = append(anonEnds, ri.End)
				}
				for _, e := range replay(t, g, id, 0) {
					adminEnds = append(adminEnds, e.End)
				}
				for _, ri := range g.runs.Visible("home", admin) {
					adminEnds = append(adminEnds, ri.End)
				}
				if len(anonEnds) != 3 || len(adminEnds) != 3 {
					t.Fatalf("show output %v: %d ends for the viewer, %d for the admin, want 3 each", show, len(anonEnds), len(adminEnds))
				}
				for _, e := range anonEnds {
					if e == nil || e.Status != c.status {
						t.Fatalf("show output %v: viewer's end %+v, want status %s", show, e, c.status)
					}
					if strings.Contains(e.Reason, "/home/") || strings.Contains(e.Reason, "someone") || strings.Contains(e.Reason, "helper.log") {
						t.Errorf("show output %v: the viewer is shown %q", show, e.Reason)
					}
					if c.status == "could-not-start" && !strings.Contains(e.Reason, "admin") {
						t.Errorf("show output %v: the viewer's reason %q doesn't say who can see why", show, e.Reason)
					}
				}
				for _, e := range adminEnds {
					if e == nil || e.Reason != c.reason {
						t.Errorf("show output %v: the admin is shown %+v, want the helper's whole reason", show, e)
					}
				}
			}
		})
	}

	// HOPS's own reason (the helper restarted) names only the computer: everyone sees it.
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "x")})
	g.runs.Hello(g.id, nil, 0)
	for _, by := range []Caller{{SignedIn: false}, {SignedIn: true}} {
		l := g.runs.Visible("home", by)
		if len(l) != 1 || l[0].RunID != id || l[0].End == nil || l[0].End.Reason != lostReason("pgdev") {
			t.Errorf("signed in %v: %+v, want HOPS's own lost reason", by.SignedIn, l)
		}
	}
}

// Task 7.25: the run bar shows a failed run's reason, so the one HOPS gives when a helper reports an end without
// saying how it ended says what that means for the person and what to do.
func TestAnEndWithoutAStatusSaysWhatToDo(t *testing.T) {
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	g.runs.Accept(g.id, []ReportEvent{{RunID: id, Seq: 1, Kind: "end", End: &EndInfo{}}})
	const want = "The HOPS helper said the script ended, but not how, so HOPS can't say whether it worked. Check on that computer whether it did its job."
	l := g.runs.Visible("home", Caller{SignedIn: true})
	if len(l) != 1 || l[0].End == nil || l[0].End.Status != "failed" || l[0].End.Reason != want {
		t.Errorf("end %+v, want failed with %q", l, want)
	}
}
