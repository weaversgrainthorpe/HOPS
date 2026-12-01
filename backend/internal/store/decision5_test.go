package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Decision 5 (review of piece 3, #5): one spelling for each look. Auto is the default text colour, so it is stored
// absent: a save that sends "auto" is refused in plain words, and the one-off upgrade reads an old "auto" as absent
// without listing it.
func TestTextColourAutoIsStoredAbsent(t *testing.T) {
	d := sample()
	d.Tabs[0].Items[0].TextColor = "auto"
	var r *Refusal
	if err := CheckDashboard(d); !errors.As(err, &r) {
		t.Fatalf("textColor \"auto\": got %v, want a Refusal", err)
	}
	found := false
	for _, p := range r.Problems {
		plainWords(t, p.Where+": "+p.Rule)
		if strings.HasPrefix(p.Where, `the tile "A"`) && strings.Contains(p.Rule, "text colour") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no problem about the text colour in %v", r.Problems)
	}
	for _, ok := range []string{"", "light", "dark"} {
		d := sample()
		d.Tabs[0].Items[0].TextColor = ok
		if err := CheckDashboard(d); err != nil {
			t.Errorf("textColor %q: %v", ok, err)
		}
	}

	raw := rawFixture(t, "configdoc/testdata/v3_full_fields.json")
	if b, _ := json.Marshal(raw); !strings.Contains(string(b), `"textColor":"auto"`) {
		t.Fatal("the fixture no longer holds an old \"auto\": pick another")
	}
	got, err := convertInto(t, created(t), raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range got.trees {
		for _, tab := range tr.Dashboard.Tabs {
			if tab.TextColor == "auto" {
				t.Errorf("tab %s: textColor \"auto\" stored", tab.ID)
			}
		}
		tr.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.TextColor == "auto" {
				t.Errorf("%s: textColor \"auto\" stored", it.ID)
			}
		})
	}
	for _, c := range got.conv.Changes {
		if c.Field == "textColor" {
			t.Errorf("an old \"auto\" was listed: %+v", c)
		}
	}
}
