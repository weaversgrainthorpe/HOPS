package safemode

import (
	"net/http"
	"sort"
	"strings"
	"testing"
)

// TestPermissionsPolicyNamesOnlyFeaturesBrowsersKnow is Task 5.A5b item 9 (pen test C7): Chromium logs
// "Unrecognized feature: 'bluetooth'" on every HOPS page, as it doesn't know that name in Permissions-Policy.
// The header names only features current Chromium recognises (Firefox doesn't read the header, so it logs
// nothing either way), and still turns off camera, microphone, location, payment and device access.
func TestPermissionsPolicyNamesOnlyFeaturesBrowsersKnow(t *testing.T) {
	known := map[string]bool{"camera": true, "microphone": true, "geolocation": true, "payment": true,
		"usb": true, "serial": true, "hid": true}
	h := http.Header{}
	SetSharedHeaders(h)
	var got []string
	for _, entry := range strings.Split(h.Get("Permissions-Policy"), ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok || value != "()" {
			t.Errorf("entry %q: want name=() (turned off)", entry)
			continue
		}
		if !known[name] {
			t.Errorf("Permissions-Policy names %q, which Chromium doesn't recognise (it logs an error on every page)", name)
		}
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"camera", "geolocation", "hid", "microphone", "payment", "serial", "usb"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Permissions-Policy turns off %v, want %v", got, want)
	}
}
