package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// hangUp drops the connection without an answer.
func hangUp(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if c, _, err := hj.Hijack(); err == nil {
			c.Close()
		}
	}
}

// partial sends a 200 that promises more body than it sends, then hangs up.
func partial(ct, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: %s\r\nContent-Length: 100000\r\n\r\n%s", ct, body)
		buf.Flush()
		c.Close()
	}
}

// Task 114: Discovery lists only web pages a person can open. A 2xx HTML
// page, a 401 or 403 sign-in page, a 401 asking for the browser's sign-in box
// and a redirect (same host and port) to a page are listed. A 405 with no
// body, a 404, a 500, JSON, a SOAP fault, plain text, an empty answer and a
// port that doesn't speak HTTP are not: each is kept, with its reason, for
// Diagnostics.
func TestHTTPFallback_OnlyWebPagesListed(t *testing.T) {
	type site struct {
		name    string
		handler http.HandlerFunc
		listed  bool
		why     scanfacts.LeftOut // when not listed
	}
	html := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}
	}
	typed := func(status int, ct, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}
	}
	sites := []site{
		{name: "200 HTML", handler: html(200, "<html><head><title>Node-RED</title></head><body>flows</body></html>"), listed: true},
		{name: "200 HTML sent as text/plain", handler: typed(200, "text/plain", "<!DOCTYPE html><html><body>app</body></html>"), listed: true},
		{name: "401 HTML sign-in page", handler: html(401, "<html><head><title>Sign in</title></head><body>form</body></html>"), listed: true},
		{name: "403 HTML sign-in page", handler: html(403, "<html><head><title>Jenkins</title></head><body>sign in</body></html>"), listed: true},
		{name: "401 with WWW-Authenticate", handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Basic realm="router"`)
			w.WriteHeader(401)
		}, listed: true},
		{name: "redirect to a page", handler: func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.Redirect(w, r, "/dashboard", http.StatusFound)
				return
			}
			html(200, "<html><head><title>Uptime Kuma</title></head><body>ok</body></html>")(w, r)
		}, listed: true},
		{name: "405 with no body", handler: typed(405, "", ""), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: 405}},
		{name: "404", handler: func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: 404}},
		{name: "500", handler: html(500, "<html><head><title>Oops</title></head><body>broken</body></html>"), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: 500}},
		{name: "JSON", handler: typed(200, "application/json", `{"status":"ok"}`), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutData}},
		{name: "SOAP fault", handler: typed(500, "text/xml", `<?xml version="1.0"?><SOAP-ENV:Envelope><SOAP-ENV:Body><SOAP-ENV:Fault/></SOAP-ENV:Body></SOAP-ENV:Envelope>`), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: 500}},
		{name: "SOAP answer 200", handler: typed(200, "application/soap+xml", `<?xml version="1.0"?><env:Envelope/>`), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutData}},
		{name: "plain text", handler: typed(200, "text/plain", "pong"), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutData}},
		{name: "empty", handler: typed(200, "text/html", ""), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutEmpty}},
		{name: "a redirect to another host", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://elsewhere.example:8443/login?state=secret&token=abc", http.StatusFound)
		}, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirect, Target: "elsewhere.example:8443"}},
		{name: "a redirect to a very long host is cut short", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://"+strings.Repeat("a", 300)+".example/", http.StatusFound)
		}, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirect, Target: strings.Repeat("a", maxTargetLen-1) + "…"}},
		{name: "a followed redirect that didn't answer", handler: func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.Redirect(w, r, "/login?next=secret", http.StatusFound)
				return
			}
			hangUp(w)
		}, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutRedirectDead, FetchFailure: scanfacts.FetchClosed}},
		{name: "two redirects", handler: func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/":
				http.Redirect(w, r, "/ui", http.StatusFound)
			case "/ui":
				http.Redirect(w, r, "/ui/", http.StatusFound)
			default:
				html(200, "<html><body>ui</body></html>")(w, r)
			}
		}, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutTwoHops}},
		{name: "a Bearer 401 from an API", handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="registry"`)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"errors":[{"code":"UNAUTHORIZED"}]}`)
		}, why: scanfacts.LeftOut{Reason: scanfacts.LeftOutStatus, HTTPCode: 401}},
		{name: "a Bearer 401 with a sign-in page", handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer`)
			html(401, "<html><head><title>Sign in</title></head><body>form</body></html>")(w, r)
		}, listed: true},
		{name: "a page that stopped partway, HTML so far", handler: partial("text/html", "<!DOCTYPE html><html><head><title>Grafana</title></head><body>"), listed: true},
		{name: "a body that stopped partway, not HTML", handler: partial("application/octet-stream", "\x00\x01binary"), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutUnfinished, FetchFailure: scanfacts.FetchClosed}},
		{name: "a web server's default page", handler: html(200, "<html><head><title>Welcome to nginx!</title></head><body>Welcome to nginx!</body></html>"), why: scanfacts.LeftOut{Reason: scanfacts.LeftOutDefaultPage}},
		{name: "HTML after a byte-order mark, sent as text/plain", handler: typed(200, "text/plain", "\ufeff<!DOCTYPE html><html><body>app</body></html>"), listed: true},
		{name: "a doctype and only a script, sent as text/plain", handler: typed(200, "text/plain", "<!DOCTYPE><script>location='/ui/'</script>"), listed: true},
	}

	o, store, _ := newLimitsOrchestrator(t)
	scanID := NewID()
	if _, err := store.CreateScan(scanID, "127.0.0.1/32", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	byPort := map[int]site{}
	var ports []int
	for _, s := range sites {
		srv := httptest.NewServer(s.handler)
		t.Cleanup(srv.Close)
		u, _ := url.Parse(srv.URL)
		port, _ := strconv.Atoi(u.Port())
		byPort[port] = s
		ports = append(ports, port)
	}
	// A port that is open but doesn't speak HTTP: it says hello and hangs up.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, "SSH-2.0-OpenSSH_9.6\r\n")
			c.Close()
		}
	}()
	rawPort := ln.Addr().(*net.TCPAddr).Port
	byPort[rawPort] = site{name: "not HTTP", why: scanfacts.LeftOut{Reason: scanfacts.LeftOutNotHTTP}}
	ports = append(ports, rawPort)

	startRunIn(t, o, scanID)
	o.probeHost(context.Background(), scanID, "127.0.0.1", ports, newPassiveHints(), nil)

	rows := sinkResults(t, o)
	listed := map[int]bool{}
	for _, r := range rows {
		listed[r.Port] = true
	}
	reasons := map[int]scanfacts.LeftOut{}
	for _, l := range sinkOf(t, o).snapshot().leftOut {
		if l.Host != "127.0.0.1" {
			t.Errorf("left out %+v: wrong host", l)
		}
		reasons[l.Port] = leftOutWhy(l)
	}
	for port, s := range byPort {
		why, left := reasons[port]
		switch {
		case s.listed && !listed[port]:
			t.Errorf("%s: not listed (left out: %+v)", s.name, why)
		case s.listed && left:
			t.Errorf("%s: also left out", s.name)
		case !s.listed && listed[port]:
			t.Errorf("%s: listed, want left out", s.name)
		case !s.listed && why != s.why:
			t.Errorf("%s: why %+v, want %+v", s.name, why, s.why)
		}
	}
}

// A web server's default page is left out with its reason, never dropped.
func TestHTTPFallback_DefaultPageLeftOutWithReason(t *testing.T) {
	snap := &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "text/html"}, Body: []byte("<html><title>Welcome to nginx!</title><body>Welcome to nginx!</body></html>")}
	hits := httpFallbackDetector{}.Run(context.Background(), &Probe{Host: "192.0.2.4", OpenPorts: []int{80}, HTTPResponses: map[int]*HTTPSnapshot{80: snap}})
	if len(hits) != 1 || hits[0].LeftOut == nil || *hits[0].LeftOut != (scanfacts.LeftOut{Reason: scanfacts.LeftOutDefaultPage}) {
		t.Fatalf("hits = %+v", hits)
	}
}

// Not listed is per scan: one scan's rows only, one per address, port and
// path (two of a file's sites behind one proxy are two rows), and they go
// with their scan.
func TestListLeftOut_PerScanByPath(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	for _, id := range []string{"s1", "s2"} {
		if _, err := store.CreateScan(id, "192.0.2.0/24", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(store.InsertLeftOut(&LeftOut{ScanID: "s1", Host: "192.0.2.5", Port: 8000, Reason: "old"}))
	must(store.InsertLeftOut(&LeftOut{ScanID: "s2", Host: "192.0.2.10", Port: 443, URL: "https://proxy.lan/metrics/", Reason: "Answered with data, not a web page"}))
	must(store.InsertLeftOut(&LeftOut{ScanID: "s2", Host: "192.0.2.10", Port: 443, URL: "https://proxy.lan/api/", Reason: "Answered with data, not a web page"}))
	must(store.InsertLeftOut(&LeftOut{ScanID: "s2", Host: "192.0.2.9", Port: 80, Reason: "first by address"}))
	ls, err := store.ListLeftOut("s2")
	must(err)
	if len(ls) != 3 || ls[0].Host != "192.0.2.9" || ls[1].URL != "https://proxy.lan/api/" || ls[2].URL != "https://proxy.lan/metrics/" {
		t.Fatalf("s2 = %+v", ls)
	}
	if n, err := store.CountLeftOut("s2"); err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	must(store.DeleteScan("s2"))
	if ls, err = store.ListLeftOut("s2"); err != nil || len(ls) != 0 {
		t.Fatalf("after delete = %+v, %v", ls, err)
	}
	if ls, _ = store.ListLeftOut("s1"); len(ls) != 1 || ls[0].Reason != "old" {
		t.Fatalf("s1 = %+v", ls)
	}
}

// Sites from a file keep the same rule: a page or a sign-in box is a row;
// JSON, a 405 and plain text are left out, each with its reason.
func TestFileCheck_OnlyWebPagesListed(t *testing.T) {
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><title>Grafana</title></html>")
	}))
	box := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(401)
	}))
	api := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	soap := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(405)
	}))
	text := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "pong")
	}))
	var addrs []FileAddress
	for _, p := range []int{page, box, api, soap, text} {
		addrs = append(addrs, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: p})
	}
	o, _, _, rows := runFileCheckFor(t, addrs, nil)
	listed := map[int]bool{}
	for _, r := range rows {
		listed[r.Port] = true
	}
	if len(rows) != 2 || !listed[page] || !listed[box] {
		t.Fatalf("rows = %+v", rows)
	}
	left := leftOutOf(t, o)
	at := func(p int) scanfacts.FileEntry { return left[net.JoinHostPort("127.0.0.1", strconv.Itoa(p))] }
	if at(api).Reason != scanfacts.LeftOutData || at(text).Reason != scanfacts.LeftOutData ||
		at(soap).Reason != scanfacts.LeftOutStatus || at(soap).HTTPCode != 405 || len(left) != 3 {
		t.Errorf("left out = %v", left)
	}
}

// M1: an open port whose web answer failed says why: it took too long, or
// its https set-up failed, else it isn't a web server.
func TestHTTPFallback_RootFailureSaysWhy(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, scanfacts.LeftOutNotHTTP},
		{context.DeadlineExceeded, scanfacts.LeftOutTimeout},
		{tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, scanfacts.LeftOutTLS},
		{errors.New(`malformed HTTP response "SSH-2.0-OpenSSH_9.6"`), scanfacts.LeftOutNotHTTP},
	} {
		p := &Probe{Host: "192.0.2.4", OpenPorts: []int{8443}, HTTPResponses: map[int]*HTTPSnapshot{}, rootErr: map[int]error{8443: c.err}}
		hits := httpFallbackDetector{}.Run(context.Background(), p)
		if len(hits) != 1 || hits[0].LeftOut == nil || *hits[0].LeftOut != (scanfacts.LeftOut{Reason: c.want}) {
			t.Errorf("%v: hits = %+v, want %q", c.err, hits, c.want)
		}
	}
}

// I3: a followed redirect's query (it may carry a token) is never stored,
// and a long target is cut short in the reason.
func TestFileCheck_RedirectQueryNeverStored(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/login?token=secret123", http.StatusFound)
			return
		}
		fmt.Fprint(w, "<html><title>Grafana</title></html>")
	}))
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	o, store, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	// Nothing the check wrote into the tables holds it, nor anything in the old copy.
	if d := sinkOf(t, o).snapshot(); strings.Contains(fmt.Sprintf("%+v %+v %+v", d.results, d.entries, d.leftOut), "secret") {
		t.Errorf("a query string was written: %+v %+v", d.results, d.entries)
	}
	var n int
	if err := store.db.QueryRow(`SELECT (SELECT COUNT(*) FROM scan_left_out WHERE reason LIKE '%secret%' OR url LIKE '%secret%')
		+ (SELECT COUNT(*) FROM scan_file_entries WHERE reason LIKE '%secret%' OR address LIKE '%secret%')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a query string was stored: %d, %v", n, err)
	}

	long := "another" + strings.Repeat("x", 300) + ".home.example"
	withFakeFileDNS(t, map[string][]string{long: {"127.0.0.1"}})
	other := loopSite(t, http.RedirectHandler("http://"+long+"/x?token=secret", http.StatusFound))
	o, _, _, _ = runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: other}}, nil)
	why := leftOutOf(t, o)[net.JoinHostPort("127.0.0.1", strconv.Itoa(other))]
	if why.Reason != scanfacts.FileOtherAddress || strings.Contains(why.Target, "secret") || !strings.HasSuffix(why.Target, "…") ||
		utf8.RuneCountInString(why.Target) > maxTargetLen {
		t.Errorf("reason = %+v", why)
	}
}

// I1 in Sites from a file: a page that stopped partway is listed when what
// arrived was HTML, and otherwise left out as a page that didn't finish
// loading, never as an empty one.
func TestFileCheck_PartialBody(t *testing.T) {
	page := loopSite(t, partial("text/html", "<!DOCTYPE html><html><head><title>Jellyfin</title></head><body>"))
	blob := loopSite(t, partial("application/octet-stream", "\x00\x01binary"))
	o, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: page}, {Scheme: "http", Host: "127.0.0.1", Port: blob}}, nil)
	if len(rows) != 1 || rows[0].Port != page || rows[0].Name != "Jellyfin" {
		t.Fatalf("rows = %+v", rows)
	}
	if why := leftOutOf(t, o)[net.JoinHostPort("127.0.0.1", strconv.Itoa(blob))]; why.Reason != scanfacts.LeftOutUnfinished || why.FetchFailure != scanfacts.FetchClosed {
		t.Errorf("reason = %+v", why)
	}
}

// M6: a web server's default page is left out from a file too, as in a scan.
func TestFileCheck_DefaultPageLeftOut(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Welcome to nginx!</title></head><body>Welcome to nginx!</body></html>")
	}))
	o, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why := leftOutOf(t, o)[net.JoinHostPort("127.0.0.1", strconv.Itoa(port))]; why.Reason != scanfacts.LeftOutDefaultPage {
		t.Errorf("reason = %+v", why)
	}
}
