package sampleplace

import (
	"strings"
	"testing"
)

// The Sample's dashboards are named as they are, with an accent or quote marks of their own (Task 9.43, A21-16).
func TestTheAddedDashboardsAreNamedAsTheyAre(t *testing.T) {
	got := SampleAddedWords([]AddedDashboard{{Name: `Café "Süd" 2`, Usual: `Café "Süd"`}}, "")
	if !strings.Contains(got, `the dashboard "Café "Süd" 2", a tour`) || strings.Contains(got, `\`) {
		t.Error(got)
	}
}
