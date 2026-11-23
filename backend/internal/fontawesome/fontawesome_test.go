package fontawesome

import (
	"encoding/json"
	"testing"
)

func TestCounts(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		min    int
	}{{"fa6-solid", 1300}, {"fa6-regular", 150}, {"fa6-brands", 450}} {
		n, err := Count(tc.prefix)
		if err != nil {
			t.Fatal(err)
		}
		if n < tc.min {
			t.Errorf("%s: only %d icons", tc.prefix, n)
		}
	}
	if _, err := Count("mdi"); err == nil {
		t.Error("mdi is not a Font Awesome set")
	}
}

func TestSubset(t *testing.T) {
	raw, err := Subset("fa6-brands", []string{"github", "github-square", "no-such-icon"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Prefix   string                     `json:"prefix"`
		Icons    map[string]json.RawMessage `json:"icons"`
		Aliases  map[string]json.RawMessage `json:"aliases"`
		NotFound []string                   `json:"not_found"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Prefix != "fa6-brands" || out.Icons["github"] == nil {
		t.Fatalf("github missing: %s", raw)
	}
	// An alias comes with the icon it points at.
	if out.Aliases["github-square"] == nil || out.Icons["square-github"] == nil {
		t.Errorf("alias not resolved: %s", raw)
	}
	if len(out.NotFound) != 1 || out.NotFound[0] != "no-such-icon" {
		t.Errorf("not_found = %v", out.NotFound)
	}
	if _, err := Subset("mdi", []string{"x"}); err == nil {
		t.Error("only Font Awesome sets are served")
	}
}
