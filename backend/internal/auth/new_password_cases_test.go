package auth

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/new_password_cases.json is THE new-password rule's shared cases: the browser's copy
// (frontend/src/lib/utils/validation.ts validateNewPassword) runs the same file (decision 16).
func TestValidateNewPassword_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/new_password_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Text   string `json:"text"`
			Repeat int    `json:"repeat"`
			Valid  bool   `json:"valid"`
			Why    string `json:"why"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		n := c.Repeat
		if n == 0 {
			n = 1
		}
		got := ValidateNewPassword(strings.Repeat(c.Text, n)) == nil
		if got != c.Valid {
			t.Errorf("%s (%q x %d): accepted %v, want %v", c.Why, c.Text, n, got, c.Valid)
		}
	}
}
