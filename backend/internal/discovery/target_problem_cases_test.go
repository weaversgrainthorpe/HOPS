package discovery

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// testdata/target_problem_cases.json is THE shared cases of what is wrong with a scan's targets, and in which words:
// the New scan page's targetsProblem (frontend/src/lib/settings/discoveryTargets.ts) runs the same file.
func TestScanTargets_SharedProblems(t *testing.T) {
	raw, err := os.ReadFile("testdata/target_problem_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Own   []string `json:"own"`
		Cases []struct {
			Targets string `json:"targets"`
			Problem string `json:"problem"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 || len(table.Own) == 0 {
		t.Fatal("no cases")
	}
	withOwnNetworks(t, table.Own...)
	if own, err := OwnIPv4Networks(); err != nil || !slices.Equal(own, table.Own) {
		t.Fatalf("OwnIPv4Networks = %v %v, want %v", own, err, table.Own)
	}
	for _, c := range table.Cases {
		err := ValidateTargets(c.Targets)
		if err == nil {
			err = CheckHomeTargets(c.Targets)
		}
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.Problem {
			t.Errorf("%q:\n got %q\nwant %q", c.Targets, got, c.Problem)
		}
	}
}
