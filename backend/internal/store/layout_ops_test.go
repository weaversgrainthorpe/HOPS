package store

import (
	"encoding/json"
	"os"
	"testing"
)

// THE cells an item takes when it lands on a tab, shared with the browser's tabSpan (decision 16).
func TestTabSpanSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/tab_span_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name string
			Item Item
			Want struct{ W, H int }
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("tab_span_cases.json has no cases")
	}
	for _, c := range file.Cases {
		w, h, ok := TabSpan(&c.Item)
		if !ok || w != c.Want.W || h != c.Want.H {
			t.Errorf("%s: %dx%d (%v), want %dx%d", c.Name, w, h, ok, c.Want.W, c.Want.H)
		}
	}
}
