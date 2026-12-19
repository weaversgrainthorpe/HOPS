package store

import "testing"

// The ways a web address on another site can be written are each read as the one address HOPS fetches; what isn't a
// web address is never fetched (FetchableAddr, the one rule the upgrade, a restore and an import use).
func TestOutsidePicture_EveryForm(t *testing.T) {
	for in, want := range map[string]string{
		"//example.com/a.png":         "http://example.com/a.png",
		`https:\\example.com\a.png`:   "https://example.com/a.png",
		"https:example.com/a.png":     "https://example.com/a.png",
		"HTTP://example.com/a.png":    "http://example.com/a.png",
		" http://example.com/a\n.png": "http://example.com/a.png",
	} {
		if got, ok := FetchableAddr(in); !ok || got != want {
			t.Errorf("FetchableAddr(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, s := range []string{"ftp://example.com/a.png", "javascript:alert(1)", "data:text/html,hi", "example.com/a.png", "https://"} {
		if _, ok := FetchableAddr(s); ok {
			t.Errorf("FetchableAddr(%q): ok", s)
		}
	}
}
