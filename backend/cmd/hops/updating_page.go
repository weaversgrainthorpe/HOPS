package main

import (
	"log/slog"
	"net"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The "HOPS is updating" page in the start sequence (owner, 2026-12-05: "Yes, show an 'updating' page"). Before a
// start-up step that can take noticeable time (slowStepAhead: an upgrade, or applying a restore staged on
// Settings › Backups), HOPS serves the page on the address it last listened on, as the "can't start safely" page
// does. When the step is done, the next server takes the page's listener over (listenTakingOver): HOPS itself
// (openListener), or the "can't start safely" page when the step failed (serveSafeMode). A start that stops
// (os.Exit) ends the page with the process: it never stays up over a failure.

// updatingPage is the page while it is shown (nil: none). Only the start sequence uses it, on one goroutine.
var updatingPage *safemode.Updating

// startPageAddr is where the pages HOPS serves before it can serve itself listen: the last port HOPS listened on
// (else 8080) with its "Listen on" choice, --host deciding the host when given.
func startPageAddr(cfg *config.Config) string {
	host := cfg.BindHost
	if _, listen, ok := safemode.LastAddr(cfg.DataDir); ok && host == "" {
		host = settings.ListenHost(listen)
	}
	return net.JoinHostPort(host, strconv.Itoa(safemode.Port(cfg.DataDir)))
}

// showUpdatingPage shows the updating page while step (its words for the log) runs. An address it can't have is
// logged, and the start goes on as it would without the page (browsers can't connect until HOPS serves).
func showUpdatingPage(cfg *config.Config, step string) {
	addr := startPageAddr(cfg)
	u, err := safemode.StartUpdating(addr, step)
	if err != nil {
		slog.Warn("couldn't show the 'HOPS is updating' page; HOPS goes on, and browsers can't connect until it is ready",
			"component", "safemode", "addr", addr, "step", step, "error", err)
		return
	}
	updatingPage = u
}

// stopUpdatingPage stops the page and frees its address (nothing when none is shown).
func stopUpdatingPage() {
	updatingPage.Stop()
	updatingPage = nil
}

// listenTakingOver is net.Listen, except that the address the updating page holds is taken over from it, still
// open, with no moment a browser can't connect. Any other address first stops the page (it may share the port).
func listenTakingOver(network, addr string) (net.Listener, error) {
	if updatingPage.Holds(addr) {
		ln := updatingPage.Handover()
		updatingPage = nil
		slog.Info("the 'HOPS is updating' page is done and hands its address on", "component", "safemode", "addr", addr)
		return ln, nil
	}
	stopUpdatingPage()
	return net.Listen(network, addr)
}
