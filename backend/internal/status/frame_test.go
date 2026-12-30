package status

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// These tests only reach local httptest servers, a closed local port or an
// address the guard refuses before dialling; nothing leaves the machine.

const testHOPS = "http://192.168.1.5:8080"

func TestJudgeFrame_ReadsTheHeadersAsABrowserDoes(t *testing.T) {
	site, _ := url.Parse("https://nas.example.lan/ui")
	cases := []struct {
		name string
		xfo  []string
		csp  []string
		hops string
		want string
	}{
		{"no headers", nil, nil, testHOPS, FrameOpens},
		{"DENY", []string{"DENY"}, nil, testHOPS, FrameRefuses},
		{"deny, any case", []string{"deny"}, nil, testHOPS, FrameRefuses},
		{"SAMEORIGIN from another origin", []string{"SAMEORIGIN"}, nil, testHOPS, FrameRefuses},
		{"SAMEORIGIN from the same origin", []string{"SAMEORIGIN"}, nil, "https://nas.example.lan", FrameOpens},
		{"SAMEORIGIN repeated", []string{"SAMEORIGIN", "sameorigin"}, nil, testHOPS, FrameRefuses},
		{"conflicting values", []string{"SAMEORIGIN, ALLOWALL"}, nil, "https://nas.example.lan", FrameRefuses},
		{"ALLOW-FROM is ignored", []string{"ALLOW-FROM https://other.example.lan"}, nil, testHOPS, FrameOpens},
		{"frame-ancestors 'none'", nil, []string{"default-src 'self'; frame-ancestors 'none'"}, testHOPS, FrameRefuses},
		{"frame-ancestors empty", nil, []string{"frame-ancestors"}, testHOPS, FrameRefuses},
		{"frame-ancestors 'self' from elsewhere", nil, []string{"frame-ancestors 'self'"}, testHOPS, FrameRefuses},
		{"frame-ancestors 'self' from itself", nil, []string{"frame-ancestors 'self'"}, "https://nas.example.lan", FrameOpens},
		{"frame-ancestors *", nil, []string{"frame-ancestors *"}, testHOPS, FrameOpens},
		{"frame-ancestors names HOPS", nil, []string{"frame-ancestors 'self' http://192.168.1.5:8080"}, testHOPS, FrameOpens},
		{"frame-ancestors names HOPS's host, wrong port", nil, []string{"frame-ancestors http://192.168.1.5"}, testHOPS, FrameRefuses},
		{"frame-ancestors any port", nil, []string{"frame-ancestors http://192.168.1.5:*"}, testHOPS, FrameOpens},
		{"frame-ancestors scheme source", nil, []string{"frame-ancestors http:"}, testHOPS, FrameOpens},
		{"frame-ancestors https: only", nil, []string{"frame-ancestors https:"}, testHOPS, FrameRefuses},
		{"frame-ancestors wildcard host", nil, []string{"frame-ancestors https://*.example.lan"}, "https://hops.example.lan", FrameOpens},
		{"frame-ancestors another site", nil, []string{"frame-ancestors https://portal.example.com"}, testHOPS, FrameRefuses},
		{"frame-ancestors wins over DENY", []string{"DENY"}, []string{"frame-ancestors *"}, testHOPS, FrameOpens},
		{"two policies, one refuses", nil, []string{"frame-ancestors *", "frame-ancestors 'none'"}, testHOPS, FrameRefuses},
		{"two policies in one header", nil, []string{"frame-ancestors *, frame-ancestors 'self'"}, testHOPS, FrameRefuses},
		{"CSP without frame-ancestors: XFO decides", []string{"DENY"}, []string{"default-src 'self'"}, testHOPS, FrameRefuses},
		{"an unreadable source", nil, []string{"frame-ancestors http://[::1"}, testHOPS, FrameUnknown},
		{"an unreadable source after one that lets HOPS in", nil, []string{"frame-ancestors * http://[::1"}, testHOPS, FrameOpens},
		// A source with a path: CSP 3 compares it with the ancestor's path ("/"), so a browser refuses it: never "opens".
		{"frame-ancestors names HOPS with a path", nil, []string{"frame-ancestors http://192.168.1.5:8080/app"}, testHOPS, FrameUnknown},
		{"frame-ancestors names HOPS with the path /", nil, []string{"frame-ancestors http://192.168.1.5:8080/"}, testHOPS, FrameOpens},
		// An empty member is kept (the HTML standard): two members with sameorigin refuse, even on the site's own origin.
		{"SAMEORIGIN with an empty member, same origin", []string{"SAMEORIGIN, "}, nil, "https://nas.example.lan", FrameRefuses},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := http.Header{}
			for _, v := range c.xfo {
				h.Add("X-Frame-Options", v)
			}
			for _, v := range c.csp {
				h.Add("Content-Security-Policy", v)
			}
			got := judgeFrame(h, site, c.hops)
			if got.State != c.want {
				t.Fatalf("judgeFrame = %+v, want %s", got, c.want)
			}
			if got.State == FrameUnknown && got.Reason != frameUnreadable {
				t.Errorf("reason = %q", got.Reason)
			}
		})
	}
}

// A report-only policy enforces nothing: the page still opens.
func TestJudgeFrame_ReportOnlyIsIgnored(t *testing.T) {
	site, _ := url.Parse("http://app.example.lan/")
	h := http.Header{}
	h.Add("Content-Security-Policy-Report-Only", "frame-ancestors 'none'")
	if got := judgeFrame(h, site, testHOPS); got.State != FrameOpens {
		t.Fatalf("got %+v", got)
	}
}

// frameServer answers each path with its own headers and records the
// methods it was asked with.
func frameServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/deny":
			w.Header().Set("X-Frame-Options", "DENY")
		case "/self":
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		case "/garbled":
			w.Header().Set("Content-Security-Policy", "frame-ancestors http://[::1")
		case "/to-deny":
			http.Redirect(w, r, "/deny", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/broken":
			w.WriteHeader(http.StatusBadGateway)
		case "/cut":
			// The connection breaks mid-reply: a failure with no plain cause.
			hj, _ := w.(http.Hijacker)
			conn, buf, _ := hj.Hijack()
			_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n")
			_ = buf.Flush()
			conn.Close()
			return
		case "/login":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.WriteHeader(http.StatusUnauthorized)
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 64<<10)))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, methods...)
	}
}

func TestCheckFrame_ThreeAnswers(t *testing.T) {
	srv, methods := frameServer(t)
	c, _, svc := newTestChecker(t, `{"dashboards":[]}`)
	// Status checks Off: the dialog's check is the admin's own action, so it still runs.
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	closed := closedPort(t)
	cases := []struct {
		url, state, reason string
	}{
		{srv.URL + "/fine", FrameOpens, ""},
		{srv.URL + "/deny", FrameRefuses, ""},
		{srv.URL + "/self", FrameRefuses, ""},
		{srv.URL + "/to-deny", FrameRefuses, ""},
		{srv.URL + "/login", FrameRefuses, ""},
		{srv.URL + "/garbled", FrameUnknown, "the site's answer couldn't be read"},
		{srv.URL + "/loop", FrameUnknown, "it kept sending HOPS on to another page, too many times"},
		{srv.URL + "/broken", FrameUnknown, "it sent an error page instead of its own (the service behind it isn't answering, 502), so HOPS couldn't read its answer"},
		{"http://" + closed + "/", FrameUnknown, "the site didn't answer, as nothing is listening at that address"},
		{"http://169.254.169.254/latest", FrameUnknown, "HOPS never contacts this kind of address, for safety"},
		{"ftp://files.example.lan/", FrameUnknown, "only web addresses (http:// or https://) can be checked"},
		{"ssh://admin@box.example.lan", FrameUnknown, "only web addresses (http:// or https://) can be checked"},
	}
	for _, tc := range cases {
		got := c.CheckFrame(context.Background(), tc.url, testHOPS)
		if got.State != tc.state || got.Reason != tc.reason {
			t.Errorf("%s: got %+v, want %s %q", tc.url, got, tc.state, tc.reason)
		}
	}
	// One GET each (a browser's window asks with GET), never a HEAD first.
	for _, m := range methods() {
		if !strings.HasPrefix(m, "GET ") {
			t.Errorf("asked with %s", m)
		}
	}
}

// HOPS opened over https: a browser never shows an http site in its page (mixed content), whatever the site's headers
// say, so the answer is that it won't open, and why (A19-5). A site on the browser's own computer is the exception
// browsers make; a site that refuses by its headers keeps that reason.
func TestCheckFrame_AnHTTPSiteNeverOpensInsideHOPSOverHTTPS(t *testing.T) {
	const hops, why = "https://hops.example.lan", "you opened HOPS with https:// and the site uses http://, which browsers don't show inside an https:// page"
	srv, _ := frameServer(t)
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	toHTTP := httptest.NewTLSServer(http.RedirectHandler("http://nas.example.lan:"+port+"/fine", http.StatusFound))
	defer toHTTP.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer secure.Close()
	toHTTPS := httptest.NewServer(http.RedirectHandler(secure.URL+"/", http.StatusFound))
	defer toHTTPS.Close()
	c := newBareChecker(t)
	c.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	at := func(server, path string) string { // the server by a name: not "this computer" to a browser
		return strings.Replace(server, "127.0.0.1", "nas.example.lan", 1) + path
	}
	refused := FrameVerdict{State: FrameRefuses, Reason: why}
	for _, tc := range []struct {
		name, url, hops string
		want            FrameVerdict
	}{
		{"an http site", at(srv.URL, "/fine"), hops, refused},
		{"with an answer HOPS can't read", at(srv.URL, "/garbled"), hops, refused},
		{"that refuses anyway", at(srv.URL, "/deny"), hops, FrameVerdict{State: FrameRefuses}},
		{"an https site that sends visitors to an http one", at(toHTTP.URL, "/"), hops, refused},
		{"an http address that sends visitors to an https one", at(toHTTPS.URL, "/"), hops, refused},
		{"an https site", at(secure.URL, "/"), hops, FrameVerdict{State: FrameOpens}},
		{"an http site on this computer", srv.URL + "/fine", hops, FrameVerdict{State: FrameOpens}},
		{"an http site, HOPS opened over http", at(srv.URL, "/fine"), testHOPS, FrameVerdict{State: FrameOpens}},
	} {
		if got := c.CheckFrame(context.Background(), tc.url, tc.hops); got != tc.want {
			t.Errorf("%s (%s): got %+v, want %+v", tc.name, tc.url, got, tc.want)
		}
	}
}

// Same origin as HOPS: SAMEORIGIN lets it in.
func TestCheckFrame_SameOriginAsHOPS(t *testing.T) {
	srv, _ := frameServer(t)
	c, _, _ := newTestChecker(t, `{"dashboards":[]}`)
	if got := c.CheckFrame(context.Background(), srv.URL+"/login", srv.URL); got.State != FrameOpens {
		t.Fatalf("got %+v", got)
	}
}

// Check all links now asks a tile set to Inside HOPS in its one request; a
// tile set otherwise is asked nothing more (HEAD as before).
func TestRunScan_AsksInsideHOPSTilesInTheSameRequest(t *testing.T) {
	srv, methods := frameServer(t)
	cfg := `{"dashboards":[{"id":"d1","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
		{"id":"g1","name":"Apps","entries":[
			{"id":"framed","name":"Framed","url":"` + srv.URL + `/deny","openMode":"iframe"},
			{"id":"tab","name":"Tab","url":"` + srv.URL + `/plain","openMode":"newtab"}
		]}]}]}]}`
	c, _, _ := newTestChecker(t, cfg)
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Probe) != 2 || !plan.Probe[0].InsideHOPS || plan.Probe[1].InsideHOPS {
		t.Fatalf("plan = %+v", plan.Probe)
	}
	plan.Probe[0].Entry.FrameOrigin = testHOPS
	var mu sync.Mutex
	got := map[string]ScanOutcome{}
	c.RunScan(context.Background(), plan.Probe, 2, func(i int, o ScanOutcome) {
		mu.Lock()
		got[plan.Probe[i].Entry.ID] = o
		mu.Unlock()
	})
	if o := got["framed"]; !o.Up || o.Frame == nil || o.Frame.State != FrameRefuses {
		t.Errorf("framed = %+v", o)
	}
	if o := got["tab"]; !o.Up || o.Frame != nil {
		t.Errorf("tab = %+v", o)
	}
	want := map[string]bool{"GET /deny": true, "HEAD /plain": true}
	m := methods()
	if len(m) != 2 || !want[m[0]] || !want[m[1]] {
		t.Errorf("requests = %v, want one GET /deny and one HEAD /plain", m)
	}
	now, err := c.LocateTiles()
	if err != nil || !now["framed"].InsideHOPS || now["tab"].InsideHOPS {
		t.Errorf("LocateTiles: %v %+v", err, now)
	}
}

// The reason a site HOPS couldn't check gives, in plain words, for each way it fails (IH-5).
func TestFrameReasons_PlainWords(t *testing.T) {
	if got := frameFailed("no answer within 10 seconds").Reason; got != "HOPS couldn't reach it (no answer within 10 seconds)" {
		t.Errorf("timeout: %q", got)
	}
	if got := frameFailed(shownUnknown).Reason; got != "HOPS couldn't connect to it (Settings › Logs has the technical reason, until HOPS next restarts)" {
		t.Errorf("no plain cause: %q", got)
	}
	site, _ := url.Parse("http://app.example.lan/")
	// HOPS couldn't tell its own address: the next step is the place's own (R2-3).
	noOrigin := judgeFrame(http.Header{}, site, "::not an origin")
	if got := noOrigin.Then(FrameNoOriginInDialog).Reason; got != "HOPS couldn't tell its own address. Reload the page and choose Inside HOPS again" {
		t.Errorf("no origin, in the tile dialog: %q", got)
	}
	if got := noOrigin.Then(FrameNoOriginInScan).Reason; got != "HOPS couldn't tell its own address. Reload the page and click Check again" {
		t.Errorf("no origin, in Check all links now: %q", got)
	}
	if got := frameFailed("no answer within 10 seconds").Then(FrameNoOriginInScan).Reason; got != "HOPS couldn't reach it (no answer within 10 seconds)" {
		t.Errorf("another reason gained a step: %q", got)
	}
}

// A blocked address is said as what it is, never with a pointer to a Settings page that doesn't cover it (R2-2):
// in the Inside HOPS check's reason and on the tile's status badge.
func TestBlockedAddress_NamesNoSettingsPage(t *testing.T) {
	if frameBlocked != "HOPS never contacts this kind of address, for safety" {
		t.Errorf("check reason: %q", frameBlocked)
	}
	if shownBlocked != "Not checked: HOPS never contacts this kind of address, for safety." {
		t.Errorf("badge: %q", shownBlocked)
	}
	for _, s := range []string{frameBlocked, shownBlocked} {
		if strings.Contains(s, "Settings") {
			t.Errorf("names a Settings page: %q", s)
		}
	}
}

// A failure with no plain cause points to Settings › Logs, and the log has the line (IH-4).
func TestCheckFrame_LogsAFailureWithNoPlainCause(t *testing.T) {
	srv, _ := frameServer(t)
	c, _, _ := newTestChecker(t, `{"dashboards":[]}`)
	logs := captureLogs(t)
	got := c.CheckFrame(context.Background(), srv.URL+"/cut", testHOPS)
	if got.State != FrameUnknown || got.Reason != "HOPS couldn't connect to it (Settings › Logs has the technical reason, until HOPS next restarts)" {
		t.Fatalf("got %+v", got)
	}
	if line := logs.String(); !strings.Contains(line, "inside HOPS check") || !strings.Contains(line, srv.URL+"/cut") || !strings.Contains(line, "error=") {
		t.Errorf("log = %q", line)
	}
}

// Fix round 26 (owner): every reason HOPS couldn't check a site is in plain words, never a network term or a raw error
// ("connection refused", "reset", "unreachable"); the raw cause is in HOPS's log, once.
func TestFrameReasons_NoNetworkTerms(t *testing.T) {
	technical := regexp.MustCompile(`(?i)refused|reset|unreachable|dial|tcp|eof|errno|connect:`)
	for _, c := range []struct{ shown, want string }{ // shown: the badge's words for each cause (shownFail)
		{"no answer within 10 seconds", "HOPS couldn't reach it (no answer within 10 seconds)"},
		{"the name couldn't be found", "HOPS couldn't reach it (the name couldn't be found)"},
		{"the name couldn't be looked up", "HOPS couldn't reach it (the name couldn't be looked up)"},
		{shownRefused, "the site didn't answer, as nothing is listening at that address"},
		{shownReset, "the site cut the connection off before it answered"},
		{shownUnreachable, "HOPS can't reach that address from the computer it runs on"},
		{shownUnknown, frameNoCause},
	} {
		got := frameFailed(c.shown).Reason
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.shown, got, c.want)
		}
		if technical.MatchString(got) {
			t.Errorf("%q: a network term: %q", c.shown, got)
		}
	}
	for _, s := range []string{frameUnreadable, frameNotWeb, frameBadAddress, frameBlocked, frameRedirBlock, frameTooMany,
		frameRedirNotWeb, frameNoOrigin, frameNoCause} {
		if technical.MatchString(s) {
			t.Errorf("a network term: %q", s)
		}
	}
}

// A site where nothing listens: the reason says so plainly, and the raw cause is logged once.
func TestCheckFrame_NothingListeningIsSaidPlainlyAndLoggedOnce(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + ln.Addr().String() + "/"
	ln.Close()
	c, _, _ := newTestChecker(t, `{"dashboards":[]}`)
	logs := captureLogs(t)
	got := c.CheckFrame(context.Background(), addr, testHOPS)
	if got.State != FrameUnknown || got.Reason != "the site didn't answer, as nothing is listening at that address" {
		t.Fatalf("got %+v", got)
	}
	if n := strings.Count(logs.String(), "inside HOPS check"); n != 1 || !strings.Contains(logs.String(), "refused") {
		t.Errorf("logged %d times: %q", n, logs.String())
	}
}
