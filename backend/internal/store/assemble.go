package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// ErrNoDashboard: no dashboard has that id.
var ErrNoDashboard = errors.New("there is no dashboard with that id")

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
// one (an item without its kind's row, say) is an error naming the item, never a quiet gap.
func Assemble(ctx context.Context, db *sql.DB, dashboardID string) (*Tree, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("couldn't start reading the dashboard: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	return assemble(ctx, tx, dashboardID)
}

// treeCTE is every item of dashboard ?1: the items on its tabs, then their items, at any depth.
const treeCTE = `WITH RECURSIVE tree(id) AS (
  SELECT i.id FROM items i JOIN tabs t ON i.tab_id = t.id WHERE t.dashboard_id = ?1
  UNION ALL
  SELECT i.id FROM items i JOIN tree ON i.parent_folder_id = tree.id) `

// choicesWhere picks the background choices of dashboard ?1, its tabs and its folders (needs treeCTE).
const choicesWhere = ` WHERE bc.dashboard_id = ?1 OR bc.tab_id IN (SELECT id FROM tabs WHERE dashboard_id = ?1)
  OR bc.folder_id IN (SELECT id FROM tree)`

func assemble(ctx context.Context, q querier, dashboardID string) (*Tree, error) {
	d, err := readDashboard(ctx, q, dashboardID)
	if err != nil {
		return nil, err
	}
	tabs, err := readTabs(ctx, q, dashboardID)
	if err != nil {
		return nil, err
	}
	d.Tabs = tabs
	if err := readItems(ctx, q, d); err != nil {
		return nil, err
	}
	if err := readBackgrounds(ctx, q, d); err != nil {
		return nil, err
	}
	tree := &Tree{Dashboard: d}
	if tree.Icons, err = readIconEntries(ctx, q, dashboardID); err != nil {
		return nil, err
	}
	if tree.Backgrounds, err = readBackgroundEntries(ctx, q, dashboardID); err != nil {
		return nil, err
	}
	return tree, nil
}

func readDashboard(ctx context.Context, q querier, id string) (*Dashboard, error) {
	var (
		d                               Dashboard
		size, left, title, titleText    sql.NullString
		checks, interval, timeout, idle sql.NullInt64
		animated                        sql.NullInt64
	)
	err := q.QueryRowContext(ctx, `SELECT id, name, path, position, revision, admin_only, new_item_size,
  header_left_text, header_title, header_title_text, status_checks_enabled, status_interval_minutes,
  status_timeout_seconds, edit_idle_minutes, animated_folder_backgrounds FROM dashboards WHERE id = ?`, id).
		Scan(&d.ID, &d.Name, &d.Path, &d.Position, &d.Revision, &d.AdminOnly, &size, &left, &title, &titleText,
			&checks, &interval, &timeout, &idle, &animated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDashboard
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read the dashboard: %w", err)
	}
	d.NewItemSize = size.String
	d.Header = Header{LeftText: left.String, Title: title.String, TitleText: titleText.String}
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

func readTabs(ctx context.Context, q querier, dashboardID string) ([]*Tab, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.id, t.name, t.stops_status_checks, `+fmt.Sprintf(lookSelect, "t")+`
FROM tabs t LEFT JOIN icons ic ON ic.id = t.icon_id WHERE t.dashboard_id = ? ORDER BY t.position`, dashboardID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the dashboard's tabs: %w", err)
	}
	defer rows.Close()
	tabs := []*Tab{}
	for rows.Next() {
		t := &Tab{Items: []*Item{}}
		var l lookScan
		if err := rows.Scan(append([]any{&t.ID, &t.Name, &t.StopsStatusChecks}, l.targets()...)...); err != nil {
			return nil, fmt.Errorf("couldn't read a tab: %w", err)
		}
		t.Look = l.look()
		tabs = append(tabs, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the dashboard's tabs: %w", err)
	}
	return tabs, nil
}

// placed is an item as read, with where it goes.
type placed struct {
	it       *Item
	tab      string
	parent   string
	position int
}

func readItems(ctx context.Context, q querier, d *Dashboard) error {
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
		return fmt.Errorf("couldn't read the dashboard's tiles and folders: %w", err)
	}
	defer rows.Close()
	var all []placed
	byID := map[string]*Item{}
	for rows.Next() {
		var (
			p                                                             placed
			it                                                            = &Item{}
			tab, parent, size, desc                                       sql.NullString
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
		)
		targets := []any{&it.ID, &it.Kind, &tab, &parent, &p.position, &x, &y, &size, &it.Name, &desc}
		targets = append(targets, l.targets()...)
		targets = append(targets, &hasF, &fOpen, &fW, &fH, &fContent, &fSizing, &fCols, &fRows, &fShape, &fTabPos, &fMin,
			&fShow, &fStops,
			&hasL, &lURL, &lAway, &lMode, &lCheck, &lTimeout, &lMust,
			&hasN, &nShape, &nPin, &nPinColour, &nMetal, &nPlace, &nDroops, &nTape, &nTail, &nFold, &nW, &nH,
			&hasS, &sHelper, &sName, &sShow, &sWhen, &sStop, &sSigned)
		if err := rows.Scan(targets...); err != nil {
			return fmt.Errorf("couldn't read a tile or folder: %w", err)
		}
		it.Size, it.Description, it.Look = size.String, desc.String, l.look()
		p.it, p.tab, p.parent = it, tab.String, parent.String
		if tab.Valid {
			it.Placement = &Placement{X: int(x.Int64), Y: int(y.Int64)}
		}
		switch {
		case it.Kind == KindFolder && hasF:
			it.Folder = &Folder{Open: fOpen.Int64 == 1, ContentSize: fContent.String, ItemSizing: fSizing.String,
				Shape: fShape.String, TabPosition: fTabPos.String, MinimisedIcon: fMin.String,
				ShowTitle: fShow.Int64 == 1, StopsStatusChecks: fStops.Int64 == 1, Items: []*Item{}}
			if fCols.Valid {
				it.Folder.MaxTiles = &MaxTiles{Cols: int(fCols.Int64), Rows: int(fRows.Int64)}
			}
			if it.Placement != nil && fW.Valid {
				it.Placement.W, it.Placement.H = int(fW.Int64), int(fH.Int64)
			}
		case it.Kind == KindLink && hasL:
			it.Link = &Link{URL: lURL.String, AwayURL: lAway.String, OpenMode: lMode.String,
				StatusCheck: lCheck.Int64 == 1, TimeoutSeconds: optInt(lTimeout), MustContain: lMust.String}
		case it.Kind == KindNote && hasN:
			it.Note = &Note{Shape: nShape.String, Pin: nPin.String, PinColor: nPinColour.String, PinMetal: nMetal.String,
				PinAt: nPlace.String, Droop: nDroops.Int64 == 1, Tape: nTape.String, Tail: nTail.String, Fold: nFold.String}
			if it.Placement != nil && nW.Valid {
				it.Placement.W, it.Placement.H = int(nW.Int64), int(nH.Int64)
			}
		case it.Kind == KindScript && hasS:
			it.Script = &Script{Computer: sHelper.String, Action: sName.String, ShowOutput: sShow.Int64 == 1,
				WhenClicked: sWhen.String, StopAfterMinutes: optInt(sStop), SignedInOnly: sSigned.Int64 == 1}
		default:
			return fmt.Errorf("couldn't read the dashboard %q: its %s %q is stored without its own settings (the dashboard is damaged)",
				d.Name, kindWord(it.Kind), it.Name)
		}
		all = append(all, p)
		byID[it.ID] = it
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("couldn't read the dashboard's tiles and folders: %w", err)
	}
	if err := readUpCodes(ctx, q, d.ID, byID); err != nil {
		return err
	}
	sort.Slice(all, func(a, b int) bool { return all[a].position < all[b].position })
	tabs := map[string]*Tab{}
	for _, t := range d.Tabs {
		tabs[t.ID] = t
	}
	for _, p := range all {
		if t := tabs[p.tab]; t != nil {
			t.Items = append(t.Items, p.it)
		} else if f := byID[p.parent]; f != nil && f.Folder != nil {
			f.Folder.Items = append(f.Folder.Items, p.it)
		}
	}
	return nil
}

func readUpCodes(ctx context.Context, q querier, dashboardID string, byID map[string]*Item) error {
	rows, err := q.QueryContext(ctx, treeCTE+`SELECT item_id, from_code, to_code FROM link_tile_up_codes
WHERE item_id IN (SELECT id FROM tree) ORDER BY item_id, from_code`, dashboardID)
	if err != nil {
		return fmt.Errorf("couldn't read the tiles' status codes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var r CodeRange
		if err := rows.Scan(&id, &r.From, &r.To); err != nil {
			return fmt.Errorf("couldn't read a tile's status codes: %w", err)
		}
		if it := byID[id]; it != nil && it.Link != nil {
			it.Link.UpCodes = append(it.Link.UpCodes, r)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("couldn't read the tiles' status codes: %w", err)
	}
	return nil
}

func readBackgrounds(ctx context.Context, q querier, d *Dashboard) error {
	rows, err := q.QueryContext(ctx, treeCTE+`SELECT bc.id, bc.dashboard_id, bc.tab_id, bc.folder_id, bc.kind, bc.colour,
  bc.picture_id, bg.builtin_key, bc.opacity, bc.fit, bc.overlay_opacity, bc.overlay_blur, bc.slide_seconds,
  bc.transition, bc.transition_seconds
FROM background_choices bc LEFT JOIN backgrounds bg ON bg.id = bc.picture_id`+choicesWhere, d.ID)
	if err != nil {
		return fmt.Errorf("couldn't read the dashboard's backgrounds: %w", err)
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
	for rows.Next() {
		var (
			id                                  int64
			dash, tab, folder, colour, key      sql.NullString
			fit, transition                     sql.NullString
			picture, blur, slide                sql.NullInt64
			opacity, overlay, transitionSeconds sql.NullFloat64
			b                                   = &Background{}
		)
		if err := rows.Scan(&id, &dash, &tab, &folder, &b.Kind, &colour, &picture, &key, &opacity, &fit, &overlay, &blur,
			&slide, &transition, &transitionSeconds); err != nil {
			return fmt.Errorf("couldn't read a background: %w", err)
		}
		b.Color, b.Fit, b.Transition = colour.String, fit.String, transition.String
		if picture.Valid {
			b.Picture = pictureRef(key, picture.Int64)
		}
		b.Opacity, b.OverlayOpacity, b.OverlayBlur = optFloat(opacity), optFloat(overlay), optInt(blur)
		b.Interval, b.TransitionDuration = optInt(slide), optFloat(transitionSeconds)
		switch {
		case dash.Valid:
			d.Background = b
		case tab.Valid && tabs[tab.String] != nil:
			tabs[tab.String].Background = b
		case folder.Valid && folders[folder.String] != nil:
			folders[folder.String].Folder.Background = b
		}
		byChoice[id] = b
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("couldn't read the dashboard's backgrounds: %w", err)
	}
	rows.Close()
	slides, err := q.QueryContext(ctx, treeCTE+`SELECT sp.choice_id, sp.picture_id, bg.builtin_key
FROM slideshow_pictures sp JOIN backgrounds bg ON bg.id = sp.picture_id
WHERE sp.choice_id IN (SELECT bc.id FROM background_choices bc`+choicesWhere+`) ORDER BY sp.choice_id, sp.position`, d.ID)
	if err != nil {
		return fmt.Errorf("couldn't read the slideshows' pictures: %w", err)
	}
	defer slides.Close()
	for slides.Next() {
		var choice, picture int64
		var key sql.NullString
		if err := slides.Scan(&choice, &picture, &key); err != nil {
			return fmt.Errorf("couldn't read a slideshow's picture: %w", err)
		}
		if b := byChoice[choice]; b != nil {
			b.Images = append(b.Images, pictureRef(key, picture))
		}
	}
	if err := slides.Err(); err != nil {
		return fmt.Errorf("couldn't read the slideshows' pictures: %w", err)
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
		return nil, fmt.Errorf("couldn't read the dashboard's %s: %w", what, err)
	}
	defer rows.Close()
	out := []PictureEntry{}
	for rows.Next() {
		var id int64
		var key, name, colour, sha, media sql.NullString
		if err := rows.Scan(&id, &key, &name, &colour, &sha, &media); err != nil {
			return nil, fmt.Errorf("couldn't read one of the dashboard's %s: %w", what, err)
		}
		e := PictureEntry{Ref: pictureRef(key, id), Name: name.String, Colour: colour.String}
		if sha.Valid {
			e.Address = "/pictures/" + sha.String + "." + mediaExt[media.String]
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the dashboard's %s: %w", what, err)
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
