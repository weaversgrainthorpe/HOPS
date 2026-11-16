package assets

import (
	"bytes"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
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
	if len(names) != 90 {
		t.Fatalf("backgrounds.ts offers %d preset files, want the 90 that shipped as JPEGs", len(names))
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

// The duplicates share one file; the two presets that showed another's
// picture now have their own; anything else is not a preset.
func TestPresetAliasesAndOwnPictures(t *testing.T) {
	same := func(a, b string) bool {
		pa, oka := PresetFile(a)
		pb, okb := PresetFile(b)
		if !oka || !okb {
			t.Fatalf("%s or %s doesn't resolve", a, b)
		}
		ba, _ := fs.ReadFile(Presets, pa)
		bb, _ := fs.ReadFile(Presets, pb)
		return bytes.Equal(ba, bb)
	}
	if !same("storage-cloud.jpg", "data-center.jpg") || !same("motherboard.jpg", "circuit-board.jpg") {
		t.Error("an alias doesn't show the picture it was a copy of")
	}
	if same("pink-gradient.jpg", "orange-glow.jpg") || same("raspberry-pi.jpg", "apps-terminal.jpg") {
		t.Error("Orange glow and Raspberry Pi must have pictures of their own")
	}
	for _, bad := range []string{"data-center.png", "nope.jpg", "../presets/data-center.jpg", "presets/data-center.jpg", ".jpg", "data-center"} {
		if p, ok := PresetFile(bad); ok {
			t.Errorf("PresetFile(%q) = %q; want no preset", bad, p)
		}
	}
}
