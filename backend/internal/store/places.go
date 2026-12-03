package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
)

// Where each icon and background is used, with the ids the screens need for Locate and Edit… (Settings › Icons,
// Settings › Backgrounds, a delete's in-use question): one query per column that points at an icon or a
// background (read from the schema, as WhereUsed's words are), never a walk of a document. A column with no place
// query fails loudly (a test checks every one has one), so a table added later can't be left out quietly.

// The kinds of place.
const (
	UseTile               = "tile"
	UseFolder             = "folder"
	UseTab                = "tab"
	UseDashboard          = "dashboard"
	UseIconCategory       = "icon-category"
	UseBackgroundCategory = "background-category"
	UseDetectorCategory   = "detector-category"
	UseDetector           = "detector"
	UseScanResult         = "scan-result"
)

// UsePlace is one place an icon or background is used. Its browser type is generated (cmd/twinsgen).
type UsePlace struct {
	Kind string `json:"kind"`
	// ID is the tile's, folder's, tab's or dashboard's own id; a category's ref; a detector's or a scan result's
	// row number.
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	// The dashboard it is on (empty for a place on a Settings page).
	DashboardID   string `json:"dashboardId"`
	DashboardPath string `json:"dashboardPath,omitempty"`
	Dashboard     string `json:"dashboard"`
	TabID         string `json:"tabId,omitempty"`
	Tab           string `json:"tab,omitempty"`
	// The folders holding a tile or folder (not the folder itself), outermost first.
	FolderIDs []string `json:"folderIds,omitempty"`
	Folders   []string `json:"folders,omitempty"`
	// Slideshow: the background is one of a slideshow's pictures.
	Slideshow bool `json:"slideshow,omitempty"`
}

// PictureUsage is GET /api/icons/usage's and GET /api/backgrounds/usage's answer: every used entry's places. An
// entry not listed is used nowhere (the whole of the data was read).
type PictureUsage struct {
	FetchedAt string      `json:"fetchedAt"`
	Uses      []EntryUses `json:"uses"`
}

// EntryUses is one used entry (its ref) and its places.
type EntryUses struct {
	Ref    string     `json:"ref"`
	Places []UsePlace `json:"places"`
}

// PlacesOf is ref's places in u (nil: used nowhere).
func (u *PictureUsage) PlacesOf(ref string) []UsePlace {
	for _, e := range u.Uses {
		if e.Ref == ref {
			return e.Places
		}
	}
	return nil
}

// layoutNames is what a place needs to know about the dashboards, tabs and folders, read once per answer.
type layoutNames struct {
	dash  map[string][2]string // id → path, name
	tab   map[string][2]string // id → dashboard id, name
	items map[string]layoutItem
}

type layoutItem struct {
	kind, name     string
	tab, parent    sql.NullString
	parentIsFolder bool
}

func readLayoutNames(ctx context.Context, q querier) (*layoutNames, error) {
	out := &layoutNames{dash: map[string][2]string{}, tab: map[string][2]string{}, items: map[string]layoutItem{}}
	rows, err := q.QueryContext(ctx, `SELECT id, path, name FROM dashboards`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, path, name string
		if err := rows.Scan(&id, &path, &name); err != nil {
			rows.Close()
			return nil, err
		}
		out.dash[id] = [2]string{path, name}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT id, dashboard_id, name FROM tabs`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, dash string
		var name sql.NullString
		if err := rows.Scan(&id, &dash, &name); err != nil {
			rows.Close()
			return nil, err
		}
		out.tab[id] = [2]string{dash, name.String}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT id, kind, name, tab_id, parent_folder_id FROM items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var it layoutItem
		var name sql.NullString
		if err := rows.Scan(&id, &it.kind, &name, &it.tab, &it.parent); err != nil {
			return nil, err
		}
		it.name = name.String
		out.items[id] = it
	}
	return out, rows.Err()
}

// itemPlace is the place of item id: its tab, its dashboard and the folders it is in.
func (l *layoutNames) itemPlace(id string) (UsePlace, bool) {
	it, ok := l.items[id]
	if !ok {
		return UsePlace{}, false
	}
	p := UsePlace{Kind: UseTile, ID: id, Name: it.name}
	if it.kind == "folder" {
		p.Kind = UseFolder
	}
	cur := it
	for hops := 0; !cur.tab.Valid && cur.parent.Valid; hops++ {
		parent, ok := l.items[cur.parent.String]
		if !ok || hops > len(l.items) { // a broken chain (Check database names it): placed by what is known
			break
		}
		p.FolderIDs = append([]string{cur.parent.String}, p.FolderIDs...)
		p.Folders = append([]string{parent.name}, p.Folders...)
		cur = parent
	}
	if cur.tab.Valid {
		l.fillTab(&p, cur.tab.String)
	}
	return p, true
}

// fillTab fills in the tab and dashboard of place p.
func (l *layoutNames) fillTab(p *UsePlace, tab string) {
	t := l.tab[tab]
	d := l.dash[t[0]]
	p.TabID, p.Tab, p.DashboardID, p.DashboardPath, p.Dashboard = tab, t[1], t[0], d[0], d[1]
}

// placeQuery gives, for one column that points at an icon or a background, every row that does: the entry's row
// id and its place.
type placeQuery func(ctx context.Context, q querier, l *layoutNames) ([]entryPlace, error)

type entryPlace struct {
	entry int64
	place UsePlace
}

// scanPairs runs query (giving an entry's row id and a key) and makes each row's place.
func scanPairs(ctx context.Context, q querier, query string, mk func(key string) (UsePlace, bool)) ([]entryPlace, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []entryPlace
	for rows.Next() {
		var entry int64
		var key sql.NullString
		if err := rows.Scan(&entry, &key); err != nil {
			return nil, err
		}
		if p, ok := mk(key.String); ok {
			out = append(out, entryPlace{entry, p})
		}
	}
	return out, rows.Err()
}

func categoryPlaces(list, kind string) placeQuery {
	return func(ctx context.Context, q querier, _ *layoutNames) ([]entryPlace, error) {
		rows, err := q.QueryContext(ctx, `SELECT icon_id, id, builtin_key, name FROM `+list+` WHERE icon_id IS NOT NULL ORDER BY position, id`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []entryPlace
		for rows.Next() {
			var entry, id int64
			var key, name sql.NullString
			if err := rows.Scan(&entry, &id, &key, &name); err != nil {
				return nil, err
			}
			p := UsePlace{Kind: kind, ID: YoursRef(id), Name: name.String}
			if key.Valid {
				p.ID = key.String
				if !name.Valid {
					b, _ := BuiltInCategory(list, key.String) // a key HOPS doesn't have is named by Check database
					p.Name = b.Name
				}
			}
			out = append(out, entryPlace{entry, p})
		}
		return out, rows.Err()
	}
}

func namedPlaces(query, kind string) placeQuery {
	return func(ctx context.Context, q querier, _ *layoutNames) ([]entryPlace, error) {
		rows, err := q.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []entryPlace
		for rows.Next() {
			var entry, id int64
			var name sql.NullString
			if err := rows.Scan(&entry, &id, &name); err != nil {
				return nil, err
			}
			out = append(out, entryPlace{entry, UsePlace{Kind: kind, ID: strconv.FormatInt(id, 10), Name: name.String}})
		}
		return out, rows.Err()
	}
}

// choicePlace is the place whose background choice this is: a dashboard's, a tab's or a folder's.
func choicePlace(l *layoutNames, dash, tab, folder sql.NullString) (UsePlace, bool) {
	switch {
	case dash.Valid:
		d, ok := l.dash[dash.String]
		return UsePlace{Kind: UseDashboard, ID: dash.String, Name: d[1], DashboardID: dash.String, DashboardPath: d[0], Dashboard: d[1]}, ok
	case tab.Valid:
		t, ok := l.tab[tab.String]
		p := UsePlace{Kind: UseTab, ID: tab.String, Name: t[1]}
		l.fillTab(&p, tab.String)
		return p, ok
	case folder.Valid:
		p, ok := l.itemPlace(folder.String)
		if ok { // a folder's background place names the folder among its folders (Settings › Backgrounds' row)
			p.FolderIDs = append(p.FolderIDs, folder.String)
			p.Folders = append(p.Folders, p.Name)
		}
		return p, ok
	}
	return UsePlace{}, false
}

func backgroundChoicePlaces(query string, slideshow bool) placeQuery {
	return func(ctx context.Context, q querier, l *layoutNames) ([]entryPlace, error) {
		rows, err := q.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []entryPlace
		for rows.Next() {
			var entry int64
			var dash, tab, folder sql.NullString
			if err := rows.Scan(&entry, &dash, &tab, &folder); err != nil {
				return nil, err
			}
			if p, ok := choicePlace(l, dash, tab, folder); ok {
				p.Slideshow = slideshow
				out = append(out, entryPlace{entry, p})
			}
		}
		return out, rows.Err()
	}
}

// placeQueries: for each column that points at an icon or a background, its places.
var placeQueries = map[string]placeQuery{
	"tabs.icon_id": func(ctx context.Context, q querier, l *layoutNames) ([]entryPlace, error) {
		return scanPairs(ctx, q, `SELECT icon_id, id FROM tabs WHERE icon_id IS NOT NULL`, func(tab string) (UsePlace, bool) {
			p := UsePlace{Kind: UseTab, ID: tab, Name: l.tab[tab][1]}
			l.fillTab(&p, tab)
			return p, true
		})
	},
	"items.icon_id": func(ctx context.Context, q querier, l *layoutNames) ([]entryPlace, error) {
		return scanPairs(ctx, q, `SELECT icon_id, id FROM items WHERE icon_id IS NOT NULL`, l.itemPlace)
	},
	"icon_categories.icon_id":       categoryPlaces(IconCategories, UseIconCategory),
	"background_categories.icon_id": categoryPlaces(BackgroundCategories, UseBackgroundCategory),
	"discovery_categories.icon_id":  categoryPlaces(DiscoveryCategories, UseDetectorCategory),
	"detectors.icon_id": namedPlaces(`SELECT icon_id, id, coalesce(name, builtin_key) FROM detectors WHERE icon_id IS NOT NULL ORDER BY id`,
		UseDetector),
	"scan_results.icon_id": namedPlaces(`SELECT icon_id, id, coalesce(edit_name, name) FROM scan_results WHERE icon_id IS NOT NULL ORDER BY id`,
		UseScanResult),
	"scan_results.edit_icon_id": namedPlaces(`SELECT edit_icon_id, id, coalesce(edit_name, name) FROM scan_results WHERE edit_icon_id IS NOT NULL ORDER BY id`,
		UseScanResult),
	"background_choices.picture_id": backgroundChoicePlaces(
		`SELECT picture_id, dashboard_id, tab_id, folder_id FROM background_choices WHERE picture_id IS NOT NULL`, false),
	"slideshow_pictures.picture_id": backgroundChoicePlaces(`SELECT DISTINCT s.picture_id, c.dashboard_id, c.tab_id, c.folder_id
FROM slideshow_pictures s JOIN background_choices c ON c.id = s.choice_id`, true),
}

// placesOf is every used entry of table (icons or backgrounds), by its row id.
func placesOf(ctx context.Context, q querier, table string) (map[int64][]UsePlace, error) {
	refs, err := referencesTo(table + "(id)")
	if err != nil {
		return nil, err
	}
	l, err := readLayoutNames(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("reading the dashboards, tabs and folders: %w", err)
	}
	out := map[int64][]UsePlace{}
	for _, r := range refs {
		fn, ok := placeQueries[r.table+"."+r.column]
		if !ok {
			return nil, fmt.Errorf("no place query for %s.%s", r.table, r.column)
		}
		ps, err := fn(ctx, q, l)
		if err != nil {
			return nil, fmt.Errorf("finding where %s are used in %s: %w", table, r.table, err)
		}
		for _, ep := range ps {
			out[ep.entry] = append(out[ep.entry], ep.place)
		}
	}
	return out, nil
}

// Usage is every used icon's (table "icons") or background's ("backgrounds") places, by ref.
func Usage(ctx context.Context, db *sql.DB, table string, now string) (*PictureUsage, error) {
	if table != "icons" && table != "backgrounds" {
		return nil, fmt.Errorf("store: %q has no usage", table)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(picturesCheckFailed, "starting to read where each is used", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	byID, err := placesOf(ctx, tx, table)
	if err != nil {
		return nil, failure(picturesCheckFailed, "where used", err)
	}
	out := &PictureUsage{FetchedAt: now, Uses: []EntryUses{}}
	if len(byID) == 0 {
		return out, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, builtin_key FROM `+table)
	if err != nil {
		return nil, failure(picturesCheckFailed, "reading the "+table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var key sql.NullString
		if err := rows.Scan(&id, &key); err != nil {
			return nil, failure(picturesCheckFailed, "reading the "+table, err)
		}
		if ps, ok := byID[id]; ok {
			out.Uses = append(out.Uses, EntryUses{Ref: pictureRef(key, id), Places: ps})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, failure(picturesCheckFailed, "reading the "+table, err)
	}
	return out, nil
}

// PlacesOfEntry is the places of the one entry ref of table (a delete's in-use answer).
func PlacesOfEntry(ctx context.Context, db *sql.DB, table, ref string) ([]UsePlace, error) {
	u, err := Usage(ctx, db, table, "")
	if err != nil {
		return nil, err
	}
	return u.PlacesOf(ref), nil
}
