package store

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The built-in catalogue (ruling "built-ins read from HOPS"): every built-in icon, background and
// category is read from the running binary by its key, never from a copy in the database.

func TestBuiltInIconsFromTheBinary(t *testing.T) {
	for _, c := range []struct {
		key, name, category string
	}{
		{"mdi:home", "Home", ""},                  // an icon-set icon: no category
		{"fa6-brands:docker", "Docker", ""},       // another set
		{"simple-icons:proxmox", "Proxmox", ""},   // and another
		{"iconoir:internet", "Internet", ""},      // and Iconoir (Task R3.6c-IC)
		{"app:plex", "Plex", "media"},             // an app icon, in the category HOPS's rules give it
		{"app:plex-light", "Plex Light", "media"}, // a light copy: its logo's category
		{"app:home-assistant", "Home Assistant", "automation"},
	} {
		b, ok, err := BuiltInIcon(c.key)
		if err != nil || !ok {
			t.Fatalf("BuiltInIcon(%q) = %v, %v; want a built-in", c.key, ok, err)
		}
		if b.Key != c.key || b.Name != c.name || b.Category != c.category {
			t.Errorf("BuiltInIcon(%q) = %+v; want name %q, category %q", c.key, b, c.name, c.category)
		}
	}
	if b, _, _ := BuiltInIcon("app:plex"); b.Address != assets.DashboardIconURL("plex") {
		t.Errorf("app:plex's picture is at %q", b.Address)
	}
	for _, key := range []string{"mdi:no-such-icon-here", "iconoir:no-such-icon-here", "logos:box", "app:no-such-app-here", "app:", "yours:1", "home",
		"preset:network-grid.jpg", "", "mdi:", "app:../etc/passwd", "app:Plex"} {
		if _, ok, err := BuiltInIcon(key); ok || err != nil {
			t.Errorf("BuiltInIcon(%q) = %v, %v; want unknown, no error", key, ok, err)
		}
	}
}

func TestBuiltInBackgroundsFromTheBinary(t *testing.T) {
	first := assets.BuiltInBackgrounds[0]
	b, ok := BuiltInBackground("preset:" + first.File)
	if !ok || b.Name != first.Name || b.Category != first.Category || b.Address != "/presets/"+first.File {
		t.Fatalf("BuiltInBackground(preset:%s) = %+v, %v", first.File, b, ok)
	}
	for _, key := range []string{"preset:a.jpg", "preset:", "network-grid.jpg", "mdi:home", "preset:../x.jpg"} {
		if _, ok := BuiltInBackground(key); ok {
			t.Errorf("BuiltInBackground(%q) is known; want unknown", key)
		}
	}
	if n := len(BuiltInBackgroundKeys()); n != len(assets.BuiltInBackgrounds) || n < 90 {
		t.Errorf("%d built-in background keys; the binary has %d", n, len(assets.BuiltInBackgrounds))
	}
}

func TestBuiltInCategoriesFromTheBinary(t *testing.T) {
	for _, c := range []struct{ list, key, name string }{
		{IconCategories, "uploads", "Uploads"},
		{IconCategories, "other-apps", "Other apps"},
		{IconCategories, "media", "Media & Streaming"},
		{BackgroundCategories, "network", "Network"},
		{BackgroundCategories, "uploaded", "Uploads"},
		{DiscoveryCategories, discovery.CategoryMedia, discovery.BuiltinCategoryInfo(discovery.CategoryMedia).DisplayName},
	} {
		b, ok := BuiltInCategory(c.list, c.key)
		if !ok || b.Name != c.name || b.Icon == "" {
			t.Errorf("BuiltInCategory(%s, %q) = %+v, %v; want %q", c.list, c.key, b, ok, c.name)
		}
	}
	for _, c := range []struct{ list, key string }{
		{IconCategories, "uploaded"}, {BackgroundCategories, "uploads"}, {DiscoveryCategories, "no-such-one"},
		{"icons", "media"}, {IconCategories, ""},
	} {
		if _, ok := BuiltInCategory(c.list, c.key); ok {
			t.Errorf("BuiltInCategory(%s, %q) is known; want unknown", c.list, c.key)
		}
	}
	// Every category a built-in uses is a built-in category of its list.
	for _, bg := range assets.BuiltInBackgrounds {
		if _, ok := BuiltInCategory(BackgroundCategories, bg.Category); !ok {
			t.Errorf("built-in background %q is in %q, which isn't a built-in background category", bg.Name, bg.Category)
		}
	}
	for _, list := range CategoryLists {
		if len(BuiltInCategories(list)) == 0 {
			t.Errorf("no built-in categories for %s", list)
		}
	}
}

// A built-in's name and category are never stored: its thin row holds only its key, and the name
// comes from the running HOPS.
func TestBuiltInNameNeverStored(t *testing.T) {
	db := created(t)
	d := &Dashboard{ID: "d", Name: "D", Path: "/d", Tabs: []*Tab{{ID: "t", Name: "T", Look: Look{Icon: "app:plex"}, Items: []*Item{}}}}
	mustSave(t, db, d, 0)
	var name, cat any
	if err := db.QueryRowContext(context.Background(), `SELECT name, category_id FROM icons WHERE builtin_key = 'app:plex'`).Scan(&name, &cat); err != nil {
		t.Fatal(err)
	}
	if name != nil || cat != nil {
		t.Fatalf("the thin row stores name %v, category %v; want neither", name, cat)
	}
}

// A built-in key this HOPS doesn't have is refused at Save in plain words (design §4.3 step 1, "a known
// built-in"; the phase 1.3 review's finding 12), and nothing is changed.
func TestSaveRefusesAnUnknownBuiltIn(t *testing.T) {
	runRefusals(t, []refusalCase{
		{"unknown set icon", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "mdi:no-such-icon-here" }, `the tile "A"`, "its icon isn't one HOPS has"},
		{"unknown set", func(d *Dashboard) { d.Tabs[0].Icon = "logos:box" }, `the "One" tab`, "its icon isn't one HOPS has"},
		{"unknown app icon", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "app:no-such-app-here" }, `the tile "A"`, "its icon isn't one HOPS has"},
		{"unknown preset", func(d *Dashboard) { d.Background.Images[0] = "preset:a.jpg" }, "the dashboard \"Home\"'s background",
			"one of its backgrounds isn't one of HOPS's or one of yours; choose another"},
		{"unknown single preset", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundPicture, Picture: "preset:a.jpg"}
		}, `the "Two" tab's background`, "it isn't one of HOPS's backgrounds or one of yours; choose another"},
	})
	db := created(t)
	mustSave(t, db, sample(), 0)
	before := dump(t, db)
	d := sample()
	d.Tabs[0].Items[0].Icon = "app:no-such-app-here"
	if _, err := SaveDashboard(context.Background(), db, d, 1); err == nil {
		t.Fatal("an unknown built-in icon was saved")
	}
	if dump(t, db) != before {
		t.Fatal("a refused save changed the database")
	}
}

// Phase 3.4 (owner 2026-11-29): HOPS's picks keep HOPS's name and category; any other set icon is listed by its
// Source (its set's categories come from iconsets); app icons are the "app" Source with HOPS's category.
func TestBuiltInIconCategoriesAndSources(t *testing.T) {
	p := database.BuiltInIconPicks[0]
	b, ok, err := BuiltInIcon(p.Icon)
	if err != nil || !ok || b.Name != p.Name || b.Category != p.Category || b.Source != "mdi" {
		t.Fatalf("pick %s: %+v %v %v", p.Icon, b, ok, err)
	}
	b, ok, err = BuiltInIcon("mdi:account")
	if err != nil || !ok || b.Category != "" || b.Source != "mdi" {
		t.Fatalf("mdi:account: %+v %v %v", b, ok, err)
	}
	b, ok, err = BuiltInIcon("fa6-regular:bell")
	if err != nil || !ok || b.Source != "font-awesome" {
		t.Fatalf("fa6-regular:bell: %+v %v %v", b, ok, err)
	}
	b, ok, err = BuiltInIcon("simple-icons:github")
	if err != nil || !ok || b.Source != "simple-icons" || b.Category != "" {
		t.Fatalf("simple-icons:github: %+v %v %v", b, ok, err)
	}
	b, ok, err = BuiltInIcon("app:plex")
	if err != nil || !ok || b.Source != AppSource || b.Category == "" {
		t.Fatalf("app:plex: %+v %v %v", b, ok, err)
	}
	if bg, ok := BuiltInBackground(BuiltInBackgroundKeys()[0]); !ok || bg.Source != PresetSource {
		t.Fatalf("preset: %+v", bg)
	}
}
