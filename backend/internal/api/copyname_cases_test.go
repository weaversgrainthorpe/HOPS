package api

import (
	"encoding/json"
	"os"
	"testing"
)

// testdata/copy_name_cases.json is THE copy-naming rule's shared cases: the browser's copy
// (frontend/src/lib/editor/copyName.ts) runs the same file (decision 16).
func TestCopyName_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/copy_name_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Name   string   `json:"name"`
			Taken  []string `json:"taken"`
			Always bool     `json:"always"`
			Want   string   `json:"want"`
		} `json:"cases"`
		Fitting []struct {
			Name   string   `json:"name"`
			Taken  []string `json:"taken"`
			Always bool     `json:"always"`
			Want   string   `json:"want"`
		} `json:"fitting"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 || len(table.Fitting) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		taken := map[string]bool{}
		for _, n := range c.Taken {
			taken[n] = true
		}
		if got := copyName(c.Name, taken, c.Always); got != c.Want {
			t.Errorf("copyName(%q, %v, %v) = %q, want %q", c.Name, c.Taken, c.Always, got, c.Want)
		}
	}
	for _, c := range table.Fitting {
		taken := map[string]bool{}
		for _, n := range c.Taken {
			taken[n] = true
		}
		if got := copyNameFitting(c.Name, taken, c.Always); got != c.Want {
			t.Errorf("copyNameFitting(%q, %v, %v) = %q, want %q", c.Name, c.Taken, c.Always, got, c.Want)
		}
	}
}
