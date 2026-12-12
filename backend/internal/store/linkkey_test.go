package store

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/link_key_cases.json is THE "same address" rule: the browser's linkKey
// (frontend/src/lib/settings/onDashboards.ts) runs the same file (decision 16; 3.7c review S3).
func TestLinkKey_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/link_key_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Address string  `json:"address"`
			Key     *string `json:"key"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		want := ""
		if c.Key != nil {
			want = *c.Key
		}
		if got := LinkKey(c.Address); got != want {
			t.Errorf("%q: %q, want %q", c.Address, got, want)
		}
	}
}
