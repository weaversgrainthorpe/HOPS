package sampleplace

import (
	"fmt"
	"testing"
)

// FreeAddress numbers the address alone, as Free numbers a name and address together: -2, -3 … on its end, one of
// HOPS's own pages counts as taken (any case), and when every numbered address is taken it says so, never loops.
func TestFreeAddressIsFreesAddressRule(t *testing.T) {
	taken := NewSampleTaken()
	taken.AddDashboard("Home", "/home")
	taken.AddDashboard("Home 2", "/home-2")
	for path, want := range map[string]string{"/lab": "/lab", "/home": "/home-3", "/settings": "/settings-2", "/Settings": "/Settings-2"} {
		if got, err := taken.FreeAddress(path); err != nil || got != want {
			t.Errorf("%s: %q %v, want %s", path, got, err, want)
		}
	}
	for i := 2; i <= 50; i++ {
		taken.AddDashboard(fmt.Sprintf("Full %d", i), fmt.Sprintf("/full-%d", i))
	}
	taken.AddDashboard("Full", "/full")
	if got, err := taken.FreeAddress("/full"); err == nil {
		t.Errorf("every address like /full is taken, yet got %q", got)
	}
}

// An address is compared exactly, letter case included, as released 3.1.0 numbered it and as the save's clash check
// and the database compare it (owner's ruling on f2): beside /Lab a new /lab is free; beside /lab the next is /lab-2.
// A name is still compared in any case.
func TestAnAddressIsComparedCaseExactAndANameInAnyCase(t *testing.T) {
	upper := NewSampleTaken()
	upper.AddDashboard("Lab", "/Lab")
	if got, err := upper.FreeAddress("/lab"); err != nil || got != "/lab" {
		t.Errorf("beside /Lab: FreeAddress(/lab) = %q %v, want /lab", got, err)
	}
	if _, pathTaken := upper.Taken("Other", "/lab"); pathTaken {
		t.Error("beside /Lab: /lab reported taken")
	}
	if n, p, err := upper.Free("Other", "/lab"); err != nil || n != "Other" || p != "/lab" {
		t.Errorf("beside /Lab: Free(Other, /lab) = %q %q %v, want Other at /lab", n, p, err)
	}
	if n, p, err := upper.Free("LAB", "/x"); err != nil || n != "LAB (2)" || p != "/x-2" {
		t.Errorf("beside \"Lab\": Free(LAB, /x) = %q %q %v, want \"LAB (2)\" at /x-2 (a name in any case)", n, p, err)
	}
	lower := NewSampleTaken()
	lower.AddDashboard("Lab", "/lab")
	if got, err := lower.FreeAddress("/lab"); err != nil || got != "/lab-2" {
		t.Errorf("beside /lab: FreeAddress(/lab) = %q %v, want /lab-2", got, err)
	}
}
