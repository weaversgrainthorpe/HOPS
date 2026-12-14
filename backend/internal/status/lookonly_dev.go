//go:build dev

package status

// The look-only preview (dev builds only, removed at phase 3.12 with the batch-3 switch; api.LookOnly) runs on a
// copy of the owner's data: HOPS contacts none of the sites in it.

// The words for a probe the preview doesn't make: the tile's badge (a sentence of its own, as shown.go's
// "Not checked: …"), and the Inside HOPS check's reason (a clause after "because").
const (
	ShownLookOnly = "Not checked: this preview is look-only, so status checks are switched off."
	frameLookOnly = "this preview is look-only, so HOPS contacts no sites"
)

// LookOnly makes c ask no site, whoever asks and whatever the copy's Status checks setting says: no check pass runs
// (and the stored results stay as they are), and every other probe answers "not checked" with the preview's words.
// The one exception is the e2e's test server (--status-loopback-only, OnlyLoopback): its checks run, and contact only
// this computer (controller, 2026-12-14, Q1). Called once, before Start.
func (c *Checker) LookOnly() {
	if c.thisComputerOnly != nil {
		return // the test server: its checks run, on this computer only
	}
	c.skipAll = ShownLookOnly
	c.skipFrame = frameLookOnly
}
