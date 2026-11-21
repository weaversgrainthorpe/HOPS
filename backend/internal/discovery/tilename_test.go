package discovery

import "testing"

// Task 37: placeholder titles are no name, in every route.
func TestIsPlaceholderTitle(t *testing.T) {
	for _, p := range []string{
		"Loading..", "Loading…", "Loading", "Loading...", "loading", "  LOADING.. ",
		"React App", "Vite App", "Vue App", "Svelte App", "Vite + React + TS",
		"Index of /", "Index of /media/", "Welcome to nginx!", "Welcome to nginx",
		"Document", "Untitled", "Home", "", ".", "...", "…",
	} {
		if !IsPlaceholderTitle(p) {
			t.Errorf("%q is a placeholder", p)
		}
		if got := TidyTitle(p); got != "" {
			t.Errorf("TidyTitle(%q) = %q, want no name", p, got)
		}
	}
	for _, real := range []string{
		"Home Assistant", "Grafana", "Loading Dock Manager", "My Documents", "Immich", "Homepage", "Vite Dashboard", "nginx proxy manager",
	} {
		if IsPlaceholderTitle(real) {
			t.Errorf("%q is a real name", real)
		}
	}
}

func TestTileName_PlaceholderFallsThrough(t *testing.T) {
	page := &HTTPSnapshot{Status: 200, Body: []byte("<html><head><title>Loading..</title></head></html>")}
	for _, c := range []struct {
		name   string
		in     NameInputs
		want   string
		source string
	}{
		{"to the reverse-DNS host name", NameInputs{Page: page, Host: "192.0.2.23", ReverseNames: func() []string { return []string{"photos.example.lan"} }}, "photos", NameFromHost},
		{"to the address's own host name", NameInputs{Page: page, Host: "photos.example.lan"}, "photos", NameFromHost},
		{"to the address", NameInputs{Page: page, Host: "192.0.2.23"}, "192.0.2.23", NameFromAddress},
		{"an app name still wins", NameInputs{App: "Photo App", Page: page, Host: "192.0.2.23"}, "Photo App", NameFromApp},
	} {
		if got, src, _ := TileName(c.in); got != c.want || src != c.source {
			t.Errorf("%s: %q (%s), want %q (%s)", c.name, got, src, c.want, c.source)
		}
	}
}
