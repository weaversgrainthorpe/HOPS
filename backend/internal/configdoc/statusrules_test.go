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
}

func TestTileRules_ReadsFields(t *testing.T) {
	r := TileRules(Obj{"statusCheck": Obj{"timeoutSeconds": 7.0, "upCodes": "200-299, 404", "mustContain": "ok"}})
	if r.TimeoutSeconds != 7 || r.MustContain != "ok" || len(r.UpCodes) != 2 || r.UpCodes[1] != (CodeRange{404, 404}) {
		t.Errorf("got %+v", r)
	}
	if z := TileRules(Obj{}); z.TimeoutSeconds != 0 || z.UpCodes != nil || z.MustContain != "" {
		t.Errorf("no statusCheck: got %+v", z)
	}
	if z := TileRules(Obj{"statusCheck": Obj{"timeoutSeconds": 121, "upCodes": "abc", "mustContain": 5}}); z.TimeoutSeconds != 0 || z.UpCodes != nil || z.MustContain != "" {
		t.Errorf("invalid stored values must be ignored: got %+v", z)
	}
	if r := TileRules(Obj{"statusCheck": Obj{"timeoutSeconds": 120}}); r.TimeoutSeconds != 120 {
		t.Errorf("a wait of 120 seconds (the most, as the global setting's) is ignored: got %+v", r)
	}
	if r := TileRules(Obj{"statusCheck": Obj{"timeoutSeconds": 12}}); r.TimeoutSeconds != 12 {
		t.Errorf("int timeout: got %+v", r)
	}
}

func TestVerifyDashboard_StatusCheckRules(t *testing.T) {
	mk := func(sc Obj) Obj {
		d := showcaseDash(t, "r1")
		tile := d["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)[0].(Obj)
		tile["statusCheck"] = sc
		d["settings"] = Obj{"statusChecksEnabled": nil, "statusCheckIntervalMinutes": nil, "statusCheckTimeoutSeconds": nil,
			"editIdleTimeoutMinutes": nil, "animatedFolderBackgrounds": nil}
		return d
	}
	bad := []struct {
		name string
		sc   Obj
		want []string
	}{
		{"timeout 0", Obj{"timeoutSeconds": 0}, []string{"statusCheck.timeoutSeconds"}},
		{"timeout 121", Obj{"timeoutSeconds": 121}, []string{"statusCheck.timeoutSeconds"}},
		{"timeout 1.5", Obj{"timeoutSeconds": 1.5}, []string{"statusCheck.timeoutSeconds"}},
		{"timeout string", Obj{"timeoutSeconds": "10"}, []string{"statusCheck.timeoutSeconds"}},
		{"upCodes number", Obj{"upCodes": 200}, []string{"statusCheck.upCodes"}},
		{"upCodes bad", Obj{"upCodes": "299-200"}, []string{"statusCheck.upCodes", "the first number must not be bigger"}},
		{"mustContain number", Obj{"mustContain": 5}, []string{"statusCheck.mustContain"}},
		{"mustContain blank", Obj{"mustContain": "   "}, []string{"statusCheck.mustContain"}},
		{"mustContain long", Obj{"mustContain": strings.Repeat("é", MaxMustContainRunes+1)}, []string{"statusCheck.mustContain"}},
	}
	for _, c := range bad {
		wantProblem(t, VerifyDashboard(mk(c.sc)), c.want...)
	}
	good := []Obj{
		{"timeoutSeconds": nil, "upCodes": nil, "mustContain": nil},
		{"timeoutSeconds": 120, "upCodes": "200-299, 404", "mustContain": strings.Repeat("é", MaxMustContainRunes)},
		{"timeoutSeconds": 1, "upCodes": ""},
	}
	for i, sc := range good {
		if err := VerifyDashboard(mk(sc)); err != nil {
			t.Errorf("good[%d]: %v", i, err)
		}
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
