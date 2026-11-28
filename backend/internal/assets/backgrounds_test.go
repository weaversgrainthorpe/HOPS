package assets

import (
	"strings"
	"testing"
)

// Task 58's checks of the built-in backgrounds, kept with the list (moved from the browser's
// constants/backgrounds.test.ts when the list moved here). That no two are the same picture is
// checked on the stored files (presets_test.go).

func TestBuiltInBackgrounds_NoTwoShareANameIgnoringCase(t *testing.T) {
	seen := map[string]string{}
	for _, b := range BuiltInBackgrounds {
		key := strings.ToLower(strings.TrimSpace(b.Name))
		if other, ok := seen[key]; ok {
			t.Errorf("%s %q has the same name as %s", b.ID, b.Name, other)
		}
		seen[key] = b.ID
	}
}

func TestBuiltInBackgrounds_IDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range BuiltInBackgrounds {
		if seen[b.ID] {
			t.Errorf("%s is listed twice (saved choices and lists refer to it; it never changes)", b.ID)
		}
		seen[b.ID] = true
	}
}

func TestBuiltInBackgrounds_EachInACategoryThatExists(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range BuiltInBackgroundCategories {
		cats[c.ID] = true
	}
	if len(BuiltInBackgroundCategories) != 12 || len(cats) != 12 {
		t.Errorf("%d built-in categories (%d ids), want 12", len(BuiltInBackgroundCategories), len(cats))
	}
	for _, b := range BuiltInBackgrounds {
		if !cats[b.Category] {
			t.Errorf("%s: category %q doesn't exist", b.ID, b.Category)
		}
	}
}

func TestBuiltInBackgrounds_RenamedDuplicatesSayWhatTheyShow(t *testing.T) {
	byID := map[string]BuiltInBackground{}
	for _, b := range BuiltInBackgrounds {
		byID[b.ID] = b
		if b.Name == "Data center" {
			t.Errorf("%s is still called Data center (Task 58)", b.ID)
		}
	}
	for _, c := range []struct{ id, name, category, file string }{
		{"network-2", "Patch panel cables", "", ""},
		{"storage-4", "Blue-lit motherboard", "tech", ""},
		{"server-2", "Soldering at the bench", "homelab", ""},
		{"smarthome-1", "", "", "modern-smart-home.jpg"},
		{"docker-5", "Warehouse shelves", "storage", ""},
		{"minimal-2", "Pink to orange", "", ""},
	} {
		b, ok := byID[c.id]
		if !ok {
			t.Errorf("%s is missing", c.id)
			continue
		}
		if (c.name != "" && b.Name != c.name) || (c.category != "" && b.Category != c.category) || (c.file != "" && b.File != c.file) {
			t.Errorf("%s = %+v, want %+v", c.id, b, c)
		}
	}
}
