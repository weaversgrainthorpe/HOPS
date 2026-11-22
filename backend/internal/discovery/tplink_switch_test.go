package discovery

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"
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
