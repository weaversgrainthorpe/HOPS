package api

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Discovery's Add on the new tables (the data rework, phase 3.3; design §4.3): the found sites become link tiles on
// the chosen dashboard in ONE save (store.SaveDashboardAdding), as Add does today: into the chosen folder, or one
// folder per category at the tab's level. "Added" is worked out live (design §2.11, R15): no mark is written, and a
// site already a tile on any dashboard is refused inside the save's transaction. The ticked results are the latest
// scan's (handleScanAdd, discovery_scan_add.go).

const promoteDashboardGone = "The dashboard you chose is no longer on HOPS. Reload the page and choose again."

// addPlace is where an Add puts its tiles: the dashboard (read now, at revision base; a new one is made in the
// save), the tab, and the folder chosen (nil: one folder per category at the tab's level).
type addPlace struct {
	d      *store.Dashboard
	base   int64
	tab    *store.Tab
	folder *store.Item
}

// addPlaceOf reads and checks t (validatePromoteTarget passed): the dashboard (or a new one with its unique
// address), its tab (or a new one) and the folder chosen. Refused, said and nothing changed (false): the
// dashboard, tab or folder no longer there, the dashboard being edited in another browser.
func (r *Router) addPlaceOf(w http.ResponseWriter, req *http.Request, t *promoteTarget) (*addPlace, bool) {
	bad := func(format string, a ...any) {
		writeAPIError(w, newAPIError(http.StatusBadRequest, fmt.Sprintf(format, a...)))
	}
	p := &addPlace{}
	if t.NewDashboard != nil {
		index, err := store.Index(req.Context(), r.storeDB)
		if err != nil {
			writeAPIError(w, tablesRefusal(err, "", promoteDashboardGone))
			return nil, false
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
			return nil, false
		}
		p.d = &store.Dashboard{ID: id, Name: name, Path: normPath(ensureUniqueDashboardPath(paths, path)), Tabs: []*store.Tab{}}
	} else {
		tree, err := store.Assemble(req.Context(), r.storeDB, t.DashboardID)
		if errors.Is(err, store.ErrNoDashboard) {
			bad(promoteDashboardGone)
			return nil, false
		}
		if err != nil {
			writeAPIError(w, tablesRefusal(err, t.DashboardID, promoteDashboardGone))
			return nil, false
		}
		p.d, p.base = tree.Dashboard, tree.Dashboard.Revision
		// Into a dashboard being edited elsewhere: refused (a new one never is).
		if le := r.editLeaseRefusal(p.d.ID, configdoc.Obj{"id": p.d.ID, "name": p.d.Name}, leaseTokenOf(req)); le != nil {
			writeAPIError(w, le)
			return nil, false
		}
	}
	if t.NewTab != nil {
		id, ae := newNodeID("tab")
		if ae != nil {
			writeAPIError(w, ae)
			return nil, false
		}
		p.tab = &store.Tab{ID: id, Name: strings.TrimSpace(t.NewTab.Name), Items: []*store.Item{}}
		p.d.Tabs = append(p.d.Tabs, p.tab)
	} else {
		for _, x := range p.d.Tabs {
			if x.ID == t.TabID {
				p.tab = x
			}
		}
		if p.tab == nil {
			bad("The tab you chose is no longer on the dashboard %q. Reload the page and choose again.", untitled(p.d.Name))
			return nil, false
		}
	}
	if t.FolderID != "" {
		(&store.Dashboard{Tabs: []*store.Tab{p.tab}}).Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
			if it.ID == t.FolderID && it.Folder != nil {
				p.folder = it
			}
		})
		if p.folder == nil {
			bad("The folder you chose is no longer on that tab. Reload the page and choose again.")
			return nil, false
		}
	}
	return p, true
}

// addFolder is the category folder a tile of an Add goes in when no folder was chosen: the category's key, name
// and icon.
type addFolder struct {
	Key, Name, Icon string
}

// addInto adds tiles (made at the dashboard's New item size) to place in ONE save (store.SaveDashboardAdding):
// into the chosen folder, or tile i into folders[i]'s folder at the tab's level (one with that name reused, else
// made where there is room). icons are pages' own pictures, made yours in the save; notes are said with the
// answer. Refused, nothing added: a site already a tile (named as it was checked), a picture the door refuses,
// what every save refuses.
func (r *Router) addInto(w http.ResponseWriter, req *http.Request, place *addPlace, tiles []*store.Item, folders []addFolder,
	icons []store.FoundIcon, notes []string) {
	d, tab := place.d, place.tab
	// The new tiles by id, to name a refused one by the name and address that were checked (the row's Edit…
	// changes in).
	added := map[string]bool{}
	byItem := map[string]*store.Item{}
	for _, it := range tiles {
		added[it.ID], byItem[it.ID] = true, it
	}
	if place.folder != nil {
		place.folder.Folder.Items = append(place.folder.Folder.Items, tiles...)
		store.GrowFolderHolding(tab, place.folder.ID) // pushes what it now overlaps below it: never refused for room
	} else {
		// One folder per category, in the order each first appears.
		var order []string
		byCat := map[string][]*store.Item{}
		infos := map[string]addFolder{}
		for i, f := range folders {
			if _, seen := byCat[f.Key]; !seen {
				order = append(order, f.Key)
				infos[f.Key] = f
			}
			byCat[f.Key] = append(byCat[f.Key], tiles[i])
		}
		space := tabSpace(tab)
		for _, cat := range order {
			info := infos[cat]
			if f := tabFolderNamed(tab, info.Name); f != nil {
				f.Folder.Items = append(f.Folder.Items, byCat[cat]...)
				store.GrowFolderHolding(tab, f.ID)
				continue
			}
			f, ae := newCategoryFolderItem(info.Name, info.Icon, byCat[cat], d.NewItemSize)
			if ae != nil {
				writeAPIError(w, ae)
				return
			}
			fw, fh := store.FolderBoxFor(f, len(byCat[cat]), promoteTilesPerRow)
			b := space.placeCells(0, float64(fw), float64(fh))
			f.Placement = &store.Placement{X: int(b.x), Y: int(b.y), W: int(b.w), H: int(b.h)}
			tab.Items = append(tab.Items, f)
		}
	}
	pics := store.NewPictures(filepath.Join(r.config.DataDir, "pictures"))
	tree, err := pics.SaveDashboardAdding(req.Context(), r.storeDB, d, place.base, added, icons)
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
			writeJSONError(w, fmt.Sprintf("%q at %s is already a tile on a dashboard, so nothing was added. Untick it, or give it "+
				"another address in its Edit…, then click Add again.", it.Name, it.Link.URL), http.StatusConflict)
			return
		}
		writeAPIError(w, tablesRefusal(err, d.ID, promoteDashboardGone))
		return
	}
	resp := map[string]interface{}{"promoted": len(tiles), "dashboardPath": tree.Dashboard.Path, "dashboardId": tree.Dashboard.ID}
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

// newCategoryFolderItem is the folder Add makes for one category (name, icon), holding its tiles: made in HOPS
// (own size items, the Flat shape, its title shown, open), at the dashboard's New item size. Its box is set by the
// caller.
func newCategoryFolderItem(name, icon string, tiles []*store.Item, newSize string) (*store.Item, *apiError) {
	id, ae := newNodeID("folder")
	if ae != nil {
		return nil, ae
	}
	return &store.Item{ID: id, Kind: store.KindFolder, Name: name, Size: newSize, Icon: icon,
		Folder: &store.Folder{Open: true, ItemSizing: "own", // own size: no one contents size (decision 4); boxed as Medium
			Shape: configdoc.ShapeCreated, ShowTitle: true,
			Items: tiles}}, nil
}

// plainWordsOf is an error's plain words: a store refusal or failure says its own; anything else its text.
func plainWordsOf(err error) string {
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		return p.Plain()
	}
	return err.Error()
}
