package main

import (
	"image"
	"strings"
	"testing"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func resources(t *testing.T, sizes []int, ver string) *winres.ResourceSet {
	t.Helper()
	rs := &winres.ResourceSet{}
	if sizes != nil {
		var imgs []image.Image
		for _, s := range sizes {
			imgs = append(imgs, image.NewNRGBA(image.Rect(0, 0, s, s)))
		}
		icon, err := winres.NewIconFromImages(imgs)
		if err != nil {
			t.Fatal(err)
		}
		if err := rs.SetIcon(winres.Name("APP"), icon); err != nil {
			t.Fatal(err)
		}
	}
	if ver != "" {
		var vi version.Info
		vi.SetFileVersion(ver)
		vi.SetProductVersion(ver)
		vi.Set(0, version.ProductName, "HOPS helper")
		rs.SetVersionInfo(vi)
	}
	return rs
}

var all = []int{256, 64, 48, 32, 24, 16}

func TestCheckAccepts(t *testing.T) {
	for _, v := range []string{"3.2.0", "3.2.0-rc1"} {
		if err := check(resources(t, all, v), v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
}

func TestCheckRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		rs   *winres.ResourceSet
		want string
	}{
		{"no icon", resources(t, nil, "3.2.0"), "no icon"},
		{"a size missing", resources(t, []int{256, 64, 48, 32, 16}, "3.2.0"), "24"},
		{"no version", resources(t, all, ""), "no version"},
		{"another version", resources(t, all, "3.1.9"), "[3 1 9 0]"},
	} {
		err := check(c.rs, "3.2.0")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", c.name, err, c.want)
		}
	}
}
