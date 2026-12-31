package plainerr

import (
	"encoding/json"
	"os"
	"testing"
)

// A name in a message reads as the person typed it: in quotes, never as code (Task 9.02, A02-5). The HOPS helper's own
// words.Quoted runs the same cases (helper/internal/words/words_test.go).
func TestQuotedShowsANameAsItWasTyped(t *testing.T) {
	raw, err := os.ReadFile("testdata/quoted_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ About, Name, Shown string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 7 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		if got := Quoted(c.Name); got != c.Shown {
			t.Errorf("%s: Quoted(%q) = %s, want %s", c.About, c.Name, got, c.Shown)
		}
	}
}
