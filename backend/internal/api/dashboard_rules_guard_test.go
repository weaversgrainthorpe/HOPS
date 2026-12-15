package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	for _, tc := range cases {
		d := v3BodyOldForB5e(t, c, "d2")
		rev := d["revision"]
		d[tc.Field] = tc.Value
		code, resp := v3PutOldForB5e(c, "d2", d, rev)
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
	for seg := range reservedDashboardSegments {
		if !inTable[seg] {
			t.Errorf("reserved segment %q has no case in testdata/dashboard_name_path_rules.json", seg)
		}
	}
	for seg := range inTable {
		if !reservedDashboardSegments[seg] {
			t.Errorf("the table reserves %q, which the server does not", seg)
		}
	}
	if !strings.Contains(fmt.Sprint(loadRuleCases(t)), fmt.Sprintf("longer than %d characters", MaxDashboardNameRunes)) {
		t.Errorf("the table does not check the %d-character name limit", MaxDashboardNameRunes)
	}
}
