package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
)

// The detector dialog checks a detector before it sends it (frontend/src/lib/settings/detectorPatterns.ts,
// detectorRefusal), in the server's words: one wording for each rule (review 3.7b M2). Both sides run the same
// table (testdata/detector_save_rules.json; the browser's detectorPatterns.test.ts reads it too), so the two can't
// drift apart unnoticed.
type detectorRuleCase struct {
	Why        string         `json:"why"`
	Detector   map[string]any `json:"detector"`
	Want       string         `json:"want"`
	Edit       bool           `json:"edit"`
	ServerOnly bool           `json:"serverOnly"`
}

func TestDetectorSaveRules_ServerMatchesSharedTable(t *testing.T) {
	raw, err := os.ReadFile("testdata/detector_save_rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Base  map[string]any     `json:"base"`
		Cases []detectorRuleCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cases) == 0 || len(doc.Base) == 0 {
		t.Fatal("no cases in the shared detector rules table")
	}
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	for i, tc := range doc.Cases {
		body := map[string]any{}
		for k, v := range doc.Base {
			body[k] = v
		}
		// A name of its own for each case, so the saved ones never meet each other (the rules don't read it).
		body["name"] = fmt.Sprintf("Lab %d", i)
		for k, v := range tc.Detector {
			body[k] = v
		}
		method, path := http.MethodPost, detectorsPath
		if tc.Edit {
			code, out := c.do(http.MethodPost, detectorsPath, detectorBody(fmt.Sprintf("Kept %d", i)))
			ref, _ := out["ref"].(string)
			if code != http.StatusCreated || ref == "" {
				t.Fatalf("%s: making the detector to edit: %d %v", tc.Why, code, out)
			}
			method, path = http.MethodPut, detectorPath(ref)
		}
		code, out := c.do(method, path, body)
		if tc.Want == "" {
			if code != http.StatusOK && code != http.StatusCreated {
				t.Errorf("%s: want it saved, got %d %v", tc.Why, code, out)
			}
			continue
		}
		if got := errText(out); code != http.StatusBadRequest || got != tc.Want {
			t.Errorf("%s:\n got %d %q\nwant 400 %q", tc.Why, code, got, tc.Want)
		}
	}
}
