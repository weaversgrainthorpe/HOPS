package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The old code's icon helpers that its outside-pictures pass and database check still use (outside_pass.go,
// db_check.go): where an icon address is used in the stored layout, and the uploaded-icon address rule. Settings ›
// Icons itself is answered from the tables (pictures_tables.go).

// maxIconNameLen bounds icon and category names (characters).
const maxIconNameLen = store.MaxNameLen

// An uploaded icon's URL: a plain file name under /icons/ (what uploads produce), never a path, a hidden file or
// another origin.
var iconImageURLPattern = regexp.MustCompile(`^/icons/[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}$`)

func validIconImageURL(u string) bool {
	return iconImageURLPattern.MatchString(u) && !strings.Contains(u, "..")
}

// iconUse is one place that shows an image: a tile, folder, tab or dashboard.
// The ids are for Locate and the tile dialog (Settings › Icons lists every
// place with its own buttons); the names are for the place's label.
type iconUse struct {
	Kind          string `json:"kind"` // tile | folder | tab | dashboard | detector-category | detector | icon-category | background-category
	ID            string `json:"id"`   // the tile's, folder's, tab's or dashboard's own id
	Name          string `json:"name"`
	DashboardID   string `json:"dashboardId"`
	DashboardPath string `json:"dashboardPath"`
	Dashboard     string `json:"dashboard"`
	TabID         string `json:"tabId,omitempty"`
	Tab           string `json:"tab,omitempty"`
	// Folder is the innermost folder holding a tile or folder, if any.
	Folder string `json:"folder,omitempty"`
	// The folders holding a tile or folder (not the folder itself),
	// outermost first: ids for Locate, names for the place's path.
	FolderIDs []string `json:"folderIds,omitempty"`
	Folders   []string `json:"folders,omitempty"`
}

func useStr(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }

// dashboardIconUse, tabIconUse and nodeIconUse: the place a dashboard, a tab
// or a tile/folder is (shared by the uploads' and the packaged icons' usage).
func dashboardIconUse(dash configdoc.Obj) iconUse {
	name := useStr(dash, "name")
	return iconUse{Kind: "dashboard", ID: useStr(dash, "id"), Name: name, DashboardID: useStr(dash, "id"), DashboardPath: useStr(dash, "path"), Dashboard: name}
}

func tabIconUse(dash, tab configdoc.Obj) iconUse {
	u := dashboardIconUse(dash)
	u.Kind, u.ID, u.Name, u.TabID, u.Tab = "tab", useStr(tab, "id"), useStr(tab, "name"), useStr(tab, "id"), useStr(tab, "name")
	return u
}

func nodeIconUse(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) iconUse {
	u := tabIconUse(dash, tab)
	u.Kind, u.ID, u.Name = "tile", useStr(node, "id"), useStr(node, "name")
	if node["kind"] == "folder" {
		u.Kind = "folder"
	}
	if len(path) > 0 {
		u.Folder = useStr(path[len(path)-1], "name")
		u.FolderIDs = make([]string, len(path))
		u.Folders = make([]string, len(path))
		for i, f := range path {
			u.FolderIDs[i], u.Folders[i] = useStr(f, "id"), useStr(f, "name")
		}
	}
	return u
}

// iconUsageByURL walks a v3 document and returns, for each image URL, the
// places that use it as their icon (iconUrl), in document order.
func iconUsageByURL(doc configdoc.Obj) map[string][]iconUse {
	out := map[string][]iconUse{}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		if u := useStr(dash, "iconUrl"); u != "" {
			out[u] = append(out[u], dashboardIconUse(dash))
		}
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			if tab == nil {
				continue
			}
			if u := useStr(tab, "iconUrl"); u != "" {
				out[u] = append(out[u], tabIconUse(dash, tab))
			}
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if u := useStr(node, "iconUrl"); u != "" {
			out[u] = append(out[u], nodeIconUse(dash, tab, path, node))
		}
		return true
	})
	return out
}

// cleanDisplayName is the one name rule (store.CleanName: valid text, at most maxIconNameLen characters, no
// control characters, the invisible formatting characters removed) for an icon's or background's name, in the
// words of what is named ("The icon"). Names are stored and shown as text only.
func cleanDisplayName(s, what string) (string, error) {
	n, err := store.CleanName(s)
	if err != nil {
		return "", fmt.Errorf("%s couldn't be saved: %s", what, err.Error())
	}
	return n, nil
}

// iconFilePath maps an uploaded icon's URL (/icons/<file>) to its file in the
// data directory, or "" when the URL is not a plain uploaded-icon path.
func (r *Router) iconFilePath(imageURL string) string {
	if !validIconImageURL(imageURL) {
		return ""
	}
	return filepath.Join(r.config.DataDir, "icons", strings.TrimPrefix(imageURL, "/icons/"))
}

// decodeJSONBody decodes a small JSON request body (at most 64 KiB).
func decodeJSONBody(req *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(req.Body, 64<<10)).Decode(v)
}

// writeJSONBody encodes v after the caller has written the status.
func writeJSONBody(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}
