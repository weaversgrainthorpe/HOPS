package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// serving is a server on a free port of this computer that answers /api/health with answer.
func serving(t *testing.T, answer http.HandlerFunc) (port int) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", answer)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func TestHealth_Answers(t *testing.T) {
	for _, c := range []struct {
		code int
		body string
		want Health
	}{
		{200, `{"status":"ok","version":"3.2.0","uptime":1.5,"bootId":"x","database":{"connected":true}}`, Health{Status: "ok", Version: "3.2.0"}},
		{503, `{"status":"updating","seconds":75}`, Health{Status: "updating", Seconds: 75}},
		{503, `{"status":"unavailable"}`, Health{Status: "unavailable"}},
		{200, `{"status":"busy","version":"3.2.0"}`, Health{Status: "busy", Version: "3.2.0"}},
		{200, `<html>a router's page</html>`, Health{}},
		{200, `{"status":7}`, Health{}},
		{200, ``, Health{}},
		{200, `{"status":"healthy","version":"9"}`, Health{}}, // another program's word, not one of HOPS's
	} {
		port := serving(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.code)
			_, _ = io.WriteString(w, c.body)
		})
		got, err := askHealth("", port)
		c.want.Body = c.body
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v", c.body, got, err, c.want)
		}
	}
}

func TestHealth_LongAnswer(t *testing.T) {
	port := serving(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok","version":"3.2.0","x":"`+strings.Repeat("x", 200_000)+`"}`)
	})
	got, err := askHealth("", port)
	if err != nil || len(got.Body) != 64<<10 || got.Status != "" {
		t.Errorf("status %q, %d bytes, %v", got.Status, len(got.Body), err)
	}
}

func TestHealth_NoRedirect(t *testing.T) {
	followed := false
	other := serving(t, func(w http.ResponseWriter, r *http.Request) {
		followed = true
		_, _ = io.WriteString(w, `{"status":"ok","version":"3.2.0"}`)
	})
	port := serving(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%d/api/health", other), http.StatusFound)
	})
	if got, err := askHealth("", port); err != nil || got.Status != "" || followed {
		t.Errorf("got %+v, %v, followed %v", got, err, followed)
	}
}

func TestHealth_NothingThere(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	must(t, l.Close())
	_, err = askHealth("", port)
	names(t, err, "connection refused", fmt.Sprintf("http://127.0.0.1:%d", port))
	var op *net.OpError
	if !errors.As(err, &op) {
		t.Errorf("%v doesn't keep its cause", err)
	}
}

// Something takes the call and says nothing, as a program that hangs does.
func TestHealth_NoAnswerInTime(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	client := healthClient()
	client.Timeout = 50 * time.Millisecond
	_, err = askWith(client, "", l.Addr().(*net.TCPAddr).Port)
	names(t, err, "took more than")
}

// A proxy would answer from another place, or say that HOPS isn't there.
func TestHealth_NoProxy(t *testing.T) {
	t.Setenv("http_proxy", "http://192.0.2.99:3128")
	t.Setenv("HTTP_PROXY", "http://192.0.2.99:3128")
	client := healthClient()
	var dialled []string
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil { // Go reads those settings only once, so the call below may not show it
		t.Error("it asks for a proxy")
	}
	transport.DialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialled = append(dialled, addr)
		return nil, errors.New("no network in a test")
	}
	if client.Timeout != 5*time.Second {
		t.Errorf("it waits %v for an answer", client.Timeout)
	}
	if _, err := client.Get("http://192.0.2.10:8080/api/health"); err == nil {
		t.Error("it answered")
	}
	if !slices.Equal(dialled, []string{"192.0.2.10:8080"}) {
		t.Errorf("it called %q", dialled)
	}
}

// HOPS answers only to names it knows (421 to any other), and a name after --host may not be one of those yet.
func TestHealth_StartedWithAName(t *testing.T) {
	names := api.NewHostCheck(func() []string { return nil }, "")
	srv := httptest.NewServer(names.Front(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok","version":"3.2.0"}`)
	})))
	defer srv.Close()
	client := healthClient()
	var dialled string
	client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialled = addr // the name, which this test's computer doesn't know
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	got, err := askWith(client, "nas.example.lan", 8080)
	if err != nil || got.Status != "ok" || got.Version != "3.2.0" || dialled != "nas.example.lan:8080" {
		t.Errorf("at %s: %+v, %v", dialled, got, err)
	}
}

func TestHealthAddress(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"", 8080, "http://127.0.0.1:8080"},
		{"0.0.0.0", 8080, "http://127.0.0.1:8080"},
		{"::", 80, "http://127.0.0.1:80"},
		{"[::]", 80, "http://127.0.0.1:80"},
		{"192.0.2.10", 80, "http://192.0.2.10:80"},
		{"2001:db8::7", 8080, "http://[2001:db8::7]:8080"},
		{"[2001:db8::7]", 8080, "http://[2001:db8::7]:8080"},
		{"fe80::1%eth0", 8080, "http://[fe80::1%25eth0]:8080"},
		{"nas.example.lan", 8080, "http://nas.example.lan:8080"},
	} {
		if got := healthAddress(c.host, c.port); got != c.want {
			t.Errorf("%q, %d: %s, want %s", c.host, c.port, got, c.want)
		}
	}
}

// waiting is a new HOPS that was started at the fake's present time, and what WaitNew said meanwhile.
type waiting struct {
	*fakeSys
	data  string
	start time.Time
	said  []string
}

func newWaiting(t *testing.T) *waiting {
	t.Helper()
	f := newFakeSys(t)
	f.service(ourService).Running = true
	w := &waiting{fakeSys: f, data: f.layout.Data(), start: f.clock}
	must(t, os.Mkdir(w.data, 0o750))
	return w
}

func (w *waiting) port(t *testing.T, text string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(w.data, safemode.LastPortFile), []byte(text), 0o600))
}

func (w *waiting) wait(host, version string, saved ...int) error {
	return WaitNew(context.Background(), w, w.data, host, saved, version, func(s string) { w.said = append(w.said, s) })
}

func (w *waiting) gone() time.Duration { return w.clock.Sub(w.start) }

// asked is each address the health was asked at.
func (w *waiting) asked() (all []string) {
	for _, c := range w.calls {
		if a, ok := strings.CutPrefix(c, "Health "); ok && !slices.Contains(all, a) {
			all = append(all, a)
		}
	}
	return all
}

func notReady(t *testing.T, err error, state WaitState) *NotReady {
	t.Helper()
	var n *NotReady
	if !errors.As(err, &n) || n.State != state {
		t.Fatalf("got %v, want a NotReady that is %q", err, state)
	}
	return n
}

func TestWaitNew_OK(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) {
		if w.gone() < 10*time.Second {
			return Health{}, errors.New("nothing answers yet")
		}
		return Health{Status: "ok", Version: "3.2.0"}, nil
	}
	must(t, w.wait("", "3.2.0"))
	if len(w.said) > 0 || w.gone() > 12*time.Second {
		t.Errorf("after %v it had said %q", w.gone(), w.said)
	}
}

func TestWaitNew_AnyVersion(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{Status: "ok", Version: "3.1.0"}, nil }
	must(t, w.wait("", ""))
}

func TestWaitNew_AnotherVersion(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{Status: "ok", Version: "3.1.0"}, nil }
	n := notReady(t, w.wait("", "3.2.0"), Answers)
	names(t, n, "3.1.0", "3.2.0", "http://127.0.0.1:8080")
	if n.Last.Version != "3.1.0" || w.gone() < time.Minute || w.gone() > 65*time.Second {
		t.Errorf("after %v: %+v", w.gone(), n.Last)
	}
}

// other has another program answer at a port.
func (w *waiting) other(port int, who string, h Health) {
	w.ports[port] = who
	was := w.health
	w.health = func(host string, p int) (Health, error) {
		if p == port {
			return h, nil
		}
		if was == nil {
			return Health{}, errors.New("nothing answers")
		}
		return was(host, p)
	}
}

// .last-port is copied with the old data, so another HOPS may be listening there, of the same version even.
func TestWaitNew_AnotherHOPS(t *testing.T) {
	const who = `"hops" (process 700)`
	for name, h := range map[string]Health{"ready": {Status: "ok", Version: "3.2.0"}, "updating": {Status: "updating"},
		"can't start": {Status: "unavailable"}, "not HOPS": {Body: "<html>a router's page"}} {
		for _, old := range []string{"", "9000\n"} {
			// At the last port, or at a saved one.
			w := newWaiting(t)
			port, saved := safemode.DefaultPort, []int{9100}
			if old != "" {
				w.port(t, old)
				port = 9000
			}
			w.other(port, who, h)
			n := notReady(t, w.wait("", "3.2.0", saved...), Silent)
			names(t, n, strconv.Itoa(port), "9100", who)
			if w.gone() < time.Minute || w.gone() > 65*time.Second || len(w.said) > 0 || n.Last != (Health{}) {
				t.Errorf("%s: after %v it had said %q, and has %+v", name, w.gone(), w.said, n.Last)
			}

			w = newWaiting(t)
			w.other(9100, who, h)
			names(t, notReady(t, w.wait("", "3.2.0", saved...), Silent), "Another program has port 9100: "+who)

			w = newWaiting(t)
			w.port(t, "8080\n")
			w.other(9100, who, h)
			ours := w.health
			w.health = func(host string, port int) (Health, error) {
				if port == 8080 && w.gone() > 30*time.Second {
					return Health{Status: "ok", Version: "3.2.0"}, nil
				}
				return ours(host, port)
			}
			must(t, w.wait("", "3.2.0", saved...))
			if w.gone() < 30*time.Second || w.gone() > 35*time.Second {
				t.Errorf("%s at the saved port: it waited %v", name, w.gone())
			}
		}
	}
}

// While HOPS updates its data it answers at the port saved in Settings, and .last-port still has the old one, or isn't
// there at all.
func TestWaitNew_UpdatingAtTheSavedPort(t *testing.T) {
	for _, last := range []string{"", "8080\n"} {
		w := newWaiting(t)
		if last != "" {
			w.port(t, last)
		}
		w.health = func(_ string, port int) (Health, error) {
			switch {
			case port != 9000:
				return Health{}, errors.New("nothing answers")
			case w.gone() < 5*time.Minute:
				return Health{Status: "updating", Seconds: int64(w.gone() / time.Second)}, nil
			}
			return Health{Status: "ok", Version: "3.2.0"}, nil
		}
		w.other(8080, `"hops" (process 700)`, Health{Status: "ok", Version: "3.2.0"})
		must(t, w.wait("", "3.2.0", 9000, 0, 9000))
		if w.gone() < 5*time.Minute || w.gone() > 5*time.Minute+5*time.Second || len(w.said) < 5 {
			t.Errorf("after %v it had said %q", w.gone(), w.said)
		}
		if got := w.asked(); !slices.Equal(got, []string{" 8080", " 9000"}) {
			t.Errorf("asked %q", got)
		}
	}
}

func TestWaitNew_CantStartAtTheSavedPort(t *testing.T) {
	w := newWaiting(t)
	w.health = func(_ string, port int) (Health, error) {
		if port != 9000 {
			return Health{}, errors.New("nothing answers")
		}
		return Health{Status: "unavailable"}, nil
	}
	n := notReady(t, w.wait("", "3.2.0", 9000), CantStart)
	if n.Address != "http://127.0.0.1:9000" || n.Last.Status != "unavailable" {
		t.Errorf("%+v", n)
	}
}

// silentOurs is a computer where HOPS has the port, but doesn't answer.
type silentOurs struct{ *waiting }

func (silentOurs) PortHolder(int) (string, error) { return `"hops" (process 812)`, nil }

func TestWaitNew_OursIsNoOther(t *testing.T) {
	w := newWaiting(t)
	err := WaitNew(context.Background(), silentOurs{w}, w.data, "", nil, "3.2.0", func(string) {})
	saysNot(t, notReady(t, err, Silent), "812", "Another program")
}

// Whose answer it is can't be found out: it doesn't count, and that is said.
func TestWaitNew_CantTellWhose(t *testing.T) {
	why := errors.New("systemd is away")
	for _, what := range []string{"Listens", "PortHolder"} {
		w := newWaiting(t)
		w.other(8080, `"hops" (process 700)`, Health{Status: "ok", Version: "3.2.0"})
		w.fail = func(call string) error {
			if strings.HasPrefix(call, what) {
				return why
			}
			return nil
		}
		err := w.wait("", "3.2.0")
		names(t, notReady(t, err, Silent), "systemd is away", "8080")
		if !errors.Is(err, why) {
			t.Errorf("%v doesn't keep its cause", err)
		}
	}
}

// The same, and by the end nothing has the port any more.
func TestWaitNew_CantTellWhoseItWas(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{Status: "ok", Version: "3.2.0"}, nil }
	w.fail = func(call string) error {
		if strings.HasPrefix(call, "Listens") {
			return errors.New("systemd is away")
		}
		return nil
	}
	names(t, notReady(t, w.wait("", "3.2.0"), Silent), "omething answered at port 8080", "systemd is away")
}

// Something answers on the port, but the service has ended: it can't be the new HOPS.
func TestWaitNew_NotTheService(t *testing.T) {
	w := newWaiting(t)
	w.service(ourService).Running = false
	w.other(8080, `"hops" (process 700)`, Health{Status: "ok", Version: "3.2.0"})
	n := notReady(t, w.wait("", "3.2.0"), Silent)
	names(t, n, "isn't running", `"hops" (process 700)`)
}

func TestWaitNew_CantAskSystemd(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{Status: "ok", Version: "3.2.0"}, nil }
	why := errors.New("systemd is away")
	w.fail = func(call string) error {
		if strings.HasPrefix(call, "Running") {
			return why
		}
		return nil
	}
	err := w.wait("", "3.2.0")
	names(t, err, "systemd is away")
	if !errors.Is(err, why) {
		t.Errorf("%v doesn't keep its cause", err)
	}
}

func TestWaitNew_NotHOPS(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{Body: "<html>\x1b[2J a router's page"}, nil }
	err := w.wait("", "3.2.0")
	notReady(t, err, Answers)
	names(t, err, "a router's page", "http://127.0.0.1:8080")
	if strings.Contains(err.Error(), "\x1b") {
		t.Errorf("a code for the terminal is in %q", err)
	}
}

func TestWaitNew_UpdatingFor2Hours(t *testing.T) {
	w := newWaiting(t)
	const long = 2 * time.Hour
	w.health = func(string, int) (Health, error) {
		if w.gone() < long {
			return Health{Status: "updating", Seconds: int64(w.gone() / time.Second)}, nil
		}
		return Health{Status: "ok", Version: "3.2.0"}, nil
	}
	must(t, w.wait("", "3.2.0"))
	if w.gone() < long || w.gone() > long+5*time.Second {
		t.Errorf("it waited %v", w.gone())
	}
	// The first line, 1 a minute, and 1 once it is taking long.
	if len(w.said) < 118 || len(w.said) > 122 {
		t.Fatalf("it said %d lines", len(w.said))
	}
	if !strings.Contains(w.said[0], "several minutes on a small computer") || !strings.Contains(w.said[1], "1 minute so far") {
		t.Errorf("it began with %q", w.said[:2])
	}
	if !slices.ContainsFunc(w.said, func(s string) bool { return strings.Contains(s, "1 hour 30 minutes so far") }) {
		t.Error("it doesn't say how long it has been")
	}
	logs := 0
	for _, s := range w.said {
		if strings.Contains(s, "sudo journalctl -u hops -f") {
			logs++
		}
	}
	if logs != 1 {
		t.Errorf("it said %d times where the log is", logs)
	}
}

func TestWaitNew_StopsAnsweringWhileUpdating(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) {
		if w.gone() < 5*time.Minute {
			return Health{Status: "updating", Seconds: 1}, nil
		}
		return Health{}, errors.New("nothing answers")
	}
	notReady(t, w.wait("", "3.2.0"), StoppedUpdating)
	if w.gone() < 6*time.Minute-5*time.Second || w.gone() > 6*time.Minute+5*time.Second {
		t.Errorf("it waited %v", w.gone())
	}
}

func TestWaitNew_CantStart(t *testing.T) {
	for _, status := range []string{"unavailable", "unsafe-to-start"} {
		w := newWaiting(t)
		w.health = func(string, int) (Health, error) { return Health{Status: status}, nil }
		notReady(t, w.wait("", "3.2.0"), CantStart)
		if w.gone() > 0 {
			t.Errorf("%s: it waited %v", status, w.gone())
		}
	}
}

func TestWaitNew_Silent(t *testing.T) {
	w := newWaiting(t)
	w.health = func(string, int) (Health, error) { return Health{}, errors.New("connection refused") }
	n := notReady(t, w.wait("192.0.2.10", "3.2.0", 8080), Silent) // the saved port is the last one, as it mostly is
	names(t, n, "at http://192.0.2.10:8080 for 1 minute", "connection refused")
	saysNot(t, n, "Another program")
	if w.gone() < time.Minute || w.gone() > 65*time.Second {
		t.Errorf("it waited %v", w.gone())
	}
	if strings.Contains(n.Error(), "isn't running") {
		t.Errorf("the service is running: %v", n)
	}
	w = newWaiting(t)
	w.service(ourService).Running = false
	names(t, w.wait("", "3.2.0"), "isn't running")
}

// The new HOPS listens where the old one did, wherever that is.
func TestWaitNew_WhereItListens(t *testing.T) {
	for _, c := range []struct{ host, lastPort, want string }{
		{"", "", " 8080"},
		{"", "80\n", " 80"},
		{"192.0.2.10", "80\n", "192.0.2.10 80"},
		{"::", "443\n", ":: 443"},
	} {
		w := newWaiting(t)
		if c.lastPort != "" {
			w.port(t, c.lastPort)
		}
		w.health = func(string, int) (Health, error) { return Health{Status: "ok", Version: "3.2.0"}, nil }
		must(t, w.wait(c.host, "3.2.0"))
		if got := w.asked(); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%+v: asked %q", c, got)
		}
	}
}

// A port saved in Settings but never used until now: HOPS writes the new one once it listens there.
func TestWaitNew_PortChanges(t *testing.T) {
	w := newWaiting(t)
	w.port(t, "8080\n")
	w.tick = func() {
		if w.gone() >= 20*time.Second {
			w.port(t, "80\n")
		}
	}
	w.health = func(_ string, port int) (Health, error) {
		if port != 80 || w.gone() < 20*time.Second {
			return Health{}, errors.New("nothing answers")
		}
		return Health{Status: "ok", Version: "3.2.0"}, nil
	}
	must(t, w.wait("", "3.2.0"))
	if got := w.asked(); !slices.Equal(got, []string{" 8080", " 80"}) {
		t.Errorf("asked %q", got)
	}
}

func TestWaitNew_PortFileDamaged(t *testing.T) {
	for _, text := range []string{"", "eighty", "0", "70000"} {
		w := newWaiting(t)
		w.port(t, text)
		w.health = func(string, int) (Health, error) { return Health{}, errors.New("nothing answers") }
		err := w.wait("", "3.2.0")
		names(t, notReady(t, err, Silent), named(filepath.Join(w.data, safemode.LastPortFile)), strconv.Itoa(safemode.DefaultPort))
	}
}

// Ctrl+C: the wait has no end of its own while HOPS is updating.
func TestWaitNew_Stopped(t *testing.T) {
	w := newWaiting(t)
	ctx, stop := context.WithCancel(context.Background())
	w.health = func(string, int) (Health, error) { return Health{Status: "updating"}, nil }
	w.tick = func() {
		if w.gone() > 3*time.Minute {
			stop()
		}
	}
	err := WaitNew(ctx, w, w.data, "", nil, "3.2.0", func(string) {})
	if !errors.Is(err, context.Canceled) || w.gone() > 3*time.Minute+5*time.Second {
		t.Errorf("after %v: %v", w.gone(), err)
	}
}
