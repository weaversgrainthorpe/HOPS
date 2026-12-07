package configdoc

import "testing"

// Review 3.6c list r14, R14-6: the one server source for a nameless thing's word.
func TestUntitled(t *testing.T) {
	for in, want := range map[string]string{"": "Untitled", "  ": "Untitled", "\t\n": "Untitled", "Home": "Home", " Home ": " Home "} {
		if got := Untitled(in); got != want {
			t.Errorf("Untitled(%q) = %q, want %q", in, got, want)
		}
	}
}
