package api

import (
	"errors"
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

// iconExistsLookup is the icon check for the old code's icon and background categories (categoryIconProblem): an icon is valid only when a tile made from it
// draws (discovery.RouteTileIcon). That is an Iconify "prefix:name", a
// packaged Dashboard Icons picture (/api/icons/dashboard/<slug>.svg), or a
// picture of the icon library (/icons/…, with its row). Anything else, a bare
// name ("plex") included, is refused: RouteTileIcon gives a bare name no icon,
// so taking one would store a category with its icon quietly dropped. A lookup that fails (the database, the
// packaged icons or the icon names list can't be read) is an error, wrapped in
// errIconCheck: the caller answers 500 "Couldn't check the icon",
// never "that icon can't be used" (Task 82 fix round 1, no silent failures).
func (r *Router) iconExistsLookup(id string) (bool, error) {
	ok, err := r.iconExistsCheck(id)
	if err != nil {
		slog.Error("icons: icon existence check failed", "component", "icons", "icon", id, "error", err)
		return false, fmt.Errorf("%w: %w", errIconCheck, err)
	}
	return ok, nil
}

// errIconCheck wraps a failure to check an icon (the check itself failed): a server error, never a refusal of
// the icon (Task 82 fix round 1, no silent failures).
var errIconCheck = errors.New("couldn't check the icon")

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
	return false, nil
}

// iconifyNameKnown: a well-formed Iconify name that is short enough to store (the icon library's
// limits: a prefix of at most 50 characters, a name of at most 100), in an icon set HOPS includes, and
// a real icon of it: "mdi:nope" would draw nothing (Task 80 fix round 1, C5). A name of another
// collection is refused (Task 166: it would be fetched from a third party). The embedded list failing
// to read is a broken build: an error, never a quiet refusal.
func iconifyNameKnown(id string) (bool, error) {
	prefix, name, _ := strings.Cut(id, ":")
	if len(prefix) > 50 || len(name) > 100 {
		return false, nil
	}
	if !iconnames.Checked(id) {
		return false, nil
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

// iconNameProblem says why an icon name (a tab's, folder's or tile's "icon") can't be used, or "" when
// it can (or is empty). Task 166 (owner's ruling): only the icon sets HOPS includes (iconnames.Prefixes:
// Material Design Icons, Simple Icons, Font Awesome and Iconoir, every one sent by HOPS itself) are ever
// drawn by name; any other Iconify set would be fetched from a third party, so it is refused.
func iconNameProblem(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	prefix, rest, ok := strings.Cut(s, ":")
	if ok && rest != "" {
		for _, p := range iconnames.Prefixes {
			if prefix == p {
				return ""
			}
		}
	}
	return iconSetsWords
}

// iconSetsWords is why another icon name can't be used, and which can.
const iconSetsWords = "it isn't from an icon set HOPS includes; only names starting mdi: (Material Design Icons), " +
	"simple-icons: (Simple Icons), fa6-solid:, fa6-regular: or fa6-brands: (Font Awesome), or iconoir: (Iconoir) can be used"

// otherIconSet reports whether s is an icon name ("prefix:name", not a picture's address) from a set
// HOPS doesn't include.
func otherIconSet(s string) bool {
	return strings.Contains(s, ":") && !strings.Contains(s, "/") && iconNameProblem(s) != ""
}

// categoryIconProblem: why an icon or background category of the old code (a HOPS whose start-up didn't convert)
// can't have this icon, or "" when it can. A category's icon is optional (Task 87): an empty icon is none, and
// passes. Any other is checked by this one rule (iconExistsLookup): an Iconify name, or a picture HOPS serves (one of
// the icon library's, such as an upload in Uploads, or a packaged Dashboard Icons picture), so every list of
// categories draws it. The icon is normalised in place (an Iconify name lower-cased). A bare name is refused. A check that
// failed is the error (answer it with writeIconCheckFailure, a 500), never a problem with the icon. (Discovery's
// categories are on the tables since 3.7b b13: their icon is a pointer the store checks.)
func (r *Router) categoryIconProblem(icon *string) (string, error) {
	if strings.TrimSpace(*icon) == "" {
		*icon = "" // no icon: allowed (Task 87)
		return "", nil
	}
	*icon = discovery.NormaliseIcon(*icon)
	ok := false
	if *icon != "" {
		var err error
		if ok, err = r.iconExistsLookup(*icon); err != nil {
			return "", err
		}
	}
	if ok {
		if name, url := discovery.RouteTileIcon(*icon); name != "" {
			*icon = name
		} else {
			*icon = url
		}
		return "", nil
	}
	if otherIconSet(*icon) {
		return "That icon (" + shownIconName(*icon) + ") can't be used for a category: " + iconSetsWords + ". Choose one with Edit icon beside Icon.", nil
	}
	return "That icon (" + shownIconName(*icon) + ") can't be used for a category: use an icon name such as mdi:server, or choose one with Edit icon beside Icon.", nil
}

// shownIconName is an icon as an error message names it: never more than 60 characters (a 60 KB
// name sent by an API client is not echoed back in full).
func shownIconName(icon string) string {
	if r := []rune(icon); len(r) > 60 {
		return string(r[:57]) + "…"
	}
	return icon
}
