package converters

import "testing"

// The names in an import's notes read as the other dashboard's file has them, with their accents and their own quote
// marks (Task 9.43, A21-16).
func TestNotesNameThingsAsTheyWereTyped(t *testing.T) {
	const want = `"Café "Süd""`
	if got := quotedName(`Café "Süd"`); got != want {
		t.Errorf("a name: %s, want %s", got, want)
	}
	if got := keyName(`Café "Süd"`); got != want {
		t.Errorf("a setting HOPS doesn't know: %s, want %s", got, want)
	}
}
