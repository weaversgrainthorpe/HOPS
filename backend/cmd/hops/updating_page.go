package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The "HOPS is updating" page in the start sequence (owner, 2026-12-05: "Yes, show an 'updating' page"). Before a
// start-up step that can take noticeable time (slowStepAhead: an upgrade, or applying a restore staged on
// Settings › Backups), HOPS serves the page where it will listen itself (startListenAddr: the address saved in the data, or the last
// one it used when the data can't be read), as the "can't start safely" page does. When the step is done, the next server takes the page's listener over (listenTakingOver): HOPS itself
// (openListener), or the "can't start safely" page when the step failed (serveSafeMode). A start that stops
// (os.Exit) ends the page with the process: it never stays up over a failure.

// updatingPage is the page while it is shown (nil: none). Only the start sequence uses it, on one goroutine.
var updatingPage *safemode.Updating

// startPageAddr is where the pages HOPS serves before it can serve itself listen (the "HOPS is updating" page and
// the "can't start safely" page): where HOPS itself will (startListenAddr). When that can't be read from the data,
// the log says why and what the pages use instead, and so does why (empty when it could be read).
func startPageAddr(cfg *config.Config) (addr string, where store.StartPageWhere, why string) {
	addr, where, why = startListenAddr(cfg)
	if why != "" {
		slog.Warn("couldn't read where HOPS will listen from its data, so the page HOPS shows while it starts uses "+addr,
			"component", "safemode", "addr", addr, "why", why)
	}
	return addr, where, why
}

// startListenAddr is where HOPS will listen on this start: the port and Listen on saved in the data it starts on
// (store.SavedListen, by the rule HOPS's own server reads them with; the staged file's when a restore is staged, as
// HOPS then starts on it: it holds where HOPS listened when Restore was clicked, StageRestore; never one an earlier
// start undid, restoreswap.StateUndone), --host deciding the host when given (listenAddr, as openListener). Read
// through a private copy, changing nothing in the data folder. When the data can't be read, the last address HOPS
// listened on, else HOPS's default port, and why (never silent; owner's controller, 2026-12-06).
func startListenAddr(cfg *config.Config) (addr string, where store.StartPageWhere, why string) {
	data := store.LiveDBPath(cfg.DataDir)
	if pending := restoreswap.PendingRestorePath(data); exists(pending) && !restoreswap.JournalSays(data, restoreswap.StateUndone) {
		data = pending
	}
	var port int
	var listen string
	err := errors.New("there is no database yet")
	if exists(data) {
		err = safemode.WithPrivateCopy(data, func(db *sql.DB) error {
			var e error
			port, listen, e = store.SavedListen(context.Background(), db)
			return e
		})
	}
	at := func(l string, p int) (string, store.StartPageWhere) {
		return listenAddr(cfg.BindHost, l, p), startWhere(cfg.BindHost, l, p)
	}
	if err == nil {
		addr, where = at(listen, port)
		return addr, where, ""
	}
	if p, l, ok := safemode.LastAddr(cfg.DataDir); ok {
		addr, where = at(l, p)
		return addr, where, err.Error() + "; using the last address HOPS listened on"
	}
	addr, where = at(settings.ListenAll, safemode.DefaultPort)
	return addr, where, err.Error() + "; and HOPS hasn't listened here before, so using its default port"
}

// pageFellBack is what the admin is told about this start's "HOPS is updating" page when it couldn't read the saved
// port (nil: it read it, or no page was shown): where it answered, and why; made into a notice once HOPS listens
// (startPageNotices).
var pageFellBack *fellBack

type fellBack struct {
	where store.StartPageWhere
	why   string
}

// startWhere is where a page or HOPS answers, as the start-page notice compares them: the port, and the Listen on
// choice, or store.StartPageHostGiven when --host decides the host for both (listenAddr; review 3.6c list r3, P7).
func startWhere(hostOverride, listen string, port int) store.StartPageWhere {
	if hostOverride != "" {
		listen = store.StartPageHostGiven
	} else if listen != settings.ListenLocal {
		listen = settings.ListenAll // as listenAddr reads any other choice
	}
	return store.StartPageWhere{Port: port, Listen: listen}
}

// startPageNotices are this start's notices about its "HOPS is updating" page, for the admin once HOPS is up and
// answering where serving says (controller, 2026-12-06, review 3.6c list fixes Q1: never only a log line; review 3.6c
// list r2, N1, and r3, P7: with both addresses, so the words say whether the page answered where HOPS does).
func startPageNotices(hostOverride string, serving api.Serving) []store.NewNotice {
	if pageFellBack == nil {
		return nil
	}
	hops := startWhere(hostOverride, serving.Listen, serving.Port)
	return []store.NewNotice{{Kind: store.StartPagePortKind, Subject: store.StartPagePortSubject(pageFellBack.where, hops),
		Detail: pageFellBack.why}}
}

// showUpdatingPage shows the updating page while step (its words for the log) runs. An address it can't have is
// logged, and the start goes on as it would without the page (browsers can't connect until HOPS serves). When the
// page couldn't read the saved port, the admin is told once HOPS is up (startPageNotices).
func showUpdatingPage(cfg *config.Config, step string) {
	pageFellBack = nil
	addr, where, why := startPageAddr(cfg)
	u, err := safemode.StartUpdating(addr, step)
	if err != nil {
		slog.Warn("couldn't show the 'HOPS is updating' page; HOPS goes on, and browsers can't connect until it is ready",
			"component", "safemode", "addr", addr, "step", step, "error", err)
		return
	}
	updatingPage = u
	serviceListens()
	if why != "" {
		pageFellBack = &fellBack{where: where, why: why + " (the page listened on " + addr + ")"}
	}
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
