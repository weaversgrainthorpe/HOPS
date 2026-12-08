package api

import (
	"image"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Settings › Backgrounds: where each background picture is used, and the
// size of each uploaded picture. Computed from the stored layout and the
// files on every request, never cached; when the layout can't be read the
// answer is an error, never "not used".

// bgUse is one dashboard, tab or folder whose background shows a picture
// (its single picture or one of its slideshow's).
type bgUse struct {
	Kind          string `json:"kind"` // dashboard | tab | folder
	ID            string `json:"id"`
	Name          string `json:"name"`
	DashboardID   string `json:"dashboardId"`
	DashboardPath string `json:"dashboardPath"`
	Dashboard     string `json:"dashboard"`
	TabID         string `json:"tabId,omitempty"`
	Tab           string `json:"tab,omitempty"`
	// The folders from the tab down to (and including) a folder use,
	// outermost first: ids for Locate, names for the place's label.
	FolderIDs []string `json:"folderIds,omitempty"`
	Folders   []string `json:"folders,omitempty"`
	// Off: the background is switched off (the inherit form keeps the
	// picture stored, but it isn't shown until switched back on).
	Off bool `json:"off,omitempty"`
	// Slideshow: the picture is one of a slideshow's (the others still show).
	Slideshow bool `json:"slideshow,omitempty"`
}

// bgFile is what the page says about an uploaded picture's file.
type bgFile struct {
	Bytes  int64 `json:"bytes"`
	Width  int   `json:"width,omitempty"`
	Height int   `json:"height,omitempty"`
	// Missing: the picture is listed but its file isn't on the server.
	Missing bool `json:"missing,omitempty"`
	// Unreadable: the file is there but its picture size couldn't be read.
	Unreadable bool `json:"unreadable,omitempty"`
}

// backgroundURLs returns the picture URLs a background object shows (its
// single picture, or its slideshow's, each once) and whether it is off.
func backgroundURLs(raw any) (urls []string, off bool) {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return nil, false
	}
	off, _ = bg["inherit"].(bool)
	seen := map[string]bool{}
	add := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	switch bg["type"] {
	case "image":
		s, _ := bg["value"].(string)
		add(s)
	case "slideshow":
		imgs, _ := bg["images"].([]any)
		for _, im := range imgs {
			s, _ := im.(string)
			add(s)
		}
	}
	return urls, off
}

// backgroundUsageByURL walks a v3 document and returns, for each picture
// URL, the dashboards, tabs and folders whose background uses it, in
// document order (each dashboard, then its tabs, then its folders).
func backgroundUsageByURL(doc configdoc.Obj) map[string][]bgUse {
	return backgroundUsageWith(doc, backgroundURLs)
}

// backgroundUsageWith is backgroundUsageByURL with the pictures each background holds read by urlsOf
// (Task 195's outside pictures read every stored one, whatever the type draws).
func backgroundUsageWith(doc configdoc.Obj, urlsOf func(any) ([]string, bool)) map[string][]bgUse {
	out := map[string][]bgUse{}
	str := func(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }
	record := func(raw any, use bgUse) {
		urls, off := urlsOf(raw)
		use.Off = off
		if bg, ok := raw.(configdoc.Obj); ok {
			use.Slideshow = bg["type"] == "slideshow"
		}
		for _, u := range urls {
			out[u] = append(out[u], use)
		}
	}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		base := bgUse{DashboardID: str(dash, "id"), DashboardPath: str(dash, "path"), Dashboard: str(dash, "name")}
		du := base
		du.Kind, du.ID, du.Name = "dashboard", base.DashboardID, base.Dashboard
		record(dash["background"], du)
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			if tab == nil {
				continue
			}
			tu := base
			tu.Kind, tu.ID, tu.Name, tu.TabID, tu.Tab = "tab", str(tab, "id"), str(tab, "name"), str(tab, "id"), str(tab, "name")
			record(tab["background"], tu)
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if node["kind"] != "folder" {
			return true
		}
		if _, has := node["background"]; !has {
			return true
		}
		chain := append(append([]configdoc.Obj(nil), path...), node)
		ids := make([]string, len(chain))
		names := make([]string, len(chain))
		for i, f := range chain {
			ids[i], names[i] = str(f, "id"), str(f, "name")
		}
		record(node["background"], bgUse{
			Kind: "folder", ID: str(node, "id"), Name: str(node, "name"),
			DashboardID: str(dash, "id"), DashboardPath: str(dash, "path"), Dashboard: str(dash, "name"),
			TabID: str(tab, "id"), Tab: str(tab, "name"), FolderIDs: ids, Folders: names,
		})
		return true
	})
	return out
}

// backgroundFiles reports each uploaded picture's file: its size in bytes
// and in pixels (read from the header only), by URL. Listed pictures whose
// file is gone are marked missing, never left out.
// listErr is set (in words) when the pictures folder couldn't be listed.
func (r *Router) backgroundFiles(listed []BackgroundImage) (out map[string]bgFile, listErr string) {
	out = map[string]bgFile{}
	dir := filepath.Join(r.config.DataDir, "backgrounds")
	describe := func(name string) (bgFile, bool) {
		p := filepath.Join(dir, name)
		st, err := os.Lstat(p) // #nosec G304 G703 -- name validated (ValidImageName / a directory listing) under the data dir
		if err != nil || !st.Mode().IsRegular() {
			return bgFile{Missing: true}, false
		}
		f := bgFile{Bytes: st.Size()}
		fh, err := os.Open(p) // #nosec G304 -- see above
		if err != nil {
			slog.Warn("background usage: could not open a picture", "component", "backgrounds", "file", name, "error", err)
			f.Unreadable = true
			return f, true
		}
		defer fh.Close()
		cfg, _, err := image.DecodeConfig(fh)
		if err != nil {
			slog.Warn("background usage: could not read a picture's size", "component", "backgrounds", "file", name, "error", err)
			f.Unreadable = true
			return f, true
		}
		f.Width, f.Height = cfg.Width, cfg.Height
		return f, true
	}
	// Every picture file on disk (the list shows those without a record too).
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !database.AllowedImageExt("backgrounds", strings.ToLower(filepath.Ext(name))) {
				continue
			}
			if f, ok := describe(name); ok {
				out["/backgrounds/"+name] = f
			}
		}
	} else if !os.IsNotExist(err) {
		slog.Warn("background usage: could not list the pictures folder", "component", "backgrounds", "error", err)
		listErr = plainFailure("Couldn't read the folder of uploaded backgrounds, so their sizes are unknown", err)
	}
	for _, img := range listed {
		if img.Source != "uploaded" || !strings.HasPrefix(img.URL, "/backgrounds/") {
			continue
		}
		if _, ok := out[img.URL]; ok {
			continue
		}
		name := strings.TrimPrefix(img.URL, "/backgrounds/")
		if !database.ValidImageName(name) {
			out[img.URL] = bgFile{Missing: true}
			continue
		}
		f, _ := describe(name)
		out[img.URL] = f
	}
	return out, listErr
}

// handleBackgroundUsage: GET /api/backgrounds/usage (admin). "uses" maps a
// picture URL to the places that show it; a URL that isn't a key is not
// used (the whole layout was read). "files" maps each uploaded picture's URL
// to its file's size. Not cached.
func (r *Router) handleBackgroundUsage(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("background usage: could not read the layout", "component", "backgrounds", "error", err)
		writeJSONError(w, plainFailure("Couldn't read the dashboards to work out where backgrounds are used", err), http.StatusInternalServerError)
		return
	}
	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", plainerr.ReloadAgain, err)
		return
	}
	files, filesErr := r.backgroundFiles(bgData.Images)
	resp := map[string]any{
		"fetchedAt": hopstime.Stamp(time.Now()),
		"uses":      backgroundUsageByURL(doc),
		"files":     files,
	}
	if filesErr != "" {
		resp["filesError"] = filesErr
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, resp)
}

// unrecordedBackgroundFile finds the picture file whose name without its
// extension is id (the ID the list gives a file with no record), with any
// case of extension ("Photo.JPG"). Only names from the folder listing are
// returned, so id can never point outside it; the name must pass
// ValidImageName and have a background picture extension. regularOnly
// refuses anything but a regular file (a symlink, a device).
func (r *Router) unrecordedBackgroundFile(id string, regularOnly bool) (string, bool) {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return "", false
	}
	entries, err := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("backgrounds: could not list the pictures folder", "component", "backgrounds", "error", err)
		}
		return "", false
	}
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		if e.IsDir() || name[:len(name)-len(ext)] != id || !database.AllowedImageExt("backgrounds", strings.ToLower(ext)) || !database.ValidImageName(name) {
			continue
		}
		if regularOnly && !e.Type().IsRegular() {
			continue
		}
		return name, true
	}
	return "", false
}
