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
		`1 icon in the file is bigger than the 10 MB HOPS takes for an icon in an import: "huge.png". The import lists where it is used and what to do.`,
		`2 backgrounds in the file are bigger than the 100 MB HOPS takes for a background in an import: "big.jpg" and "wide.jpg". The import lists where each is used and what to do.`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("preview:\n got %q\nwant %q", got, want)
	}
	if got := TooBigPreviewLines(nil); len(got) != 0 {
		t.Errorf("none too big: %q", got)
	}
}
