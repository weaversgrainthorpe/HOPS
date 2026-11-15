package main

import (
	"fmt"
	"log/slog"
	"net"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// netListen is net.Listen; a variable so tests can make an address unusable.
var netListen = net.Listen

// openListener binds the address saved in Settings › Global settings ›
// Server (Port and Listen on; --host, when given, decides the host). If HOPS
// can't use it (the port is taken, or not allowed), it goes back to the last
// address that worked, which the settings page and an admin notice then
// show, with why. The address is remembered (for safe mode and the next
// fallback) only once it is bound, so a port that couldn't be used is never
// remembered as one that worked.
func openListener(dataDir, hostOverride string, port int, listen string) (net.Listener, api.Serving, error) {
	hostFor := func(choice string) string {
		if hostOverride != "" {
			return hostOverride
		}
		return settings.ListenHost(choice)
	}
	addr := func(choice string, p int) string { return net.JoinHostPort(hostFor(choice), strconv.Itoa(p)) }

	serving := api.Serving{Port: port, Listen: listen, HostOverride: hostOverride}
	ln, err := netListen("tcp", addr(listen, port))
	if err != nil {
		lastPort, lastListen, ok := safemode.LastAddr(dataDir)
		if !ok || addr(lastListen, lastPort) == addr(listen, port) {
			return nil, serving, fmt.Errorf("%s, and there is no other address that worked before to go back to", api.ListenProblem(port, err))
		}
		ln2, err2 := netListen("tcp", addr(lastListen, lastPort))
		if err2 != nil {
			return nil, serving, fmt.Errorf("%s, and the last address that worked (port %d) can't be used either: %s",
				api.ListenProblem(port, err), lastPort, api.ListenProblem(lastPort, err2))
		}
		ln = ln2
		serving.Fallback = &api.ListenFallback{
			WantedPort: port, WantedListen: listen, UsingPort: lastPort, UsingListen: lastListen,
			Reason: api.ListenProblem(port, err),
		}
		serving.Port, serving.Listen = lastPort, lastListen
		slog.Error("could not listen on the saved address; using the last one that worked (Settings › Global settings › Server says so)",
			"wanted_port", port, "using_port", lastPort, "reason", serving.Fallback.Reason)
	}
	if err := safemode.RememberAddr(dataDir, serving.Port, serving.Listen); err != nil {
		slog.Warn("could not remember the address for the recovery page and the next start", "error", err)
	}
	return ln, serving, nil
}
