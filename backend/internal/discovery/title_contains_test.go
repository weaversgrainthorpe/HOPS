package discovery

import "testing"

// Task 9.12, A37-4: "Title contains" is compared with the title as a person reads it too: Create detector fills it in
// from the name HOPS shows, where "&amp;" is "&" and a line break is a space.
func TestTitleContainsReadsTheTitleAsShown(t *testing.T) {
	for _, c := range []struct {
		page, contains string
		want           bool
	}{
		{"Bob&#39;s NAS", "Bob's NAS", true},
		{"Books &amp; Audio", "Books & Audio", true},
		{"My\n   film  shelf", "my film shelf", true},
		{"Books &amp; Audio", "books &amp; audio", true}, // as the page writes it: as before
		{"Books &amp; Audio", "Books and Audio", false},
	} {
		d := httpFingerprintDetector{titleContains: []string{c.contains}}
		snap := &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>" + c.page + "</title></head></html>")}
		if got, _ := d.matchKinds(snap); got != c.want {
			t.Errorf("title %q, Title contains %q: matched %v, want %v", c.page, c.contains, got, c.want)
		}
		// The name a result shows is what Create detector fills in: it always finds the page it came from.
		d.titleContains = []string{TidyTitle(extractHTMLTitle(snap.Body))}
		if got, _ := d.matchKinds(snap); !got {
			t.Errorf("title %q: a detector made from its shown name %q doesn't find it", c.page, d.titleContains[0])
		}
	}
}
