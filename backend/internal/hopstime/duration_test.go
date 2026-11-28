package hopstime

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// testdata/duration_cases.json is THE words for a length of time: the browser's formatDuration
// (frontend/src/lib/utils/dateTime.ts) runs the same file (decision 16).
func TestDurationWords_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/duration_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			MS    int64  `json:"ms"`
			Words string `json:"words"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		if got := DurationWords(time.Duration(c.MS) * time.Millisecond); got != c.Words {
			t.Errorf("%d ms: %q, want %q", c.MS, got, c.Words)
		}
	}
}
