package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// netListen is net.Listen, taking the "HOPS is updating" page's listener over when it holds the address
// (listenTakingOver); a variable so tests can make an address unusable.
var netListen = listenTakingOver

// openListener binds the address saved in Settings › Global settings ›
// Server (Port and Listen on; --host, when given, decides the host). If HOPS
// can't use it (the port is taken, or not allowed), it goes back to the last
// address that worked, which the settings page and an admin notice then
// show, with why. The address is remembered (for safe mode and the next
// fallback) only once it is bound, so a port that couldn't be used is never
// remembered as one that worked.
func openListener(dataDir, hostOverride string, port int, listen string) (net.Listener, api.Serving, error) {
	addr := func(choice string, p int) string { return listenAddr(hostOverride, choice, p) }

	serving := api.Serving{Port: port, Listen: listen, HostOverride: hostOverride}
	ln, err := netListen("tcp", addr(listen, port))
	if err != nil && hostOverride != "" && api.AddressProblem(err) {
		return nil, serving, errors.New(hostProblem(hostOverride, err) + changeHost(runtime.GOOS, hostOverride, inContainer()))
	}
	if err != nil {
		lastPort, lastListen, ok := safemode.LastAddr(dataDir)
		if !ok {
			return nil, serving, fmt.Errorf("%s, and there is no other address that worked before to go back to. %s",
				api.ListenProblem(port, err), howToListen(err))
		}
		// Keep the Listen on choice you saved if it works on the last port that worked (so "This
		// computer only" is never undone by a port problem); only then the whole last address.
		var tried []string
		var lastErr error
		for _, choice := range []string{listen, lastListen} {
			a := addr(choice, lastPort)
			if a == addr(listen, port) || containsAddr(tried, a) {
				continue
			}
			tried = append(tried, a)
			ln2, err2 := netListen("tcp", a)
			if err2 != nil {
				lastErr = err2
				continue
			}
			ln = ln2
			serving.Fallback = &api.ListenFallback{
				WantedPort: port, WantedListen: listen, UsingPort: lastPort, UsingListen: choice,
				Reason: api.ListenProblem(port, err),
			}
			serving.Port, serving.Listen = lastPort, choice
			slog.Error("could not listen on the saved address; using the last port that worked (Settings › Global settings › Server says so)",
				"wanted_port", port, "using_port", lastPort, "using_listen", choice, "reason", serving.Fallback.Reason)
			break
		}
		if ln == nil {
			if lastErr == nil {
				return nil, serving, fmt.Errorf("%s, and there is no other address that worked before to go back to. %s",
					api.ListenProblem(port, err), howToListen(err))
			}
			return nil, serving, fmt.Errorf("%s, and the last port that worked (%d) can't be used either: %s. %s",
				api.ListenProblem(port, err), lastPort, api.ListenProblem(lastPort, lastErr), howToListen(err, lastErr))
		}
	}
	addrNotNoted = ""
	if err := safemode.RememberAddr(dataDir, serving.Port, serving.Listen); err != nil {
		// Said to the admin once HOPS is up (addressNoteNotices), never only logged (f1 ruling 2).
		slog.Warn("could not remember the address for the recovery page and the next start", "error", err)
		addrNotNoted = err.Error()
	}
	return ln, serving, nil
}

// hostProblem says that HOPS can't listen on host, its --host, for err: an address this computer doesn't have, or a name it
// can't find. In Docker that is HOPS's container, which has other addresses than the computer. It is a whole sentence, with a space
// after it.
func hostProblem(host string, err error) string {
	where, now := "this computer", " now"
	if inContainer() {
		where, now = "HOPS's container", ""
	}
	why := "which isn't an address of " + where + now
	var name *net.DNSError
	if errors.As(err, &name) {
		why = "a name that " + where + " can't find an address for"
	}
	return textf("HOPS was started with --host %s, %s. ", host, why)
}

// changeHost is how to change or take out --host host where it is written: the command of somebody who starts HOPS themselves, and
// the service of the system goos. The service that the install command makes on Windows and a Mac is changed by that command, never
// by hand, as Settings › Global settings says it (chooseAgain in its page). In Docker (container) it is in docker-compose.yml.
func changeHost(goos, host string, container bool) string {
	if container {
		return textf("In docker-compose.yml, take --host %s out of HOPS's command, then type docker compose up -d.", host)
	}
	service := "For a service on Linux, in a terminal: type sudo systemctl edit --full hops. In the line that starts with ExecStart, change or delete " +
		"--host <host>. Save and close the file, then type sudo systemctl restart hops."
	const install = ", and type the install command with --host and the new address at its end, or 0.0.0.0 for every network connection. That command is at " +
		"\"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#%s\". It also upgrades HOPS if there is a newer version."
	switch goos {
	case "windows":
		service = "For the Windows service HOPS server: " + howByHand(goos).terminal + fmt.Sprintf(install, "options-on-windows")
	case "darwin":
		service = "For the Mac service " + macService + ": " + howByHand(goos).terminal + fmt.Sprintf(install, "options-on-a-mac")
	}
	return strings.ReplaceAll("Use one of this computer's addresses instead. Or take --host <host> out: Listen on in HOPS's Settings then decides where HOPS answers. "+
		"If you start HOPS yourself, change the command that starts it, "+plainerr.ThenStartAgain+". "+service, "<host>", hopsfind.Shown(host))
}

// howToListen is what to do after HOPS couldn't listen, for errs. HOPS's port is a setting inside HOPS, which can't open, so for a
// port that another program has it is that program's that is changed (DEPLOY-DETAILS.md › HOPS won't start).
func howToListen(errs ...error) string {
	for _, err := range errs {
		if api.ListenProblem(0, err) == api.ListenProblem(0, syscall.EADDRINUSE) { // it knows Windows's own number for it too
			return "Stop the other program, or give that program another port. Then start HOPS."
		}
	}
	return "Put that right, " + plainerr.ThenStartAgain + "."
}

// addrNotNoted is why this start couldn't note the address HOPS answers on (openListener), or "".
var addrNotNoted string

// addressNoteNotices is this start's notice that the address HOPS answers on couldn't be noted, for the admin once
// HOPS is up, or none.
func addressNoteNotices() []store.NewNotice {
	if addrNotNoted == "" {
		return nil
	}
	return []store.NewNotice{{Kind: store.AddressNotNotedKind, Detail: addrNotNoted}}
}

// servingRouter is what openServing tells: HOPS's router (api.Router).
type servingRouter interface {
	SetServing(api.Serving)
	RaiseStartNotices([]store.NewNotice)
}

// openServing opens HOPS's listener (openListener) and tells the router where HOPS answers, then raises the
// start-page notice, which needs that address, and the notice of an address that couldn't be noted, beside start-up's
// others (startPageNotices, addressNoteNotices). Start-up's own notices
// are handed to the router before this (main.go, SetUpgradeOutcome straight after NewRouter), so a listener that
// can't open, which ends the start, never loses them (review 3.6c list r3, P1). Nothing is served before it returns.
func openServing(r servingRouter, dataDir, hostOverride string, port int, listen string) (net.Listener, error) {
	ln, serving, err := openListener(dataDir, hostOverride, port, listen)
	if err != nil {
		return nil, err
	}
	r.SetServing(serving)
	r.RaiseStartNotices(append(startPageNotices(hostOverride, serving), addressNoteNotices()...))
	return ln, nil
}

// listenAddr is the address for a port and Listen on choice, --host (hostOverride) deciding the host when given:
// HOPS's own server (openListener) and the pages it serves before it can serve itself (startListenAddr) alike.
func listenAddr(hostOverride, listen string, port int) string {
	host := hostOverride
	if host == "" {
		host = settings.ListenHost(listen)
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func containsAddr(list []string, a string) bool {
	for _, x := range list {
		if x == a {
			return true
		}
	}
	return false
}
