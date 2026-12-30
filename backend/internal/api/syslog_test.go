package api

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

type fakeSyslog struct{ st syslogsend.Status }

func (f *fakeSyslog) Status() syslogsend.Status { return f.st }
func (f *fakeSyslog) Hostname() string          { return "testbox" }

func TestSyslogStatusInLogsAndNotice(t *testing.T) {
	rt, router, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	fetch := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/logs", nil)
		req.Header.Set("Cookie", "hops_session="+c.token+"; hops_csrf="+c.csrf)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		st, _ := out["syslog"].(map[string]any)
		return st
	}
	// No sender, or sending off: nothing said.
	if st := fetch(); st != nil {
		t.Fatalf("no sender: %v", st)
	}
	f := &fakeSyslog{}
	rt.SetSyslog(f)
	if st := fetch(); st != nil {
		t.Fatalf("off: %v", st)
	}
	if _, ok := rt.syslogNotice(time.Now()); ok {
		t.Fatal("a notice while off")
	}
	// Sending fine.
	sent := time.Date(2026, 11, 22, 5, 52, 24, 0, time.UTC)
	f.st = syslogsend.Status{Enabled: true, Target: "192.168.1.5:514", Protocol: "tls", LastSent: sent}
	st := fetch()
	if st["target"] != "192.168.1.5:514" || st["protocol"] != "tls" || st["lastSentAt"] != "2026-11-22T05:52:24Z" || st["failingSince"] != nil {
		t.Fatalf("ok: %v", st)
	}
	if _, ok := rt.syslogNotice(time.Now()); ok {
		t.Fatal("a notice while sending works")
	}
	// Failing: said on the page and as a sticky warning.
	f.st = syslogsend.Status{Enabled: true, Target: "192.168.1.5:514", Protocol: "tcp", FailingSince: sent,
		Reason: "connection refused", Detail: "Couldn't connect to 192.168.1.5:514: connection refused.", Waiting: 120, Dropped: 35}
	st = fetch()
	if st["reason"] != "connection refused" || st["waiting"] != float64(120) || st["dropped"] != float64(35) || st["failingSince"] != "2026-11-22T05:52:24Z" {
		t.Fatalf("failing: %v", st)
	}
	// A failure younger than the grace: the status line says it, the notice waits.
	fresh := f.st
	fresh.FailingSince = time.Now().Add(-5 * time.Second)
	f.st = fresh
	if _, ok := rt.syslogNotice(time.Now()); ok {
		t.Fatal("a notice within the grace period")
	}
	if st := fetch(); st["reason"] != "connection refused" {
		t.Fatalf("the status line must show a fresh failure at once: %v", st)
	}
	fresh.FailingSince, fresh.MaybeLost, fresh.NotBackfilled = sent, 4, 7
	f.st = fresh
	if st := fetch(); st["maybeLost"] != float64(4) || st["notBackfilled"] != float64(7) {
		t.Fatalf("counts: %v", st)
	}
	n, ok := rt.syslogNotice(time.Now())
	if !ok || n.ID != "syslog-failing" || !n.Sticky || n.Level != "warning" || n.Link == nil || n.Link.Href != "/settings/logs" ||
		!strings.Contains(n.Text, "your syslog server 192.168.1.5:514") || !strings.Contains(n.Text, "connection refused") ||
		!strings.Contains(n.Text, "120 lines waiting, 35 dropped. Lines written while it can't be reached may never arrive there, but HOPS's own log has them.") || !strings.Contains(n.Text, "4 lines sent over UDP while it refused may not have arrived.") ||
		n.At != "2026-11-22T05:52:24Z" {
		t.Fatalf("notice %+v", n)
	}
	// The notice reaches the signed-in admin's config.
	req := httptest.NewRequest("GET", "/api/config", nil)
	req.Header.Set("Cookie", "hops_session="+c.token+"; hops_csrf="+c.csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), `"syslog-failing"`) {
		t.Fatalf("config lacks the notice: %s", w.Body.String())
	}
	// Not for a signed-out visitor.
	req = httptest.NewRequest("GET", "/api/config", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if strings.Contains(w.Body.String(), "syslog") {
		t.Fatal("a signed-out visitor sees the syslog notice")
	}
}

func postSyslogTest(t *testing.T, router http.Handler, session, csrf string) (int, syslogsend.TestResult) {
	t.Helper()
	req := authedRequest("POST", "/api/syslog/test", nil, session, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var res syslogsend.TestResult
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, res
}

func TestSyslogTestLineUsesTheSavedSettings(t *testing.T) {
	rt, router, _ := setupTestRouterInDir(t, t.TempDir())
	rt.SetSyslog(&fakeSyslog{})
	session, csrf := loginTestUserWithCSRF(t, router)

	// Without CSRF: refused (the route audit checks this for every route too).
	req := httptest.NewRequest("POST", "/api/syslog/test", nil)
	req.Header.Set("Authorization", "Bearer "+session)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("no CSRF: %d", w.Code)
	}
	// GET: 405.
	if code, _ := postSyslogTestMethod(t, router, "GET", session, csrf); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", code)
	}

	// Nothing saved yet: says what to do.
	code, res := postSyslogTest(t, router, session, csrf)
	if code != 200 || res.OK || !strings.Contains(res.Text, "Type the server's name or address in Server") {
		t.Fatalf("empty: %d %+v", code, res)
	}

	// A local TCP listener, saved as the server (sending itself stays Off).
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		got <- line
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	// The server first: syslog's other settings can only be saved while one is set.
	for _, kv := range [][2]string{{settings.KeySyslogServer, "127.0.0.1"}, {settings.KeySyslogPort, port}, {settings.KeySyslogProtocol, "tcp"}} {
		if w := putSetting(t, router, session, csrf, kv[0], kv[1]); w.Code != 200 {
			t.Fatalf("save %s: %d %s", kv[0], w.Code, w.Body.String())
		}
	}
	code, res = postSyslogTest(t, router, session, csrf)
	if code != 200 || !res.OK || res.Text != `Sent a test line to 127.0.0.1:`+port+` (TCP). Look for "HOPS test line" on your syslog server.` {
		t.Fatalf("sent: %d %+v", code, res)
	}
	l.Close() // ends the reader: the frame has no newline
	select {
	case line := <-got:
		if !strings.Contains(line, syslogsend.TestMessage) || !strings.Contains(line, " testbox hops ") {
			t.Fatalf("received %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing arrived")
	}

	// Nothing listening any more: why, in words.
	code, res = postSyslogTest(t, router, session, csrf)
	if code != 200 || res.OK || res.Text != "Couldn't connect to 127.0.0.1:"+port+": nothing is listening at that address. Check that your syslog "+
		"server is running and takes TCP on port "+port+", then click Send a test line on Settings › Global settings." {
		t.Fatalf("refused: %d %+v", code, res)
	}
}

func postSyslogTestMethod(t *testing.T, router http.Handler, method, session, csrf string) (int, string) {
	t.Helper()
	req := authedRequest(method, "/api/syslog/test", nil, session, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestSyslogSettingsThroughTheAPI(t *testing.T) {
	_, router, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, router)
	list := getSettings(t, router, session, csrf)
	want := map[string]string{
		settings.KeySyslogServer: "host", settings.KeySyslogPort: "int",
		settings.KeySyslogProtocol: "enum", settings.KeySyslogMinLevel: "enum", settings.KeySyslogCertificate: "pem",
	}
	for k, typ := range want {
		s := findSetting(t, list, k)
		if s.Type != typ || s.RestartRequired {
			t.Errorf("%s: type %q restart %v", k, s.Type, s.RestartRequired)
		}
	}
	// Syslog has no On/Off of its own: it is On exactly while a server is saved, and the answer says which.
	for _, s := range list {
		if s.Key == settings.KeySyslogEnabled {
			t.Error("the old On/Off switch is still listed")
		}
	}
	syslogOn := func() bool {
		t.Helper()
		req := authedRequest("GET", "/api/settings", nil, session, csrf)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var a store.SettingsAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != http.StatusOK {
			t.Fatalf("GET /api/settings: %d %v", w.Code, err)
		}
		return a.SyslogOn
	}
	if syslogOn() {
		t.Fatal("no server saved, yet syslog is On")
	}
	if w := putSetting(t, router, session, csrf, settings.KeySyslogEnabled, "true"); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "Syslog is On while a server is set") {
		t.Fatalf("the old switch: %d %s", w.Code, w.Body.String())
	}
	if w := putSetting(t, router, session, csrf, settings.KeySyslogServer, "logs.example.lan"); w.Code != http.StatusOK || !syslogOn() {
		t.Fatalf("a server saved: %d %s, on %v", w.Code, w.Body.String(), syslogOn())
	}
	if w := putSetting(t, router, session, csrf, settings.KeySyslogPort, "6514"); w.Code != http.StatusOK {
		t.Fatalf("port: %d %s", w.Code, w.Body.String())
	}
	// Clearing the server turns syslog Off, shown as Off, and the rest of its settings go with it.
	if w := putSetting(t, router, session, csrf, settings.KeySyslogServer, ""); w.Code != http.StatusOK || syslogOn() {
		t.Fatalf("server cleared: %d %s, on %v", w.Code, w.Body.String(), syslogOn())
	}
	if port := findSetting(t, getSettings(t, router, session, csrf), settings.KeySyslogPort); port.Chosen || port.Value != "514" {
		t.Fatalf("server cleared: the port is still %+v", port)
	}
	if w := putSetting(t, router, session, csrf, settings.KeySyslogPort, strconv.Itoa(70000)); w.Code != http.StatusBadRequest {
		t.Fatalf("port 70000: %d", w.Code)
	}
}
