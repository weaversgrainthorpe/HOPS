package discovery

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Task 159: Caddy's JSON config (what "caddy adapt" gives, or the admin API's
// /config/). Made-up file shaped like a real one: testdata/files/sources/caddy.json.

func TestCaddyJSONPairs(t *testing.T) {
	text := readFixture(t, "sources/caddy.json")
	got := pairTexts(proxyPairs(text))
	want := []string{
		"proxmox.example.com -> https://192.0.2.3:8006",
		"sonarr.example.com -> http://192.0.2.10:8989",
		"tv.example.com -> http://192.0.2.10:8989",
		"wiki.example.com -> http://[2001:db8::20]:3000",
	}
	if !slices.Equal(got, want) {
		t.Errorf("pairs = %q\nwant %q", got, want)
	}
	// ExtractAddresses gives the same pairs from its one reading of the file.
	if ex := ExtractAddresses(text); !slices.Equal(pairTexts(ex.Proxies), want) {
		t.Errorf("ExtractAddresses pairs = %q", pairTexts(ex.Proxies))
	}
}

// Only the routes' names and the addresses they forward to: no logger name,
// log writer, ACME issuer, e-mail, TLS subject, certificate file or admin
// address; no wildcard name, no placeholder.
func TestCaddyJSONAddressesOnlySites(t *testing.T) {
	ex := ExtractAddresses(readFixture(t, "sources/caddy.json"))
	got := hostPorts(ex)
	want := []string{
		"|proxmox.example.com|0|", "https|192.0.2.3|8006|",
		"|sonarr.example.com|0|", "|tv.example.com|0|", "http|192.0.2.10|8989|",
		"|wiki.example.com|0|", "http|2001:db8::20|3000|",
		"http|203.0.113.7|8080|",
	}
	if !slices.Equal(got, want) {
		t.Errorf("addresses = %q\nwant %q", got, want)
	}
	for _, a := range ex.Addresses {
		for _, bad := range []string{"log", "acme", "certs.", "localhost", "198.51.100.50", "*", "{"} {
			if strings.Contains(a.Host, bad) {
				t.Errorf("%q is not a site", a.Host)
			}
		}
	}
	if !slices.Equal(ex.Paths, []string{"/api"}) {
		t.Errorf("paths = %q", ex.Paths)
	}
	if ex.CaddyUnreadable || ex.NotRead != 0 {
		t.Errorf("extracted = %+v", ex)
	}
}

// A file meant as Caddy JSON that isn't valid JSON is said, and its text is
// still read the generic way; other JSON (no apps.http.servers) is not
// mistaken for Caddy's.
func TestCaddyJSONUnreadableSaid(t *testing.T) {
	text := readFixture(t, "sources/caddy.json")
	cut := text[:len(text)/2]
	ex := ExtractAddresses(cut)
	if !ex.CaddyUnreadable {
		t.Fatal("a cut-off Caddy JSON file isn't said")
	}
	if len(ex.Addresses) == 0 {
		t.Error("the text of an unreadable Caddy JSON file wasn't read")
	}
	if ex := ExtractAddresses(`{"apps": {"servers": []}, "url": "http://nas.lan:5000"}`); ex.CaddyUnreadable || len(ex.Addresses) != 1 {
		t.Errorf("other JSON: %+v", ex)
	}
	if ex := ExtractAddresses(readFixture(t, "sources/npm-export.json")); ex.CaddyUnreadable {
		t.Error("an Nginx Proxy Manager export taken for Caddy JSON")
	}
}

// End to end: one row per name, its upstream noted as behind the proxy; the
// wildcard route's upstream is checked as an address of its own; the groups
// add up to the addresses found.
func TestFileCheckCaddyJSONOneRowPerName(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "<title>%s</title>", strings.Split(r.Host, ".")[0])
	}))
	upA, upB, wild := closedPort(t), closedPort(t), closedPort(t)
	withFakeFileDNS(t, map[string][]string{"proxmox.home.example": {"127.0.0.1"}, "sonarr.home.example": {"127.0.0.1"}})
	text := fmt.Sprintf(`{"logging":{"logs":{"default":{"exclude":["http.log.access.log0"]}}},
"apps":{"http":{"servers":{"srv0":{"listen":[":443"],"routes":[
 {"match":[{"host":["proxmox.home.example"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"subroute","routes":[{"handle":[
   {"handler":"reverse_proxy","transport":{"protocol":"http","tls":{"insecure_skip_verify":true}},"upstreams":[{"dial":"127.0.0.1:%d"}]}]}]}]}]}]},
 {"match":[{"host":["sonarr.home.example"]}],"handle":[{"handler":"subroute","routes":[{"handle":[
   {"handler":"reverse_proxy","upstreams":[{"dial":"127.0.0.1:%d"},{"dial":"{http.request.host}:1"}]}]}]}]},
 {"match":[{"host":["*.home.example"]}],"handle":[{"handler":"subroute","routes":[{"handle":[
   {"handler":"reverse_proxy","upstreams":[{"dial":"127.0.0.1:%d"}]}]}]}]}
]}}},"tls":{"automation":{"policies":[{"issuers":[{"module":"acme","email":"admin@example.com"}]}]}}}}`, upA, upB, wild)
	ex := ExtractAddresses(text)
	if len(ex.Addresses) != 5 || len(ex.Proxies) != 2 {
		t.Fatalf("addresses = %q, pairs = %q", hostPorts(ex), pairTexts(ex.Proxies))
	}
	// The names have no port in the file; here they answer on the test site's port.
	for i, a := range ex.Addresses {
		if strings.HasSuffix(a.Host, ".home.example") {
			ex.Addresses[i].Port = port
		}
	}
	o, store, _ := newLimitsOrchestrator(t)
	_, _, sc, rows := submitPlanAndWait(t, o, store, PlanFromExtracted(ex))
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		want := fmt.Sprintf("127.0.0.1:%d", upA)
		if strings.HasPrefix(r.Host, "sonarr") {
			want = fmt.Sprintf("127.0.0.1:%d", upB)
		}
		behind, _ := r.RawFingerprint["behind"].([]interface{})
		if len(behind) != 1 || behind[0] != want {
			t.Errorf("%s: behind = %v, want [%s]", r.Host, r.RawFingerprint["behind"], want)
		}
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.Found != 5 || s.Rows != 2 || s.BehindProxy != 2 || s.NoAnswer != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if _, ok := reasonIn(t, store, sc.ID, FileGroupNoAnswer, fmt.Sprintf("http://127.0.0.1:%d", wild)); !ok {
		t.Error("the wildcard route's address isn't listed as not answering")
	}
}

// A huge or hostile Caddy JSON file never hangs or grows the work past the
// limits: routes nested far deeper than real ones, JSON nested deeper than
// Go reads, and one route with very many names and upstreams.
func TestCaddyJSONBounded(t *testing.T) {
	const size = 5 << 20
	nested := func(levels int) string {
		open := `{"handle":[{"handler":"subroute","routes":[`
		return `{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":["deep.example.com"]}],"handle":[{"handler":"subroute","routes":[` +
			strings.Repeat(open, levels) +
			`{"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.1:80"}]}]}` +
			strings.Repeat(`]}]}`, levels) + `]}]}]}}}}}`
	}
	wide := func() string {
		var b strings.Builder
		b.WriteString(`{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":[`)
		for i := 0; b.Len() < size/2; i++ {
			fmt.Fprintf(&b, `"n%d.example.com",`, i)
		}
		b.WriteString(`"last.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[`)
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, `{"dial":"192.0.%d.%d:80"},`, i/250%250, i%250)
		}
		b.WriteString(`{"dial":"192.0.2.1:80"}]}]}]}}}}}`)
		return b.String()
	}
	cases := map[string]string{
		"routes nested 2,000 deep":       nested(2000),
		"JSON nested 5 MB deep, cut off": strings.Repeat(`{"apps":{"servers":`, size/19+1)[:size],
		"one route, very many names":     wide(),
	}
	for name, text := range cases {
		start := time.Now()
		ex := ExtractAddresses(text)
		if d := time.Since(start); d > 30*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		if len(ex.Proxies) > maxProxyPairs || len(ex.Addresses) > maxFileAddresses {
			t.Errorf("%s: %d pairs, %d addresses: over the limits", name, len(ex.Proxies), len(ex.Addresses))
		}
		switch name {
		case "routes nested 2,000 deep":
			// Past maxCaddyJSONDepth the upstream isn't reached; the name still is.
			if len(ex.Proxies) != 0 || !slices.Contains(hostPorts(ex), "|deep.example.com|0|") {
				t.Errorf("%s: %q %q", name, hostPorts(ex), pairTexts(ex.Proxies))
			}
		case "JSON nested 5 MB deep, cut off":
			if !ex.CaddyUnreadable {
				t.Errorf("%s: not said", name)
			}
		case "one route, very many names":
			if len(ex.Proxies) == 0 || ex.NotRead == 0 {
				t.Errorf("%s: %d pairs, %d not read", name, len(ex.Proxies), ex.NotRead)
			}
		}
	}
}
