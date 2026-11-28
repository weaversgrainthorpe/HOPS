package discovery

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/target_count_cases.json is THE scan-targets count's shared cases: the New scan page's
// copy (frontend/src/lib/settings/discoveryTargets.ts) runs the same file (decision 16).
func TestExpandTargets_SharedCounts(t *testing.T) {
	raw, err := os.ReadFile("testdata/target_count_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Targets string `json:"targets"`
			Count   int    `json:"count"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		hosts, err := expandTargets(c.Targets)
		if err != nil {
			t.Errorf("%q: %v", c.Targets, err)
			continue
		}
		if len(hosts) != c.Count {
			t.Errorf("%q: %d addresses, want %d", c.Targets, len(hosts), c.Count)
		}
	}
}
