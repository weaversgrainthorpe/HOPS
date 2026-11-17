package assets

import (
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
	if len(names) != 91 {
		t.Fatalf("backgrounds.ts offers %d preset files, want 91 (the 90 that shipped as JPEGs, and modern-smart-home)", len(names))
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
		names[m[1]] = true
	}
	if len(presetAliases) != 0 {
		t.Errorf("presetAliases = %v; want none (every preset has its own picture)", presetAliases)
	}
	byBytes := map[string]string{}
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
	}
	for _, bad := range []string{"data-center.png", "nope.jpg", "../presets/data-center.jpg", "presets/data-center.jpg", ".jpg", "data-center"} {
		if p, ok := PresetFile(bad); ok {
			t.Errorf("PresetFile(%q) = %q; want no preset", bad, p)
		}
	}
}
