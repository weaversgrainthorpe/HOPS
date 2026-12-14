package store

import (
	"strings"
	"testing"
)

// Phase 3.9 b12n: a picture of an older file over the most HOPS takes for its kind in an import is said with the
// limit of the kind it is (10 MB for an icon, 100 MB for a background: the Settings maximum of each upload), in the
// import's line and in the preview's, never one kind's limit for the other.
func TestImportTooBigPictureIsSaidWithItsKindsLimit(t *testing.T) {
	tile := Place{Dashboard: "First", Tab: "Tab", Kind: KindLink, Name: "Example"}
	dash := Place{Dashboard: "First", Kind: PlaceDashboard, Name: "First"}
	bg := ImportFilePicture{Ref: "/backgrounds/big.jpg", Why: reasonTooBig, Uses: []PictureUse{{Place: dash, Background: true}}}
	noKind := ImportFilePicture{Ref: "/weird/wide.jpg", Why: reasonTooBig, Uses: []PictureUse{{Place: dash, Background: true}}}
	icon := ImportFilePicture{Ref: "/icons/huge.png", Why: reasonTooBig, Uses: []PictureUse{{Place: tile}}}
	for _, c := range []struct {
		p    ImportFilePicture
		want string
	}{
		{bg, `The background "big.jpg" couldn't be added: it is bigger than the 100 MB HOPS takes for a background in an import.`},
		{noKind, `The picture "wide.jpg" couldn't be added: it is bigger than the 100 MB HOPS takes for a background in an import.`},
		{icon, `The icon "huge.png" couldn't be added: it is bigger than the 10 MB HOPS takes for an icon in an import.`},
	} {
		if got := c.p.Line(); !strings.HasPrefix(got, c.want+" ") {
			t.Errorf("line:\n got %q\nwant it to start %q", got, c.want)
		}
	}
	got := TooBigPreviewLines([]ImportFilePicture{icon, bg, noKind})
	want := []string{
		`1 icon in the file is bigger than the 10 MB HOPS takes for an icon in an import: "huge.png". If you bring in a dashboard that uses it, the import lists where it is used and what to do.`,
		`2 backgrounds in the file are bigger than the 100 MB HOPS takes for a background in an import: "big.jpg" and "wide.jpg". If you bring in a dashboard that uses one, the import lists where each is used and what to do.`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("preview:\n got %q\nwant %q", got, want)
	}
	if got := TooBigPreviewLines(nil); len(got) != 0 {
		t.Errorf("none too big: %q", got)
	}
}

// Review 3.6c list r12, R12-4: a picture whose address says no kind is told the upload of the kind it was used as; the
// bracket only when it was used as both. Phase 3.9 b12o: moved from the old import's assetFailLine (api) to the
// import's own line on the tables, the words unchanged.
func TestAPictureOfNoKindIsToldTheUploadOfItsUse(t *testing.T) {
	icon := PictureUse{Place: Place{Kind: KindLink, Name: "Jelly", Dashboard: "Home", Tab: "Media"}}
	bg := PictureUse{Place: Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Media"}, Background: true}
	for _, c := range []struct {
		name string
		uses []PictureUse
		want string
	}{
		{"icon", []PictureUse{icon}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media": the tile "Jelly" now shows HOPS's plain icon. ` +
			"To use the picture, add it with Upload icons on Settings › Icons, then open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon."},
		{"background", []PictureUse{bg}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media" now shows what's behind it. ` +
			"To use the picture, add it with Upload backgrounds on Settings › Backgrounds, then open the dashboard, click the pencil in the top bar, then the pencil next to the tab's name, and choose a background."},
		{"both", []PictureUse{icon, bg}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media": the tile "Jelly" now shows HOPS's plain icon. Dashboard "Home", tab "Media" now shows what's behind it. ` +
			"To use the picture, add it with Upload icons on Settings › Icons (or, for a background, Upload backgrounds on Settings › Backgrounds), then open the dashboard, click the pencil in the top bar, then the tile's pencil or the pencil next to the tab's name, and click Edit icon or choose a background."},
	} {
		line := ImportFilePicture{Ref: "/weird/x.png", Why: reasonNotAddress, Uses: c.uses}.Line()
		t.Logf("IMPORT line (a picture of no kind, used as %s, under Check these): %s", c.name, line)
		if line != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, line, c.want)
		}
	}
}
