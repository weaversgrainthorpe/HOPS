package settings

import "testing"

// Review 3.6e-h J6 (R29 7, tenet 12): a setting of a kind HOPS doesn't know is a fault in HOPS, and the refusal says
// where to report it, in its sisters' exact words.
func TestASettingOfAnUnknownKindSaysWhereToReportIt(t *testing.T) {
	err := validate(Definition{Key: "x", Type: "no such kind"}, "1")
	want := "HOPS can't save this setting. This is a fault in HOPS, not something you did: please report it in About HOPS " +
		"(the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts."
	if err == nil || err.Error() != want {
		t.Fatalf("got %v\nwant %q", err, want)
	}
}
