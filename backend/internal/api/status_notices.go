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

// The status checker's failures, for a signed-in admin.
const (
	statusSaveFailedText = "Status dots may be out of date: since " + store.MomentMark + " HOPS hasn't saved its status " +
		"checks, so tiles show earlier results; if this notice doesn't go at the next check, " +
		restartHow + "; " + plainerr.IfItKeepsHappening + "."
	statusPausedText = "Status dots aren't being updated: since " + store.MomentMark + " HOPS hasn't been able to read " +
		"your dashboards to check their tiles; if this notice doesn't go at the next check, " + restartHow + "; " +
		plainerr.IfItKeepsHappening + "."
)

var statusSettingsLink = &noticeLink{Href: "/settings/global#status-checks", Label: "Status check settings"}

// statusNotices are the status checker's sticky warnings: they go by
// themselves once the cause is gone.
func (r *Router) statusNotices(now time.Time) []notice {
	if r.statusHealth == nil {
		return nil
	}
	h := r.statusHealth()
	var out []notice
	// The saving and paused notices are one sentence each, from the admin's side: what it means for the status dots
	// and what to do. Their cause (the store's own sentence, the raw error) is only in HOPS's log, where the checker
	// wrote it (noteSave, noteLoad).
	if h.SaveError != "" {
		// The text marks where the moment goes; the page puts it there in the Date and time style.
		out = append(out, withMoment(notice{
			ID:     "status-save-failed",
			Text:   statusSaveFailedText,
			Level:  "warning",
			Sticky: true,
		}, h.SaveErrorAt))
	}
	// While the startup migration has failed the admin already sees that (and why); the paused
	// checks follow from it, so this notice stays away (owner ruling, Task 162 Q3).
	if h.LoadError != "" && !r.migration.Failed {
		out = append(out, withMoment(notice{
			ID:     "status-checks-paused",
			Text:   statusPausedText,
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
