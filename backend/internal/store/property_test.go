package store

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"testing"
)

// The property test (design §8, risk 4): random dashboards, saved, then changed at random and saved
// again, many times. After every save the stored dashboard is exactly what was sent, nothing is left
// behind (no item of no dashboard, no unused unchanged thin row), and every key holds.

type gen struct {
	r    *rand.Rand
	next int
}

func (g *gen) id(prefix string) string { g.next++; return fmt.Sprintf("%s%d", prefix, g.next) }

func pick[T any](g *gen, list []T) T { return list[g.r.IntN(len(list))] }

var (
	iconPool    = []string{"", "", "none", "mdi:home", "mdi:server", "mdi:cog", "app:plex", "fa6-solid:box"}
	picturePool = []string{"preset:network-grid.jpg", "preset:data-center.jpg", "preset:fiber-optics.jpg", "preset:network-cables.jpg"}
	colourPool  = []string{"", "", "#123", "#abcdef", "#000000"}
)

func (g *gen) maybeF(p float64) *float64 {
	if g.r.IntN(3) == 0 {
		return f64(float64(g.r.IntN(11)) / 10)
	}
	return nil
}

func (g *gen) look() Look {
	return Look{Icon: pick(g, iconPool), IconBgColor: pick(g, colourPool), Color: pick(g, colourPool),
		Opacity: g.maybeF(1), TextOpacity: g.maybeF(1), IconOpacity: g.maybeF(1),
		TextColor: pick(g, append([]string{"", ""}, StoredTextColours...))}
}

func (g *gen) background() *Background {
	switch g.r.IntN(5) {
	case 0:
		return &Background{Kind: BackgroundColour, Color: "#456", Opacity: g.maybeF(1)}
	case 1:
		return &Background{Kind: BackgroundPicture, Picture: pick(g, picturePool), Fit: pick(g, append([]string{""}, BackgroundFits...))}
	case 2:
		n := 1 + g.r.IntN(3) // a slideshow has at least one picture (the editor and the save refuse an empty one)
		b := &Background{Kind: BackgroundSlideshow, Interval: iptr(1 + g.r.IntN(60)), Transition: pick(g, BackgroundTransitions)}
		for range n {
			b.Images = append(b.Images, pick(g, picturePool))
		}
		return b
	}
	return nil
}

// folderBackground is a background a folder may have: a picture, a slideshow or none (never a colour: its colour is
// its own Colour).
func (g *gen) folderBackground() *Background {
	if b := g.background(); b != nil && b.Kind != BackgroundColour {
		return b
	}
	return nil
}

func (g *gen) item(depth int) *Item {
	it := &Item{ID: g.id("i"), Name: pick(g, []string{"", "Plex", "NAS", "A note"}), Size: pick(g, append([]string{""}, Sizes...)),
		Description: pick(g, []string{"", "", "words"}), Look: g.look()}
	kinds := []string{KindLink, KindLink, KindNote, KindScript}
	if depth < 3 {
		kinds = append(kinds, KindFolder, KindFolder)
	}
	g.setKind(it, pick(g, kinds), depth)
	return it
}

func (g *gen) setKind(it *Item, kind string, depth int) {
	it.Kind, it.Folder, it.Link, it.Note, it.Script = kind, nil, nil, nil, nil
	switch kind {
	case KindFolder:
		it.Folder = &Folder{Open: g.r.IntN(2) == 0, ShowTitle: g.r.IntN(2) == 0, StopsStatusChecks: g.r.IntN(4) == 0,
			Shape: pick(g, append([]string{""}, FolderShapes...)), ContentSize: pick(g, append([]string{""}, Sizes...)),
			Background: g.folderBackground(), Items: []*Item{}}
		for range g.r.IntN(4) {
			it.Folder.Items = append(it.Folder.Items, g.item(depth+1))
		}
		if depth > 0 {
			// Only one open folder inside a folder: close the inner ones (the layout rule).
			it.Folder.Open = false
		}
	case KindLink:
		it.Link = &Link{URL: "https://" + it.ID + ".example.com", OpenMode: pick(g, append([]string{""}, OpenModes...))}
		if g.r.IntN(2) == 0 {
			it.Link.StatusCheck = true
			if g.r.IntN(2) == 0 {
				it.Link.UpCodes = []CodeRange{{200, 299}, {404, 404}}[:1+g.r.IntN(2)]
				it.Link.TimeoutSeconds = iptr(1 + g.r.IntN(60))
			}
		}
	case KindNote:
		n := &Note{Shape: pick(g, append([]string{""}, NoteShapes...))}
		switch n.Shape {
		case "pinned":
			n.Pin, n.PinAt = pick(g, NotePins), pick(g, []string{"", "left", "right"})
			n.Droop = n.PinAt != "" && g.r.IntN(2) == 0
		case "taped":
			n.Tape = pick(g, NoteTapes)
		case "speech", "thought":
			n.Tail = pick(g, NoteTails)
		case "sticky":
			n.Fold = pick(g, NoteFolds)
		}
		it.Note = n
	case KindScript:
		it.Script = &Script{Computer: pick(g, []string{"h1", "h2"}), Action: "backup", ShowOutput: g.r.IntN(2) == 0,
			WhenClicked: pick(g, WhenClicked), SignedInOnly: g.r.IntN(2) == 0}
	}
}

// layout places a tab's items one under another, each inside the grid, folders at a box big enough
// for anything the generator makes, and the inner items with no place of their own.
func layout(d *Dashboard) {
	// A folder's icon is shown only by its title or its closed look (decision 4).
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.Folder != nil && !it.Folder.ShowTitle && it.Folder.MinimisedIcon != "own" {
			it.Icon = ""
		}
		// No icon drawn keeps no icon background or icon opacity (Task 5.A3c).
		if NoIconDrawn(it.Kind, it.Icon) {
			it.IconBgColor, it.IconOpacity = "", nil
		}
	})
	for _, t := range d.Tabs {
		if NoIconDrawn(PlaceTab, t.Icon) {
			t.IconBgColor, t.IconOpacity = "", nil
		}
	}
	var clear func(items []*Item)
	clear = func(items []*Item) {
		for _, it := range items {
			it.Placement = nil
			if it.Folder != nil {
				it.Folder.MaxTiles = &MaxTiles{3, 2}
				clear(it.Folder.Items)
			}
		}
	}
	for _, t := range d.Tabs {
		y := 0
		for i, it := range t.Items {
			p := &Placement{X: i % 3, Y: y}
			span, _ := SizeSpan(it.Size)
			h := span
			switch {
			case it.Folder != nil:
				p.W, p.H, h = 44, 50, 50
				it.Folder.MaxTiles = nil
				clear(it.Folder.Items)
			case it.Note != nil && i%2 == 0:
				p.W, p.H, h = span+3, 2, 2
			}
			it.Placement = p
			y += h
		}
	}
}

func (g *gen) dashboard(id string) *Dashboard {
	d := &Dashboard{ID: id, Name: "Dash " + id, Path: "/" + id, AdminOnly: g.r.IntN(4) == 0, Background: g.background()}
	for range 1 + g.r.IntN(3) {
		t := &Tab{ID: g.id("t"), Name: "Tab", Look: g.look(), Background: g.background(), Items: []*Item{}}
		for range g.r.IntN(6) {
			t.Items = append(t.Items, g.item(0))
		}
		d.Tabs = append(d.Tabs, t)
	}
	layout(d)
	return d
}

// containers is every list of items: each tab's and each folder's, with the folder (nil for a tab).
func containers(d *Dashboard) (lists []*[]*Item, owners []*Item) {
	for _, t := range d.Tabs {
		lists, owners = append(lists, &t.Items), append(owners, nil)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.Folder != nil {
			lists, owners = append(lists, &it.Folder.Items), append(owners, it)
		}
	})
	return
}

func holds(f, x *Item) bool {
	if f == x {
		return true
	}
	if f.Folder != nil {
		for _, c := range f.Folder.Items {
			if holds(c, x) {
				return true
			}
		}
	}
	return false
}

// mutate makes one random change.
func (g *gen) mutate(d *Dashboard) {
	lists, owners := containers(d)
	li := g.r.IntN(len(lists))
	list := lists[li]
	switch g.r.IntN(10) {
	case 0: // add
		*list = append(*list, g.item(2))
	case 1: // delete
		if len(*list) > 0 {
			i := g.r.IntN(len(*list))
			*list = append((*list)[:i], (*list)[i+1:]...)
		}
	case 2: // swap two
		if n := len(*list); n > 1 {
			i, j := g.r.IntN(n), g.r.IntN(n)
			(*list)[i], (*list)[j] = (*list)[j], (*list)[i]
		}
	case 3: // move to another list (never into itself)
		if len(*list) > 0 {
			i := g.r.IntN(len(*list))
			x := (*list)[i]
			ti := g.r.IntN(len(lists))
			if owners[ti] != nil && holds(x, owners[ti]) {
				return
			}
			*list = append((*list)[:i], (*list)[i+1:]...)
			*lists[ti] = append(*lists[ti], x)
		}
	case 4: // change kind (a folder only becomes something else when empty)
		if len(*list) > 0 {
			it := (*list)[g.r.IntN(len(*list))]
			if it.Folder != nil && len(it.Folder.Items) > 0 {
				return
			}
			g.setKind(it, pick(g, ItemKinds), 2)
		}
	case 5: // change looks and values
		if len(*list) > 0 {
			it := (*list)[g.r.IntN(len(*list))]
			it.Look, it.Name, it.Size = g.look(), it.Name+"!", pick(g, append([]string{""}, Sizes...))
			if it.Link != nil {
				it.Link.StatusCheck = !it.Link.StatusCheck
				it.Link.UpCodes, it.Link.TimeoutSeconds = nil, nil
				if it.Link.StatusCheck {
					it.Link.UpCodes = []CodeRange{{200, 204}}
				}
			}
		}
	case 6: // backgrounds
		d.Background = g.background()
		t := pick(g, d.Tabs)
		t.Background = g.background()
		if o := owners[li]; o != nil {
			o.Folder.Background = g.folderBackground()
		}
	case 7: // tabs: add, remove or swap
		switch {
		case len(d.Tabs) > 1 && g.r.IntN(2) == 0:
			i := g.r.IntN(len(d.Tabs))
			d.Tabs = append(d.Tabs[:i], d.Tabs[i+1:]...)
		case len(d.Tabs) > 1:
			d.Tabs[0], d.Tabs[len(d.Tabs)-1] = d.Tabs[len(d.Tabs)-1], d.Tabs[0]
		default:
			d.Tabs = append(d.Tabs, &Tab{ID: g.id("t"), Name: "New", Look: g.look(), Items: []*Item{g.item(0)}})
		}
	case 8: // a tab's look
		t := pick(g, d.Tabs)
		t.Look, t.StopsStatusChecks = g.look(), !t.StopsStatusChecks
	case 9: // the dashboard's own values
		d.AdminOnly, d.NewItemSize = !d.AdminOnly, pick(g, append([]string{""}, Sizes...))
		d.Header = Header{Left: pick(g, []string{"", "none"}), Title: pick(g, []string{"", "none"})}
		if pick(g, []string{"", "own"}) == "own" {
			d.Header.Left, d.Header.LeftText = "own", "Hi"
		}
	}
	layout(d)
}

// leftovers is what no dashboard should leave: rows with no tree, and unused unchanged thin rows.
func leftovers(t *testing.T, db *sql.DB) {
	t.Helper()
	for what, q := range map[string]string{
		"items on no dashboard": `WITH RECURSIVE tree(id) AS (SELECT id FROM items WHERE tab_id IS NOT NULL
  UNION ALL SELECT i.id FROM items i JOIN tree ON i.parent_folder_id = tree.id)
  SELECT count(*) FROM items WHERE id NOT IN (SELECT id FROM tree)`,
		"unused thin icon rows": `SELECT count(*) FROM icons WHERE builtin_key IS NOT NULL AND name IS NULL AND colour IS NULL
  AND category_id IS NULL AND id NOT IN (SELECT icon_id FROM tabs WHERE icon_id IS NOT NULL
  UNION SELECT icon_id FROM items WHERE icon_id IS NOT NULL)`,
		"unused thin background rows": `SELECT count(*) FROM backgrounds WHERE builtin_key IS NOT NULL AND name IS NULL
  AND id NOT IN (SELECT picture_id FROM background_choices WHERE picture_id IS NOT NULL
  UNION SELECT picture_id FROM slideshow_pictures)`,
		"broken keys": `SELECT count(*) FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if n != 0 {
			t.Fatalf("%d %s", n, what)
		}
	}
}

func TestPropertyRandomTreesRoundTrip(t *testing.T) {
	const rounds, edits = 40, 8
	saves := 0
	for round := range rounds {
		g := &gen{r: rand.New(rand.NewPCG(uint64(round), 2026))}
		db := created(t)
		if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h1', 'A', x'00', 1, 1), ('h2', 'B', x'00', 1, 1)`); err != nil {
			t.Fatal(err)
		}
		a, b := g.dashboard("a"), g.dashboard("b")
		mustSave(t, db, a, 0)
		mustSave(t, db, b, 0)
		revs := map[*Dashboard]int64{a: 1, b: 1}
		for e := range edits {
			d := a
			if e%3 == 2 {
				d = b
			}
			for range 1 + g.r.IntN(3) {
				g.mutate(d)
			}
			if err := CheckDashboard(d); err != nil {
				t.Fatalf("round %d edit %d: the generator made a dashboard the model refuses: %v", round, e, err)
			}
			mustSave(t, db, d, revs[d])
			revs[d]++
			saves++
			leftovers(t, db)
		}
	}
	t.Logf("%d random dashboards, %d saves of random changes, each stored exactly and leaving nothing behind", rounds*2, saves)
}
