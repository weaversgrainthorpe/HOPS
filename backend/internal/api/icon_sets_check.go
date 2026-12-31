package api

import (
	"log/slog"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// noticeIconSetsDamaged is the sticky warning for a built-in icon set HOPS couldn't read (Task 171):
// at start (iconsets.Check: every pack's checksum) or later, when a lookup failed (serveIconifySet).
// Its icons then show HOPS's plain icon. It goes with a build whose sets are whole.
const noticeIconSetsDamaged = "icon-sets-damaged"

// iconSetProblems is which built-in sets couldn't be read, in iconsets.Prefixes order. The zero value
// is ready to use; it is safe for the route's requests and GET /api/config at once.
type iconSetProblems struct {
	mu   sync.Mutex
	bad  map[string]bool
	cats bool // the sets' own categories couldn't be read at start (checkIconSetCategories)
}

// add records a set that couldn't be read (the caller logs the why: it never goes in the notice).
func (p *iconSetProblems) add(prefix string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bad == nil {
		p.bad = map[string]bool{}
	}
	p.bad[prefix] = true
}

// phrases names the sets, for a sentence: "the Material Design icons and the Simple Icons".
func (p *iconSetProblems) phrases() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var names []string
	seen := map[string]bool{}
	for _, prefix := range iconsets.Prefixes {
		ph := "the " + iconsets.Phrase(prefix)
		if p.bad[prefix] && !seen[ph] { // Font Awesome's three styles are one name
			seen[ph] = true
			names = append(names, ph)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// checkIconSets checks every built-in icon set once at start (iconsets.Check, keeping nothing);
// each problem is logged at ERROR and kept for the sticky notice, never only logged.
func (r *Router) checkIconSets(check func() []iconsets.Problem) {
	for _, p := range check() {
		slog.Error("a built-in icon set can't be read; its icons show HOPS's plain icon", "component", "icons", "set", p.Prefix, "error", p.Err)
		r.iconSetsBad.add(p.Prefix)
	}
}

func (r *Router) iconSetsNotice() (notice, bool) {
	sets := r.iconSetsBad.phrases()
	if sets == "" {
		return notice{}, false
	}
	return notice{
		ID: noticeIconSetsDamaged,
		Text: "HOPS couldn't read some of the icons that come with it: " + sets +
			". Tiles, folders and tabs that use them show HOPS's plain icon instead. Reinstall HOPS the way you installed it; " +
			"if that doesn't fix it, please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + ".",
		Level:  "warning",
		Sticky: true,
		Link:   logsPageLink,
	}, true
}

// noticeIconSetCategories is the sticky warning for the built-in icon sets' own categories (Material Design's,
// Font Awesome's and Iconoir's, phase 3.4) that couldn't be read at start: the icon lists then can't filter by them, which is
// said, never shown as "no categories".
const noticeIconSetCategories = "icon-set-categories"

// checkIconSetCategories reads the sets' categories once at start (iconsets.CheckCategories); a failure is logged
// at ERROR and kept for the sticky notice.
func (r *Router) checkIconSetCategories(check func() error) {
	if err := check(); err != nil {
		slog.Error("the built-in icon sets' categories can't be read", "component", "icons", "error", err)
		r.iconSetsBad.mu.Lock()
		r.iconSetsBad.cats = true
		r.iconSetsBad.mu.Unlock()
	}
}

func (r *Router) iconSetCategoriesNotice() (notice, bool) {
	r.iconSetsBad.mu.Lock()
	bad := r.iconSetsBad.cats
	r.iconSetsBad.mu.Unlock()
	if !bad {
		return notice{}, false
	}
	return notice{
		ID: noticeIconSetCategories,
		Text: "HOPS couldn't read the categories of the Material Design, Font Awesome and Iconoir icons that come with it, so " +
			"Settings › Icons and the icon picker can't show those icons by their categories. Every icon still works. " +
			"Reinstall HOPS the way you installed it; if that doesn't fix it, please report it in " + plainerr.ReportWhere + ". " +
			plainerr.LogsHaveReason + ".",
		Level:  "warning",
		Sticky: true,
		Link:   logsPageLink,
	}, true
}
