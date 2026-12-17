package sampleplace

import (
	"fmt"
	"testing"
)

// FreeAddress numbers the address alone, as Free numbers a name and address together: -2, -3 … on its end, one of
// HOPS's own pages counts as taken (any case), and when every numbered address is taken it says so, never loops.
func TestFreeAddressIsFreesAddressRule(t *testing.T) {
	taken := NewSampleTaken()
	taken.AddDashboard("Home", "/Home")
	taken.AddDashboard("Home 2", "/home-2")
	for path, want := range map[string]string{"/lab": "/lab", "/home": "/home-3", "/settings": "/settings-2"} {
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
