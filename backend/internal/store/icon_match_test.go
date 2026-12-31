package store

import (
	"context"
	"strings"
	"testing"
)

// Auto-match icons (phase 3.9 b6b): the matcher moved from the api into the store, one copy. Its cases are the old
// matcher's, ported as they were (api_test.go's TestMatchIconInMemory*, task151_test.go's TestIconMatchCommonWords):
// the same names give the same icons.

func matchOf(t *testing.T, icons []MatchIcon, name string) string {
	t.Helper()
	m, ok := NewIconMatcher(icons).Match(name)
	if !ok {
		return ""
	}
	return m.Ref
}

func TestIconMatcherOldCases(t *testing.T) {
	// The old TestMatchIconInMemory* cases.
	google := []MatchIcon{{ID: "proxmox", Name: "proxmox", Ref: "mdi:proxmox"}, {ID: "google", Name: "google", Ref: "app:google", HasPicture: true}}
	if got := matchOf(t, google, "Google"); got != "app:google" {
		t.Errorf("Google matched %q, want app:google", got)
	}
	ha := []MatchIcon{{ID: "home-assistant", Name: "home assistant", Ref: "app:ha", HasPicture: true}}
	if got := matchOf(t, ha, "HomeAssistant"); got != "app:ha" {
		t.Errorf("HomeAssistant matched %q, want the name run together", got)
	}
	ha[0].Name = "home-assistant"
	if got := matchOf(t, ha, "hass"); got != "app:ha" {
		t.Errorf("hass matched %q, want the alias's home-assistant", got)
	}
	if got := matchOf(t, []MatchIcon{{ID: "proxmox", Name: "proxmox", Ref: "mdi:proxmox"}}, "nonexistent-service-xyz"); got != "" {
		t.Errorf("an unknown name matched %q", got)
	}
	if got := matchOf(t, nil, ""); got != "" {
		t.Errorf("an empty name matched %q", got)
	}
	nginx := []MatchIcon{{ID: "nginx", Name: "nginx", Ref: "mdi:nginx"}, {ID: "nginx-svg", Name: "nginx", Ref: "app:nginx", HasPicture: true}}
	if got := matchOf(t, nginx, "nginx"); got != "app:nginx" {
		t.Errorf("nginx matched %q, want the one with a picture", got)
	}

	// The old TestIconMatchCommonWords cases.
	rec := func(id, name string) MatchIcon { return MatchIcon{ID: id, Name: name, Ref: id, HasPicture: true} }
	icons := []MatchIcon{
		rec("d-link", "D Link"), rec("microsoft-windows", "Microsoft Windows"), rec("cloudflare-pages", "Cloudflare Pages"),
		rec("aboard", "Aboard"), rec("maptiler", "Maptiler"), rec("asrock-rack-ipmi", "Asrock Rack Ipmi"),
		rec("amazon-web-services", "Amazon Web Services"), rec("docsify", "Docsify"), rec("flatnotes", "Flatnotes"),
		rec("docker-volume-backup", "Docker Volume Backup"), rec("librespeed", "Librespeed"), rec("diners-club", "Diners Club"),
		rec("linode", "Linode"), rec("coredns", "Coredns"), rec("copyparty", "Copyparty"), rec("fontawesome", "Fontawesome"),
		rec("ookla-speedtest", "Ookla Speedtest"), rec("github", "GitHub"), rec("proxmox", "Proxmox"), rec("homer", "Homer"),
		rec("router", "Router"), rec("nzbhydra2", "Nzbhydra2"), rec("amazon", "Amazon"), rec("home-assistant", "Home Assistant"),
		rec("plex", "Plex"), rec("pi-hole", "Pi-hole"), rec("whats-up-docker", "Whats Up Docker"), rec("docker", "Docker"),
		rec("wikijs", "Wikijs"), rec("pepperminty-wiki", "Pepperminty Wiki"),
		rec("wireguard", "WireGuard"), rec("qbittorrent", "qBittorrent"), rec("home-x", "Home X"),
	}
	for name, want := range map[string]string{
		"Unpinned Link": "", "Maintenance window": "", "Status page": "", "Ideas board": "", "Random tile": "",
		"Rack PDU": "", "Services running in the rack under the stairs": "", "Example Docs": "", "Dashy docs": "",
		"Notes Wiki": "", "Wiki": "", "Backup NAS": "", "Speed test (public)": "", "Médiathèque – Ciné-club 🎬": "",
		"Node exporter": "", "Core switch": "", "Copy SSH command": "", "Awesome Selfhosted": "",
		"Monitoring": "", "Ring": "amazon",
		"Router": "router", "Dashy on GitHub": "github", "Proxmox Backup Server": "proxmox", "Homer docs": "homer",
		"Speedtest Tracker": "ookla-speedtest", "NZBHydra": "nzbhydra2", "Home Assistant": "home-assistant",
		"hass": "home-assistant", "Pi-hole": "pi-hole", "What's up Docker": "whats-up-docker", "Wiki.js": "wikijs",
		"Plex": "plex", "WGDashboard": "wireguard", "qBit Manage": "qbittorrent", "ProxmoxBackup": "proxmox",
		"Homepage": "", "Pi": "",
	} {
		if got := matchOf(t, icons, name); got != want {
			t.Errorf("%q matched %q, want %q", name, got, want)
		}
	}
}

// The plain icon, as the old matcher read it: nothing, mdi:application, mdi:link or an mdi:help icon. No icon is a
// choice, not the plain icon.
func TestPlainIcon(t *testing.T) {
	for icon, want := range map[string]bool{"": true, "mdi:application": true, "mdi:link": true, "mdi:help-circle": true,
		"mdi:help": true, "none": false, "mdi:star": false, "app:plex": false, "yours:3": false} {
		if got := PlainIcon(icon); got != want {
			t.Errorf("PlainIcon(%q) = %v, want %v", icon, got, want)
		}
	}
}

// matchFile is a HOPS file of one dashboard whose tiles are named and iconed as given (a note last).
func matchFile(t *testing.T, tiles [][2]string) []byte {
	t.Helper()
	tab := &Tab{ID: "t", Name: "T", Items: []*Item{}}
	for i, n := range tiles {
		tab.Items = append(tab.Items, &Item{ID: "i" + string(rune('a'+i)), Kind: KindLink, Name: n[0],
			Placement: &Placement{X: (i % 6) * 8, Y: (i / 6) * 8}, Look: Look{Icon: n[1]}, Link: &Link{URL: "https://x.example"}})
	}
	tab.Items = append(tab.Items, &Item{ID: "note", Kind: KindNote, Name: "Plex", Placement: &Placement{X: 0, Y: 40},
		Look: Look{Icon: "mdi:application"}, Note: &Note{}})
	return fileBytes(t, &Export{Format: ExportFormat, Version: ExportVersion, ExportedAt: "2026-01-02T03:04:05Z",
		ExportContent: ExportContent{Dashboards: []*Dashboard{{ID: "d", Name: "Matched", Path: "/matched", Tabs: []*Tab{tab}}}}})
}

func importedIcons(t *testing.T, f *exportFixture, got *Imported) map[string]string {
	t.Helper()
	tree, err := Assemble(context.Background(), f.db, got.Dashboards[len(got.Dashboards)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	tree.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) { out[it.Kind+" "+it.Name] = it.Icon })
	return out
}

func TestImportMatchIcons(t *testing.T) {
	ctx := context.Background()
	f := &exportFixture{db: created(t), p: newPictures(t)}
	gauge, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("gauge"), Name: "Gauge"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("plex"), Name: "Plex"}); err != nil {
		t.Fatal(err)
	}
	b := matchFile(t, [][2]string{
		{"Plex", ""},                    // a built-in app icon wins over yours with the same name
		{"Jellyfin", "mdi:application"}, // the plain icon as converters write it
		{"hass", "mdi:link"},            // a brand alias
		{"Gauge", "mdi:help-circle"},    // yours (a picture) wins over HOPS's pick mdi:gauge, which has none
		{"Grafana", "mdi:star"},         // its own icon: never changed
		{"Sonarr", "none"},              // No icon is a choice: never changed
		{"Zqxv unknown", ""},            // nothing matches: stays plain
	})

	// Off: nothing matched.
	got := importWith(t, f, b, ImportOptions{})
	if got.IconsMatched != 0 {
		t.Fatalf("matched %d with Auto-match off", got.IconsMatched)
	}
	if icons := importedIcons(t, f, got); icons["link Plex"] != "" || icons["link Jellyfin"] != "mdi:application" {
		t.Fatalf("icons changed with Auto-match off: %v", icons)
	}

	// Preview: the count, nothing written.
	before := importSnapshot(t, f.db, f.p)
	p := previewOf(t, f, b)
	if after := importSnapshot(t, f.db, f.p); after != before {
		t.Fatal("the preview changed something")
	}
	if p.Dashboards[0].IconsMatched != 4 || p.IconMatchFailed != "" {
		t.Fatalf("the preview would match %d (%q), want 4", p.Dashboards[0].IconsMatched, p.IconMatchFailed)
	}

	got = importWith(t, f, b, ImportOptions{MatchIcons: true})
	if got.IconsMatched != 4 || got.IconMatchFailed != "" {
		t.Fatalf("matched %d (%q), want 4", got.IconsMatched, got.IconMatchFailed)
	}
	want := map[string]string{"link Plex": "app:plex", "link Jellyfin": "app:jellyfin", "link hass": "app:home-assistant",
		"link Gauge": gauge.Ref, "link Grafana": "mdi:star", "link Sonarr": "none", "link Zqxv unknown": "",
		"note Plex": "mdi:application"}
	icons := importedIcons(t, f, got)
	for k, v := range want {
		if icons[k] != v {
			t.Errorf("%s has %q, want %q", k, icons[k], v)
		}
	}

	// Without yours, HOPS's pick for Gauge.
	g := &exportFixture{db: created(t), p: newPictures(t)}
	got = importWith(t, g, matchFile(t, [][2]string{{"Gauge", ""}}), ImportOptions{MatchIcons: true})
	if icons := importedIcons(t, g, got); icons["link Gauge"] != "mdi:gauge" {
		t.Fatalf("Gauge has %q, want HOPS's pick mdi:gauge", icons["link Gauge"])
	}
}

// A product HOPS ships an icon for gets its own icon, never that of the brand it belongs to or of what replaced it
// (whole-code check, A03-3), whatever else its name says.
func TestImportMatchesAProductsOwnIcon(t *testing.T) {
	f := &exportFixture{db: created(t), p: newPictures(t)}
	got := importWith(t, f, matchFile(t, [][2]string{{"Omada", ""}, {"Omada Controller", ""}, {"FreeNAS", ""},
		{"Tapo", ""}}), ImportOptions{MatchIcons: true})
	icons := importedIcons(t, f, got)
	for name, want := range map[string]string{"Omada": "app:omada", "Omada Controller": "app:omada", "FreeNAS": "app:freenas",
		"Tapo": "app:tp-link"} {
		if icons["link "+name] != want {
			t.Errorf("%s has %q, want %q", name, icons["link "+name], want)
		}
	}
}

// Every alias gives the icon it names, which HOPS ships; and no alias gives a product HOPS ships an icon for another
// product's (R03-4): each app icon's own name, its words apart, is looked up as a tile's would be.
func TestNoAliasGivesAnotherProductsIcon(t *testing.T) {
	m, err := readIconLibrary(context.Background(), created(t))
	if err != nil {
		t.Fatal(err)
	}
	for alias, icon := range brandAliases {
		if got, _ := m.Match(alias); got.Ref != "app:"+icon {
			t.Errorf("%s has %q, want app:%s", alias, got.Ref, icon)
		}
	}
	meant := map[string]string{
		"app:npm":      "app:nginx-proxy-manager", // a home lab's NPM is Nginx Proxy Manager, not the package manager
		"app:postgres": "app:postgresql",          // the same product
	}
	apps := 0
	for _, ic := range m.idx {
		if !strings.HasPrefix(ic.Ref, "app:") {
			continue
		}
		apps++
		words := nameWords(ic.id)
		aliased := brandAliases[strings.Join(words, "")] != ""
		for _, w := range words {
			aliased = aliased || brandAliases[w] != ""
		}
		want := ic.Ref
		if meant[ic.Ref] != "" {
			want = meant[ic.Ref]
		}
		if got, _ := m.Match(strings.Join(words, " ")); aliased && got.Ref != want {
			t.Errorf("%q has %q, want %q", strings.Join(words, " "), got.Ref, want)
		}
	}
	if apps < 1800 {
		t.Fatalf("%d app icons looked up, want HOPS's own 1,800 and more", apps)
	}
	for name, want := range map[string]string{"TrueNAS": "app:truenas", "TrueNAS Core": "app:truenas-core",
		"TrueNAS Scale": "app:truenas-scale", "AdGuard": "app:adguard-home", "AdGuard Home": "app:adguard-home"} {
		if got, _ := m.Match(name); got.Ref != want {
			t.Errorf("%s has %q, want %q", name, got.Ref, want)
		}
	}
}

// An older file: a tile with the plain icon is matched after conversion; one whose picture couldn't be brought in
// keeps the plain icon its line names (it was never "no icon" in the file), as the old matcher left it.
func TestImportOldFileMatchIcons(t *testing.T) {
	b := []byte(`{"dashboards": [{"id": "d", "name": "Old", "path": "/old", "tabs": [{"id": "t", "name": "T", "groups": [
		{"id": "g", "name": "G", "entries": [
			{"id": "e1", "name": "Plex", "url": "https://p.example", "icon": "mdi:application"},
			{"id": "e2", "name": "Jellyfin", "url": "https://j.example", "iconUrl": "https://pics.example/j.png"}]}]}]}]}`)
	f := &exportFixture{db: created(t), p: newPictures(t)}
	p := previewOf(t, f, b)
	if p.Dashboards[0].IconsMatched != 1 {
		t.Fatalf("the preview would match %d, want 1", p.Dashboards[0].IconsMatched)
	}
	got := importWith(t, f, b, ImportOptions{MatchIcons: true})
	icons := importedIcons(t, f, got)
	if got.IconsMatched != 1 || icons["link Plex"] != "app:plex" || icons["link Jellyfin"] != "" {
		t.Fatalf("matched %d: %v, want Plex matched and Jellyfin (its picture removed) left plain", got.IconsMatched, icons)
	}
	listed := false
	for _, c := range got.Changes {
		listed = listed || (c.Place.Name == "Jellyfin" && c.ShowsNow != "")
	}
	if !listed {
		t.Fatalf("Jellyfin's removed picture isn't listed: %+v", got.Changes)
	}
}

// An export's tile whose picture of yours wasn't in the file shows the plain icon, as the result says: it isn't
// matched, since it came in with an icon of its own.
func TestImportMatchIconsLeavesMissingPictures(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{DashboardID: "d"}).File
	delete(file.Pictures, fingerprint(pngBytes("icon Plex")))
	file.Dashboards[0].Tabs[0].Items[0].Name = "Plex"
	g := &exportFixture{db: created(t), p: newPictures(t)}
	got := importWith(t, g, fileBytes(t, file), ImportOptions{MatchIcons: true})
	if icons := importedIcons(t, g, got); icons["link Plex"] != "" {
		t.Fatalf("Plex has %q, want the plain icon its missing picture left", icons["link Plex"])
	}
}
