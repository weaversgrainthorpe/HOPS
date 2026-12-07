package configdoc

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// Owner 2026-12-07 ("yes" to widening the grid-units guard), Ruling R4: a layout problem a reader can see names no grid
// size, cell, span or count of columns. Each is checked word for word, and none says a grid unit.

var gridUnit = regexp.MustCompile(`\d\s*[×x]\s*\d|(?i)\bcells?\b|\bspan\b|\d+-column`)

func problemsOf(t *testing.T, err error) []string {
	t.Helper()
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *VerifyError", err)
	}
	for i, p := range ve.Problems {
		// Only a problem in plain words reaches the reader as it is (the rest go to the log: review r17, R17-2), so only
		// those are logged for the "Every line" list.
		if i < len(ve.Plain) && ve.Plain[i] {
			t.Logf("SAVE refusal: %s", p)
		}
		if gridUnit.MatchString(p) {
			t.Errorf("a problem says a grid unit: %s", p)
		}
	}
	return ve.Problems
}

func hasProblem(t *testing.T, problems []string, want string) {
	t.Helper()
	for _, p := range problems {
		if p == want {
			return
		}
	}
	t.Errorf("want the problem %q, got %q", want, problems)
}

func TestLayoutProblemsSayNoGridUnits(t *testing.T) {
	// A folder made too small for what's in it (a plain refusal: the reader sees it as it is).
	f := currentFolder("f1", 0, 0, 10, 8, inner(currentTile("t1", "large", 0, 0)))
	f["itemSizing"] = "own"
	f["name"] = "Tools"
	d := currentDash(f)
	d["tabs"].([]any)[0].(Obj)["name"] = "Main"
	hasProblem(t, problemsOf(t, VerifyDashboard(d)),
		`the folder "Tools" on the "Main" tab is too small for what's in it. Make it bigger, or open the dashboard, click the pencil in the top bar, then right-click the folder's title and choose Fit to contents.`)

	// A placement that isn't a whole number.
	tl := currentTile("t1", "medium", 0, 0)
	tl["placement"].(Obj)["x"] = 1.5
	hasProblem(t, problemsOf(t, VerifyDashboard(currentDash(tl))), `tab[0] "t" child[0] "t1": placement.x is 1.5, want a whole number`)

	// A placement past the tab's edge.
	tl = currentTile("t1", "medium", RootColumns-2, 0)
	hasProblem(t, problemsOf(t, VerifyDashboard(currentDash(tl))), `tab[0] "t" child[0] "t1": placement {"h":4,"w":4,"x":46,"y":0} is past the tab's edge`)

	// A tile at a size other than its Size's square.
	tl = currentTile("t1", "medium", 0, 0)
	tl["placement"].(Obj)["w"] = 3
	tl["placement"].(Obj)["h"] = 3
	hasProblem(t, problemsOf(t, VerifyDashboard(currentDash(tl))), `tab[0] "t" child[0] "t1": its placement isn't the square its size "medium" takes (only a note may be wider than its size)`)

	// A tab whose grid isn't HOPS's.
	d = currentDash(currentTile("t1", "medium", 0, 0))
	d["tabs"].([]any)[0].(Obj)["root"].(Obj)["columns"] = 12
	hasProblem(t, problemsOf(t, VerifyDashboard(d)), `tab[0] "t": root columns is 12, want 48`)
	if strings.Contains(strings.Join(problemsOf(t, VerifyDashboard(d)), " "), "grid") {
		t.Errorf("the tab's problem still names the grid")
	}
}
