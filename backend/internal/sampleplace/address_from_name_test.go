package sampleplace

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// With no dashboard in the way, the one clash rule moves only an address that is one of HOPS's own pages: each shared
// case's address made from its name comes out as its `free` (the browser's suggestDashboardPath passes the same file).
func TestFreeAddressOfANameMatchesTheSharedCases(t *testing.T) {
	b, err := os.ReadFile("../configdoc/testdata/address_from_name_cases.json")
	if err != nil {
		t.Fatalf("couldn't read the shared cases: %v", err)
	}
	var doc struct {
		Cases []struct{ Why, Name, Free string } `json:"cases"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("couldn't parse the shared cases: %v", err)
	}
	if len(doc.Cases) < 40 {
		t.Fatalf("the shared cases hold %d cases, fewer than the 40 expected", len(doc.Cases))
	}
	for _, c := range doc.Cases {
		got, err := NewSampleTaken().FreeAddress(configdoc.AddressFromName(c.Name))
		if err != nil || got != c.Free {
			t.Errorf("%s: %q gives %q %v, want %q", c.Why, c.Name, got, err, c.Free)
		}
	}
}

// Beside dashboards already at `taken`, the clash rule gives each shared takenCase its `free` address: compared
// case-exact, in its one form, by the owner's ruling (2026-12-17, Task 3.12 f2 ruling 1: beside /Lab a new /lab is
// free; beside /lab the next is /lab-2). The browser's suggestDashboardPath passes the same cases.
func TestFreeAddressBesideTakenMatchesTheSharedCases(t *testing.T) {
	b, err := os.ReadFile("../configdoc/testdata/address_from_name_cases.json")
	if err != nil {
		t.Fatalf("couldn't read the shared cases: %v", err)
	}
	var doc struct {
		TakenCases []struct {
			Why, Name, Free string
			Taken           []string
		} `json:"takenCases"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("couldn't parse the shared cases: %v", err)
	}
	if len(doc.TakenCases) < 5 {
		t.Fatalf("the shared cases hold %d takenCases, fewer than the 5 expected", len(doc.TakenCases))
	}
	for _, c := range doc.TakenCases {
		taken := NewSampleTaken()
		for i, p := range c.Taken {
			taken.AddDashboard(fmt.Sprintf("Other %d", i+1), p)
		}
		got, err := taken.FreeAddress(configdoc.AddressFromName(c.Name))
		if err != nil || got != c.Free {
			t.Errorf("%s: %q beside %v gives %q %v, want %q", c.Why, c.Name, c.Taken, got, err, c.Free)
		}
	}
}
