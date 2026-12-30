package store

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
)

// Task 9.07: a sound picture far wider than it is high (or the reverse) is an icon like any other: shrunk to 128 on its long
// side, and never to 0 pixels on the other.
func TestAVeryLongThinIconIsShrunkNotRefused(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{
		{1200, 8, 128, 1}, {8, 1200, 1, 128}, {2048, 1, 128, 1}, {1200, 600, 128, 64}, {64, 32, 64, 32},
	} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, c.w, c.h))); err != nil {
			t.Fatal(err)
		}
		out, err := IconAsUploaded("image/png", b.Bytes())
		if err != nil {
			t.Errorf("%d×%d: %v", c.w, c.h, err)
			continue
		}
		got, err := png.DecodeConfig(bytes.NewReader(out))
		if err != nil || got.Width != c.wantW || got.Height != c.wantH {
			t.Errorf("%d×%d became %d×%d (%v), want %d×%d", c.w, c.h, got.Width, got.Height, err, c.wantW, c.wantH)
		}
	}
	// Every width HOPS takes that it shrinks comes out 128 wide.
	for w := 129; w <= MaxIconImageSide; w++ {
		if got := ResizeImage(image.NewGray(image.Rect(0, 0, w, 1)), 128, 128).Bounds().Dx(); got != 128 {
			t.Fatalf("%d wide became %d, want 128", w, got)
		}
	}
}

// The limit in the refusal is written in the one number style (R30).
func TestAPictureTooLargeSaysTheLimitWithCommas(t *testing.T) {
	for _, c := range []struct {
		check func([]byte) (string, error)
		want  string
	}{
		{CheckIconHeader, "its size (65535×65535) is too large: at most 2,048 pixels per side and 4.2 megapixels"},
		{CheckImageHeader, "its size (65535×65535) is too large: at most 16,384 pixels per side and 40.0 megapixels"},
	} {
		if _, err := c.check(pngClaimingSize(t, 65535, 65535)); !errors.Is(err, ErrImageTooLarge) || err.Error() != c.want {
			t.Errorf("got %v\nwant %s", err, c.want)
		}
	}
}
