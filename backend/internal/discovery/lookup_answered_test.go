package discovery

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"strings"
	"testing"
)

// Task 5.A8b, W1: an address that answers with a redirect to a place where nothing listens is said as sending
// visitors there, with that place's port, never as "Couldn't reach" the address itself (which answered).
func TestLookup_RedirectToADownPlaceSaysWhere(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "http://" + l.Addr().String()
	_ = l.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, down+"/", http.StatusFound)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	r := lookupOf(t, srv.URL+"/", LookupDeps{})
	port := down[strings.LastIndex(down, ":")+1:]
	want := addr + " sends visitors to " + down + " (port " + port + "), which didn't answer (nothing is listening at " +
		"that address); check that the service at that address is running"
	if r.Reached || !r.Answered || r.Error != want || r.Address != addr {
		t.Errorf("redirect to a down place:\n got %+v\nwant answered, %q", r, want)
	}
}

// Task 6.1, R5-4: each cause has its own words and its own thing to check, the tile's status words: a place that
// answered is never said not to have, and a name that isn't there is never "check that the service is running".
func TestLookup_RedirectSaysWhyThePlaceDidNotOpen(t *testing.T) {
	refusal, err := net.Listen("tcp", "127.0.0.1:0") // refuses every secure hello with a TLS alert
	if err != nil {
		t.Fatal(err)
	}
	defer refusal.Close()
	go func() {
		for {
			c, err := refusal.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 4096))
			_, _ = c.Write([]byte("\x15\x03\x03\x00\x02\x02\x28"))
			_ = c.Close()
		}
	}()
	plain := httptest.NewServer(page(200, "<title>Family Photos</title>"))
	defer plain.Close()
	plainAt := strings.TrimPrefix(plain.URL, "http://")
	names := func(_ context.Context, host string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: host == "gone.example.lan"}
	}
	for _, c := range []struct{ to, want string }{
		{"http://gone.example.lan", "http://gone.example.lan (port 80), which has a name that couldn't be found; check the address " +
			"the site sends visitors to, in the site's own settings"},
		{"https://unasked.example.lan", "https://unasked.example.lan (port 443), which has a name that couldn't be looked up; check " +
			"that the computer HOPS runs on can look up names"},
		{"https://" + plainAt, "https://" + plainAt + " (port " + plainAt[strings.LastIndex(plainAt, ":")+1:] + "), which answers, but " +
			"not over https; check the address the site sends visitors to, in the site's own settings"},
		{"https://" + refusal.Addr().String(), "https://" + refusal.Addr().String() + " (port " +
			refusal.Addr().String()[strings.LastIndex(refusal.Addr().String(), ":")+1:] + "), which answers, but HOPS couldn't set up " +
			"a secure (https) connection to it; check the address the site sends visitors to, in the site's own settings"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, c.to+"/", http.StatusFound)
		}))
		r := lookupOf(t, srv.URL+"/", LookupDeps{Lookup: names})
		srv.Close()
		if want := strings.TrimPrefix(srv.URL, "http://") + " sends visitors to " + c.want; r.Reached || !r.Answered || r.Error != want {
			t.Errorf("sent to %s (reached %v, answered %v):\n got %q\nwant %q", c.to, r.Reached, r.Answered, r.Error, want)
		}
	}
}

// A redirect to a place that answers is reached, as before.
func TestLookup_RedirectToAnUpPlaceIsReached(t *testing.T) {
	up := httptest.NewServer(page(200, "<title>Recipe Box</title>"))
	defer up.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, up.URL+"/app/", http.StatusFound)
	}))
	defer srv.Close()
	r := lookupOf(t, srv.URL+"/", LookupDeps{})
	if !r.Reached || r.Answered || r.Name != "Recipe Box" {
		t.Errorf("redirect to an up place: %+v, want reached and named", r)
	}
}

// A direct address where nothing listens is not reached, and says its own port (Address).
func TestLookup_DirectDownAddressKeepsItsPort(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	r := lookupOf(t, "http://"+addr+"/", LookupDeps{})
	if r.Reached || r.Answered || r.Address != addr ||
		r.Error != "nothing is listening at that address; check that the service is running, and the port in the address" {
		t.Errorf("direct down: %+v", r)
	}
}

// plainOnlyListener serves plain http, but hangs up on a connection that starts with a secure hello (a TLS
// record, 0x16), as many small services do (Python's http.server answers it with no status line at all).
func plainOnlyListener(t *testing.T, h http.Handler) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	plain := make(chan net.Conn)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				close(plain)
				return
			}
			go func() {
				br := bufio.NewReader(c)
				b, err := br.Peek(1)
				if err != nil || b[0] == 0x16 {
					_, _ = c.Write([]byte("<html>Bad request</html>"))
					_ = c.Close()
					return
				}
				plain <- &peeked{Conn: c, r: br}
			}()
		}
	}()
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(&chanListener{ch: plain, addr: l.Addr()}) }()
	t.Cleanup(func() { _ = l.Close(); _ = srv.Close() })
	return l.Addr().String()
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p *peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

type chanListener struct {
	ch   chan net.Conn
	addr net.Addr
}

func (l *chanListener) Accept() (net.Conn, error) {
	c, ok := <-l.ch
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l *chanListener) Close() error   { return nil }
func (l *chanListener) Addr() net.Addr { return l.addr }

// Task 5.A8b, W3: HOPS put https:// in front of 127.0.0.1:3000 and the service answers plain http, but answers a
// secure hello with something that isn't one: it answered, so the words say so and say to start with http://.
func TestLookup_PlainHTTPServiceAnswered(t *testing.T) {
	addr := plainOnlyListener(t, page(200, "<title>Family Photos</title>"))
	r := lookupOf(t, "https://"+addr+"/", LookupDeps{})
	if r.Reached || !r.Answered || r.Error != addr+" answered, but not over https; start the address with http://" {
		t.Errorf("plain http service asked over https: %+v", r)
	}
	// The same address over http:// is reached.
	if r := lookupOf(t, "http://"+addr+"/", LookupDeps{}); !r.Reached || r.Name != "Family Photos" {
		t.Errorf("over http: %+v", r)
	}
}

// Can't reach, reached but refused, and reached but not over https stay apart: a secure server that refuses the
// handshake, and answers nothing over http either, is "couldn't set up the secure connection", never "answered".
func TestLookup_SecureRefusalIsNotPlainHTTP(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			// As a real server does, it reads what it was sent before it refuses: hanging up on something unread
			// resets the connection, and Windows then throws the refusal away too.
			_, _ = c.Read(make([]byte, 4096))
			_, _ = c.Write([]byte("\x15\x03\x03\x00\x02\x02\x28")) // a TLS alert: handshake failure
			_ = c.Close()
		}
	}()
	r := lookupOf(t, "https://"+l.Addr().String()+"/", LookupDeps{})
	if r.Reached || r.Answered || !strings.HasPrefix(r.Error, "the secure (https) connection could not be set up") {
		t.Errorf("secure refusal: %+v", r)
	}
}

// The second try over http:// goes out in the clear, so it asks only for "/": a key, a path or a user name in an
// https:// address isn't sent with it.
func TestLookup_PlainTryCarriesNothingOfTheAddress(t *testing.T) {
	requests := make(chan string, 8)
	addr := plainOnlyListener(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := httputil.DumpRequest(r, true)
		if err != nil {
			t.Error(err)
		}
		requests <- string(b)
	}))
	r := lookupOf(t, "https://keyuser:keypass@"+addr+"/keypath/page?apikey=keyvalue#keyfragment", LookupDeps{})
	if !r.Answered || r.Reached {
		t.Fatalf("not told as a plain http service: %+v", r)
	}
	select {
	case got := <-requests:
		if !strings.HasPrefix(got, "GET / HTTP/1.1\r\n") || strings.Contains(got, "key") || strings.Contains(got, "Authorization") {
			t.Errorf("the try over http:// asked:\n%s", got)
		}
	default:
		t.Fatal("nothing was asked over http://")
	}
	if len(requests) != 0 {
		t.Errorf("asked over http:// more than once: %s", <-requests)
	}
}
