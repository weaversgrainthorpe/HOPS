package configdoc

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// Owner 2026-12-07 ("yes" to widening the grid-units guard), Ruling R4: a layout problem a reader can see names no grid
// size, cell, span or count of columns. Each is checked word for word, and none says a grid unit. (The layout rules'
// own words are the store's: store/layout_rules_test.go.)

var gridUnit = regexp.MustCompile(`\d\s*[×x]\s*\d|(?i)\bcells?\b|\bspan\b|\d+-column`)

func problemsOf(t *testing.T, err error) []string {
	t.Helper()
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *VerifyError", err)
	}
	for _, p := range ve.Problems {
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
	// A placement that isn't a whole number.
	tl := currentTile("t1", "medium", 0, 0)
	tl["placement"].(Obj)["x"] = 1.5
	hasProblem(t, problemsOf(t, VerifyDashboard(currentDash(tl))), `tab[0] "t" child[0] "t1": placement.x is 1.5, want a whole number`)

	// A tab whose grid isn't HOPS's.
	d := currentDash(currentTile("t1", "medium", 0, 0))
	d["tabs"].([]any)[0].(Obj)["root"].(Obj)["columns"] = 12
	hasProblem(t, problemsOf(t, VerifyDashboard(d)), `tab[0] "t": root columns is 12, want 48`)
	if strings.Contains(strings.Join(problemsOf(t, VerifyDashboard(d)), " "), "grid") {
		t.Errorf("the tab's problem still names the grid")
	}
}
