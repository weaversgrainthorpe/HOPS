package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Task 121: TP-Link switches were named "TP-Link Deco". The pages below are
// real (testdata/files/tplink-*.html), with nothing private in them.

func readTPFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/files/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func firingOn(p *Probe) []string {
	var ids []string
	for _, d := range coreDetectors() {
		if len(d.Run(context.Background(), p)) > 0 {
			ids = append(ids, d.ID())
		}
	}
	sort.Strings(ids)
	return ids
}

func TestTPLinkDecoNamedFromItsWebApp(t *testing.T) {
	root := fxResp{body: readTPFile(t, "tplink-deco-root.html")}
	f := fixture{name: "deco", port: 443, root: root, paths: map[string]fxResp{
		"/webpages/index.html": {body: readTPFile(t, "tplink-deco-webpages-index.html")},
		"/webpages/login.html": {status: 404, body: "not found"},
	}}
	ids, hits := firing(t, f)
	if strings.Join(ids, ",") != "core/tplink-deco" {
		t.Fatalf("fired %v, want only core/tplink-deco", ids)
	}
	if hits["core/tplink-deco"].SuggestedName != "TP-Link Deco" {
		t.Errorf("named %q", hits["core/tplink-deco"].SuggestedName)
	}
}

func TestTPLinkSwitchNotDeco(t *testing.T) {
	// The switch answers 200 with its sign-in page at every path.
	for _, page := range []string{"tplink-switch-root.html", "tplink-switch-any-path.html"} {
		body := readTPFile(t, page)
		for _, port := range []int{80, 443} {
			p := &Probe{
				Host: fxHost, OpenPorts: []int{port},
				HTTPResponses: map[int]*HTTPSnapshot{port: fxResp{body: body}.snap()},
				HTTP: func(context.Context, int, string) (*HTTPSnapshot, error) {
					return fxResp{body: body}.snap(), nil
				},
			}
			ids := firingOn(p)
			if strings.Join(ids, ",") != "core/tplink-switch" {
				t.Errorf("%s on %d: fired %v, want only core/tplink-switch", page, port, ids)
			}
			for _, d := range coreDetectors() {
				for _, h := range d.Run(context.Background(), p) {
					if h.SuggestedName != "TP-Link switch" || h.Category != CategoryNetwork {
						t.Errorf("%s: %q in %q", page, h.SuggestedName, h.Category)
					}
				}
			}
		}
	}
}

// A page that only mentions TP-Link in a footer is not a TP-Link device.
func TestTPLinkBrandAloneNamesNothing(t *testing.T) {
	body := `<html><head><title>Status</title></head><body>` + strings.Repeat("x", 300) +
		`<p>Copyright TP-Link Corporation Limited. <a href="http://www.tp-link.com">tp-link.com</a></p></body></html>`
	f := fixture{name: "footer", port: 80, root: fxResp{body: body}}
	if ids, _ := firing(t, f); len(ids) != 0 {
		t.Fatalf("brand-only page fired %v", ids)
	}
	snap := fxResp{body: body}.snap()
	p := &Probe{Host: fxHost, OpenPorts: []int{80}, HTTPResponses: map[int]*HTTPSnapshot{80: snap}}
	hits := httpFallbackDetector{}.Run(context.Background(), p)
	if len(hits) != 1 || hits[0].SuggestedName != "Status" {
		t.Fatalf("general naming gave %+v", hits)
	}
}

// Task 131: OPNsense's web page on a port the admin chose (title "Login |
// OPNsense", Server: OPNsense) is named OPNsense, Network, High.
func TestOPNsenseOnAnyPort(t *testing.T) {
	page := fxResp{
		headers: map[string]string{"Server": "OPNsense"},
		body:    html("Login | OPNsense", `<form method="post"><input name="usernamefld"></form>`),
	}
	for _, port := range []int{8443, 9443, 4443} {
		ids, hits := firing(t, fixture{name: "opnsense", port: port, root: page})
		if strings.Join(ids, ",") != "core/opnsense" {
			t.Fatalf("port %d fired %v, want only core/opnsense", port, ids)
		}
		h := hits["core/opnsense"]
		if h.SuggestedName != "OPNsense" || h.Category != CategoryNetwork || h.Confidence != ConfidenceHigh || h.Port != port {
			t.Errorf("port %d: %+v", port, h)
		}
	}
	// Off the listed ports only the header counts: a page that merely
	// mentions OPNsense (a dashboard tile) is not it.
	mention := fxResp{body: html("Home", `<a href="https://x.example/">OPNsense</a>`)}
	if ids, _ := firing(t, fixture{name: "mention", port: 9443, root: mention}); len(ids) != 0 {
		t.Errorf("a page that only mentions OPNsense fired %v", ids)
	}
}

// The same through a real local TLS server on a non-443 port, read the way a
// scan reads it.
func TestOPNsenseOverTLSOnOddPort(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "OPNsense")
		_, _ = w.Write([]byte(html("Login | OPNsense", "")))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tlsExpectedPorts[port] = true
	defer delete(tlsExpectedPorts, port)
	snap, err := httpGetProbe(context.Background(), "127.0.0.1", port, "/", true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p := &Probe{Host: "127.0.0.1", OpenPorts: []int{port}, HTTPResponses: map[int]*HTTPSnapshot{port: snap},
		HTTP: func(context.Context, int, string) (*HTTPSnapshot, error) { return nil, context.Canceled }}
	if ids := firingOn(p); strings.Join(ids, ",") != "core/opnsense" {
		t.Fatalf("fired %v", ids)
	}
}
