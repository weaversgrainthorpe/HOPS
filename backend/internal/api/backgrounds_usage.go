package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Where each background picture is used in the old code's stored layout, for its database check and its document
// saves' outside-pictures refusal (db_check.go, icon_url.go). Settings › Backgrounds itself is answered from the tables
// (pictures_tables.go).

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
