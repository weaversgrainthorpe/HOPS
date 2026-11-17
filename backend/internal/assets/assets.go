// Package assets exposes the bundled icons and background presets that ship
// inside the HOPS binary. These are read-only and embedded at build time;
// user-uploaded icons and backgrounds continue to live on disk under the data
// directory.
package assets

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
)

// The Dashboard Icons are stored gzip-compressed ("proxmox.svg.gz"; packed by
// frontend/scripts/pack-gzip.mjs), apart from hops.svg, which
// scripts/build-icons.sh writes and checks.
//
//go:embed dashboard-icons
var dashboardIconsFS embed.FS

//go:embed presets
var presetsFS embed.FS

// DashboardIcons is the packaged icon set, rooted at "dashboard-icons/". It
// lists and reads every icon by its plain name ("dashboard-icons/proxmox.svg",
// SVG text), however it is stored; DashboardIcons.Serve sends one over HTTP.
var DashboardIcons = packedfs.New(dashboardIconsFS)

// Presets holds the background presets as stored: presets/<name>.webp. Find
// one by the file name in its URL with PresetFile.
var Presets fs.FS = presetsFS

// PresetFile finds a background preset by the file name in its URL and
// returns its stored path in Presets. Saved layouts point at
// /presets/<name>.jpg (the presets were JPEGs up to HOPS 3.1); those names
// keep working, as do <name>.webp. A preset that was a byte-identical copy of
// another is stored once (presetAliases, made by
// scripts/presets/encode-presets.py; empty since Task 58 gave every preset a
// picture of its own). ok is false for anything else.
func PresetFile(filename string) (stored string, ok bool) {
	ext := path.Ext(filename)
	if ext != ".jpg" && ext != ".webp" {
		return "", false
	}
	name := strings.TrimSuffix(filename, ext)
	if k, ok := presetAliases[name]; ok {
		name = k
	}
	stored = "presets/" + name + ".webp"
	if !fs.ValidPath(stored) || strings.Count(stored, "/") != 1 {
		return "", false
	}
	if fi, err := fs.Stat(presetsFS, stored); err != nil || fi.IsDir() {
		return "", false
	}
	return stored, true
}
