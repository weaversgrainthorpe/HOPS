//go:build dev

package main

import (
	"flag"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// registerDevFlags registers the dev-only flags; this file is compiled only
// with `-tags dev`. The returned func applies them after flag.Parse.
func registerDevFlags() func() {
	frontendDir := flag.String("frontend", "", "DEV BUILD: serve the UI from this build directory on disk instead of the embedded copy")
	noMulticast := flag.Bool("no-lan-multicast", false, "DEV BUILD: Discovery sends no mDNS/SSDP onto the LAN and doesn't check the real gateway (test runs)")
	helperCode := flag.String("test-helper-code-file", "", "DEV BUILD: mint one HOPS helper pairing code at start and write it to this file (the e2e pairs the dev helper with it)")
	helperBundle := flag.String("helper-bundle", "", "DEV BUILD: serve the HOPS helper downloads from this bundle directory (manifest.json + *.gz; the e2e's fake bundle) instead of the embedded one")
	heldScans := flag.String("test-held-scans", "", "DEV BUILD: scans whose id starts with this count as having a live worker, so they are never marked as stopped (the e2e's seeded running scans)")
	loopbackOnly := flag.Bool("status-loopback-only", false, "DEV BUILD: status checks and link scans look up no names but localhost (test runs: the Sample has public sites)")
	return func() {
		if *loopbackOnly {
			slog.Warn("DEV BUILD: status checks look up no names but localhost (--status-loopback-only)")
			status.OnlyLoopback()
		}
		if *heldScans != "" {
			slog.Warn("DEV BUILD: scans whose id starts with this count as running (--test-held-scans)", "prefix", *heldScans)
			discovery.HoldScans(*heldScans)
		}
		if *helperCode != "" {
			api.SetDevHelperCodeFile(*helperCode)
		}
		if *helperBundle != "" {
			slog.Warn("DEV BUILD serving the HOPS helper downloads from disk (--helper-bundle), NOT the bundle embedded in this binary", "path", *helperBundle)
			helperbundle.SetDevDir(*helperBundle)
		}
		if *noMulticast {
			slog.Warn("DEV BUILD: Discovery's mDNS/SSDP multicast and gateway check are off (--no-lan-multicast)")
			discovery.DisableLANMulticast()
		}
		if *frontendDir == "" {
			return
		}
		if _, err := os.Stat(filepath.Join(*frontendDir, "index.html")); os.IsNotExist(err) {
			slog.Warn("--frontend dir has no index.html, using embedded UI", "path", *frontendDir)
			return
		}
		slog.Warn("DEV BUILD serving UI from disk (--frontend), NOT the copy embedded in this binary", "path", *frontendDir)
		api.SetDevFrontendDir(*frontendDir)
	}
}
