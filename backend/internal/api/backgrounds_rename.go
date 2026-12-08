package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// The built-in background category uploads go into, written once in assets.UploadsBackgroundCategory (the
// store's catalogue reads it too). 3.2 named it "Uploads", as on Settings › Icons (it was "Uploaded"); its id
// stays "uploaded".
var (
	uploadedBackgroundCategoryID   = assets.UploadsBackgroundCategory.ID
	UploadedBackgroundCategoryName = assets.UploadsBackgroundCategory.Name
)

const uploadedBackgroundCategoryOld = "Uploaded"

// renameUploadedBackgroundCategory renames the built-in "Uploaded" background category to "Uploads"
// in backgrounds.json, once, at start-up (the "Discovered" rename's pattern, icon_seeds.go). Narrow
// and idempotent: only the built-in row (id "uploaded") and only while it still has the old name, so
// a name changed any other way is left alone. Category names are unique (any case), so if one of
// your own categories is already called Uploads, the built-in keeps its old name, a warning names
// it in the log, and a notice says so (bgUploadsClashNotice). No backgrounds.json yet: nothing to do (a fresh install gets "Uploads" from defaultCategories).
// The file is replaced atomically (written beside it, then renamed), so a failure leaves it as it was.
func (r *Router) renameUploadedBackgroundCategory() error {
	return renameUploadedBackgroundCategoryIn(r.getBackgroundDataPath())
}

func renameUploadedBackgroundCategoryIn(path string) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- the data dir's own backgrounds.json, never user input
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("couldn't read %s to rename the Uploaded background category: %w", path, err)
	}
	// Decoded loosely, so every field the file has (known or not) is written back unchanged.
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("couldn't read %s to rename the Uploaded background category: %w", path, err)
	}
	var cats []map[string]json.RawMessage
	if c, ok := doc["categories"]; ok {
		if err := json.Unmarshal(c, &cats); err != nil {
			return fmt.Errorf("couldn't read the categories in %s: %w", path, err)
		}
	}
	str := func(m map[string]json.RawMessage, k string) string {
		var s string
		_ = json.Unmarshal(m[k], &s)
		return s
	}
	at := -1
	taken := ""
	for i, c := range cats {
		id, name := str(c, "id"), str(c, "name")
		if id == uploadedBackgroundCategoryID {
			if name == uploadedBackgroundCategoryOld {
				at = i
			}
			continue
		}
		if strings.EqualFold(name, UploadedBackgroundCategoryName) && taken == "" {
			taken = name
		}
	}
	if at < 0 {
		return nil // already renamed, renamed by you, or not there: left alone
	}
	if taken != "" {
		slog.Warn("the built-in background category keeps its old name: one of your own categories already has the new one",
			"component", "backgrounds", "builtin", uploadedBackgroundCategoryOld, "wanted", UploadedBackgroundCategoryName, "taken_by", taken)
		return nil
	}
	name, _ := json.Marshal(UploadedBackgroundCategoryName)
	cats[at]["name"] = name
	c, err := json.Marshal(cats)
	if err != nil {
		return err
	}
	doc["categories"] = c
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".backgrounds-*.json")
	if err != nil {
		return fmt.Errorf("couldn't rename the Uploaded background category: %w", err)
	}
	defer os.Remove(tmp.Name()) // gone after the rename; cleans up after a failure
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return fmt.Errorf("couldn't rename the Uploaded background category: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("couldn't rename the Uploaded background category: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { // #nosec G302 -- as saveBackgroundData: non-secret metadata
		return fmt.Errorf("couldn't rename the Uploaded background category: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("couldn't rename the Uploaded background category: %w", err)
	}
	return nil
}

// noticeBgUploadsTaken is the warning shown while one of your own background categories is called
// "Uploads" (computed each time from backgrounds.json, so it goes once that category is renamed).
const noticeBgUploadsTaken = "background-uploads-name-taken"

// bgUploadsClashNotice: one of your own background categories is called "Uploads", the built-in
// Uploads category's name (only possible from before 3.2 reserved it), so the built-in one is still
// called "Uploaded": said, never silent. A backgrounds.json that can't be read gives no notice here;
// Settings › Backgrounds and the background picker show that failure themselves.
func (r *Router) bgUploadsClashNotice() (notice, bool) {
	data, err := r.loadBackgroundData()
	if err != nil {
		return notice{}, false
	}
	taken := uploadsNameTakenBy(data.Categories)
	if taken == "" {
		return notice{}, false
	}
	return notice{
		ID: noticeBgUploadsTaken,
		Text: "Your category \"" + taken + "\" has the same name as HOPS's own, so new uploads go into \"" +
			uploadedBackgroundCategoryOld + "\" instead. To fix it, open Settings › Backgrounds › Manage categories and rename yours with Edit….",
		Level: "warning",
		// It can't be dismissed: it goes when the clash is fixed (never hidden while it lasts).
		Sticky: true,
	}, true
}

// noticeBgRename is the warning shown when the start-up rename failed.
const noticeBgRename = "background-uploads-rename-failed"

func (r *Router) bgRenameNotice() (notice, bool) {
	if r.bgRenameErr == nil {
		return notice{}, false
	}
	// Plain words in the text; Go's error, with its path, only in HOPS's log, where the start wrote it (review 3.6c list
	// r7, R7-3; fix round 25: no Details).
	return notice{
		ID: noticeBgRename,
		Text: "HOPS couldn't rename the background category \"Uploaded\" to \"Uploads\" when it started: " + plainerr.Reason(r.bgRenameErr) +
			". Your backgrounds are fine; the category keeps its old name. " + checkDataFolder + " Then " + restartHow + ".",
		Level:  "warning",
	}, true
}
