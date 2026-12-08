package hopstime

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// testdata/date_time_cases.json is THE look of a moment: the browser's formatDate (frontend/src/lib/utils/dateTime.ts)
// runs the same file, so a report's file says each moment exactly as the notice on screen does (review r28-29, R29-3).
func TestFormatMoment_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/date_time_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct{ At, Zone, Shape, Style, Text string } `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	was := Current()
	defer Restore(was)
	for _, c := range table.Cases {
		ApplyWith(c.Zone, "", "test")
		if Current().Name != c.Zone {
			t.Fatalf("zone %q not applied", c.Zone)
		}
		at, err := time.Parse(time.RFC3339Nano, c.At)
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatMoment(at, c.Shape, c.Style); got != c.Text {
			t.Errorf("%s %s %s %s: %q, want %q", c.At, c.Zone, c.Shape, c.Style, got, c.Text)
		}
	}
}
