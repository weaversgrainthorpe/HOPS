package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Discovery categories on the tables (3.7b step b13), the one list Settings › Discovery › Detectors' Manage
// categories changes and every Discovery Category drop-down reads. A category is named by its ref: a built-in's key
// ("media") or "yours:<id>" (path-escaped in an address). Its icon is a pointer ("" none chosen, "none" No icon, a
// built-in icon's key or "yours:<id>"), checked as the Icons and Backgrounds categories' are (store.AddCategory /
// EditCategory: one piece of code for the three lists, tenet 12).
//
//	GET    /api/discovery/categories          the list (store.DiscoveryCategoriesAnswer)
//	POST   /api/discovery/categories          Add category {name, icon?} → 201 store.CategoryAddedAnswer
//	PATCH  /api/discovery/categories/{ref}    Edit… {name?, icon?} (a part left out stays as it is) → store.PictureChanged
//	DELETE /api/discovery/categories/{ref}    Delete; ?moveTo=<ref> says where what uses it goes → store.CategoryDeleted
//
// Every change takes HOPS's backup first (tablesChange: owner, 2026-12-11, D1 "a"); a backup that couldn't be made
// is said in the answer's warning. A refusal is said in plain words (400), a failure too (500).

const discoveryCategoriesPrefix = "/api/discovery/categories/"

// categoryScanRunningText: a delete while a scan or a file's check runs (it keeps filing results in the categories
// its detectors had when it started).
const categoryScanRunningText = "A scan is running. Delete this category when it finishes."

// discoveryCategoryError is a store error as the answer: a refusal in its plain words (400), anything else a plain
// failure (500). The technical words go to the log only (R4).
func discoveryCategoryError(w http.ResponseWriter, err error, what string) {
	var refused *store.Refused
	if errors.As(err, &refused) {
		slog.Info("a Discovery category change was refused", "component", "discovery", "detail", refused.Detail())
		writeJSONError(w, sentence(refused.Plain()), http.StatusBadRequest)
		return
	}
	var failure *store.Failure
	if errors.As(err, &failure) {
		slog.Error("a Discovery category change failed", "component", "discovery", "what", what, "detail", failure.Detail())
		writeJSONError(w, sentence(failure.Plain()), http.StatusInternalServerError)
		return
	}
	writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't "+what, plainerr.ReloadAgain, err)
}

// handleDiscoveryCategoriesCollection: GET (the list) and POST (Add category) on /api/discovery/categories.
func (r *Router) handleDiscoveryCategoriesCollection(w http.ResponseWriter, req *http.Request) {
	if r.storeDB == nil {
		writeJSONError(w, scanNoTablesWords("Couldn't load the discovery categories"), http.StatusInternalServerError)
		return
	}
	switch req.Method {
	case http.MethodGet:
		list, err := store.ReadDiscoveryCategories(req.Context(), r.storeDB)
		if err != nil {
			discoveryCategoryError(w, err, "load the discovery categories")
			return
		}
		if list.UsesDetail != "" {
			slog.Error("discovery: what uses each category couldn't be counted", "component", "discovery", "detail", list.UsesDetail)
		}
		writeJSON(w, list)
	case http.MethodPost:
		var c store.CategoryChange
		if err := decodeJSONBody(req, &c); err != nil || c.Name == nil {
			writeDevRefusal(w, `Add category needs a JSON body: {"name": "…", "icon": "…"}`, http.StatusBadRequest)
			return
		}
		icon := ""
		if c.Icon != nil {
			icon = *c.Icon
		}
		added, err := store.AddCategory(req.Context(), r.storeDB, store.DiscoveryCategories, *c.Name, icon)
		if err != nil {
			discoveryCategoryError(w, err, "add the category")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		writeJSONBody(w, store.CategoryAddedAnswer{Ref: added.Ref, Warning: backupWarning(req)})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleDiscoveryCategoriesItem: Edit… (PATCH) and Delete (DELETE) of one category of yours.
func (r *Router) handleDiscoveryCategoriesItem(w http.ResponseWriter, req *http.Request) {
	// req.URL.Path is already unescaped: the ref is unescaped once, never twice (as the picture categories').
	ref := strings.TrimPrefix(req.URL.Path, discoveryCategoriesPrefix)
	if ref == "" || strings.Contains(ref, "/") {
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	if r.storeDB == nil {
		writeJSONError(w, scanNoTablesWords("Couldn't change the category"), http.StatusInternalServerError)
		return
	}
	ctx := req.Context()
	switch req.Method {
	case http.MethodPatch:
		var c store.CategoryChange
		if err := decodeJSONBody(req, &c); err != nil || (c.Name == nil && c.Icon == nil) {
			writeDevRefusal(w, `Edit category needs a JSON body: {"name": "…", "icon": "…"}`, http.StatusBadRequest)
			return
		}
		if err := store.EditCategory(ctx, r.storeDB, store.DiscoveryCategories, ref, c.Name, c.Icon); err != nil {
			discoveryCategoryError(w, err, "change the category")
			return
		}
		writeJSON(w, store.PictureChanged{OK: true, Warning: backupWarning(req)})
	case http.MethodDelete:
		// A running scan read its detectors when it started and keeps filing results in their categories, so a
		// delete now could leave it a category that no longer exists. The scan slot is held for the delete, so no
		// scan starts during it either.
		if !r.discoveryOrch.Reserve() {
			writeJSONError(w, categoryScanRunningText, http.StatusConflict)
			return
		}
		defer r.discoveryOrch.Release()
		moved, err := store.DeleteCategory(ctx, r.storeDB, store.DiscoveryCategories, ref, req.URL.Query().Get("moveTo"))
		if err != nil {
			discoveryCategoryError(w, err, "delete the category")
			return
		}
		writeJSON(w, store.CategoryDeleted{Moved: moved, Warning: backupWarning(req)})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// ---- the old discovery store's categories, for the old routes that still read them until 3.7b b18 -------------

// discoveryCategoryList is the old store's merged list (the old Add and a result's category on the old scan routes).
func (r *Router) discoveryCategoryList() ([]discovery.CategoryInfo, error) {
	return r.discoveryStore.Categories()
}

// categoryIconFields: the folder fields for an old category's icon (an image is the folder's iconUrl).
func categoryIconFields(icon string) (name, url string) {
	if strings.HasPrefix(icon, "/") {
		return "", icon
	}
	return icon, ""
}
