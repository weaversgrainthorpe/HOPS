package settings

import "testing"

// Task 7.30: no port number "always works": another program may use it, and Windows keeps some for itself. Port's own
// lines say what is true, and what to pick; word for word.
func TestPortSaysWhichNumbersToPick(t *testing.T) {
	const want = "The number after the colon in your HOPS address (http://your-server:8080). After you change it and restart HOPS, " +
		"open HOPS at the new number and update your bookmarks. Pick a number that nothing else on this computer uses. " +
		"Numbers from 1024 to 65535 need no special permission (lower ones may), though Windows keeps some of them for itself. " +
		"HOPS checks the number is free before saving it. " +
		"If HOPS still can't use it when it starts, it goes back to the last port that worked and says so at the top of this page."
	if d, ok := Lookup(KeyServerPort); !ok || d.Description != want {
		t.Errorf("Port:\ngot  %s\nwant %s", d.Description, want)
	}
}
