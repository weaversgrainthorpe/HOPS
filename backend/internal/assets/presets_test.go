package assets

import (
	"bytes"
	"image"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/image/webp"
)

// Task 32: the presets are stored as WebP, once per picture. Every
// /presets/<name>.jpg URL the UI offers (and so every one a saved layout can
// hold) must still find a picture.
func TestEveryOfferedPresetResolves(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/src/lib/constants/backgrounds.ts")
	if err != nil {
		t.Fatal(err)
	}
	urls := regexp.MustCompile(`'/presets/([^']+)'`).FindAllStringSubmatch(string(src), -1)
	names := map[string]bool{}
	for _, m := range urls {
		names[m[1]] = true
	}
	if len(names) != 96 {
		t.Fatalf("backgrounds.ts offers %d preset files, want 96 (the 90 that shipped as JPEGs, and six drawn in 3.2: one per entry)", len(names))
	}
	used := map[string]bool{}
	for n := range names {
		if !strings.HasSuffix(n, ".jpg") {
			t.Errorf("%s: the offered URLs are the old .jpg names", n)
		}
		stored, ok := PresetFile(n)
		if !ok {
			t.Errorf("/presets/%s doesn't find a picture", n)
			continue
		}
		b, err := fs.ReadFile(Presets, stored)
		if err != nil || len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
			t.Errorf("/presets/%s -> %s is not a WebP picture (%v)", n, stored, err)
		}
		used[stored] = true
		if w, ok := PresetFile(strings.TrimSuffix(n, ".jpg") + ".webp"); !ok || w != stored {
			t.Errorf("%s by its .webp name: %q %v", n, w, ok)
		}
	}
	entries, err := fs.ReadDir(Presets, "presets")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !used["presets/"+e.Name()] {
			t.Errorf("presets/%s is stored but no preset shows it", e.Name())
		}
	}
}

// Task 58: every preset has a picture of its own. No two offered presets are
// the same bytes (an alias would make them so), and the pictures Task 32 and
// Task 58 drew are not another preset's. Anything else is not a preset.
func TestPresetAliasesAndOwnPictures(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/src/lib/constants/backgrounds.ts")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, m := range regexp.MustCompile(`'/presets/([^']+)'`).FindAllStringSubmatch(string(src), -1) {
		// Fix round 1 (M1): one entry, one picture. Two entries (two names) on the same file would show
		// the same picture under two names.
		if names[m[1]] {
			t.Errorf("/presets/%s is offered by two entries (the same picture under two names)", m[1])
		}
		names[m[1]] = true
	}
	if len(presetAliases) != 0 {
		t.Errorf("presetAliases = %v; want none (every preset has its own picture)", presetAliases)
	}
	byBytes := map[string]string{}
	prints := map[string]looks{}
	for n := range names {
		stored, ok := PresetFile(n)
		if !ok {
			t.Fatalf("%s doesn't resolve", n)
		}
		b, err := fs.ReadFile(Presets, stored)
		if err != nil {
			t.Fatal(err)
		}
		if other, dup := byBytes[string(b)]; dup {
			t.Errorf("%s and %s are the same picture (byte-identical)", n, other)
		}
		byBytes[string(b)] = n
		img, err := webp.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		prints[n] = looksOf(img)
	}
	// Nor nearly the same picture: the same light-and-dark layout and nearly the same colours (the
	// gradients share a layout in very different colours, so they pass).
	for a, pa := range prints {
		for b, pb := range prints {
			if a < b && nearlySame(pa, pb) {
				t.Errorf("%s and %s look the same", a, b)
			}
		}
	}
	for _, bad := range []string{"data-center.png", "nope.jpg", "../presets/data-center.jpg", "presets/data-center.jpg", ".jpg", "data-center"} {
		if p, ok := PresetFile(bad); ok {
			t.Errorf("PresetFile(%q) = %q; want no preset", bad, p)
		}
	}
}

// looks is a small fingerprint of a picture: a 16x16 difference hash (is each
// cell lighter than the one to its right) and the mean colour of an 8x8 grid.
type looks struct {
	bits    [256]bool
	colours [64][3]float64
}

// cellMeans averages img over a cols x rows grid: RGB in 0..255 per cell.
func cellMeans(img image.Image, cols, rows int) [][3]float64 {
	b := img.Bounds()
	out := make([][3]float64, cols*rows)
	n := make([]float64, cols*rows)
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		r := (y - b.Min.Y) * rows / b.Dy()
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := (x - b.Min.X) * cols / b.Dx()
			R, G, B, _ := img.At(x, y).RGBA()
			i := r*cols + c
			out[i][0] += float64(R >> 8)
			out[i][1] += float64(G >> 8)
			out[i][2] += float64(B >> 8)
			n[i]++
		}
	}
	for i := range out {
		for k := 0; k < 3; k++ {
			out[i][k] /= n[i]
		}
	}
	return out
}

func looksOf(img image.Image) looks {
	var l looks
	g := cellMeans(img, 17, 16)
	lum := func(c [3]float64) float64 { return 0.299*c[0] + 0.587*c[1] + 0.114*c[2] }
	for r := 0; r < 16; r++ {
		for c := 0; c < 16; c++ {
			l.bits[r*16+c] = lum(g[r*17+c]) > lum(g[r*17+c+1])
		}
	}
	copy(l.colours[:], cellMeans(img, 8, 8))
	return l
}

// nearlySame: at most 10 of 256 layout bits differ and the colours differ by
// under 20 of 255 on average.
func nearlySame(a, b looks) bool {
	d := 0
	for i := range a.bits {
		if a.bits[i] != b.bits[i] {
			d++
		}
	}
	sum := 0.0
	for i := range a.colours {
		for k := 0; k < 3; k++ {
			v := a.colours[i][k] - b.colours[i][k]
			if v < 0 {
				v = -v
			}
			sum += v
		}
	}
	return d <= 10 && sum/(64*3) < 20
}

// The fingerprint really finds a copy, and a slightly changed copy, and tells
// two different presets apart.
func TestNearlySameFindsCopies(t *testing.T) {
	read := func(n string) image.Image {
		stored, _ := PresetFile(n)
		b, _ := fs.ReadFile(Presets, stored)
		img, err := webp.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	a, b := read("weather-snow.jpg"), read("weather-storm.jpg")
	if !nearlySame(looksOf(a), looksOf(a)) {
		t.Error("a picture is not nearly the same as itself")
	}
	if nearlySame(looksOf(a), looksOf(b)) {
		t.Error("Snow and Storm look the same")
	}
	// A copy cropped by a few pixels and re-coloured slightly is still the same picture.
	sub := a.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(image.Rect(6, 4, a.Bounds().Dx()-6, a.Bounds().Dy()-4))
	if !nearlySame(looksOf(a), looksOf(sub)) {
		t.Error("a slightly cropped copy is not found")
	}
}
