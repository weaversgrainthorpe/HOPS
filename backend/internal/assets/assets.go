// Package assets exposes the bundled icons and background presets that ship
// inside the HOPS binary. These are read-only and embedded at build time;
// user-uploaded icons and backgrounds continue to live on disk under the data
// directory.
package assets

import (
	"embed"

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

// Presets is the embedded filesystem rooted at "presets/".
var Presets = presetsFS
