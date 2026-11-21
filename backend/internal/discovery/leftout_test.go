package discovery

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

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
		reason  string // when not listed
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
		{name: "405 with no body", handler: typed(405, "", ""), reason: "Answered, but not with a web page (405 Method Not Allowed)"},
		{name: "404", handler: func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, reason: "Answered, but not with a web page (404 Not Found)"},
		{name: "500", handler: html(500, "<html><head><title>Oops</title></head><body>broken</body></html>"), reason: "Answered, but not with a web page (500 Internal Server Error)"},
		{name: "JSON", handler: typed(200, "application/json", `{"status":"ok"}`), reason: leftOutData},
		{name: "SOAP fault", handler: typed(500, "text/xml", `<?xml version="1.0"?><SOAP-ENV:Envelope><SOAP-ENV:Body><SOAP-ENV:Fault/></SOAP-ENV:Body></SOAP-ENV:Envelope>`), reason: "Answered, but not with a web page (500 Internal Server Error)"},
		{name: "SOAP answer 200", handler: typed(200, "application/soap+xml", `<?xml version="1.0"?><env:Envelope/>`), reason: leftOutData},
		{name: "plain text", handler: typed(200, "text/plain", "pong"), reason: leftOutData},
		{name: "empty", handler: typed(200, "text/html", ""), reason: leftOutEmpty},
		{name: "a redirect to another host", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://elsewhere.example/", http.StatusFound)
		}, reason: fmt.Sprintf(leftOutRedirect, "http://elsewhere.example/")},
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
	byPort[rawPort] = site{name: "not HTTP", reason: leftOutNotHTTP}
	ports = append(ports, rawPort)

	o.probeHost(context.Background(), scanID, "127.0.0.1", ports, newPassiveHints(), nil)

	rows, err := store.ListResults(scanID)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[int]bool{}
	for _, r := range rows {
		listed[r.Port] = true
	}
	left, err := store.ListLeftOut()
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[int]string{}
	for _, l := range left {
		if l.ScanID != scanID || l.Host != "127.0.0.1" {
			t.Errorf("left out %+v: wrong scan or host", l)
		}
		reasons[l.Port] = l.Reason
	}
	for port, s := range byPort {
		switch {
		case s.listed && !listed[port]:
			t.Errorf("%s: not listed (left out: %q)", s.name, reasons[port])
		case s.listed && reasons[port] != "":
			t.Errorf("%s: also left out", s.name)
		case !s.listed && listed[port]:
			t.Errorf("%s: listed, want left out", s.name)
		case !s.listed && reasons[port] != s.reason:
			t.Errorf("%s: reason %q, want %q", s.name, reasons[port], s.reason)
		}
	}
}

// A web server's default page is left out with its reason, never dropped.
func TestHTTPFallback_DefaultPageLeftOutWithReason(t *testing.T) {
	snap := &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "text/html"}, Body: []byte("<html><title>Welcome to nginx!</title><body>Welcome to nginx!</body></html>")}
	hits := httpFallbackDetector{}.Run(context.Background(), &Probe{Host: "192.0.2.4", OpenPorts: []int{80}, HTTPResponses: map[int]*HTTPSnapshot{80: snap}})
	if len(hits) != 1 || hits[0].LeftOut != leftOutDefaultPage {
		t.Fatalf("hits = %+v", hits)
	}
}

// Diagnostics shows the latest reason per address and port, and not one a
// later scan listed.
func TestListLeftOut_LatestAndNotListedSince(t *testing.T) {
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
	must(store.InsertLeftOut(&LeftOut{ScanID: "s2", Host: "192.0.2.5", Port: 8000, Reason: "new"}))
	must(store.InsertLeftOut(&LeftOut{ScanID: "s1", Host: "192.0.2.6", Port: 80, Reason: "gone"}))
	// 192.0.2.6:80 is listed by a later scan.
	if _, err := store.db.Exec(`UPDATE scan_left_out SET created_at = '2020-01-01T00:00:00Z' WHERE host = '192.0.2.6'`); err != nil {
		t.Fatal(err)
	}
	must(store.InsertResult(&Result{ID: NewID(), ScanID: "s2", Host: "192.0.2.6", Port: 80, DetectorID: "core/http-fallback", Confidence: ConfidenceMedium, SuggestedName: "x", SuggestedURL: "http://192.0.2.6", CurateState: CuratePending}))
	ls, err := store.ListLeftOut()
	must(err)
	if len(ls) != 1 || ls[0].Reason != "new" || ls[0].ScanID != "s2" {
		t.Fatalf("left out = %+v", ls)
	}
	// Deleting the scan deletes its addresses left out.
	must(store.DeleteScan("s2"))
	ls, err = store.ListLeftOut()
	must(err)
	if len(ls) != 1 || ls[0].Reason != "old" {
		t.Fatalf("after delete = %+v", ls)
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
	_, store, _, rows := runFileCheckFor(t, addrs, nil)
	listed := map[int]bool{}
	for _, r := range rows {
		listed[r.Port] = true
	}
	if len(rows) != 2 || !listed[page] || !listed[box] {
		t.Fatalf("rows = %+v", rows)
	}
	left := leftOutOf(t, store)
	at := func(p int) string { return left[net.JoinHostPort("127.0.0.1", strconv.Itoa(p))] }
	if at(api) != leftOutData || at(text) != leftOutData || at(soap) != "Answered, but not with a web page (405 Method Not Allowed)" || len(left) != 3 {
		t.Errorf("left out = %v", left)
	}
}
