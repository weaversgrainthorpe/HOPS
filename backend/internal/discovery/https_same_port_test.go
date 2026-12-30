package discovery

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// bothSchemes is a made-up server that speaks http and https on one port of 127.0.0.1, as Cockpit does: it tells them
// apart by a connection's first byte. https false: a secure connection is dropped.
func bothSchemes(t *testing.T, https bool, h http.HandlerFunc) int {
	t.Helper()
	ts := httptest.NewTLSServer(nil)
	cfg := &tls.Config{Certificates: ts.TLS.Certificates}
	ts.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	t.Cleanup(func() { srv.Close() })
	go srv.Serve(bothListener{ln, cfg, https})
	return ln.Addr().(*net.TCPAddr).Port
}

type bothListener struct {
	net.Listener
	cfg   *tls.Config
	https bool
}

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c peekedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

func (l bothListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		pc := peekedConn{c, bufio.NewReader(c)}
		first, err := pc.r.Peek(1)
		switch {
		case err != nil: // the port try, which sends nothing
		case first[0] != 0x16:
			return pc, nil
		case l.https:
			return tls.Server(pc, l.cfg), nil
		}
		c.Close()
	}
}

// Task 9.11, A11-02: a port whose plain http answer sends visitors to https on that same port (Cockpit's 9090, many
// others) is asked again over https, and stays https for the app checks, the row's address and the web-page rule.
func TestScanAsksAgainOverHTTPSOnTheSamePort(t *testing.T) {
	toHTTPS := func(then http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil {
				http.Redirect(w, r, "https://"+r.Host+r.URL.Path, http.StatusMovedPermanently)
				return
			}
			then(w, r)
		}
	}
	page := func(title string) http.HandlerFunc {
		return toHTTPS(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "<html><head><title>"+title+"</title></head><body>x</body></html>")
		})
	}
	known, unknown := bothSchemes(t, true, page("Made-up Cockpit")), bothSchemes(t, true, page("Workshop"))
	broken := bothSchemes(t, false, page("Never seen"))
	loop := bothSchemes(t, true, toHTTPS(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/", http.StatusFound)
	}))

	o, _ := newLimitsOrchestrator(t)
	scanID := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1/32", Intensity: IntensityLight})
	det := httpFingerprintDetector{id: "core/made-up", name: "Made-up", ports: []int{known}, titleContains: []string{"Made-up Cockpit"}}
	o.probeHost(context.Background(), scanID, "127.0.0.1", []int{known, unknown, broken, loop}, newPassiveHints(), []Detector{det})

	got := map[int]string{}
	for _, r := range sinkResults(t, o) {
		got[r.Port] = r.Detector + " " + r.URL
	}
	if want := fmt.Sprintf("core/made-up https://127.0.0.1:%d/", known); got[known] != want {
		t.Errorf("the known app: %q, want %q", got[known], want)
	}
	if want := fmt.Sprintf("core/http-fallback https://127.0.0.1:%d", unknown); !strings.HasPrefix(got[unknown], want) {
		t.Errorf("the other page: %q, want %q", got[unknown], want)
	}
	// A port still not listed says why, truly: https gave no answer; it is never "keeps sending visitors to another
	// page", nor another address, for http to https on the port itself.
	why := map[int]scanfacts.LeftOut{}
	for _, l := range sinkLeftOut(t, o) {
		why[l.Port] = leftOutWhy(l)
	}
	if want := (scanfacts.LeftOut{Reason: scanfacts.LeftOutNotHTTP}); why[broken] != want {
		t.Errorf("https that doesn't answer: %+v, want %+v", why[broken], want)
	}
	// Https that sends visitors back to http: a true loop.
	if why[loop].Reason != scanfacts.LeftOutTwoHops {
		t.Errorf("a loop: %+v", why[loop])
	}
	if len(got) != 2 || len(why) != 2 {
		t.Errorf("listed %v, left out %v", got, why)
	}
}

// Synology's DSM and others speak https on 5001: it is asked over https first.
func TestPort5001IsAskedOverHTTPS(t *testing.T) {
	if !isTLSExpectedPort(5001) {
		t.Error("5001 is asked over plain http")
	}
}
