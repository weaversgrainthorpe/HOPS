package configdoc

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// AddressCase is one case of the shared file both copies of the rule pass: the address made from Name is Want, and,
// with no dashboard in the way, the clash rule gives Free (sampleplace's test checks Free).
type AddressCase struct {
	Why  string `json:"why"`
	Name string `json:"name"`
	Want string `json:"want"`
	Free string `json:"free"`
}

// loadAddressCases reads the shared cases; a file that can't be read, can't be parsed or holds too few cases fails
// the test (it never passes over nothing).
func loadAddressCases(t *testing.T) []AddressCase {
	t.Helper()
	b, err := os.ReadFile("testdata/address_from_name_cases.json")
	if err != nil {
		t.Fatalf("couldn't read the shared cases: %v", err)
	}
	var doc struct {
		Cases []AddressCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("couldn't parse the shared cases: %v", err)
	}
	if len(doc.Cases) < 40 {
		t.Fatalf("the shared cases hold %d cases, fewer than the 40 expected", len(doc.Cases))
	}
	return doc.Cases
}

// The server's copy of the rule gives every shared case's address (the browser's addressFromName passes the same
// file: frontend/src/lib/utils/dashboardPath.test.ts).
func TestAddressFromName_SharedCases(t *testing.T) {
	for _, c := range loadAddressCases(t) {
		if got := AddressFromName(c.Name); got != c.Want {
			t.Errorf("%s: AddressFromName(%q) = %q, want %q", c.Why, c.Name, got, c.Want)
		}
	}
}

// The accent table covers exactly the letters its comment names, each once, each folded to plain small letters; and
// the shared cases hold every letter of it, so both copies are checked across the whole table.
func TestAddressLetterFolds_CoverWhatTheySay(t *testing.T) {
	want := map[rune]bool{}
	for r := rune(0xC0); r <= 0x17F; r++ {
		if r != 0xD7 && r != 0xF7 {
			want[r] = true
		}
	}
	for _, r := range "ȘșȚț" {
		want[r] = true
	}
	seen := map[rune]string{}
	for to, letters := range AddressLetterFolds {
		if to == "" || strings.Trim(to, "abcdefghijklmnopqrstuvwxyz") != "" {
			t.Errorf("%q folds to %q, which isn't plain small letters", letters, to)
		}
		for _, r := range letters {
			if other, dup := seen[r]; dup {
				t.Errorf("%q is in the table twice (%q and %q)", r, other, to)
			}
			seen[r] = to
			if !want[r] {
				t.Errorf("%q (U+%04X) is in the table but outside what it covers", r, r)
			}
		}
	}
	for r := range want {
		if _, ok := seen[r]; !ok {
			t.Errorf("%q (U+%04X) is missing from the table", r, r)
		}
	}
	inCases := map[rune]bool{}
	for _, c := range loadAddressCases(t) {
		for _, r := range c.Name {
			inCases[r] = true
		}
	}
	for r := range seen {
		if !inCases[r] {
			t.Errorf("no shared case has %q (U+%04X), so the browser's copy isn't checked on it", r, r)
		}
	}
}
