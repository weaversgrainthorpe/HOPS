package api

import (
	"bytes"
	"encoding/json"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// fakeListen stands in for the network in the port check: busy ports answer
// with their error, every other port is free. It records what was tried.
func fakeListen(t *testing.T, busy map[int]error) *[]string {
	t.Helper()
	var tried []string
	old := tryListen
	tryListen = func(host string, port int) error {
		tried = append(tried, net.JoinHostPort(host, strconv.Itoa(port)))
		return busy[port]
	}
	t.Cleanup(func() { tryListen = old })
	return &tried
}

func settingsRuntime(t *testing.T, c *apiClient) ([]store.SettingRow, map[string]any) {
	t.Helper()
	w := c.rawReq("GET", "/api/settings", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Settings []store.SettingRow `json:"settings"`
		Runtime  map[string]any     `json:"runtime"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Settings, resp.Runtime
}

func putValue(c *apiClient, key, value string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"value": value})
	return c.rawReq("PUT", "/api/settings/"+key, body, "application/json")
}

// putList saves a list setting: every entry (none: an empty list).
func putList(c *apiClient, key string, entries ...string) *httptest.ResponseRecorder {
	if entries == nil {
		entries = []string{}
	}
	body, _ := json.Marshal(map[string][]string{"list": entries})
	return c.rawReq("PUT", "/api/settings/"+key, body, "application/json")
}

// Port: a port HOPS can't use is refused before it is saved, with the reason
// in plain words; a free one is saved; the port HOPS uses now needs no check.
func TestPortIsCheckedBeforeSaving(t *testing.T) {
	tried := fakeListen(t, map[int]error{3000: syscall.EADDRINUSE, 80: syscall.EACCES})
	router, _ := setupTestRouter(t)
	c := newClient(t, router)

	// In a fixed order (a slice, not a map): the "tried" check below lists them in order.
	for _, tc := range []struct{ port, want string }{
		{"3000", "port 3000 is already used by another program on this computer"},
		{"80", "HOPS isn't allowed to use port 80 on this computer"},
	} {
		port, want := tc.port, tc.want
		w := putValue(c, settings.KeyServerPort, port)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) || !strings.Contains(w.Body.String(), "Nothing was changed") {
			t.Errorf("PUT %s: %d %s, want 409 saying %q", port, w.Code, w.Body.String(), want)
		}
		// Task 7.30: what to do next, and never that a number like the one just refused "always works".
		const next = ". Choose another number from 1024 to 65535 that nothing else on this computer uses. Nothing was changed."
		if !strings.Contains(w.Body.String(), next) || strings.Contains(w.Body.String(), "always works") {
			t.Errorf("PUT %s: %s, want it to say %q", port, w.Body.String(), next)
		}
	}
	list, _ := settingsRuntime(t, c)
	if v := findSetting(t, list, settings.KeyServerPort).Value; v != "8080" {
		t.Fatalf("a refused port was saved: %s", v)
	}
	if w := putValue(c, settings.KeyServerPort, "9090"); w.Code != http.StatusOK {
		t.Fatalf("free port: %d %s", w.Code, w.Body.String())
	}
	// Tried on every network connection (Listen on's default).
	if got := strings.Join(*tried, " "); got != ":3000 :80 :9090" {
		t.Fatalf("tried %q", got)
	}
	*tried = nil
	if w := putValue(c, settings.KeyServerPort, "8080"); w.Code != http.StatusOK || len(*tried) != 0 {
		t.Fatalf("the port in use now: %d, tried %v", w.Code, *tried)
	}
}

// Task 8.35: HOPS was started with --host, and this computer no longer has that address (or can't find that name): no other
// number helps, so the answer says what is wrong and where --host is put right. A port that is taken still asks for another number.
func TestPortWithAHostThisComputerDoesntHave(t *testing.T) {
	const another = "Choose another number"
	fakeListen(t, map[int]error{
		9090: &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRNOTAVAIL)},
		9091: &net.OpError{Op: "listen", Err: &net.DNSError{Err: "no such host", Name: "hops.example.lan", IsNotFound: true}},
		3000: syscall.EADDRINUSE,
	})
	rt, router, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)
	rt.SetServing(Serving{Port: 8080, Listen: settings.ListenAll, HostOverride: "hops.example.lan"})
	for _, port := range []string{"9090", "9091"} {
		w := putValue(c, settings.KeyServerPort, port)
		if text := w.Body.String(); w.Code != http.StatusConflict || strings.Contains(text, another) ||
			!strings.Contains(text, "Can't use this port: HOPS was started with --host hops.example.lan, and this computer can't use that address, whatever the port. "+
				"The note under Listen on, on this page (Settings › Global settings), says how to change that. Nothing was changed.") {
			t.Errorf("PUT %s: %d %s", port, w.Code, text)
		}
	}
	if w := putValue(c, settings.KeyServerPort, "3000"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), another) {
		t.Errorf("a port that is taken: %d %s", w.Code, w.Body.String())
	}
}

// The real check, with a real port held by another listener.
func TestPortCheckFindsARealBusyPort(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	w := putValue(c, settings.KeyServerPort, strconv.Itoa(busy))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already used by another program") {
		t.Fatalf("busy port %d: %d %s", busy, w.Code, w.Body.String())
	}
}

// In a container on the host's own network (network_mode: host, which the guide suggests for Discovery) there is no
// port mapping: Port is changed here as on any computer (Task 5.B5; HOPS had no way at all to change it there).
func TestPortIsChangedHereInAContainerOnTheHostsNetwork(t *testing.T) {
	fakeListen(t, nil)
	wasIn, wasMapped := inContainer, portMapped
	inContainer, portMapped = func() bool { return true }, func() bool { return false }
	t.Cleanup(func() { inContainer, portMapped = wasIn, wasMapped })
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	if w := putValue(c, settings.KeyServerPort, "9090"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// In a container the port mapping decides: Port and Listen on are never saved.
func TestPortAndListenAreReadOnlyInAContainer(t *testing.T) {
	fakeListen(t, nil)
	old := portMapped
	portMapped = func() bool { return true }
	t.Cleanup(func() { portMapped = old })
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	for key, value := range map[string]string{settings.KeyServerPort: "9090", settings.KeyServerListen: settings.ListenLocal} {
		w := putValue(c, key, value)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "container's port mapping") {
			t.Errorf("%s in a container: %d %s", key, w.Code, w.Body.String())
		}
	}
}

// Listen on: "This computer only" is refused from another device (it would
// lock that device out after the restart), accepted from this computer, and
// refused while --host decides.
func TestListenOnLockOutCare(t *testing.T) {
	fakeListen(t, nil)
	rt, router, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)

	w := putValue(c, settings.KeyServerListen, settings.ListenLocal) // httptest's RemoteAddr is 192.0.2.1
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "from another device") {
		t.Fatalf("from another device: %d %s", w.Code, w.Body.String())
	}
	body, _ := json.Marshal(map[string]string{"value": settings.ListenLocal})
	req := authedRequest("PUT", "/api/settings/"+settings.KeyServerListen, strings.NewReader(string(body)), c.token, c.csrf)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("from this computer: %d %s", rec.Code, rec.Body.String())
	}
	if w := putValue(c, settings.KeyServerListen, settings.ListenAll); w.Code != http.StatusOK {
		t.Fatalf("back to every connection: %d %s", w.Code, w.Body.String())
	}

	rt.SetServing(Serving{Port: 8080, Listen: settings.ListenAll, HostOverride: "127.0.0.1"})
	w = putValue(c, settings.KeyServerListen, settings.ListenAll)
	// Task 8.62: the steps have one home, the note on the row, and the service that HOPS installs is never edited by hand.
	// The row is disabled while --host decides, so only a page opened before that start gets here: it is reloaded first.
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "HOPS was started with --host 127.0.0.1, which decides where it listens. "+
		"Reload the page: the note under Listen on (Settings › Global settings) then says how to choose here. Nothing was changed.") ||
		strings.Contains(w.Body.String(), "service file") {
		t.Fatalf("with --host: %d %s", w.Code, w.Body.String())
	}
	_, runtime := settingsRuntime(t, c)
	if runtime["hostOverride"] != "127.0.0.1" {
		t.Fatalf("runtime %v: the page must show that --host decides", runtime)
	}
}

// Task 9.59 (8): a browser on HOPS's own computer that came by one of that computer's network addresses isn't on another device.
// That address stops working all the same, for it and for a reverse proxy there that uses it, so the change is refused with the
// address to use. A reverse proxy on another computer is another device.
func TestThisComputerOnlyFromItsOwnNetworkAddress(t *testing.T) {
	fakeListen(t, nil)
	was := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = was })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(192, 168, 1, 10), Mask: net.CIDRMask(24, 32)}, &net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)}}, nil
	}
	rt, router, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	rt.SetServing(Serving{Port: 9090, Listen: settings.ListenAll})
	c := newClient(t, router)
	const own = "You opened HOPS by a network address of the computer it runs on, or through a reverse proxy there that uses one. With " +
		"\"This computer only\", that address stops working after the restart. On that computer, open http://127.0.0.1:9090 and choose it there. If you use " +
		"a reverse proxy, first change it to that address for HOPS. (A proxy running in a Docker container usually can't use it: keep Every network " +
		"connection for it.) Nothing was changed."
	for from, want := range map[string]string{
		"192.168.1.10:50000":   own,
		"[fe80::1%eth0]:50000": own,
		"192.168.1.11:50000":   "You're using HOPS from another device, ",
		"127.0.0.1:50000":      "",
		"[::1]:50000":          "",
	} {
		for _, header := range []string{"", "192.168.1.50"} { // a reverse proxy says who it asks for
			req := authedRequest("PUT", "/api/settings/"+settings.KeyServerListen, strings.NewReader(`{"value":"`+settings.ListenLocal+`"}`), c.token, c.csrf)
			req.RemoteAddr = from
			if header != "" {
				req.Header.Set("X-Forwarded-For", header)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			var body struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if ok := rec.Code == http.StatusOK; ok != (want == "") || !strings.HasPrefix(body.Error, want) {
				t.Errorf("from %s (for %q): %d %s\nwant %s", from, header, rec.Code, body.Error, want)
			}
		}
	}
}

// Saved against in use: the API says, per restart setting, what the running
// server uses and whether a saved value waits for a restart, so the page's
// banner survives a reload. Saving the value in use again clears it.
func TestSavedVersusInUse(t *testing.T) {
	fakeListen(t, nil)
	router, _ := setupTestRouter(t)
	c := newClient(t, router)

	pending := func() map[string]store.SettingRow {
		list, _ := settingsRuntime(t, c)
		out := map[string]store.SettingRow{}
		for _, s := range list {
			if s.PendingRestart {
				out[s.Key] = s
			}
			if s.RestartRequired != (s.InUse != nil) {
				t.Errorf("%s: restartRequired %v but inUse %v", s.Key, s.RestartRequired, s.InUse)
			}
		}
		return out
	}
	if p := pending(); len(p) != 0 {
		t.Fatalf("fresh start: pending %v", p)
	}
	putValue(c, settings.KeyServerPort, "9090")
	putValue(c, settings.KeyHTTPIdleTimeoutSeconds, "300")
	putValue(c, settings.KeyLogLevel, "debug") // applies at once: never pending
	p := pending()
	if len(p) != 2 || *p[settings.KeyServerPort].InUse != "8080" || p[settings.KeyServerPort].Value != "9090" {
		t.Fatalf("pending %+v", p)
	}
	if _, ok := p[settings.KeyHTTPIdleTimeoutSeconds]; !ok {
		t.Fatal("the idle timeout isn't pending")
	}
	putValue(c, settings.KeyServerPort, "8080")
	putList(c, settings.KeyProxyTrustedCIDRs, "192.0.2.0/24")
	if p := pending(); len(p) != 2 || *p[settings.KeyProxyTrustedCIDRs].InUse != "" {
		t.Fatalf("a proxy saved, none in use: pending %+v", p)
	}
	putList(c, settings.KeyProxyTrustedCIDRs)
	if p := pending(); len(p) != 1 {
		t.Fatalf("after saving the values in use again: %v", p)
	}
}

// A start that couldn't use the saved port: the settings page and every
// admin page say which port HOPS uses, and why (never only a log line).
func TestListenFallbackIsShown(t *testing.T) {
	rt, router, _ := setupTestRouterCore(t, "", nil, map[string]string{settings.KeyServerPort: "9000"}, t.TempDir())
	rt.SetServing(Serving{Port: 8080, Listen: settings.ListenAll, Fallback: &ListenFallback{
		WantedPort: 9000, WantedListen: settings.ListenAll, UsingPort: 8080, UsingListen: settings.ListenAll,
		Reason: "port 9000 is already used by another program on this computer",
	}})
	c := newClient(t, router)
	list, runtime := settingsRuntime(t, c)
	port := findSetting(t, list, settings.KeyServerPort)
	if *port.InUse != "8080" || !port.PendingRestart {
		t.Fatalf("port %+v: in use is what HOPS bound", port)
	}
	text, _ := runtime["fallbackText"].(string)
	for _, want := range []string{"couldn't use the saved port 9000", "already used by another program", "using port 8080", "Open HOPS at port 8080"} {
		if !strings.Contains(text, want) {
			t.Errorf("fallback text %q lacks %q", text, want)
		}
	}
	_, cfg := c.do("GET", "/api/config", nil)
	found := false
	for _, n := range noticesOf(t, cfg) {
		if n["id"] == noticeListenFallback && n["sticky"] == true && n["level"] == "warning" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no sticky fallback notice in %v", cfg["notices"])
	}
}

// Restart HOPS: answers first (with the boot id the page waits to change),
// then asks main.go to restart, the way a backup restore does.
func TestRestartEndpoint(t *testing.T) {
	old := restartDelay.Load()
	restartDelay.Store(int64(0))
	t.Cleanup(func() { restartDelay.Store(old) })
	rt, router, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)

	if w := c.rawReq("GET", "/api/restart", nil, ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", w.Code)
	}
	anon := httptest.NewRecorder()
	router.ServeHTTP(anon, httptest.NewRequest("POST", "/api/restart", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("not signed in: %d", anon.Code)
	}
	select {
	case <-rt.ShutdownRequested():
		t.Fatal("restarted without a signed-in request")
	default:
	}
	w := c.rawReq("POST", "/api/restart", nil, "")
	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	if w.Code != http.StatusOK || resp["restarting"] != true || resp["bootId"] != rt.bootID {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	select {
	case <-rt.ShutdownRequested():
	case <-time.After(2 * time.Second):
		t.Fatal("no restart was requested")
	}
	// The next start takes no start-up backup (no older automatic backup is pushed out).
	if !safemode.TakeRestartMark(rt.config.DataDir, time.Now()) {
		t.Fatal("the restart was not marked for the next start")
	}
}

// The restart probe: a picture only from a HOPS that started under another
// boot id than the one given, so "answers at the new address" is said only
// when a new start of HOPS answered (never another program on that port).
// Public and read-only; it shows nothing /api/health doesn't.
func TestRestartProbe(t *testing.T) {
	rt, router, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	get := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/restart-probe.png"+q, nil))
		return w
	}
	for _, q := range []string{"", "?not=", "?not=" + rt.bootID} {
		if w := get(q); w.Code != http.StatusNotFound || bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
			t.Errorf("%q: %d, want 404 (the same start, or no boot id given)", q, w.Code)
		}
	}
	w := get("?not=0123456789abcdef")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("another start's boot id: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the probe may be cached")
	}
	if _, err := png.Decode(bytes.NewReader(w.Body.Bytes())); err != nil {
		t.Fatalf("not a valid PNG: %v", err)
	}
	post := httptest.NewRecorder()
	router.ServeHTTP(post, httptest.NewRequest("POST", "/api/restart-probe.png?not=x", nil))
	if post.Code == http.StatusOK {
		t.Fatal("POST answered")
	}
}

// The fallback banner names what failed: the port, or the Listen on choice.
func TestListenFallbackTextNamesWhatFailed(t *testing.T) {
	port := listenFallbackText(&ListenFallback{WantedPort: 9000, WantedListen: settings.ListenAll, UsingPort: 8080, UsingListen: settings.ListenAll, Reason: "r"})
	if !strings.Contains(port, "choose a port that's free") {
		t.Fatal(port)
	}
	listen := listenFallbackText(&ListenFallback{WantedPort: 8080, WantedListen: settings.ListenLocal, UsingPort: 8080, UsingListen: settings.ListenAll, Reason: "r"})
	if strings.Contains(listen, "choose a port") || !strings.Contains(listen, "couldn't listen on this computer only") || !strings.Contains(listen, "Check Listen on") {
		t.Fatal(listen)
	}
	// Both say where and how to restart (the Restart HOPS button still works: the server answers).
	for _, text := range []string{port, listen} {
		if !strings.HasSuffix(text, "then restart HOPS (Settings › Global settings › Restart HOPS).") {
			t.Fatalf("no how-to-restart: %s", text)
		}
	}
}
