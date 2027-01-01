package api

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// What the running server actually uses, against what is saved. Settings
// marked "Applies after restart" are read once, at start: the admin page
// shows, from the server (so it survives a reload), which saved values are
// not in use yet, and the Restart HOPS button applies them.

// Serving is what main.go actually bound at start.
type Serving struct {
	// Port and Listen ("all" / "local") are what HOPS listens on now.
	Port   int
	Listen string
	// HostOverride is the --host flag when HOPS was started with one: it
	// decides where HOPS listens, whatever "Listen on" says.
	HostOverride string
	// Fallback is set when the saved port (or Listen on) couldn't be used
	// at start and HOPS went back to the last address that worked.
	Fallback *ListenFallback
}

// ListenFallback says which address HOPS wanted, which it uses, and why (the Settings page's wire has it).
type ListenFallback = store.ListenFallback

// noticeListenFallback is the sticky notice shown while HOPS runs on the
// last address that worked instead of the saved one.
const noticeListenFallback = "listen-fallback"

// snapshotInUse records, at start, the value of every setting that applies
// only after a restart: what the running server uses.
func (r *Router) snapshotInUse() {
	r.servingMu.Lock()
	defer r.servingMu.Unlock()
	r.inUse = map[string]string{}
	for _, v := range r.settings.Snapshot().All() {
		if v.RestartRequired {
			r.inUse[v.Key] = v.Value
		}
	}
	r.serving = Serving{Port: r.settings.Int(settings.KeyServerPort), Listen: r.settings.Text(settings.KeyServerListen)}
}

// SetServing records the address HOPS actually listens on (main.go, once
// bound): after a fallback that is not what is saved.
func (r *Router) SetServing(s Serving) {
	r.servingMu.Lock()
	defer r.servingMu.Unlock()
	r.serving = s
	r.inUse[settings.KeyServerPort] = strconv.Itoa(s.Port)
	r.inUse[settings.KeyServerListen] = s.Listen
}

func (r *Router) servingNow() Serving {
	r.servingMu.RLock()
	defer r.servingMu.RUnlock()
	return r.serving
}

// inUseValue is the value of a restart setting the running server uses,
// and whether it has one (only restart settings do).
func (r *Router) inUseValue(key string) (string, bool) {
	r.servingMu.RLock()
	defer r.servingMu.RUnlock()
	v, ok := r.inUse[key]
	return v, ok
}

// listenFallbackNotice is the sticky notice for a start that couldn't use
// the saved address, or false when HOPS uses what is saved.
func (r *Router) listenFallbackNotice() (notice, bool) {
	fb := r.servingNow().Fallback
	if fb == nil {
		return notice{}, false
	}
	return notice{
		ID:     noticeListenFallback,
		Level:  "warning",
		Sticky: true,
		Text:   listenFallbackText(fb),
		Link:   &noticeLink{Href: "/settings/global#server", Label: "Settings › Global settings › Server"},
	}, true
}

// restartHow is "restart HOPS" with where and how, for every message the
// server writes while it still answers (the page's Restart HOPS button works).
const restartHow = "restart HOPS (Settings › Global settings › Restart HOPS)"

// listenFallbackText says which address HOPS uses and why.
func listenFallbackText(fb *ListenFallback) string {
	using := fmt.Sprintf("port %d", fb.UsingPort)
	if fb.UsingListen != fb.WantedListen {
		using += " (" + listenWords(fb.UsingListen) + ")"
	}
	wanted := fmt.Sprintf("port %d", fb.WantedPort)
	if fb.WantedListen != fb.UsingListen {
		wanted += " (" + listenWords(fb.WantedListen) + ")"
	}
	if fb.WantedPort == fb.UsingPort {
		// The port was fine: it was the Listen on choice that couldn't be used.
		return fmt.Sprintf("HOPS couldn't listen on %s when it started (%s), so it is using %s, the last choice that worked. "+
			"Check Listen on in Settings › Global settings › Server, then "+restartHow+".",
			listenWords(fb.WantedListen), fb.Reason, listenWords(fb.UsingListen))
	}
	return fmt.Sprintf("HOPS couldn't use the saved %s when it started (%s), so it is using %s, the last one that worked. "+
		"Open HOPS at port %d, choose a port that's free in Settings › Global settings › Server, then "+restartHow+".",
		wanted, fb.Reason, using, fb.UsingPort)
}

// restartProbePNG is a 1×1 transparent PNG, encoded once.
var restartProbePNG = func() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		panic(fmt.Sprintf("encode the restart probe picture: %v", err)) // a 1×1 picture always encodes
	}
	return b.Bytes()
}()

// handleRestartProbe serves GET /api/restart-probe.png?not=<boot id> (public):
// a 1×1 picture only when this HOPS started under another boot id than
// `not`, else 404. After a Restart HOPS that moves the port, the settings
// page loads it from the new address (its content security policy lets it
// show pictures from HOPS's own computer on another port, but read only its
// own address), so "HOPS now
// answers there" is said only when a new start of HOPS itself answered, never
// another program on that port. It reveals nothing /api/health doesn't.
func (r *Router) handleRestartProbe(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	not := req.URL.Query().Get("not")
	if not == "" || not == r.bootID {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(restartProbePNG) // #nosec G104 -- response write: a client that hung up cannot be told
}

// listenWords names a "Listen on" choice as the settings page does.
func listenWords(choice string) string {
	if choice == settings.ListenLocal {
		return "this computer only"
	}
	return "every network connection"
}

// ListenProblem turns a failed bind into plain words: why HOPS can't use
// port on this computer.
func ListenProblem(port int, err error) string {
	winInUse, winDenied, winNoAddr := platformListenErrors(err)
	switch {
	case errors.Is(err, syscall.EADDRINUSE), winInUse:
		return fmt.Sprintf("port %d is already used by another program on this computer", port)
	case winDenied:
		// Windows: a port another program holds exclusively, or one Windows reserves (Hyper-V, WSL).
		return fmt.Sprintf("Windows doesn't let HOPS use port %d (another program holds it, or Windows reserves it: in PowerShell, netsh interface ipv4 show excludedportrange protocol=tcp lists the reserved ones)", port)
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return fmt.Sprintf("HOPS isn't allowed to use port %d on this computer (numbers below 1024 need special permission)", port)
	case errors.Is(err, syscall.EADDRNOTAVAIL), winNoAddr:
		return fmt.Sprintf("this computer has no such address to listen on for port %d", port)
	}
	return fmt.Sprintf("HOPS can't use port %d: %v", port, err)
}

// AddressProblem reports whether a failed bind is about the address (this computer doesn't have it, or can't find that
// name), so that no other port helps.
func AddressProblem(err error) bool {
	_, _, winNoAddr := platformListenErrors(err)
	var name *net.DNSError
	return winNoAddr || errors.Is(err, syscall.EADDRNOTAVAIL) || errors.As(err, &name)
}

// tryListen checks that HOPS could listen on host:port now, by opening and
// closing it. A variable so tests can stand in for the network.
var tryListen = func(host string, port int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return ln.Close()
}

// checkServerSetting refuses a Port or Listen on change that would lock you
// out after the restart, with the reason in plain words: in a container
// with a port mapping (it decides), while --host decides, a port HOPS can't use,
// or "This computer only" chosen where HOPS couldn't be reached after it: from another device, or by this computer's network
// address. "" means it's fine.
func (r *Router) checkServerSetting(req *http.Request, key, value string) string {
	if key != settings.KeyServerPort && key != settings.KeyServerListen {
		return ""
	}
	if portMapped() {
		return "HOPS runs in a container, so its port and where it listens are set by the container's port mapping " +
			"(for example \"3000:8080\" in docker-compose.yml), not here. Nothing was changed."
	}
	serving := r.servingNow()
	switch key {
	case settings.KeyServerListen:
		if serving.HostOverride != "" {
			return fmt.Sprintf("HOPS was started with --host %s, which decides where it listens. Reload the page: the note under "+
				"Listen on (Settings › Global settings) then says how to choose here. Nothing was changed.", serving.HostOverride)
		}
		if value == settings.ListenLocal {
			from, err := netip.ParseAddr(remoteAddrIP(req.RemoteAddr))
			from = from.Unmap().WithZone("")
			if err == nil && !from.IsLoopback() && isOwnAddress(from) {
				return fmt.Sprintf("You opened HOPS by a network address of the computer it runs on, or through a reverse proxy there that uses one. With "+
					"\"This computer only\", that address stops working after the restart. On that computer, open http://127.0.0.1:%d and choose it there. If you "+
					"use a reverse proxy, first change it to that address for HOPS. (A proxy running in a Docker container usually can't use it: keep Every "+
					"network connection for it.) Nothing was changed.", serving.Port)
			}
			if err != nil || !from.IsLoopback() {
				return "You're using HOPS from another device, which couldn't reach HOPS after the restart with \"This computer only\". " +
					"Set up the reverse proxy on this computer first, open HOPS through it, then choose this. (A proxy running in a " +
					"Docker container usually can't reach HOPS this way: keep Every network connection for it.) Nothing was changed."
			}
		}
		return ""
	case settings.KeyServerPort:
		port, err := strconv.Atoi(value)
		if err != nil {
			return "" // the settings service refuses it, with its own reason
		}
		if port == serving.Port {
			return "" // HOPS is using it right now
		}
		host := settings.ListenHost(r.settings.Text(settings.KeyServerListen))
		if serving.HostOverride != "" {
			host = serving.HostOverride
		}
		if err := tryListen(host, port); err != nil {
			slog.Info("refused a port HOPS can't use", "component", "settings", "port", port, "error", err)
			if serving.HostOverride != "" && AddressProblem(err) {
				return fmt.Sprintf("Can't use this port: HOPS was started with --host %s, and this computer can't use that address, whatever the port. "+
					"The note under Listen on, on this page (Settings › Global settings), says how to change that. Nothing was changed.", serving.HostOverride)
			}
			return "Can't use this port: " + ListenProblem(port, err) + ". Choose another number from 1024 to 65535 that nothing else on this computer uses. Nothing was changed."
		}
	}
	return ""
}

// isOwnAddress reports whether a is one of this computer's own network addresses.
func isOwnAddress(a netip.Addr) bool {
	all, err := interfaceAddrs()
	if err != nil {
		slog.Warn("couldn't list this computer's own addresses, so a browser on it is taken as another device", "component", "settings", "error", err)
		return false
	}
	for _, one := range all {
		if n, ok := one.(*net.IPNet); ok && n.IP.Equal(a.AsSlice()) {
			return true
		}
	}
	return false
}

// restoreWaits: a restore is staged, to be applied at the next start.
func (r *Router) restoreWaits() bool {
	return r.backups.PendingRestore()
}

// restartDelay is how long after answering a Restart HOPS request the server
// starts shutting down, so the answer reaches the browser first. Atomic: tests
// change it while an earlier restart's wait may still be reading it.
var restartDelay atomic.Int64 // a time.Duration

func init() { restartDelay.Store(int64(time.Second)) }

// handleRestart serves POST /api/restart (admin): HOPS answers, then
// restarts the same way a backup restore does (it starts itself again in
// place; under a service manager that can't be done, it exits and the
// service manager starts it). The page then waits for /api/health to show a
// new bootId.
func (r *Router) handleRestart(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A waiting restore is applied by this restart and replaces every dashboard: refused, like Restore
	// itself, while any dashboard is being edited. The restore waiting is the tables' (hops.db.restore-pending).
	if r.restoreWaits() {
		if le := r.anyEditLeaseRefusal("Not restarted, so the waiting restore wasn't applied: ", leaseTokenOf(req)); le != nil {
			writeAPIError(w, le)
			return
		}
	}
	slog.Info("restart requested from Settings › Global settings", "component", "settings")
	// The next start takes no start-up backup: a restart changes no data, and a backup per click
	// would push older automatic backups out. A mark that can't be written only means one more backup.
	if err := safemode.MarkRestart(r.config.DataDir, time.Now()); err != nil {
		slog.Warn("could not mark the restart; the next start takes its usual start-up backup", "component", "settings", "error", err)
	}
	writeJSON(w, map[string]interface{}{
		"restarting": true,
		"bootId":     r.bootID,
		"message":    "HOPS is restarting. It should be back in a few seconds.",
	})
	go func() {
		time.Sleep(time.Duration(restartDelay.Load()))
		r.RequestShutdown()
	}()
}
