package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Discovery's Add on the new tables (the data rework, phase 3.3; design §4.3): the found sites become link tiles on
// the chosen dashboard in ONE save (store.SaveDashboardAdding), as Add does today: into the chosen folder, or one
// folder per category at the tab's level. "Added" is worked out live (design §2.11, R15): no mark is written, and a
// site already a tile on any dashboard is refused inside the save's transaction. The scan and its results are still
// the old code's until phase 3.7.

const promoteDashboardGone = "The dashboard you chose is no longer on HOPS. Reload the page and choose again."

// promoteInTables adds ordered (the ticked results, loaded and checked by handlePromoteScan) to t.
func (r *Router) promoteInTables(w http.ResponseWriter, req *http.Request, t *promoteTarget, ordered []*discovery.Result, cats []discovery.CategoryInfo) {
	bad := func(format string, a ...any) {
		writeAPIError(w, newAPIError(http.StatusBadRequest, fmt.Sprintf(format, a...)))
	}
	var d *store.Dashboard
	var base int64
	if t.NewDashboard != nil {
		index, err := store.Index(req.Context(), r.storeDB)
		if err != nil {
			writeAPIError(w, tablesRefusal(err, "", promoteDashboardGone))
			return
		}
		paths := make([]interface{}, 0, len(index))
		for _, e := range index {
			paths = append(paths, map[string]interface{}{"path": e.Path})
		}
		name := strings.TrimSpace(t.NewDashboard.Name)
		path := strings.TrimSpace(t.NewDashboard.Path)
		if path == "" {
			path = slugifyDashboardPath(name)
		}
		id, ae := newNodeID("dashboard")
		if ae != nil {
			writeAPIError(w, ae)
			return
		}
		d = &store.Dashboard{ID: id, Name: name, Path: normPath(ensureUniqueDashboardPath(paths, path)), Tabs: []*store.Tab{}}
	} else {
		tree, err := store.Assemble(req.Context(), r.storeDB, t.DashboardID)
		if errors.Is(err, store.ErrNoDashboard) {
			bad(promoteDashboardGone)
			return
		}
		if err != nil {
			writeAPIError(w, tablesRefusal(err, t.DashboardID, promoteDashboardGone))
			return
		}
		d, base = tree.Dashboard, tree.Dashboard.Revision
		// Into a dashboard being edited elsewhere: refused (a new one never is).
		if le := r.editLeaseRefusal(d.ID, configdoc.Obj{"id": d.ID, "name": d.Name}, leaseTokenOf(req)); le != nil {
			writeAPIError(w, le)
			return
		}
	}
	var tab *store.Tab
	if t.NewTab != nil {
		id, ae := newNodeID("tab")
		if ae != nil {
			writeAPIError(w, ae)
			return
		}
		tab = &store.Tab{ID: id, Name: strings.TrimSpace(t.NewTab.Name), Items: []*store.Item{}}
		d.Tabs = append(d.Tabs, tab)
	} else {
		for _, x := range d.Tabs {
			if x.ID == t.TabID {
				tab = x
			}
		}
		if tab == nil {
			bad("The tab you chose is no longer on the dashboard %q. Reload the page and choose again.", nameOrUntitled(d.Name))
			return
		}
	}
	// The tiles first; a page's own icon becomes one of yours in the save's own transaction, so a refused Add
	// leaves no picture behind.
	var icons []store.FoundIcon
	added := map[string]bool{}
	// The new tiles by id, to name a refused one by the name and address that were checked (the row's Edit…
	// changes in).
	byItem := map[string]*store.Item{}
	tiles := make([]*store.Item, len(ordered))
	var notes []string
	for i, res := range ordered {
		it, icon, note, ae := resultItem(res, d.NewItemSize)
		if ae != nil {
			writeAPIError(w, ae)
			return
		}
		if note != "" {
			notes = append(notes, note)
		}
		if icon != nil {
			icons = append(icons, *icon)
		}
		tiles[i], added[it.ID], byItem[it.ID] = it, true, it
	}
	if t.FolderID != "" {
		var folder *store.Item
		(&store.Dashboard{Tabs: []*store.Tab{tab}}).Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if it.ID == t.FolderID && it.Folder != nil {
				folder = it
			}
		})
		if folder == nil {
			bad("The folder you chose is no longer on that tab. Reload the page and choose again.")
			return
		}
		folder.Folder.Items = append(folder.Folder.Items, tiles...)
		store.GrowFolderHolding(tab, t.FolderID) // pushes what it now overlaps below it: never refused for room
	} else {
		// One folder per category, in the order each first appears; a category that no longer exists files under
		// Other (the results page says so before Add).
		var order []string
		byCat := map[string][]*store.Item{}
		infos := map[string]discovery.CategoryInfo{}
		for i, res := range ordered {
			info, _ := discovery.ResolveCategory(res.Category, cats)
			if _, seen := byCat[info.Slug]; !seen {
				order = append(order, info.Slug)
				infos[info.Slug] = info
			}
			byCat[info.Slug] = append(byCat[info.Slug], tiles[i])
		}
		space := tabSpace(tab)
		for _, cat := range order {
			info := infos[cat]
			if f := tabFolderNamed(tab, info.DisplayName); f != nil {
				f.Folder.Items = append(f.Folder.Items, byCat[cat]...)
				store.GrowFolderHolding(tab, f.ID)
				continue
			}
			f, note, ae := newCategoryFolderItem(info, byCat[cat], d.NewItemSize)
			if ae != nil {
				writeAPIError(w, ae)
				return
			}
			if note != "" {
				notes = append(notes, note)
			}
			fw, fh := store.FolderBoxFor(f, len(byCat[cat]), promoteTilesPerRow)
			b := space.placeCells(0, float64(fw), float64(fh))
			f.Placement = &store.Placement{X: int(b.x), Y: int(b.y), W: int(b.w), H: int(b.h)}
			tab.Items = append(tab.Items, f)
		}
	}
	pics := store.NewPictures(filepath.Join(r.config.DataDir, "pictures"))
	tree, err := pics.SaveDashboardAdding(req.Context(), r.storeDB, d, base, added, icons)
	if err != nil {
		var already *store.AlreadyATile
		var iconRefused *store.FoundIconRefused
		if errors.As(err, &iconRefused) {
			it := byItem[iconRefused.ItemID]
			writeAPIError(w, rowTileRefusal(it.Name, it.Link.URL, "Icon: "+strings.TrimSuffix(plainWordsOf(iconRefused.Err), ".")))
			return
		}
		if errors.As(err, &already) {
			it := byItem[already.ItemID]
			writeJSONError(w, fmt.Sprintf("%q at %s has already been added (it is a tile on a dashboard). Untick it and try again.",
				it.Name, it.Link.URL), http.StatusConflict)
			return
		}
		writeAPIError(w, tablesRefusal(err, d.ID, promoteDashboardGone))
		return
	}
	resp := map[string]interface{}{"promoted": len(ordered), "dashboardPath": tree.Dashboard.Path, "dashboardId": tree.Dashboard.ID}
	r.answerAfterTablesWrite(req, resp, notes)
	writeJSON(w, resp)
}

// tabFolderNamed is the tab-level folder of tab named name (case and spaces aside), or nil.
func tabFolderNamed(tab *store.Tab, name string) *store.Item {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, it := range tab.Items {
		if it.Folder != nil && it.Placement != nil && strings.ToLower(strings.TrimSpace(it.Name)) == want {
			return it
		}
	}
	return nil
}

// newCategoryFolderItem is the folder Add makes for one category, holding its tiles: made in HOPS (own size
// items, the Flat shape, its title shown, open), at the dashboard's New item size, with the category's icon.
// Its box is set by the caller.
func newCategoryFolderItem(info discovery.CategoryInfo, tiles []*store.Item, newSize string) (*store.Item, string, *apiError) {
	id, ae := newNodeID("folder")
	if ae != nil {
		return nil, "", ae
	}
	f := &store.Item{ID: id, Kind: store.KindFolder, Name: info.DisplayName, Size: newSize,
		Folder: &store.Folder{Open: true, ItemSizing: "own", // own size: no one contents size (decision 4); boxed as Medium
			Shape: configdoc.ShapeCreated, ShowTitle: true,
			Items: tiles}}
	iconName, iconURL := categoryIconFields(info.Icon)
	icon, ok := builtInIconOf(iconName, iconURL)
	f.Icon = icon
	if !ok {
		return f, oldPictureNote("the folder", info.DisplayName), nil
	}
	return f, "", nil
}

// builtInIconOf is the tree's icon for an icon given by name (a built-in's key, kept as it is) or by a picture
// HOPS serves: a packaged Dashboard Icon (/api/icons/dashboard/<name>.svg) is the built-in "app:<name>" (one HOPS
// doesn't have is refused by the save, naming the tile). false: the picture is one in the icon library of before
// HOPS moved to its new storage, which the tree can't point at (the item gets no icon, and the answer says so).
func builtInIconOf(name, url string) (string, bool) {
	switch {
	case url == "":
		return name, true
	case strings.HasPrefix(url, discovery.DashboardIconPrefix):
		return "app:" + strings.TrimSuffix(strings.TrimPrefix(url, discovery.DashboardIconPrefix), ".svg"), true
	}
	// A built-in's name given as well is not used: the picture is the icon the admin saw, never swapped silently.
	return "", false
}

// oldPictureNote says that what was added has no icon because its picture is from before the new storage.
func oldPictureNote(what, name string) string {
	return fmt.Sprintf("Added without its icon: %s %q (its picture is from before HOPS moved to its new storage); choose one in its Edit.",
		what, name)
}

// resultItem is the link tile Add makes from res, with the Edit… changes the row holds, at size newSize unless
// the row was given one; a page's own icon (a data: picture) is made one of yours first. note says the tile was
// added without its icon (a picture from before the new storage), when so. icon is the page's own picture, to
// be made one of yours in the save (nil for none).
func resultItem(res *discovery.Result, newSize string) (it *store.Item, icon *store.FoundIcon, note string, ae *apiError) {
	ov := res.CurateOverrides
	name := res.SuggestedName
	if v, ok := ov["name"].(string); ok && v != "" {
		name = v
	}
	address := res.SuggestedURL
	if v, ok := ov["url"].(string); ok && v != "" {
		address = v
	}
	if ae := checkResultOverrides(name, address, ov); ae != nil {
		return nil, nil, "", ae
	}
	id, ae := newNodeID("tile")
	if ae != nil {
		return nil, nil, "", ae
	}
	it = &store.Item{ID: id, Kind: store.KindLink, Name: name, Size: newSize, Description: res.SuggestedDesc,
		Link: &store.Link{URL: address}}
	if v, ok := ov["description"].(string); ok {
		it.Description = v
	}
	if v, ok := ov["size"].(string); ok && v != "" {
		it.Size = v
	}
	if v, ok := ov["openMode"].(string); ok && v != "newtab" {
		it.Link.OpenMode = v
	}
	if v, ok := ov[configdoc.AwayURLKey].(string); ok {
		it.Link.AwayURL = v
	}
	if sc, ok := ov["statusCheck"].(map[string]interface{}); ok {
		if p := rowStatusCheck(it.Link, sc); p != "" {
			return nil, nil, "", rowTileRefusal(name, address, "Status check: "+p)
		}
	}
	for key, to := range map[string]*string{"color": &it.Color, "textColor": &it.TextColor, "iconBgColor": &it.IconBgColor} {
		if v, ok := ov[key].(string); ok {
			*to = v
		}
	}
	for key, to := range map[string]**float64{"opacity": &it.Opacity, "textOpacity": &it.TextOpacity, "iconOpacity": &it.IconOpacity} {
		if v, ok := ov[key].(float64); ok {
			*to = &v
		}
	}
	// The icon: the one the results list shows, or the row's Edit… choice.
	iconName, iconURL := res.TileIcon, res.TileIconURL
	_, hasIcon := ov["icon"]
	_, hasIconURL := ov["iconUrl"]
	if hasIcon || hasIconURL {
		iconName, iconURL = "", ""
		if v, _ := ov["icon"].(string); v != "" {
			iconName, iconURL = discovery.RouteTileIcon(v)
		}
		if v, _ := ov["iconUrl"].(string); v != "" {
			iconURL = v
			if n, _ := ov["icon"].(string); !strings.Contains(n, ":") {
				iconName = ""
			}
		}
	}
	switch {
	case ov["noIcon"] == true:
		it.Icon = "none"
	case strings.HasPrefix(strings.ToLower(iconURL), "data:"):
		_, data, err := decodeImageDataURL(iconURL) // the door reads the kind from the bytes themselves
		if err != nil {
			return nil, nil, "", rowTileRefusal(name, address, "Icon: "+strings.TrimSuffix(plainWordsOf(err), "."))
		}
		icon = &store.FoundIcon{ItemID: it.ID, Name: name, Bytes: data}
	default:
		icon, ok := builtInIconOf(iconName, iconURL)
		it.Icon = icon
		if !ok {
			note = oldPictureNote("the tile", name)
		}
	}
	return it, icon, note, nil
}

// plainWordsOf is an error's plain words: a store refusal or failure says its own; anything else its text.
func plainWordsOf(err error) string {
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		return p.Plain()
	}
	return err.Error()
}

// rowStatusCheck sets l's status check from a row's stored settings (enabled, and its rules while it is on: a
// rule does nothing while the check is off, and the tile can't keep one then, decision 4); a rule HOPS can't use
// is the problem, in words.
func rowStatusCheck(l *store.Link, sc map[string]interface{}) string {
	l.StatusCheck = sc["enabled"] == true
	if !l.StatusCheck {
		return ""
	}
	if v, has := sc["timeoutSeconds"]; has && v != nil {
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) || f < 1 || f > float64(configdoc.MaxTileTimeoutSeconds) {
			return fmt.Sprintf("the timeout must be a whole number of seconds from 1 to %d", configdoc.MaxTileTimeoutSeconds)
		}
		n := int(f)
		l.TimeoutSeconds = &n
	}
	if v, ok := sc["mustContain"].(string); ok {
		l.MustContain = v
	}
	if v, has := sc["upCodes"]; has && v != nil {
		s, ok := v.(string)
		codes, err := configdoc.ParseUpCodes(s)
		if !ok || err != nil {
			return "the codes that count as up can't be read (write them like 200-399, 401)"
		}
		for _, c := range codes {
			l.UpCodes = append(l.UpCodes, store.CodeRange{From: c.Lo, To: c.Hi})
		}
	}
	return ""
}
