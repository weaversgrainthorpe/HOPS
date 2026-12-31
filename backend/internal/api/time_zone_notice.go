package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// timeZoneLink is where the HOPS time zone is chosen.
var timeZoneLink = &noticeLink{Href: "/settings/global#time-zone", Label: "Settings › Global settings › Time zone"}

// utcNoticeID is the notice that HOPS uses UTC nobody chose; onceUTCRight records that the admin dismissed it.
const (
	utcNoticeID  = "time-zone-utc"
	onceUTCRight = "utc-notice-dismissed"
)

// timeZoneNotice asks the admin to choose the HOPS time zone (tenet 13) while HOPS uses one nobody
// chose for a reason that may be wrong: the saved zone isn't one this HOPS knows, or nothing is saved
// and the computer's zone is UTC or can't be read. It goes once a zone is saved; the
// one about UTC also when dismissed: UTC is right, so it is never asked again (owner, 2026-12-23).
func (r *Router) timeZoneNotice() (notice, bool) {
	st := hopstime.Current()
	if v, _ := r.settings.Snapshot().Get(settings.KeyTimeZone); v.Unusable != "" {
		bad := v.Stored
		return notice{
			ID: "time-zone-unknown",
			Text: fmt.Sprintf("The saved time zone %s isn't one this HOPS knows, so HOPS is showing dates and times in %s. "+
				"Choose your time zone: Settings › Global settings › Time zone.", plainerr.Quoted(bad), st.Name),
			Level:  "warning",
			Sticky: true,
			Link:   timeZoneLink,
		}, true
	}
	if !st.UsesUTCByDefault() {
		return notice{}, false
	}
	if _, dismissed, err := store.DoneOnce(context.Background(), r.storeDB, onceUTCRight); err != nil {
		logRaw("notices: couldn't read whether the notice about UTC was dismissed; it is shown", err)
	} else if dismissed {
		return notice{}, false
	}
	// Why HOPS picked the zone, then what to do (owner finding, 2026-12-09): Dismiss when UTC is right (owner,
	// 2026-12-23: "there appears no way of getting rid of the time zone message"), else where to choose another. The
	// computer's zone is UTC here (by whichever of its names, such as Etc/UTC), so the notice calls it UTC.
	text := "HOPS is using UTC for dates and times, because that is the time zone of the computer it runs on."
	if st.Computer == "" {
		text = "HOPS couldn't read the time zone of the computer it runs on, so it is using UTC for dates and times."
	}
	text += " If UTC is right, click Dismiss. If it isn't: Settings › Global settings › Time zone, " +
		"choose yours and click Save."
	return notice{ID: utcNoticeID, Text: text, Link: timeZoneLink}, true
}

// dismissUTC keeps that the admin dismissed the notice about UTC. handled false: id isn't that notice.
func (r *Router) dismissUTC(w http.ResponseWriter, req *http.Request, id string) (handled bool) {
	if id != utcNoticeID {
		return false
	}
	if _, err := store.MarkDoneOnce(req.Context(), r.storeDB, onceUTCRight, hopstime.NowMillis()); err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't hide the notice", plainerr.TryAgain, err, "notice", id)
		return true
	}
	writeJSONSuccess(w)
	return true
}
