package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The Edit dashboard dialog checks a changed name and address before anything is written
// (frontend/src/lib/utils/dashboardPath.ts), in the server's words. Both sides run the same table
// (testdata/dashboard_name_path_rules.json; the frontend's dashboardPath.test.ts reads it too), so
// the two can't drift apart unnoticed.
type ruleCase struct {
	Field    string `json:"field"`
	Value    string `json:"value"`
	Reserved string `json:"reserved"`
	Want     string `json:"want"`
}

func loadRuleCases(t *testing.T) []ruleCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/dashboard_name_path_rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cases []ruleCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("no cases in the shared rules table")
	}
	return doc.Cases
}

func TestDashboardNamePathRules_ServerMatchesSharedTable(t *testing.T) {
	cases := loadRuleCases(t)
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	for _, tc := range cases {
		d := v3Body(t, c, "d2")
		rev := d["revision"]
		d[tc.Field] = tc.Value
		code, resp := v3Put(c, "d2", d, rev)
		got := fmt.Sprint(resp)
		if tc.Want == "" {
			if code != 200 {
				t.Errorf("%s %q: want accepted, got %d %v", tc.Field, tc.Value, code, resp)
			}
			continue
		}
		if code == 200 || !strings.Contains(strings.ToLower(got), strings.ToLower(tc.Want)) {
			t.Errorf("%s %q: want refusal containing %q, got %d %v", tc.Field, tc.Value, tc.Want, code, resp)
		}
	}
}

// Every reserved first segment the server knows is in the table (so the frontend is checked for it).
func TestDashboardNamePathRules_TableCoversEveryReservedSegment(t *testing.T) {
	inTable := map[string]bool{}
	for _, tc := range loadRuleCases(t) {
		if tc.Reserved != "" {
			inTable[tc.Reserved] = true
		}
	}
	for seg := range configdoc.ReservedDashboardSegments {
		if !inTable[seg] {
			t.Errorf("reserved segment %q has no case in testdata/dashboard_name_path_rules.json", seg)
		}
	}
	for seg := range inTable {
		if !configdoc.ReservedDashboardSegments[seg] {
			t.Errorf("the table reserves %q, which the server does not", seg)
		}
	}
	if !strings.Contains(fmt.Sprint(loadRuleCases(t)), fmt.Sprintf("longer than %d characters", MaxDashboardNameRunes)) {
		t.Errorf("the table does not check the %d-character name limit", MaxDashboardNameRunes)
	}
}

// Create and Save as a new dashboard refuse the same addresses as a save, checked as sent (a leading space is never
// stored as "/ /x"), in the same words, and change nothing. Duplicate makes its address from the name
// (configdoc.AddressFromName), so it never takes one the rules refuse.
func TestDashboardAddressRulesOnCreateAndSaveAsNew(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, tc := range loadRuleCases(t) {
		if tc.Field != "path" || tc.Want == "" || strings.Contains(tc.Want, "already the address") {
			continue // a taken address is moved to a free one by Save as a new dashboard (TestTablesSaveAsNew…)
		}
		code, resp := c.do("POST", "/api/dashboards", map[string]any{"name": "New", "path": tc.Value})
		if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), tc.Want) {
			t.Errorf("create at %q: want 400 containing %q, got %d %v", tc.Value, tc.Want, code, resp)
		}
		d := v3Body(t, c, "d1")
		d["path"] = tc.Value
		code, resp = c.do("POST", "/api/dashboards", saveAsNewBody(d))
		if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), tc.Want) {
			t.Errorf("save as new at %q: want 400 containing %q, got %d %v", tc.Value, tc.Want, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "refused creates and saves as new")
}
