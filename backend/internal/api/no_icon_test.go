package api

import (
	"testing"
)

// On the tables (phase 3.9 b12w): No icon is the icon "none"; the save keeps it, and the export imported as Keep both
// keeps it.
func TestTile_NoIconSavesAndRoundTrips(t *testing.T) {
	saved, imp := roundTripFirstTile(t, func(tile map[string]any) { tile["icon"] = "none" })
	if saved["icon"] != "none" {
		t.Fatalf("stored tile lost No icon: %v", saved)
	}
	if imp["icon"] != "none" {
		t.Errorf("imported tile lost No icon: %v", imp)
	}
}
