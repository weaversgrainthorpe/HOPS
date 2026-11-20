package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
)

var (
	iconifyName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*:[a-z0-9]+(-[a-z0-9]+)*$`)

	packagedIconsOnce sync.Once
	packagedIconSet   map[string]bool
	packagedIconErr   error
)

// packagedIconKnown reports whether slug is an embedded Dashboard Icons SVG.
// The embed is read once; a read failure is an error (a broken build), never a
// quiet "unknown icon".
func packagedIconKnown(slug string) (bool, error) {
	packagedIconsOnce.Do(func() {
		names, err := shippedDashboardIcons()
		packagedIconErr = err
		packagedIconSet = make(map[string]bool, len(names))
		for _, n := range names {
			packagedIconSet[n] = true
		}
	})
	if packagedIconErr != nil {
		return false, fmt.Errorf("read the packaged icons: %w", packagedIconErr)
	}
	return packagedIconSet[slug], nil
}

// iconExistsLookup is the Store's icon check (fingerprints, and detectors
// through detectorIconProblem): an icon is valid only when a tile made from it
// draws (discovery.RouteTileIcon). That is an Iconify "prefix:name", a
// packaged Dashboard Icons slug, a packaged Dashboard Icons picture
// (/api/icons/dashboard/<slug>.svg), or a picture of the icon library
// (/icons/…, with its row). A bare icon id is refused: it would be routed as a
// Dashboard Icons slug and draw nothing. A lookup that fails (the database, the
// packaged icons or the icon names list can't be read) is an error, wrapped in
// discovery.ErrIconCheck: the caller answers 500 "Couldn't check the icon",
// never "that icon can't be used" (Task 82 fix round 1, no silent failures).
func (r *Router) iconExistsLookup(id string) (bool, error) {
	ok, err := r.iconExistsCheck(id)
	if err != nil {
		slog.Error("icons: icon existence check failed", "component", "icons", "icon", id, "error", err)
		return false, fmt.Errorf("%w: %w", discovery.ErrIconCheck, err)
	}
	return ok, nil
}

// iconLookupQuery is the icon library lookup by picture address (a var so a test can break it).
var iconLookupQuery = `SELECT COUNT(*) FROM icons WHERE image_url = ?`

func (r *Router) iconExistsCheck(id string) (bool, error) {
	if strings.HasPrefix(id, "/") {
		if !discovery.IsServedIconPath(id) {
			return false, nil
		}
		if slug, ok := strings.CutPrefix(id, "/api/icons/dashboard/"); ok {
			slug, svg := strings.CutSuffix(slug, ".svg")
			if !svg {
				return false, nil
			}
			return packagedIconKnown(slug)
		}
		var n int
		if err := r.db.QueryRow(iconLookupQuery, id).Scan(&n); err != nil {
			return false, fmt.Errorf("read the icon library: %w", err)
		}
		return n > 0, nil
	}
	id = strings.ToLower(id)
	if iconifyName.MatchString(id) {
		return iconifyNameKnown(id)
	}
	return packagedIconKnown(id)
}

// iconifyNameKnown: a well-formed Iconify name that is short enough to store (the icon library's
// limits: a prefix of at most 50 characters, a name of at most 100) and, in a collection HOPS bundles
// (mdi, simple-icons), a real icon: "mdi:nope" would draw nothing (Task 80 fix round 1, C5). A name of
// another collection can't be checked here (HOPS has no list of it) and is accepted; it shows online.
// The embedded list failing to read is a broken build: an error, never a quiet refusal.
func iconifyNameKnown(id string) (bool, error) {
	prefix, name, _ := strings.Cut(id, ":")
	if len(prefix) > 50 || len(name) > 100 {
		return false, nil
	}
	if !iconnames.Checked(id) {
		return true, nil
	}
	ok, err := iconnames.Known(id)
	if err != nil {
		return false, fmt.Errorf("read the icon names list: %w", err)
	}
	return ok, nil
}

// writeIconCheckFailure: the icon couldn't be checked (a server problem, not a bad icon).
func writeIconCheckFailure(w http.ResponseWriter, err error) {
	writePlainError(w, http.StatusInternalServerError, "Couldn't check the icon", err)
}
