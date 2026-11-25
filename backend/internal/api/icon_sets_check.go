package api

import (
	"log/slog"
	"strings"
)

// noticeIconSetsDamaged is the sticky warning for a built-in icon set that couldn't be read at start
// (Task 171, iconsets.Check): its icons then show HOPS's generic icon. It goes with a build whose sets are whole.
const noticeIconSetsDamaged = "icon-sets-damaged"

// checkIconSets reads every built-in icon set through once at start (iconsets.Check, keeping
// nothing); a problem is logged at ERROR and kept for the sticky notice, never only logged.
func (r *Router) checkIconSets(check func() error) {
	err := check()
	if err == nil {
		return
	}
	slog.Error("some built-in icon sets can't be read; their icons show HOPS's generic icon", "component", "icons", "error", err)
	r.iconSetsProblem = strings.ReplaceAll(err.Error(), "\n", "; ")
}

func (r *Router) iconSetsNotice() (notice, bool) {
	if r.iconSetsProblem == "" {
		return notice{}, false
	}
	return notice{
		ID: noticeIconSetsDamaged,
		Text: "HOPS couldn't read some of the icons that come with it: " + r.iconSetsProblem +
			". Tiles, folders and tabs that use those icons show HOPS's generic icon instead. Installing this HOPS version again " +
			"should fix it; if it doesn't, please report it. The details are in Settings › Logs.",
		Level:  "warning",
		Sticky: true,
		Link:   logsPageLink,
	}, true
}
