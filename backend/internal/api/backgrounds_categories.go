package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Background categories (Settings › Backgrounds' Manage categories dialog), checked as Settings › Icons checks its categories (icons_manage.go):
//   - names are trimmed, 1–100 characters, no control characters, and unique ignoring case;
//   - "Uploads" is the built-in category's name, so it is never a name of your own (Task 48), even
//     while the built-in one still has its old name "Uploaded";
//   - a category can have its own icon (optional, Task 87): none sent on create, or "", is no icon; on
//     edit a missing icon changes nothing and "" clears it; any other is checked by categoryIconProblem
//     (the rule every kind of category shares: an Iconify name or a picture HOPS serves, such as an
//     upload in Uploads);
//   - built-in categories can't be renamed or deleted;
//   - a category that holds pictures is refused (409, with pictureCount) unless moveTo names where
//     they go: pictures are never deleted with their category, and never moved without being asked.

// isBuiltinBackgroundCategory: one of the categories HOPS ships (defaultCategories).
func isBuiltinBackgroundCategory(id string) bool {
	for _, c := range defaultCategories {
		if c.ID == id {
			return true
		}
	}
	return false
}

// uploadsNameTakenBy: the name of one of your own background categories that is called "Uploads"
// (any case), the built-in Uploads category's name, or "" when none is. Such a category can only be
// left from before 3.2 reserved the name (Task 48); while it is there, the built-in category keeps its
// old name "Uploaded", so no two categories share a name, and a notice says so (bgUploadsClashNotice).
func uploadsNameTakenBy(cats []BackgroundCategory) string {
	for _, c := range cats {
		if !isBuiltinBackgroundCategory(c.ID) && strings.EqualFold(strings.TrimSpace(c.Name), UploadedBackgroundCategoryName) {
			return c.Name
		}
	}
	return ""
}

// mergeBuiltinBackgroundCategories makes the stored list hold every built-in category as HOPS ships
// it (Task 90): one missing from the file (an older or hand-restored backgrounds.json) is added, and
// a built-in one's icon is the shipped one (built-in categories can't be edited). The built-in Uploads
// category is called "Uploads", or "Uploaded" while one of your own categories has the name "Uploads"
// (uploadsNameTakenBy: never two categories with one name, and never your category renamed for you).
// It changes only what was read; the file is written with it on the next save.
func mergeBuiltinBackgroundCategories(data *BackgroundData) {
	uploadsName := UploadedBackgroundCategoryName
	if uploadsNameTakenBy(data.Categories) != "" {
		uploadsName = uploadedBackgroundCategoryOld
	}
	for _, def := range defaultCategories {
		at := backgroundCategoryIndex(data, def.ID)
		if at < 0 {
			c := def
			if c.ID == uploadedBackgroundCategoryID {
				c.Name = uploadsName
			}
			data.Categories = append(data.Categories, c)
			continue
		}
		data.Categories[at].Icon = def.Icon
		if def.ID == uploadedBackgroundCategoryID && data.Categories[at].Name == uploadedBackgroundCategoryOld {
			// The 3.2 rename (backgrounds_rename.go), as soon as the name is free.
			data.Categories[at].Name = uploadsName
		}
	}
}

// backgroundCategoryNameProblem: why name can't be used by the category exceptID (""
// for a new one), or "" when it can.
func backgroundCategoryNameProblem(data *BackgroundData, name, exceptID string) string {
	if strings.EqualFold(name, UploadedBackgroundCategoryName) || strings.EqualFold(name, uploadedBackgroundCategoryOld) {
		return fmt.Sprintf("%q is the name of the built-in category for uploads. Choose another name.", name)
	}
	for _, c := range data.Categories {
		if c.ID != exceptID && strings.EqualFold(strings.TrimSpace(c.Name), name) {
			return fmt.Sprintf("There is already a category called %q.", c.Name)
		}
	}
	return ""
}

func backgroundCategoryIndex(data *BackgroundData, id string) int {
	for i, c := range data.Categories {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// newBackgroundCategoryID: a random id no category has (never shown).
func newBackgroundCategoryID(data *BackgroundData) (string, error) {
	for range 8 {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		id := hex.EncodeToString(b)
		if backgroundCategoryIndex(data, id) < 0 && !isBuiltinBackgroundCategory(id) {
			return id, nil
		}
	}
	return "", fmt.Errorf("no free category id")
}

// validBackgroundCategoryID: an id a caller may suggest (a slug: a-z, 0-9 and dashes).
func validBackgroundCategoryID(id string) bool {
	return categoryIDRe.MatchString(id)
}

// handleBackgroundCategories: GET (list) and POST (add) /api/backgrounds/categories (admin).
// POST answers with the category as stored; its id is the one suggested when that is free and
// valid, else a new one, so a caller must use the id in the answer.
func (r *Router) handleBackgroundCategories(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Lock order: bgMu, then iconFilesMu, then a database transaction (backgrounds_web_copy.go).
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	if req.Method == http.MethodGet {
		writeJSON(w, bgData.Categories)
		return
	}

	var body BackgroundCategory
	if err := decodeJSONBody(req, &body); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	name, err := cleanCategoryName(body.Name)
	if err != nil {
		writeJSONError(w, err.Error()+".", http.StatusBadRequest)
		return
	}
	if body.ID != "" && !validBackgroundCategoryID(body.ID) {
		writeDevRefusal(w, badCategoryIDText, http.StatusBadRequest)
		return
	}
	own := 0
	for _, c := range bgData.Categories {
		if !isBuiltinBackgroundCategory(c.ID) {
			own++
		}
	}
	if own >= maxOwnCategories {
		writeJSONError(w, categoryLimitText, http.StatusBadRequest)
		return
	}
	if problem := backgroundCategoryNameProblem(bgData, name, ""); problem != "" {
		writeJSONError(w, problem, http.StatusConflict)
		return
	}
	id := body.ID
	if !validBackgroundCategoryID(id) || backgroundCategoryIndex(bgData, id) >= 0 || isBuiltinBackgroundCategory(id) {
		if id, err = newBackgroundCategoryID(bgData); err != nil {
			writeJSONError(w, "HOPS couldn't add that just now. Try again.", http.StatusInternalServerError)
			return
		}
	}
	icon := strings.TrimSpace(body.Icon) // none sent, or "": no icon (Task 87)
	if p, err := r.categoryIconProblem(&icon); err != nil {
		writeIconCheckFailure(w, err)
		return
	} else if p != "" {
		writeJSONError(w, p, http.StatusBadRequest)
		return
	}
	cat := BackgroundCategory{ID: id, Name: name, Icon: icon}
	bgData.Categories = append(bgData.Categories, cat)
	if err := r.saveBackgroundData(bgData); err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the change to your backgrounds", "See Settings › Logs.", err)
		return
	}
	writeJSON(w, cat)
}

// handleBackgroundCategoryActions: PUT (rename) and DELETE[?moveTo=other]
// /api/backgrounds/categories/{id} (admin; your own categories only).
func (r *Router) handleBackgroundCategoryActions(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPut && req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	categoryID := strings.TrimPrefix(req.URL.Path, "/api/backgrounds/categories/")
	if categoryID == "" {
		writeDevRefusal(w, "Category ID required", http.StatusBadRequest)
		return
	}
	if isBuiltinBackgroundCategory(categoryID) {
		verb := "renamed"
		if req.Method == http.MethodDelete {
			verb = "deleted"
		}
		writeJSONError(w, "Built-in categories can't be "+verb+".", http.StatusBadRequest)
		return
	}
	// Lock order: bgMu, then iconFilesMu, then a database transaction (backgrounds_web_copy.go).
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", "Reload the page; if it keeps happening, see Settings › Logs.", err)
		return
	}
	at := backgroundCategoryIndex(bgData, categoryID)
	if at < 0 {
		writeJSONError(w, "That category no longer exists.", http.StatusNotFound)
		return
	}

	if req.Method == http.MethodPut {
		var body struct {
			Name *string `json:"name"`
			Icon *string `json:"icon"`
		}
		if err := decodeJSONBody(req, &body); err != nil {
			writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		if body.Name != nil {
			name, err := cleanCategoryName(*body.Name)
			if err != nil {
				writeJSONError(w, err.Error()+".", http.StatusBadRequest)
				return
			}
			if problem := backgroundCategoryNameProblem(bgData, name, categoryID); problem != "" {
				writeJSONError(w, problem, http.StatusConflict)
				return
			}
			bgData.Categories[at].Name = name
		}
		// No icon field leaves the icon as it is; "" clears it (Task 87: optional).
		if body.Icon != nil {
			icon := strings.TrimSpace(*body.Icon)
			if p, err := r.categoryIconProblem(&icon); err != nil {
				writeIconCheckFailure(w, err)
				return
			} else if p != "" {
				writeJSONError(w, p, http.StatusBadRequest)
				return
			}
			bgData.Categories[at].Icon = icon
		}
		if err := r.saveBackgroundData(bgData); err != nil {
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the change to your backgrounds", "See Settings › Logs.", err)
			return
		}
		writeJSONSuccess(w)
		return
	}

	// DELETE
	moveTo := req.URL.Query().Get("moveTo")
	if moveTo != "" {
		if moveTo == categoryID {
			writeJSONError(w, "Choose a different category for its backgrounds.", http.StatusBadRequest)
			return
		}
		if backgroundCategoryIndex(bgData, moveTo) < 0 {
			writeJSONError(w, "The category chosen for its backgrounds doesn't exist.", http.StatusBadRequest)
			return
		}
	}
	count := 0
	for _, img := range bgData.Images {
		if img.Category == categoryID {
			count++
		}
	}
	if count > 0 && moveTo == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(w, map[string]any{
			"error":        "This category has " + counted.Words(count, "background; choose where it goes before deleting it.", "backgrounds; choose where they go before deleting it."),
			"status":       http.StatusConflict,
			"pictureCount": count,
		})
		return
	}
	for i, img := range bgData.Images {
		if img.Category == categoryID {
			bgData.Images[i].Category = moveTo
		}
	}
	bgData.Categories = append(bgData.Categories[:at], bgData.Categories[at+1:]...)
	if err := r.saveBackgroundData(bgData); err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the change to your backgrounds", "See Settings › Logs.", err)
		return
	}
	writeJSON(w, map[string]any{"success": true, "moved": count})
}
