package configdoc

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

type upCase struct {
	In     string   `json:"in"`
	OK     bool     `json:"ok"`
	Ranges [][2]int `json:"ranges"`
	Error  string   `json:"error"`
}

func TestParseUpCodes_SharedCases(t *testing.T) {
	b, err := os.ReadFile("testdata/up_codes_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []upCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got, err := ParseUpCodes(c.In)
		if !c.OK {
			if err == nil {
				t.Errorf("%q: want an error, got %v", c.In, got)
			} else if !strings.Contains(err.Error(), c.Error) {
				t.Errorf("%q: error %q does not contain %q", c.In, err, c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.In, err)
			continue
		}
		if len(got) != len(c.Ranges) {
			t.Errorf("%q: got %v, want %v", c.In, got, c.Ranges)
			continue
		}
		for i, r := range got {
			if r.Lo != c.Ranges[i][0] || r.Hi != c.Ranges[i][1] {
				t.Errorf("%q: got %v, want %v", c.In, got, c.Ranges)
			}
		}
	}
}

func TestParseUpCodes_ReasonText(t *testing.T) {
	_, err := ParseUpCodes("299-200")
	if err == nil || err.Error() != `"299-200": the first number must not be bigger than the second` {
		t.Errorf("got %v", err)
	}
	// What was typed is shown as it was typed, as the page shows it (upCodes.ts; Task 9.43).
	if _, err := ParseUpCodes(`"é"`); err == nil || err.Error() != `""é"" isn't a code or range: use numbers like 404 or 200-299` {
		t.Errorf("got %v", err)
	}
}

// A tile's own wait goes as high as the global Wait for an answer for (and so a dashboard's, which has the same
// limits): one most, not two (owner, 2026-12-10: "yes"; schema batch #7).
func TestTileWaitMatchesTheGlobalSetting(t *testing.T) {
	d, ok := settings.Lookup(settings.KeyStatusCheckTimeoutSeconds)
	if !ok {
		t.Fatal("no global Wait for an answer for setting")
	}
	if MaxTileTimeoutSeconds != d.Max || d.Min != 1 {
		t.Errorf("a tile waits 1 to %d seconds; the global setting %v to %v", MaxTileTimeoutSeconds, d.Min, d.Max)
	}
}
