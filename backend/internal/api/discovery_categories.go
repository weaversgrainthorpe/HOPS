package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Discovery categories (admin-only):
//   GET    /api/discovery/categories            the merged list (built-in, then yours), each with its uses
//   POST   /api/discovery/categories            add one of yours {name, icon}
//   PATCH  /api/discovery/categories/{slug}     edit it {name, icon} (either may be left out)
// Your own categories (the Manage categories dialog) can have their own icon (optional, Task 87), checked as a detector's icon is: one
// that draws. None sent on create, or "", is no icon; on edit a missing icon changes nothing and ""
// clears it.
//   DELETE /api/discovery/categories/{slug}     delete; ?moveTo=<slug> says where its uses go
// The rules are the Icons and Backgrounds categories' (discovery_categories.go in the discovery package).

type discoveryCategoryWire struct {
	discovery.CategoryInfo
	Uses discovery.CategoryUses `json:"uses"`
}

// categoryIconProblem: why a category can't have this icon, or "" when it can. A category can have its
// own icon (optional), of every kind (detector, icon and background categories: Task 87, one rule):
// an empty icon is none, and passes. Any other is checked by this one rule, a detector's
// (detectorIconProblem, iconExistsLookup): an Iconify name, or a picture HOPS serves (one of the icon
// library's, such as an upload in Uploads, or a packaged Dashboard Icons picture), so every list of
// categories draws it. The icon is normalised in place, a packaged slug becoming its picture's
// address. A check that failed is the error (answer it with writeIconCheckFailure, a 500), never a
// problem with the icon.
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

// categoryIconFields: the folder fields for a category's icon (an image is the folder's iconUrl).
func categoryIconFields(icon string) (name, url string) {
	if strings.HasPrefix(icon, "/") {
		return "", icon
	}
	return icon, ""
}

// discoveryCategoryList is the merged list, read once per request.
func (r *Router) discoveryCategoryList() ([]discovery.CategoryInfo, error) {
	return r.discoveryStore.Categories()
}

// builtinDetectorCategoryCounts counts the built-in detectors by category, leaving out those
// with a stored change (counted from the database with your own).
func (r *Router) builtinDetectorCategoryCounts() (map[string]int, error) {
	stored, _, err := r.discoveryStore.ListDetectors()
	if err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for _, u := range stored {
		changed[u.ID] = true
	}
	out := map[string]int{}
	for _, d := range r.discoveryOrch.Registry().BundledSpecific() {
		v := discovery.DetectorWireView(d)
		if v == nil || changed[d.ID()] {
			continue
		}
		c := v.Category
		if c == "" {
			c = discovery.CategoryOther
		}
		out[c]++
	}
	return out, nil
}

func (r *Router) handleDiscoveryCategoriesCollection(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.handleListDiscoveryCategories(w)
	case http.MethodPost:
		r.handleCreateDiscoveryCategory(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) handleDiscoveryCategoriesItem(w http.ResponseWriter, req *http.Request) {
	slug := strings.TrimPrefix(req.URL.Path, "/api/discovery/categories/")
	if slug == "" || strings.Contains(slug, "/") {
		writeDevRefusal(w, "Category required", http.StatusBadRequest)
		return
	}
	switch req.Method {
	case http.MethodPatch:
		r.handleUpdateDiscoveryCategory(w, req, slug)
	case http.MethodDelete:
		r.handleDeleteDiscoveryCategory(w, req, slug)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleListDiscoveryCategories answers {categories, usesError?}. The uses are read separately:
// when they can't be, the list still comes back (every drop-down needs it) and usesError says
// why, so the page shows the counts as unknown, never as 0.
func (r *Router) handleListDiscoveryCategories(w http.ResponseWriter) {
	list, err := r.discoveryCategoryList()
	if err != nil {
		slog.Error("discovery: category list failed", "component", "discovery", "error", err)
		writeJSONError(w, plainFailure("Couldn't load the discovery categories", err), http.StatusInternalServerError)
		return
	}
	resp := map[string]any{}
	var uses map[string]discovery.CategoryUses
	builtins, err := r.builtinDetectorCategoryCounts()
	if err == nil {
		uses, err = r.discoveryStore.CategoryUsage(builtins)
	}
	if err != nil {
		slog.Error("discovery: category uses failed", "component", "discovery", "error", err)
		resp["usesError"] = plainFailure("Couldn't count what uses each category", err)
	}
	out := make([]discoveryCategoryWire, 0, len(list))
	for _, c := range list {
		out = append(out, discoveryCategoryWire{CategoryInfo: c, Uses: uses[c.Slug]})
	}
	resp["categories"] = out
	writeJSON(w, resp)
}

type discoveryCategoryBody struct {
	Name *string `json:"name"`
	Icon *string `json:"icon"`
}

func writeDiscoveryCategoryError(w http.ResponseWriter, what string, err error) {
	var ne *discovery.CategoryNameError
	var ve *discovery.ValidationError
	var iu *discovery.CategoryInUseError
	switch {
	case errors.As(err, &ne):
		writeJSONError(w, ne.Reason, http.StatusBadRequest)
	case errors.As(err, &ve):
		writeJSONError(w, ve.Reason, http.StatusBadRequest)
	case errors.As(err, &iu):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(w, map[string]any{"error": iu.Error(), "status": http.StatusConflict, "useCount": iu.Uses.Total(), "uses": iu.Uses})
	case errors.Is(err, discovery.ErrCategoryBuiltin):
		writeJSONError(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, discovery.ErrCategoryNotFound):
		writeJSONError(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, discovery.ErrCategoryLimit):
		writeJSONError(w, err.Error(), http.StatusBadRequest)
	default:
		slog.Error("discovery: category "+what+" failed", "component", "discovery", "error", err)
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't "+what+" the category", plainerr.TryAgain, err)
	}
}

func (r *Router) handleCreateDiscoveryCategory(w http.ResponseWriter, req *http.Request) {
	var b discoveryCategoryBody
	if err := decodeJSONBody(req, &b); err != nil {
		writeDevRefusal(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	name, icon := "", ""
	if b.Name != nil {
		name = *b.Name
	}
	if b.Icon != nil {
		icon = strings.TrimSpace(*b.Icon)
	}
	// None sent, or "": the category has no icon (Task 87: a category's icon is optional).
	if p, err := r.categoryIconProblem(&icon); err != nil {
		writeIconCheckFailure(w, err)
		return
	} else if p != "" {
		writeJSONError(w, p, http.StatusBadRequest)
		return
	}
	c, err := r.discoveryStore.CreateCategory(name, icon)
	if err != nil {
		writeDiscoveryCategoryError(w, "add", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSONBody(w, discoveryCategoryWire{CategoryInfo: c})
}

func (r *Router) handleUpdateDiscoveryCategory(w http.ResponseWriter, req *http.Request, slug string) {
	var b discoveryCategoryBody
	if err := decodeJSONBody(req, &b); err != nil {
		writeDevRefusal(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	// No icon field leaves the icon as it is; "" clears it (Task 87: a category's icon is optional).
	if b.Name == nil && b.Icon == nil {
		writeJSONError(w, "Nothing changed: enter a new name or choose an icon.", http.StatusBadRequest)
		return
	}
	if b.Icon != nil {
		icon := strings.TrimSpace(*b.Icon)
		if p, err := r.categoryIconProblem(&icon); err != nil {
			writeIconCheckFailure(w, err)
			return
		} else if p != "" {
			writeJSONError(w, p, http.StatusBadRequest)
			return
		}
		b.Icon = &icon
	}
	c, err := r.discoveryStore.UpdateCategory(slug, b.Name, b.Icon)
	if err != nil {
		writeDiscoveryCategoryError(w, "save", err)
		return
	}
	writeJSON(w, discoveryCategoryWire{CategoryInfo: c})
}

// handleDeleteDiscoveryCategory answers {deleted, moved, movedTo}: what moved, so the page says so.
func (r *Router) handleDeleteDiscoveryCategory(w http.ResponseWriter, req *http.Request, slug string) {
	moveTo := strings.TrimSpace(req.URL.Query().Get("moveTo"))
	// A running scan read its detectors when it started and keeps saving results in their
	// categories, so a delete now would leave results in a category that no longer exists.
	// The scan slot is held for the delete, so no scan starts during it either.
	if !r.discoveryOrch.Reserve() {
		writeJSONError(w, "A scan is running. Delete this category when it finishes.", http.StatusConflict)
		return
	}
	defer r.discoveryOrch.Release()
	moved, err := r.discoveryStore.DeleteCategory(slug, moveTo)
	if err != nil {
		writeDiscoveryCategoryError(w, "delete", err)
		return
	}
	writeJSON(w, map[string]any{"deleted": slug, "moved": moved, "movedTo": moveTo})
}
