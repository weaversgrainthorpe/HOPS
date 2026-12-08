package api

import (
	"fmt"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// SetStatusHealth connects the status checker, whose state is shown to a
// signed-in admin as notices: checks that can't keep up with their interval,
// and results that couldn't be saved. Neither is left to the log alone.
func (r *Router) SetStatusHealth(f func() status.Health) { r.statusHealth = f }

var statusSettingsLink = &noticeLink{Href: "/settings/global#status-checks", Label: "Status check settings"}

// statusNotices are the status checker's sticky warnings: they go by
// themselves once the cause is gone.
func (r *Router) statusNotices(now time.Time) []notice {
	if r.statusHealth == nil {
		return nil
	}
	h := r.statusHealth()
	var out []notice
	if h.SaveError != "" {
		// The text marks where the moment goes; the page puts it there in the Date and time style.
		since := store.MomentMark
		out = append(out, withMoment(notice{
			ID: "status-save-failed",
			Text: fmt.Sprintf("HOPS couldn't save status check results (since %s: %s). Status badges may be out of date. "+
				"This goes once a save works; "+plainerr.IfItKeepsHappening+".", since, h.SaveError),
			Level:  "warning",
			Sticky: true,
		}, h.SaveErrorAt))
	}
	// While the startup migration has failed the admin already sees that (and why); the paused
	// checks follow from it, so this notice stays away (owner ruling, Task 162 Q3).
	if h.LoadError != "" && !r.migration.Failed {
		since := store.MomentMark
		out = append(out, withMoment(notice{
			ID: "status-checks-paused",
			Text: fmt.Sprintf("Status checks are paused: HOPS couldn't read your dashboards (since %s: %s). "+
				"Status dots are not being updated. This goes once HOPS can read them again; "+plainerr.IfItKeepsHappening+".", since, h.LoadError),
			Level:  "warning",
			Sticky: true,
		}, h.LoadErrorAt))
	}
	if h.Behind(now) {
		var what string
		if h.Running {
			what = fmt.Sprintf("Checking %s has taken %s so far (%s done), longer than the check interval (%s). Tiles not checked yet show as unknown.",
				counted.Words(h.Total, "tile", "tiles"), hopstime.DurationWords(now.Sub(h.Started)), counted.Text(h.Done), hopstime.DurationWords(h.Interval))
		} else {
			what = fmt.Sprintf("The last round of status checks took %s for %s, longer than the check interval (%s), so badges update less often than set.",
				hopstime.DurationWords(h.Took), counted.Words(h.Total, "tile", "tiles"), hopstime.DurationWords(h.Interval))
		}
		out = append(out, notice{
			ID: "status-checks-behind",
			Text: what + " Tiles that don't answer slow it down most: each waits for the whole timeout. " +
				"Fix or remove tiles whose service is gone, turn their status checks off, or lower the timeout.",
			Level:  "warning",
			Sticky: true,
			Link:   statusSettingsLink,
		})
	}
	return out
}
