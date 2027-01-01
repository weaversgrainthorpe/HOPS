package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 5.A5c (owner, 2026-12-20: "yes - add the known names list"): HOPS answers only to names it knows, so a
// web page that points its own name at HOPS (DNS rebinding) can't read or do what a signed-out viewer can.

// testsComputerName is the computer's name every test HOPS has: example.com, the name httptest.NewRequest gives
// every request, so the tests written before the check still reach HOPS as a browser on this computer would.
// The tests of the check set their own (useComputerName).
const testsComputerName = "example.com"

func useComputerName(t *testing.T, name string) {
	t.Helper()
	old := hostNameOS
	hostNameOS = func() (string, error) { return name, nil }
	t.Cleanup(func() { hostNameOS = old })
}

// asHost is a request by this name (Host), from a LAN address unless remote is given.
func asHost(method, path, host string, body []byte, token, csrf string) *http.Request {
	req := authedRequest(method, path, bytes.NewReader(body), token, csrf)
	req.Host = host
	req.RemoteAddr = "192.0.2.50:41000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// A visit by a name HOPS doesn't know gets the refusal (421) on every route, and nothing behind it runs: no
// sign-in is tried (the limit isn't touched), no remote script tile is run, no page is read.
func TestUnknownNameIsTurnedAwayBeforeAnything(t *testing.T) {
	useComputerName(t, "pi-hops.example.lan")
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	login, _ := json.Marshal(map[string]string{"password": "wrong"})
	run, _ := json.Marshal(map[string]string{"dashboardId": "d1", "tileId": "t1"})
	for _, host := range []string{"evil.example", "evil.example:18437", "127.0.0.1.nip.invalid", "EVIL.example.", "[::1", "evil.example:x"} {
		for _, c := range []struct {
			method, path string
			body         []byte
		}{{"GET", "/", nil}, {"GET", "/api/config", nil}, {"POST", "/api/auth/login", login}, {"POST", "/api/runs", run},
			{"GET", "/settings/global", nil}, {"OPTIONS", "/api/config", nil}} {
			w := serve(h, asHost(c.method, c.path, host, c.body, "", ""))
			if w.Code != http.StatusMisdirectedRequest {
				t.Errorf("%s %s by %q: %d %s, want 421", c.method, c.path, host, w.Code, w.Body.String())
				continue
			}
			if strings.HasPrefix(c.path, "/api/") {
				if ct := w.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("%s %s by %q: Content-Type %q, want JSON", c.method, c.path, host, ct)
				}
			} else if !strings.Contains(w.Body.String(), "HOPS didn't open") {
				t.Errorf("%s %s by %q: not the refusal page: %s", c.method, c.path, host, w.Body.String())
			}
		}
	}
	// No sign-in was tried: every wrong try above was turned away, so this client's whole allowance is left.
	for i := 0; i < 20; i++ {
		w := serve(h, asHost("POST", "/api/auth/login", "192.0.2.10:8080", login, "", ""))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d by the address: %d %s, want 401 (the limit was used up by the turned-away tries?)", i+1, w.Code, w.Body.String())
		}
	}
	if runs := r.helperRuns; runs == nil {
		t.Fatal("no runs")
	}
}

// Nothing behind the check runs for a name it doesn't know (the handler behind it is never called).
func TestHostCheckFrontRunsNothingForAnUnknownName(t *testing.T) {
	useComputerName(t, "pi-hops")
	called := 0
	h := NewHostCheck(func() []string { return nil }, "").Front(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called++ }))
	for _, m := range []string{"GET", "POST", "PUT", "DELETE", "HEAD", "OPTIONS"} {
		w := serve(h, asHost(m, "/api/runs", "evil.example", nil, "", ""))
		if w.Code != http.StatusMisdirectedRequest {
			t.Errorf("%s: %d", m, w.Code)
		}
	}
	if called != 0 {
		t.Fatalf("the handler behind the check ran %d times for a name HOPS doesn't know", called)
	}
	if w := serve(h, asHost("GET", "/", "pi-hops", nil, "", "")); w.Code != http.StatusOK || called != 1 {
		t.Fatalf("its own name: %d, ran %d", w.Code, called)
	}
}

// The names HOPS always knows, with nothing set: any address, with or without the port; localhost and names
// ending in .localhost; this computer's name, its first part and that with .local, in any case and with a final
// dot; the host of the address for helpers. An empty Host only from this computer.
func TestTheNamesHOPSAlwaysKnows(t *testing.T) {
	useComputerName(t, "Pi-Hops.example.lan")
	h := NewHostCheck(func() []string { return nil }, "https://helpers.example.lan:8443/hops")
	for _, host := range []string{"192.0.2.10", "192.0.2.10:8080", "[2001:db8::1]", "[2001:db8::1]:8080", "2001:db8::1",
		"[::ffff:192.0.2.10]:8080", "localhost", "localhost:8080", "LOCALHOST.", "app.localhost:5173",
		"pi-hops.example.lan", "PI-HOPS.EXAMPLE.LAN.:8080", "pi-hops", "pi-hops.local", "Pi-Hops.Local.", "helpers.example.lan",
		"helpers.example.lan:8443"} {
		if !h.Known(host, "192.0.2.50:41000") {
			t.Errorf("%q was turned away", host)
		}
	}
	for _, host := range []string{"evil.example", "127.0.0.1.nip.invalid", "pi-hops.evil.example", "evil.localhost.example",
		"example.lan", "local", "hops.local", "[2001:db8::1", "[2001:db8::1]x", "192.0.2.10:99999", "a:b:c"} {
		if h.Known(host, "192.0.2.50:41000") {
			t.Errorf("%q was let in", host)
		}
	}
	if h.Known("", "192.0.2.50:41000") {
		t.Error("an empty Host from another computer was let in")
	}
	for _, from := range []string{"127.0.0.1:5000", "[::1]:5000"} {
		if !h.Known("", from) {
			t.Errorf("an empty Host from this computer (%s) was turned away", from)
		}
	}
	got, unread := h.ComputerNames()
	if unread || strings.Join(got, " ") != "pi-hops.example.lan pi-hops pi-hops.local helpers.example.lan" {
		t.Errorf("own names %v (unread %v)", got, unread)
	}
}

// This computer's name can't be read: HOPS still answers to its addresses, localhost and the list, and says so.
func TestComputerNameUnread(t *testing.T) {
	old := hostNameOS
	hostNameOS = func() (string, error) { return "", fmt.Errorf("no name") }
	t.Cleanup(func() { hostNameOS = old })
	h := NewHostCheck(func() []string { return []string{"hops.example.lan"} }, "")
	if names, unread := h.ComputerNames(); !unread || len(names) != 0 {
		t.Errorf("names %v, unread %v", names, unread)
	}
	if !h.Known("192.0.2.10", "") || !h.Known("localhost", "") || !h.Known("hops.example.lan", "") || h.Known("pi-hops", "") {
		t.Error("the names known without the computer's name are wrong")
	}
}

// A name added on Settings › Global settings works at once, without a restart, in any case and with a final dot,
// and a removed one is turned away at once. A *. entry is every name in that domain, not the domain itself.
func TestAnAddedNameWorksAtOnceAndARemovedOneIsTurnedAway(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	get := func(host string) int { return serve(h, asHost("GET", "/api/config", host, nil, "", "")).Code }
	if code := get("hops.example.lan"); code != http.StatusMisdirectedRequest {
		t.Fatalf("before it is added: %d", code)
	}
	if w := putList(c, settings.KeyServerOtherNames, "Hops.Example.LAN", "*.proxy.example.lan"); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyServerOtherNames); len(row.List) != 2 || row.List[0].Value != "*.proxy.example.lan" ||
		row.List[1].Value != "hops.example.lan" {
		t.Fatalf("kept %+v, want each lower-cased, in name order", row.List)
	}
	for _, host := range []string{"hops.example.lan", "HOPS.EXAMPLE.LAN.:8080", "jellyfin.proxy.example.lan"} {
		if code := get(host); code != http.StatusOK {
			t.Errorf("%q after it was added: %d, want 200 without a restart", host, code)
		}
	}
	if code := get("proxy.example.lan"); code != http.StatusMisdirectedRequest {
		t.Errorf("*.proxy.example.lan let in the domain itself: %d", code)
	}
	if w := putList(c, settings.KeyServerOtherNames, "*.proxy.example.lan"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if code := get("hops.example.lan"); code != http.StatusMisdirectedRequest {
		t.Errorf("a removed name: %d, want 421 at once", code)
	}
	// Reset: none.
	if w := c.rawReq("DELETE", "/api/settings/"+settings.KeyServerOtherNames, nil, ""); w.Code != http.StatusOK {
		t.Fatalf("Reset: %d %s", w.Code, w.Body.String())
	}
	if code := get("jellyfin.proxy.example.lan"); code != http.StatusMisdirectedRequest {
		t.Errorf("after Reset: %d", code)
	}
}

// The list is saved whole or not at all; a whole address pasted is refused with the name to type instead; the
// same name twice is refused; a list where a value belongs is a fault in the page.
func TestOtherNamesAreSavedWholeOrNotAtAll(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, c := settingsPage(t)
	if w := putList(c, settings.KeyServerOtherNames, "hops.example.lan"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	w := putList(c, settings.KeyServerOtherNames, "nas.example.lan", "https://hops.home.lan:8080/")
	want := `"https://hops.home.lan:8080/": that is a whole address. Type only the name in it: hops.home.lan.`
	if w.Code != http.StatusBadRequest || errorWords(t, w) != want {
		t.Fatalf("a whole address: %d %s\nwant %s", w.Code, w.Body.String(), want)
	}
	w = putList(c, settings.KeyServerOtherNames, "nas.example.lan", "NAS.example.lan.")
	if w.Code != http.StatusBadRequest || errorWords(t, w) != "The name nas.example.lan is in the list twice. Remove one of them." {
		t.Fatalf("the same name twice: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyServerOtherNames); len(row.List) != 1 || row.List[0].Value != "hops.example.lan" {
		t.Fatalf("after the refused lists: %+v, want the list as it was", row.List)
	}
	if w := putValue(c, settings.KeyServerOtherNames, "hops.example.lan"); w.Code != http.StatusBadRequest {
		t.Fatalf("a value for the list: %d", w.Code)
	}
	if row := c.settingRow(settings.KeyServerOtherNames); row.Type != "host_list" || !row.Chosen || row.RestartRequired {
		t.Errorf("the row: %+v", row)
	}
}

// A save (or Reset) that would turn away the page saving it is refused, naming the name: the admin isn't shut out.
func TestASaveNeverTurnsAwayThePageSavingIt(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if w := putList(c, settings.KeyServerOtherNames, "hops.example.lan", "nas.example.lan"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	body, _ := json.Marshal(map[string][]string{"list": {"nas.example.lan"}})
	w := serve(h, asHost("PUT", "/api/settings/"+settings.KeyServerOtherNames, "hops.example.lan", body, c.token, c.csrf))
	if w.Code != http.StatusConflict || !strings.Contains(errorWords(t, w), "You opened HOPS by the name hops.example.lan") {
		t.Fatalf("removing the page's own name: %d %s, want 409 naming it", w.Code, w.Body.String())
	}
	w = serve(h, asHost("DELETE", "/api/settings/"+settings.KeyServerOtherNames, "hops.example.lan", nil, c.token, c.csrf))
	if w.Code != http.StatusConflict {
		t.Fatalf("Reset from the page's own name: %d %s", w.Code, w.Body.String())
	}
	if row := c.settingRow(settings.KeyServerOtherNames); len(row.List) != 2 {
		t.Fatalf("a refused save changed the list: %+v", row.List)
	}
	// From the name kept, or an address, the same save goes ahead.
	w = serve(h, asHost("PUT", "/api/settings/"+settings.KeyServerOtherNames, "nas.example.lan", body, c.token, c.csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("from a name it keeps: %d %s", w.Code, w.Body.String())
	}
}

// The address for helpers' name is known as soon as it is saved on Settings › HOPS helpers.
func TestTheHelpersAddressNameIsKnownOnceSaved(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if code := serve(h, asHost("GET", "/api/health", "hops-helpers.example.lan:8080", nil, "", "")).Code; code != http.StatusMisdirectedRequest {
		t.Fatalf("before: %d", code)
	}
	if code, m := c.do("PUT", "/api/helpers/address", map[string]string{"helperAddress": "http://hops-helpers.example.lan:8080"}); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, m)
	}
	if code := serve(h, asHost("GET", "/api/health", "hops-helpers.example.lan:8080", nil, "", "")).Code; code != http.StatusOK {
		t.Fatalf("after: %d", code)
	}
}

// The names turned away are shown on Settings › Global settings beside the list: the newest 20 at most, newest
// first, each with its last time (UTC with a Z); one added to the list leaves them. Names the list can't take
// (not a name) are only logged.
func TestTurnedAwayNamesAreCountedAndShown(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r.hosts.now = func() time.Time { return clock }
	for i := 0; i < 30; i++ {
		clock = clock.Add(time.Minute)
		serve(h, asHost("GET", "/", fmt.Sprintf("junk-%02d.example:8080", i), nil, "", ""))
	}
	serve(h, asHost("GET", "/", "under_score_ok.example", nil, "", ""))
	serve(h, asHost("GET", "/", "%41.example", nil, "", ""))
	c := newClient(t, h)
	row := c.settingRow(settings.KeyServerOtherNames)
	if len(row.TurnedAway) != turnedAwayKept {
		t.Fatalf("%d names kept, want at most %d: %+v", len(row.TurnedAway), turnedAwayKept, row.TurnedAway)
	}
	if row.TurnedAway[0].Name != "under_score_ok.example" || row.TurnedAway[1].Name != "junk-29.example" ||
		row.TurnedAway[1].LastAt != "2026-12-20T10:30:00Z" || row.TurnedAway[turnedAwayKept-1].Name != "junk-11.example" {
		t.Fatalf("not the newest first: %+v", row.TurnedAway)
	}
	// The same name again moves up, once.
	clock = clock.Add(time.Minute)
	serve(h, asHost("GET", "/", "junk-20.example", nil, "", ""))
	if row := c.settingRow(settings.KeyServerOtherNames); row.TurnedAway[0].Name != "junk-20.example" || len(row.TurnedAway) != turnedAwayKept {
		t.Fatalf("again: %+v", row.TurnedAway)
	}
	if w := putList(c, settings.KeyServerOtherNames, "junk-20.example"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	for _, n := range c.settingRow(settings.KeyServerOtherNames).TurnedAway {
		if n.Name == "junk-20.example" {
			t.Error("a name added to the list is still listed as turned away")
		}
	}
}

// Each name turned away is logged once an hour, not once a visit; a flood of names is one line an hour.
func TestTurnedAwayNamesAreLoggedOnceAnHour(t *testing.T) {
	useComputerName(t, "pi-hops")
	var mu sync.Mutex
	var lines []string
	old := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(r slog.Record) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, r.Message)
	})))
	t.Cleanup(func() { slog.SetDefault(old) })
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	h := NewHostCheck(func() []string { return nil }, "")
	h.now = func() time.Time { return clock }
	front := h.Front(http.NotFoundHandler())
	count := func(word string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, l := range lines {
			if strings.Contains(l, word) {
				n++
			}
		}
		return n
	}
	for i := 0; i < 50; i++ {
		serve(front, asHost("GET", "/", "evil.example", nil, "", ""))
	}
	if n := count("turned away a visit"); n != 1 {
		t.Fatalf("logged %d times in the hour, want once", n)
	}
	clock = clock.Add(time.Hour)
	serve(front, asHost("GET", "/", "evil.example", nil, "", ""))
	if n := count("turned away a visit"); n != 2 {
		t.Fatalf("after an hour: %d, want 2", n)
	}
	for i := 0; i < turnedAwayLogNames+100; i++ {
		serve(front, asHost("GET", "/", fmt.Sprintf("n%d.example", i), nil, "", ""))
	}
	if n := count("turned away a visit"); n > turnedAwayLogNames+1 {
		t.Errorf("%d lines for a flood of names, want at most %d", n, turnedAwayLogNames+1)
	}
	if n := count("many names"); n != 1 {
		t.Errorf("the flood line: %d, want 1", n)
	}
}

type handlerFunc func(slog.Record)

func (handlerFunc) Enabled(context.Context, slog.Level) bool        { return true }
func (f handlerFunc) Handle(_ context.Context, r slog.Record) error { f(r); return nil }
func (f handlerFunc) WithAttrs([]slog.Attr) slog.Handler            { return f }
func (f handlerFunc) WithGroup(string) slog.Handler                 { return f }

// The refusal page says what happened and what to do, with HOPS's own addresses as links in the same tab, and
// nothing internal outside Details; the name is escaped (a Host can't carry markup, but the page never trusts it).
func TestTheRefusalPage(t *testing.T) {
	old := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.1.10").To4(), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("127.0.0.1").To4(), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("203.0.113.9").To4(), Mask: net.CIDRMask(24, 32)}}, nil
	}
	t.Cleanup(func() { interfaceAddrs = old })
	req := asHost("GET", "/settings", "hops.example.lan", nil, "", "")
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.168.7.20"), Port: 8080}))
	w := httptest.NewRecorder()
	writeUnknownName(w, req, `x"><script>alert(1)</script>`, linksFor(req, "", false), offersNothing)
	body := w.Body.String()
	if w.Code != http.StatusMisdirectedRequest || strings.Contains(body, "<script>") || !strings.Contains(body, "x&#34;&gt;&lt;script&gt;") {
		t.Fatalf("not escaped: %d %s", w.Code, body)
	}
	if csp := w.Header().Get("Content-Security-Policy"); csp != unknownNameCSP || w.Header().Get("X-Frame-Options") != "DENY" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", w.Header())
	}
	if outside := outsideCSPSources(unknownNameCSP); len(outside) != 0 {
		t.Errorf("the page's policy lets the browser out: %v", outside)
	}
	w = httptest.NewRecorder()
	writeUnknownName(w, req, "hops.example.lan", linksFor(req, "", false), offersNothing)
	body = w.Body.String()
	for _, want := range []string{
		"HOPS doesn't know the name <code>hops.example.lan</code>, so it didn't open.",
		"so that other websites can't reach it through your browser. Nothing has changed.",
		`<a href="http://192.168.7.20:8080/">http://192.168.7.20:8080/</a> or <a href="http://192.168.1.10:8080/">http://192.168.1.10:8080/</a>`,
		"Go to Settings › Global settings › Sign-in &amp; security › Other names for HOPS.",
		"click Add beside <code>hops.example.lan</code> (or type <code>hops.example.lan</code> yourself and click Add), then click Save.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "203.0.113.9") || strings.Contains(body, "127.0.0.1") || strings.Contains(body, "target=") {
		t.Errorf("a public, loopback or new-tab link: %s", body)
	}
	main, details, _ := strings.Cut(body, "<details>")
	for _, internal := range []string{"421", "Host header", "Misdirected"} {
		if strings.Contains(main, internal) {
			t.Errorf("%q outside Details", internal)
		}
		if !strings.Contains(details, strings.Split(internal, " ")[0]) {
			t.Errorf("Details lacks %q", internal)
		}
	}
	// Only on this computer, and in a container: the way in, said.
	if l := linksFor(req, "127.0.0.1", false); l.LocalOnly != "http://127.0.0.1:8080/" || len(l.Addresses) != 0 {
		t.Errorf("local only: %+v", l)
	}
	w = httptest.NewRecorder()
	writeUnknownName(w, req, "hops.example.lan", linksFor(req, "", true), offersNothing)
	if !strings.Contains(w.Body.String(), "the address of the computer Docker runs on") {
		t.Errorf("container: %s", w.Body.String())
	}
	// Nothing stands straight after an address, whichever the page shows: copied with it, a full stop breaks the address.
	for _, l := range []pageLinks{{}, {Container: true}, {LocalOnly: "http://127.0.0.1:8080/"}, {Addresses: []string{"http://192.168.1.10:8080/", "http://10.0.0.5:8080/"}}} {
		w = httptest.NewRecorder()
		writeUnknownName(w, req, "hops.example.lan", l, offersNothing)
		if page := w.Body.String(); !strings.Contains(page, ":8080") || regexp.MustCompile(`:8080/?(</a>)?[.,;:!)]`).MatchString(page) {
			t.Errorf("%+v: %s", l, page)
		}
	}
	// /api/: the same words as JSON.
	api := asHost("GET", "/api/config", "hops.example.lan", nil, "", "")
	w = httptest.NewRecorder()
	writeUnknownName(w, api, "hops.example.lan", pageLinks{}, offersNothing)
	if words := errorWords(t, w); !strings.HasPrefix(words, "HOPS didn't answer, because it doesn't know the name hops.example.lan.") ||
		!strings.Contains(words, "Settings › Global settings › Sign-in & security › Other names for HOPS") {
		t.Errorf("JSON: %s", words)
	}
}

// Task 9.09, A09-3: the page offers only addresses another computer can open HOPS at. Docker's own networks on this
// computer (a proxy in a container comes in on one) are never offered; and with --host, only the address HOPS listens on.
func TestTheRefusalPageOffersOnlyAddressesThatOpenHOPS(t *testing.T) {
	oldAll, oldDocker := interfaceAddrs, dockerAddrs
	t.Cleanup(func() { interfaceAddrs, dockerAddrs = oldAll, oldDocker })
	interfaceAddrs = func() ([]net.Addr, error) {
		var out []net.Addr
		for _, a := range []string{"127.0.0.1", "192.168.1.10", "172.17.0.1", "172.18.0.1", "10.0.0.5"} {
			out = append(out, &net.IPNet{IP: net.ParseIP(a), Mask: net.CIDRMask(16, 32)})
		}
		return out, nil
	}
	dockerAddrs = func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("172.17.0.1"), netip.MustParseAddr("172.18.0.1")}
	}
	for _, c := range []struct {
		what, cameInOn, on string
		want               pageLinks
	}{
		{"with Docker", "192.168.1.10", "", pageLinks{Addresses: []string{"http://192.168.1.10:8080/", "http://10.0.0.5:8080/"}}},
		{"by a proxy in a container", "172.17.0.1", "", pageLinks{Addresses: []string{"http://192.168.1.10:8080/", "http://10.0.0.5:8080/"}}},
		{"by a proxy on this computer", "127.0.0.1", "0.0.0.0", pageLinks{Addresses: []string{"http://192.168.1.10:8080/", "http://10.0.0.5:8080/"}}},
		{"--host 192.168.1.10", "192.168.1.10", "192.168.1.10", pageLinks{Addresses: []string{"http://192.168.1.10:8080/"}}},
		{"--host with a name", "10.0.0.5", "nas.example.lan", pageLinks{Addresses: []string{"http://10.0.0.5:8080/"}}},
		{"--host 127.0.0.1", "127.0.0.1", "127.0.0.1", pageLinks{LocalOnly: "http://127.0.0.1:8080/"}},
	} {
		req := asHost("GET", "/", "hops.example.lan", nil, "", "")
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(c.cameInOn), Port: 8080}))
		if got := linksFor(req, c.on, false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.what, got, c.want)
		}
	}
}

func TestDockersOwnNetworksAreToldByName(t *testing.T) {
	for name, want := range map[string]bool{"docker0": true, "br-1a2b3c4d5e6f": true, "docker_gwbridge": true, "podman0": true,
		"eth0": false, "br-lan": false, "br0": false, "vmbr0": false, "wlan0": false} {
		if got := dockerNetworkRe.MatchString(name); got != want {
			t.Errorf("%s: Docker's own = %v, want %v", name, got, want)
		}
	}
}

// offersNothing: the refusal page with no way offered to add the name.
func offersNothing() addOffer { return addOffer{} }
