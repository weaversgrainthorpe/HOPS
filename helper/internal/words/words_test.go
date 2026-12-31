package words

import (
	"encoding/json"
	"os"
	"testing"
)

// The helper writes a name as HOPS does: both run the same cases (backend/internal/plainerr/quoted_test.go).
func TestQuotedWritesANameAsHOPSDoes(t *testing.T) {
	raw, err := os.ReadFile("../../../backend/internal/plainerr/testdata/quoted_cases.json")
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
