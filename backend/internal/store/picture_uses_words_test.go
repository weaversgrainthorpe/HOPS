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
