package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// querier is what reading and saving use: a transaction (or, in tests, a transaction that fails a
// chosen write).
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Assemble reads one dashboard, whole, from its rows (design §4.2): about eight queries, each reading
// only that dashboard's rows, all in one read-only transaction so a save in between can't give a
// mixed view. Reading never writes (R27). A dashboard that isn't there is ErrNoDashboard; a damaged
// one (an item without its kind's row, say) is a *Failure naming the item, never a quiet gap.
func Assemble(ctx context.Context, db *sql.DB, dashboardID string) (*Tree, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	tree, _, err := assemble(ctx, tx, dashboardID)
	return tree, err
}

// treeCTE is every item of dashboard ?1: the items on its tabs, then their items, at any depth.
const treeCTE = `WITH RECURSIVE tree(id) AS (
  SELECT i.id FROM items i JOIN tabs t ON i.tab_id = t.id WHERE t.dashboard_id = ?1
  UNION ALL
  SELECT i.id FROM items i JOIN tree ON i.parent_folder_id = tree.id) `

// choicesWhere picks the background choices of dashboard ?1, its tabs and its folders (needs treeCTE).
const choicesWhere = ` WHERE bc.dashboard_id = ?1 OR bc.tab_id IN (SELECT id FROM tabs WHERE dashboard_id = ?1)
  OR bc.folder_id IN (SELECT id FROM tree)`

// stored is what a save needs to know of the stored dashboard besides its tree, gathered by the same
// reads: where each item and tab stands, each background choice's row id, and the icon and picture
// rows it points at (the sweep's candidates).
type stored struct {
	places   map[string]place
	tabPos   map[string]int
	choices  map[string]int64 // owner ("d"/"t"/"f" + id) → choice row id
	icons    []int64
	pictures []int64
	// strays: the items inside a folder whose kind row holds a box of its own (a folder's open box, a note's width),
	// which only an item on a tab has. The tree leaves it out (nothing uses it), so a save writes that row again
	// (writeItem), and Check database names it (an outside edit is the only way there).
	strays map[string]bool
	// collect (Check database only): an item whose kind row is missing goes into incomplete, left out of the tree,
	// and the read goes on, so every one is named and the rest of the dashboard is still checked. Otherwise the read
	// refuses the dashboard, naming it.
	collect    bool
	incomplete []*Item
}

func assemble(ctx context.Context, q querier, dashboardID string) (*Tree, *stored, error) {
	return assembleInto(ctx, q, dashboardID, &stored{})
}

// assembleChecking is assemble for Check database: the items stored incomplete are collected (stored.incomplete),
// not a refusal.
func assembleChecking(ctx context.Context, q querier, dashboardID string) (*Tree, *stored, error) {
	return assembleInto(ctx, q, dashboardID, &stored{collect: true})
}

func assembleInto(ctx context.Context, q querier, dashboardID string, st *stored) (*Tree, *stored, error) {
	st.places, st.tabPos, st.choices, st.strays = map[string]place{}, map[string]int{}, map[string]int64{}, map[string]bool{}
	d, err := readDashboard(ctx, q, dashboardID)
	if err != nil {
		return nil, nil, err
	}
	if d.Tabs, err = readTabs(ctx, q, dashboardID, st); err != nil {
		return nil, nil, err
	}
	if err := readItems(ctx, q, d, st); err != nil {
		return nil, nil, err
	}
	if err := readBackgrounds(ctx, q, d, st); err != nil {
		return nil, nil, err
	}
	tree := &Tree{Dashboard: d}
	if tree.Icons, err = readIconEntries(ctx, q, dashboardID); err != nil {
		return nil, nil, err
	}
	if tree.Backgrounds, err = readBackgroundEntries(ctx, q, dashboardID); err != nil {
		return nil, nil, err
	}
	return tree, st, nil
}

func readDashboard(ctx context.Context, q querier, id string) (*Dashboard, error) {
	var (
		d                               Dashboard
		size, left, leftText, title     sql.NullString
		titleText                       sql.NullString
		checks, interval, timeout, idle sql.NullInt64
		animated                        sql.NullInt64
	)
	err := q.QueryRowContext(ctx, `SELECT id, name, path, position, revision, admin_only, new_item_size,
  header_left, header_left_text, header_title, header_title_text, status_checks_enabled, status_interval_minutes,
  status_timeout_seconds, edit_idle_minutes, animated_folder_backgrounds FROM dashboards WHERE id = ?`, id).
		Scan(&d.ID, &d.Name, &d.Path, &d.Position, &d.Revision, &d.AdminOnly, &size, &left, &leftText, &title, &titleText,
			&checks, &interval, &timeout, &idle, &animated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDashboard
	}
	if err != nil {
		return nil, failure(readFailed, "reading the dashboard row", err)
	}
	d.NewItemSize = size.String
	d.Header = Header{Left: left.String, LeftText: leftText.String, Title: title.String, TitleText: titleText.String}
	d.Settings = DashSettings{StatusChecksEnabled: optBool(checks), StatusCheckIntervalMinutes: optInt(interval),
		StatusCheckTimeoutSeconds: optInt(timeout), EditIdleTimeoutMinutes: optInt(idle),
		AnimatedFolderBackgrounds: optBool(animated)}
	return &d, nil
}

// lookScan holds a look's columns as read: icon_choice, the icon's built-in key, icon_id, then the
// rest. Its targets go straight into Scan.
type lookScan struct {
	choice, key                       sql.NullString
	iconID                            sql.NullInt64
	backing, colour, textColour       sql.NullString
	opacity, textOpacity, iconOpacity sql.NullFloat64
}

const lookSelect = `%[1]s.icon_choice, ic.builtin_key, %[1]s.icon_id, %[1]s.icon_backing, %[1]s.colour,
  %[1]s.opacity, %[1]s.text_opacity, %[1]s.icon_opacity, %[1]s.text_colour`

func (l *lookScan) targets() []any {
	return []any{&l.choice, &l.key, &l.iconID, &l.backing, &l.colour, &l.opacity, &l.textOpacity, &l.iconOpacity,
		&l.textColour}
}

func (l *lookScan) look() Look {
	return Look{Icon: iconRef(l.choice, l.key, l.iconID), IconBgColor: l.backing.String, Color: l.colour.String,
		Opacity: optFloat(l.opacity), TextOpacity: optFloat(l.textOpacity), IconOpacity: optFloat(l.iconOpacity),
		TextColor: l.textColour.String}
}

// iconRef is the tree's pointer for a stored icon choice: "none", a built-in's key, "yours:<id>", or
// "" for nothing chosen.
func iconRef(choice, key sql.NullString, id sql.NullInt64) string {
	switch {
	case choice.String == "none":
		return "none"
	case !id.Valid:
		return ""
	case key.Valid:
		return key.String
	default:
		return YoursRef(id.Int64)
	}
}

// pictureRef is the tree's pointer at a background picture row.
func pictureRef(key sql.NullString, id int64) string {
	if key.Valid {
		return key.String
	}
	return YoursRef(id)
}

func readTabs(ctx context.Context, q querier, dashboardID string, st *stored) ([]*Tab, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.id, t.name, t.position, t.stops_status_checks, `+fmt.Sprintf(lookSelect, "t")+`
FROM tabs t LEFT JOIN icons ic ON ic.id = t.icon_id WHERE t.dashboard_id = ? ORDER BY t.position`, dashboardID)
	if err != nil {
		return nil, failure(readFailed, "reading the tabs", err)
	}
	defer rows.Close()
	tabs := []*Tab{}
	var (
		l       lookScan
		id      string
		name    string
		pos     int
		stops   bool
		targets = append([]any{&id, &name, &pos, &stops}, l.targets()...)
	)
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return nil, failure(readFailed, "reading a tab", err)
		}
		tabs = append(tabs, &Tab{ID: id, Name: name, StopsStatusChecks: stops, Look: l.look(), Items: []*Item{}})
		st.tabPos[id] = pos
		if l.iconID.Valid {
			st.icons = append(st.icons, l.iconID.Int64)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, failure(readFailed, "reading the tabs", err)
	}
	return tabs, nil
}

// placed is an item as read, with where it goes.
type placed struct {
	it *Item
	at place
}

// itemScan holds one items row and its kind rows as read. One is made per read, not per row, so a
// big dashboard reads without a heap box per column per row.
type itemScan struct {
	id, kind, name                                                string
	tab, parent, size, desc                                       sql.NullString
	position                                                      int
	x, y                                                          sql.NullInt64
	l                                                             lookScan
	hasF, hasL, hasN, hasS                                        bool
	fOpen, fW, fH, fCols, fRows, fShow, fStops                    sql.NullInt64
	fContent, fSizing, fShape, fTabPos, fMin                      sql.NullString
	lURL, lAway, lMode, lMust                                     sql.NullString
	lCheck, lTimeout                                              sql.NullInt64
	nShape, nPin, nPinColour, nMetal, nPlace, nTape, nTail, nFold sql.NullString
	nDroops, nW, nH                                               sql.NullInt64
	sHelper, sName, sWhen                                         sql.NullString
	sShow, sStop, sSigned                                         sql.NullInt64
}

func (r *itemScan) targets() []any {
	t := []any{&r.id, &r.kind, &r.tab, &r.parent, &r.position, &r.x, &r.y, &r.size, &r.name, &r.desc}
	t = append(t, r.l.targets()...)
	return append(t, &r.hasF, &r.fOpen, &r.fW, &r.fH, &r.fContent, &r.fSizing, &r.fCols, &r.fRows, &r.fShape, &r.fTabPos,
		&r.fMin, &r.fShow, &r.fStops,
		&r.hasL, &r.lURL, &r.lAway, &r.lMode, &r.lCheck, &r.lTimeout, &r.lMust,
		&r.hasN, &r.nShape, &r.nPin, &r.nPinColour, &r.nMetal, &r.nPlace, &r.nDroops, &r.nTape, &r.nTail, &r.nFold, &r.nW,
		&r.nH,
		&r.hasS, &r.sHelper, &r.sName, &r.sShow, &r.sWhen, &r.sStop, &r.sSigned)
}

// item is the row as an Item, or false when the kind's own row is missing.
func (r *itemScan) item() (*Item, bool) {
	it := &Item{ID: r.id, Kind: r.kind, Name: r.name, Size: r.size.String, Description: r.desc.String, Look: r.l.look()}
	if r.tab.Valid {
		it.Placement = &Placement{X: int(r.x.Int64), Y: int(r.y.Int64)}
	}
	switch {
	case r.kind == KindFolder && r.hasF:
		it.Folder = &Folder{Open: r.fOpen.Int64 == 1, ContentSize: r.fContent.String, ItemSizing: r.fSizing.String,
			Shape: r.fShape.String, TabPosition: r.fTabPos.String, MinimisedIcon: r.fMin.String,
			ShowTitle: r.fShow.Int64 == 1, StopsStatusChecks: r.fStops.Int64 == 1, Items: []*Item{}}
		if r.fCols.Valid {
			it.Folder.MaxTiles = &MaxTiles{Cols: int(r.fCols.Int64), Rows: int(r.fRows.Int64)}
		}
		if it.Placement != nil && r.fW.Valid {
			it.Placement.W, it.Placement.H = int(r.fW.Int64), int(r.fH.Int64)
		}
	case r.kind == KindLink && r.hasL:
		it.Link = &Link{URL: r.lURL.String, AwayURL: r.lAway.String, OpenMode: r.lMode.String,
			StatusCheck: r.lCheck.Int64 == 1, TimeoutSeconds: optInt(r.lTimeout), MustContain: r.lMust.String}
	case r.kind == KindNote && r.hasN:
		it.Note = &Note{Shape: r.nShape.String, Pin: r.nPin.String, PinColor: r.nPinColour.String, PinMetal: r.nMetal.String,
			PinAt: r.nPlace.String, Droop: r.nDroops.Int64 == 1, Tape: r.nTape.String, Tail: r.nTail.String, Fold: r.nFold.String}
		if it.Placement != nil && r.nW.Valid {
			it.Placement.W, it.Placement.H = int(r.nW.Int64), int(r.nH.Int64)
		}
	case r.kind == KindScript && r.hasS:
		it.Script = &Script{Computer: r.sHelper.String, Action: r.sName.String, ShowOutput: r.sShow.Int64 == 1,
			WhenClicked: r.sWhen.String, StopAfterMinutes: optInt(r.sStop), SignedInOnly: r.sSigned.Int64 == 1}
	default:
		return it, false
	}
	return it, true
}

func readItems(ctx context.Context, q querier, d *Dashboard, st *stored) error {
	rows, err := q.QueryContext(ctx, treeCTE+`SELECT i.id, i.kind, i.tab_id, i.parent_folder_id, i.position, i.x, i.y,
  i.size, i.name, i.description, `+fmt.Sprintf(lookSelect, "i")+`,
  f.item_id IS NOT NULL, f.open, f.open_w, f.open_h, f.content_size, f.item_sizing, f.max_cols, f.max_rows, f.shape,
  f.tab_position, f.minimised_icon, f.show_title, f.stops_status_checks,
  l.item_id IS NOT NULL, l.url, l.away_url, l.open_mode, l.status_check, l.check_timeout_seconds, l.check_must_contain,
  n.item_id IS NOT NULL, n.shape, n.pin, n.pin_colour, n.pin_metal, n.pin_place, n.droops, n.tape, n.tail, n.fold,
  n.wide_w, n.wide_h,
  s.item_id IS NOT NULL, s.helper_id, s.script_name, s.show_output, s.when_clicked, s.stop_after_minutes,
  s.signed_in_only
FROM tree JOIN items i ON i.id = tree.id
  LEFT JOIN icons ic ON ic.id = i.icon_id
  LEFT JOIN folders f ON f.item_id = i.id
  LEFT JOIN link_tiles l ON l.item_id = i.id
  LEFT JOIN note_tiles n ON n.item_id = i.id
  LEFT JOIN script_tiles s ON s.item_id = i.id`, d.ID)
	if err != nil {
		return failure(readFailed, "reading the tiles and folders", err)
	}
	defer rows.Close()
	var all []placed
	byID := map[string]*Item{}
	var r itemScan
	targets := r.targets()
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return failure(readFailed, "reading a tile or folder", err)
		}
		it, whole := r.item()
		if !whole && st.collect {
			st.incomplete = append(st.incomplete, it)
			continue
		}
		if !whole {
			return &Failure{What: fmt.Sprintf("couldn't show the dashboard %q: its %s %q is stored incomplete, so the dashboard "+
				"is damaged. Restore a backup from Settings › Backups", nameOr(d.Name), kindWord(it.Kind), nameOr(it.Name)),
				Technical: fmt.Sprintf("items row %q of kind %s has no row in its kind's table", it.ID, it.Kind)}
		}
		if !r.tab.Valid && (r.fW.Valid || r.nW.Valid) {
			st.strays[it.ID] = true
		}
		at := place{tab: r.tab.String, parent: r.parent.String, position: r.position}
		all = append(all, placed{it, at})
		byID[it.ID] = it
		st.places[it.ID] = at
		if r.l.iconID.Valid {
			st.icons = append(st.icons, r.l.iconID.Int64)
		}
	}
	if err := rows.Err(); err != nil {
		return failure(readFailed, "reading the tiles and folders", err)
	}
	if err := readUpCodes(ctx, q, d.ID, byID); err != nil {
		return err
	}
	sort.Slice(all, func(a, b int) bool { return all[a].at.position < all[b].at.position })
	tabs := map[string]*Tab{}
	for _, t := range d.Tabs {
		tabs[t.ID] = t
	}
	for _, p := range all {
		if t := tabs[p.at.tab]; t != nil {
			t.Items = append(t.Items, p.it)
		} else if f := byID[p.at.parent]; f != nil && f.Folder != nil {
			f.Folder.Items = append(f.Folder.Items, p.it)
		}
	}
	return nil
}

func readUpCodes(ctx context.Context, q querier, dashboardID string, byID map[string]*Item) error {
	rows, err := q.QueryContext(ctx, treeCTE+`SELECT item_id, from_code, to_code FROM link_tile_up_codes
WHERE item_id IN (SELECT id FROM tree) ORDER BY item_id, from_code`, dashboardID)
	if err != nil {
		return failure(readFailed, "reading the tiles' status codes", err)
	}
	defer rows.Close()
	var id string
	var r CodeRange
	for rows.Next() {
		if err := rows.Scan(&id, &r.From, &r.To); err != nil {
			return failure(readFailed, "reading a tile's status codes", err)
		}
		if it := byID[id]; it != nil && it.Link != nil {
			it.Link.UpCodes = append(it.Link.UpCodes, r)
		}
	}
	if err := rows.Err(); err != nil {
		return failure(readFailed, "reading the tiles' status codes", err)
	}
	return nil
}

func readBackgrounds(ctx context.Context, q querier, d *Dashboard, st *stored) error {
	rows, err := q.QueryContext(ctx, treeCTE+`SELECT bc.id, bc.dashboard_id, bc.tab_id, bc.folder_id, bc.kind, bc.colour,
  bc.picture_id, bg.builtin_key, bc.opacity, bc.fit, bc.overlay_opacity, bc.overlay_blur, bc.slide_seconds,
  bc.transition, bc.transition_seconds
FROM background_choices bc LEFT JOIN backgrounds bg ON bg.id = bc.picture_id`+choicesWhere, d.ID)
	if err != nil {
		return failure(readFailed, "reading the backgrounds", err)
	}
	defer rows.Close()
	tabs := map[string]*Tab{}
	for _, t := range d.Tabs {
		tabs[t.ID] = t
	}
	folders := map[string]*Item{}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.Folder != nil {
			folders[it.ID] = it
		}
	})
	byChoice := map[int64]*Background{}
	var (
		id                                  int64
		kind                                string
		dash, tab, folder, colour, key      sql.NullString
		fit, transition                     sql.NullString
		picture, blur, slide                sql.NullInt64
		opacity, overlay, transitionSeconds sql.NullFloat64
	)
	for rows.Next() {
		if err := rows.Scan(&id, &dash, &tab, &folder, &kind, &colour, &picture, &key, &opacity, &fit, &overlay, &blur,
			&slide, &transition, &transitionSeconds); err != nil {
			return failure(readFailed, "reading a background", err)
		}
		b := &Background{Kind: kind, Color: colour.String, Fit: fit.String, Transition: transition.String,
			Opacity: optFloat(opacity), OverlayOpacity: optFloat(overlay), OverlayBlur: optInt(blur), Interval: optInt(slide),
			TransitionDuration: optFloat(transitionSeconds)}
		if picture.Valid {
			b.Picture = pictureRef(key, picture.Int64)
			st.pictures = append(st.pictures, picture.Int64)
		}
		switch {
		case dash.Valid:
			d.Background = b
			st.choices["d"+dash.String] = id
		case tab.Valid && tabs[tab.String] != nil:
			tabs[tab.String].Background = b
			st.choices["t"+tab.String] = id
		case folder.Valid && folders[folder.String] != nil:
			folders[folder.String].Folder.Background = b
			st.choices["f"+folder.String] = id
		}
		byChoice[id] = b
	}
	if err := rows.Err(); err != nil {
		return failure(readFailed, "reading the backgrounds", err)
	}
	rows.Close()
	slides, err := q.QueryContext(ctx, treeCTE+`SELECT sp.choice_id, sp.picture_id, bg.builtin_key
FROM slideshow_pictures sp JOIN backgrounds bg ON bg.id = sp.picture_id
WHERE sp.choice_id IN (SELECT bc.id FROM background_choices bc`+choicesWhere+`) ORDER BY sp.choice_id, sp.position`, d.ID)
	if err != nil {
		return failure(readFailed, "reading the slideshows' pictures", err)
	}
	defer slides.Close()
	var choice, pic int64
	for slides.Next() {
		if err := slides.Scan(&choice, &pic, &key); err != nil {
			return failure(readFailed, "reading a slideshow's picture", err)
		}
		if b := byChoice[choice]; b != nil {
			b.Images = append(b.Images, pictureRef(key, pic))
		}
		st.pictures = append(st.pictures, pic)
	}
	if err := slides.Err(); err != nil {
		return failure(readFailed, "reading the slideshows' pictures", err)
	}
	return nil
}

// mediaExt is a picture file's name ending, by its media type.
var mediaExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp",
	"image/svg+xml": "svg", "video/mp4": "mp4", "video/webm": "webm"}

func readIconEntries(ctx context.Context, q querier, dashboardID string) ([]PictureEntry, error) {
	return readEntries(ctx, q, dashboardID, "icons", `SELECT ic.id, ic.builtin_key, ic.name, ic.colour, pf.sha256, pf.media_type
FROM icons ic LEFT JOIN picture_files pf ON pf.sha256 = ic.picture_sha256
WHERE ic.id IN (SELECT icon_id FROM tabs WHERE dashboard_id = ?1 UNION SELECT icon_id FROM items WHERE id IN (SELECT id FROM tree))`)
}

func readBackgroundEntries(ctx context.Context, q querier, dashboardID string) ([]PictureEntry, error) {
	return readEntries(ctx, q, dashboardID, "background pictures", `SELECT b.id, b.builtin_key, b.name, NULL, pf.sha256, pf.media_type
FROM backgrounds b LEFT JOIN picture_files pf ON pf.sha256 = b.picture_sha256
WHERE b.id IN (SELECT bc.picture_id FROM background_choices bc`+choicesWhere+`
  UNION SELECT sp.picture_id FROM slideshow_pictures sp WHERE sp.choice_id IN (SELECT bc.id FROM background_choices bc`+choicesWhere+`))`)
}

func readEntries(ctx context.Context, q querier, dashboardID, what, query string) ([]PictureEntry, error) {
	rows, err := q.QueryContext(ctx, treeCTE+query, dashboardID)
	if err != nil {
		return nil, failure(readFailed, "reading the dashboard's "+what, err)
	}
	defer rows.Close()
	out := []PictureEntry{}
	var id int64
	var key, name, colour, sha, media sql.NullString
	for rows.Next() {
		if err := rows.Scan(&id, &key, &name, &colour, &sha, &media); err != nil {
			return nil, failure(readFailed, "reading one of the dashboard's "+what, err)
		}
		e := PictureEntry{Ref: pictureRef(key, id), Name: name.String, Colour: colour.String}
		if sha.Valid {
			e.Address = picturesAddress(sha.String, media.String)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(readFailed, "reading the dashboard's "+what, err)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Ref < out[b].Ref })
	return out, nil
}

// kindWord names an item's kind in words.
func kindWord(kind string) string {
	switch kind {
	case KindFolder:
		return "folder"
	case KindNote:
		return "note"
	case KindScript:
		return "script tile"
	default:
		return "tile"
	}
}

func optInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func optBool(v sql.NullInt64) *bool {
	if !v.Valid {
		return nil
	}
	b := v.Int64 == 1
	return &b
}

func optFloat(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

// picturesAddress is where HOPS serves a picture of yours: /pictures/<sha256>.<ext> (by fingerprint, so a changed
// picture has a new address and no browser keeps an old one: design §4.6).
func picturesAddress(sha, media string) string { return "/pictures/" + fileName(sha, media) }
