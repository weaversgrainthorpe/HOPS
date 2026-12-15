package store

import "testing"

// The forms an outside picture can be written in (G1) are all outside; HOPS's own are not (the one rule the upgrade,
// a restore and an import use; ported from the api's old outside-pictures tests, phase 3.12 b5c).
func TestOutsidePicture_EveryForm(t *testing.T) {
	outside := []string{
		"http://192.0.2.1/a.png", "HTTPS://example.com/a.png", "//example.com/a.png", `https:\\example.com\a.png`,
		"https:example.com/a.png", " \thttps://example.com/a.png", "/\\example.com/a.png", "ftp://example.com/a.png",
		"javascript:alert(1)", "data:text/html,hi",
	}
	for _, s := range outside {
		if !IsOutsidePicture(s) {
			t.Errorf("%q: not seen as outside", s)
		}
	}
	// A HOPS path, absolute or relative, isn't outside (an internal address is a HOPS database matter).
	for _, s := range []string{"", "/icons/a.png", "/backgrounds/b.jpg", "/api/icons/dashboard/x.svg", "/presets/p.webp", "data:image/png;base64,AAAA", "icons/old-relative.png"} {
		if IsOutsidePicture(s) {
			t.Errorf("%q: seen as outside", s)
		}
	}
	for _, s := range []string{"https://example.com/a.png", "//example.com/a.png", "https:example.com/a.png", "https:example", "ftp://example.com/a.png"} {
		if !IsOutsideIconName(s) {
			t.Errorf("icon name %q: not seen as outside", s)
		}
	}
	for _, s := range []string{"", "mdi:server", "si:proxmox", "/icons/a.png", "fa-solid:house"} {
		if IsOutsideIconName(s) {
			t.Errorf("icon name %q: seen as outside", s)
		}
	}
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
