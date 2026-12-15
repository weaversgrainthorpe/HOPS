//go:build dev

package api

import (
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
)

// devFrontendDir is the --frontend directory. This file exists only in
// `-tags dev` builds; release binaries cannot serve the UI from disk.
var devFrontendDir string

// SetDevFrontendDir sets the on-disk UI directory (empty = embedded UI).
func SetDevFrontendDir(dir string) { devFrontendDir = dir }

func devFrontendActive() bool {
	if devFrontendDir == "" {
		return false
	}
	fi, err := os.Stat(devFrontendDir)
	return err == nil && fi.IsDir()
}

// serveSPADev serves from the on-disk directory when one is set.
func serveSPADev(w http.ResponseWriter, req *http.Request) bool {
	if !devFrontendActive() {
		return false
	}
	serveSPADisk(w, req)
	return true
}

// devSPAIndexHTML returns index.html from the on-disk directory when active.
func devSPAIndexHTML() ([]byte, bool) {
	if !devFrontendActive() {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(devFrontendDir, "index.html"))
	if err != nil {
		slog.Warn("CSP: cannot read index.html from --frontend; inline scripts will be blocked", "component", "http", "error", err)
	}
	return b, true
}

// serveSPADisk serves the SPA from devFrontendDir on disk (dev builds only),
// through the same packed reader as the embedded UI: `npm run build` stores
// its text files gzip-compressed. os.DirFS with a cleaned, unrooted name
// keeps every read inside the directory.
func serveSPADisk(w http.ResponseWriter, req *http.Request) {
	fsys := packedfs.New(os.DirFS(devFrontendDir))
	name := strings.TrimPrefix(path.Clean("/"+req.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if fi, err := fsys.Stat(name); err == nil && fi.IsDir() {
		name = path.Join(name, "index.html")
	}
	if fi, err := fsys.Stat(name); err != nil || fi.IsDir() {
		if notFoundBuildFile(w, req, name) {
			return
		}
		name = "index.html" // a SPA route
	}
	if path.Base(name) == "index.html" {
		setDiskIndexCSP(w, filepath.Join(devFrontendDir, filepath.FromSlash(name)))
	}
	if err := fsys.Serve(w, req, name); err != nil {
		http.NotFound(w, req)
	}
}

// setDiskIndexCSP recomputes the CSP for an index.html served from disk, so
// rebuilding the UI while the server runs keeps the inline-script hash in step.
func setDiskIndexCSP(w http.ResponseWriter, indexPath string) {
	b, err := os.ReadFile(indexPath)
	if err != nil {
		return // nsf: allow This is the dev build only, and ServeFile answers the missing file itself.
	}
	csp := appContentSecurityPolicy(b)
	// The img-src the middleware worked out (this HOPS's host and ports, csp.go) is kept.
	if img := imgSrcDirective(w.Header().Get("Content-Security-Policy")); img != "" {
		csp = strings.Replace(csp, cspImgSrc, img, 1)
	}
	w.Header().Set("Content-Security-Policy", csp)
}
