package store

import "testing"

// Review 3.6c list r11, R11-2: several tiles of one folder that used a picture are named once with their folder ("the
// tiles "E" and "F" in the folder "Apps""), never the folder said again for each.
func TestPictureUsesWordsNamesSeveralTilesOfOneFolderOnce(t *testing.T) {
	tile := func(name, folder string) PictureUse {
		return PictureUse{Place: Place{Kind: KindLink, Name: name, Dashboard: "Home", Tab: "Second", Folder: folder}}
	}
	shows, clicks := PictureUsesWords([]PictureUse{tile("E", "Apps"), tile("F", "Apps")})
	if want := `Dashboard "Home", tab "Second": the tiles "E" and "F" in the folder "Apps" now show HOPS's plain icon`; shows != want {
		t.Errorf("shows:\n got %q\nwant %q", shows, want)
	}
	if want := "open the dashboard, click the pencil in the top bar, then each tile's pencil, and click Edit icon"; clicks != want {
		t.Errorf("clicks:\n got %q\nwant %q", clicks, want)
	}
	// Tiles in different folders keep each one's own place.
	shows, _ = PictureUsesWords([]PictureUse{tile("E", "Apps"), tile("G", "")})
	if want := `Dashboard "Home", tab "Second": the tile "E" in the folder "Apps" and the tile "G" now show HOPS's plain icon`; shows != want {
		t.Errorf("mixed:\n got %q\nwant %q", shows, want)
	}
	if s, c := PictureUsesWords(nil); s != "" || c != "" {
		t.Errorf("nothing used it: %q %q", s, c)
	}
}

// Review 3.6c list r12, R12-5: one exact case for each branch of the words: a dashboard's and a tab's slideshow, several
// tabs, a tab and a tile of that tab, a note and a remote script tile, and an icon and a background together.
func TestPictureUsesWordsEveryBranch(t *testing.T) {
	at := func(kind, name, tab string) Place {
		return Place{Kind: kind, Name: name, Dashboard: "Home", Tab: tab}
	}
	const open = "open the dashboard, click the pencil in the top bar, then "
	for _, c := range []struct {
		name          string
		uses          []PictureUse
		shows, clicks string
	}{
		{"a dashboard's slideshow", []PictureUse{{Place: Place{Kind: PlaceDashboard, Dashboard: "Home"}, Background: true, Slideshow: true}},
			`Dashboard "Home": the dashboard's slideshow goes on without it`,
			open + "Dashboard in the bar at the bottom, and choose a background"},
		{"a tab's slideshow", []PictureUse{{Place: at(PlaceTab, "", "Main"), Background: true, Slideshow: true}},
			`Dashboard "Home", tab "Main": the tab's slideshow goes on without it`,
			open + "the pencil next to the tab's name, and choose a background"},
		{"several tabs", []PictureUse{{Place: at(PlaceTab, "", "Main")}, {Place: at(PlaceTab, "", "Media")}},
			`Dashboard "Home", tab "Main": the tab now has no icon. Dashboard "Home", tab "Media": the tab now has no icon`,
			open + "the pencil next to each tab's name, and click Choose an icon"},
		{"a tab and a tile of it", []PictureUse{{Place: at(PlaceTab, "", "Main")}, {Place: at(KindLink, "Router", "Main")}},
			`Dashboard "Home", tab "Main": the tile "Router" now shows HOPS's plain icon, and the tab now has no icon`,
			open + "the pencil next to the tab's name or the tile's pencil, and click Edit icon or Choose an icon"},
		{"a note and a remote script tile", []PictureUse{{Place: at(KindNote, "Read me", "Main")}, {Place: at(KindScript, "Reboot", "Main")}},
			`Dashboard "Home", tab "Main": the remote script tile "Reboot" now shows HOPS's plain icon, and the note "Read me" now has no icon`,
			open + "the note's pencil or the remote script tile's pencil, and click Edit icon or Choose an icon"},
		{"2 folders", []PictureUse{{Place: at(KindFolder, "Tools", "Main")}, {Place: at(KindFolder, "Cams", "Main")}},
			`Dashboard "Home", tab "Main": the folder "Tools" and the folder "Cams" now have no icon`,
			open + "each folder's pencil, and click Choose an icon"},
		{"an icon and a background", []PictureUse{{Place: at(KindLink, "Router", "Main")}, {Place: at(KindFolder, "Tools", "Main"), Background: true}},
			`Dashboard "Home", tab "Main": the tile "Router" now shows HOPS's plain icon. Dashboard "Home", tab "Main": the folder "Tools" now shows what's behind it`,
			open + "the tile's pencil or the folder's pencil, and click Edit icon or choose a background"},
	} {
		name := c.name
		shows, clicks := PictureUsesWords(c.uses)
		t.Logf("IMPORT words (%s): %s. To use the picture: %s.", name, shows, clicks)
		if shows != c.shows {
			t.Errorf("%s shows:\n got %q\nwant %q", name, shows, c.shows)
		}
		if clicks != c.clicks {
			t.Errorf("%s clicks:\n got %q\nwant %q", name, clicks, c.clicks)
		}
	}
}

// Task 6.1, R5-2: what the places that lost an icon show now, for each number of tiles and others.
func TestLostIconPlaces(t *testing.T) {
	for _, c := range []struct {
		n, tiles int
		want     string
		mixed    bool
	}{
		{1, 1, "1 place that used it now shows HOPS's plain icon", false},
		{2, 2, "2 places that used it now show HOPS's plain icon", false},
		{1, 0, "1 place that used it now has no icon", false},
		{2, 0, "2 places that used it now have no icon", false},
		{2, 1, "of the 2 places that used it, the tile now shows HOPS's plain icon and the other has no icon", true},
		{4, 2, "of the 4 places that used it, tiles now show HOPS's plain icon and the others have no icon", true},
	} {
		if got, mixed := LostIconPlaces(c.n, c.tiles); got != c.want || mixed != c.mixed {
			t.Errorf("%d places, %d tiles: %q (mixed %v), want %q (%v)", c.n, c.tiles, got, mixed, c.want, c.mixed)
		}
	}
}
