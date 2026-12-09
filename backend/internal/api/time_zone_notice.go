package api

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// timeZoneLink is where the HOPS time zone is chosen.
var timeZoneLink = &noticeLink{Href: "/settings/global#time-zone", Label: "Settings › Global settings › Time zone"}

// timeZoneNotice asks the admin to choose the HOPS time zone (tenet 13) while HOPS uses one nobody
// chose for a reason that may be wrong: the saved zone isn't one this HOPS knows, or nothing is saved
// and the computer's zone is UTC or can't be read. Sticky: it goes once a zone is saved.
func (r *Router) timeZoneNotice() (notice, bool) {
	st := hopstime.Current()
	if v, _ := r.settings.Snapshot().Get(settings.KeyTimeZone); v.Unusable != "" {
		bad := v.Stored
		return notice{
			ID: "time-zone-unknown",
			Text: fmt.Sprintf("The saved time zone %q isn't one this HOPS knows, so HOPS is showing dates and times in %s. "+
				"Choose your time zone: Settings › Global settings › Time zone.", bad, st.Name),
			Level:  "warning",
			Sticky: true,
			Link:   timeZoneLink,
		}, true
	}
	if !st.UsesUTCByDefault() {
		return notice{}, false
	}
	// Why HOPS picked the zone, then what to do (owner finding, 2026-12-09). The computer's zone is UTC here (by
	// whichever of its names, such as Etc/UTC), so the notice calls it UTC.
	text := "HOPS is using UTC for dates and times, because that is the time zone of the computer it runs on. If that " +
		"isn't yours: Settings › Global settings › Time zone, choose yours and click Save. If it is right, click Save " +
		"there and this notice goes."
	if st.Computer == "" {
		text = "HOPS couldn't read the time zone of the computer it runs on, so it is using UTC for dates and times. If " +
			"UTC isn't yours: Settings › Global settings › Time zone, choose yours and click Save. If it is right, click " +
			"Save there and this notice goes."
	}
	return notice{ID: "time-zone-utc", Text: text, Sticky: true, Link: timeZoneLink}, true
}
