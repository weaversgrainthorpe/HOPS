package discovery

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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
	if ex := ExtractAddresses(`{"apps": {"servers": []}, "url": "http://nas.lan:5000"}`); ex.CaddyUnreadable || ex.JSONUnreadable || len(ex.Addresses) != 1 {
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
   {"handler":"reverse_proxy","transport":{"protocol":"http","tls":{"insecure_skip_verify":true}},"upstreams":[{"dial":"192.0.2.77:%d"}]}]}]}]}]}]},
 {"match":[{"host":["sonarr.home.example"]}],"handle":[{"handler":"subroute","routes":[{"handle":[
   {"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.77:%d"},{"dial":"{http.request.host}:1"}]}]}]}]},
 {"match":[{"host":["*.home.example"]}],"handle":[{"handler":"subroute","routes":[{"handle":[
   {"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.77:%d"}]}]}]}]}
]}}},"tls":{"automation":{"policies":[{"issuers":[{"module":"acme","email":"admin@example.com"}]}]}}}}`, upA, upB, wild)
	ex := testSitesAt(ExtractAddresses(text))
	if len(ex.Addresses) != 5 || len(ex.Proxies) != 2 {
		t.Fatalf("addresses = %q, pairs = %q", hostPorts(ex), pairTexts(ex.Proxies))
	}
	// The names have no port in the file; here they answer on the test site's port.
	for i, a := range ex.Addresses {
		if strings.HasSuffix(a.Host, ".home.example") {
			ex.Addresses[i].Port = port
		}
	}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, PlanFromExtracted(ex))
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		want := fmt.Sprintf("127.0.0.1:%d", upA)
		if strings.HasPrefix(r.Host, "sonarr") {
			want = fmt.Sprintf("127.0.0.1:%d", upB)
		}
		behind := r.Behind
		if len(behind) != 1 || behind[0] != want {
			t.Errorf("%s: behind = %v, want [%s]", r.Host, r.Behind, want)
		}
	}
	n := notesOf(t, o)
	if s := n.Summary; s.Found != 5 || s.Rows != 2 || s.BehindProxy != 2 || s.NoAnswer != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if _, ok := reasonIn(t, o, FileGroupNoAnswer, fmt.Sprintf("http://127.0.0.1:%d", wild)); !ok {
		t.Error("the wildcard route's address isn't listed as not answering")
	}
}

// A huge or hostile Caddy JSON file never hangs or grows the work past the
// limits: JSON nested deeper or holding more pieces than a real proxy file
// is refused in plain words (before it is decoded); routes nested deeper
// than HOPS follows are counted; one route with very many names and
// upstreams is read within the caps, and what is past them is counted.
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
		for i := 0; i < 100_000; i++ {
			fmt.Fprintf(&b, `"n%d.example.com",`, i)
		}
		b.WriteString(`"last.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[`)
		for i := 0; i < 1500; i++ {
			fmt.Fprintf(&b, `{"dial":"192.0.%d.%d:80"},`, i/250%250, i%250)
		}
		b.WriteString(`{"dial":"192.0.2.1:80"}]}]}]}}}}}`)
		return b.String()
	}
	manyPieces := `{"apps":{"http":{"servers":{"s":{"routes":[` + strings.Repeat(`{},`, size/3) + `{}]}}}}}`
	// oneValue: Caddy's JSON config with one route, and one more value n bytes long.
	oneValue := func(n int) string {
		return `{"apps":{"http":{"servers":{"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["a.example.com"]}],` +
			`"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.1:80"}]}]}]}}}},"x":"` + strings.Repeat("a", n) + `"}`
	}
	cases := map[string]string{
		"routes nested 40 deep":          nested(40),
		"JSON nested 70 routes deep":     nested(70),
		"5 MB of empty routes":           manyPieces,
		"JSON nested 5 MB deep, cut off": strings.Repeat(`{"apps":{"servers":`, size/19+1)[:size],
		"one route, very many names":     wide(),
		// c2c: decoding copies a value, so one as big as the file is refused; one just under the limit is read.
		"one value of 5 MB":              oneValue(size),
		"one value just under the limit": oneValue(maxJSONValueBytes - 2),
	}
	for name, text := range cases {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		ex := ExtractAddresses(text)
		d := time.Since(start)
		runtime.ReadMemStats(&after)
		if d > 30*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		if len(ex.Proxies) > maxProxyPairs || len(ex.Addresses) > maxFileAddresses {
			t.Errorf("%s: %d pairs, %d addresses: over the limits", name, len(ex.Proxies), len(ex.Addresses))
		}
		switch name {
		case "routes nested 40 deep":
			// Past maxCaddyJSONDepth the upstream isn't reached (counted); the name still is.
			if len(ex.Proxies) != 0 || ex.ProxyTooDeep != 1 || !slices.Contains(hostPorts(ex), "|deep.example.com|0|") {
				t.Errorf("%s: %q %q, too deep %d", name, hostPorts(ex), pairTexts(ex.Proxies), ex.ProxyTooDeep)
			}
		case "one value of 5 MB":
			if ex.Refused != jsonTooLongText || !strings.Contains(jsonTooLongText, "longer than 1 MB") {
				t.Errorf("%s: refused = %q", name, ex.Refused)
			}
		case "one value just under the limit":
			if ex.Refused != "" || !slices.Contains(pairTexts(ex.Proxies), "a.example.com -> http://192.0.2.1:80") {
				t.Errorf("%s: refused = %q, pairs %q", name, ex.Refused, pairTexts(ex.Proxies))
			}
		case "JSON nested 70 routes deep":
			if ex.Refused != jsonTooDeepText {
				t.Errorf("%s: refused = %q", name, ex.Refused)
			}
		case "5 MB of empty routes":
			// Refused before it is decoded: far less memory than decoding it would take.
			if ex.Refused != jsonTooManyText {
				t.Errorf("%s: refused = %q", name, ex.Refused)
			}
			if got := after.TotalAlloc - before.TotalAlloc; got > 3*size {
				t.Errorf("%s: %d bytes allocated, more than reading it once", name, got)
			}
		case "JSON nested 5 MB deep, cut off":
			if !ex.JSONUnreadable || ex.CaddyUnreadable {
				t.Errorf("%s: json %v caddy %v", name, ex.JSONUnreadable, ex.CaddyUnreadable)
			}
		case "one route, very many names":
			// The 10,000 pairs are 10 names × the first 1,000 upstreams: the
			// other 99,991 names and 500 distinct upstreams (the last dial
			// repeats one) are counted, each once.
			if len(ex.Proxies) != maxProxyPairs || ex.NotRead == 0 || ex.ProxyNotPaired != (100_001-10)+(1500-1000) {
				t.Errorf("%s: %d pairs, %d not read, %d not paired", name, len(ex.Proxies), ex.NotRead, ex.ProxyNotPaired)
			}
		}
	}
}

// Fix round (review 1): only a file with Caddy's markers in their places is
// said to be Caddy's; other broken JSON is said as JSON; a Caddyfile's global
// block and a TOML table are not JSON at all.
func TestJSONUnreadableWords(t *testing.T) {
	for _, tc := range []struct {
		name, text  string
		caddy, json bool
	}{
		{"broken Caddy JSON", `{"apps": {"http": {"servers": {"srv0": {"routes": [`, true, false},
		{"broken other JSON naming apps and servers", `{"apps": ["a"], "servers": [{"url": "http://nas.lan:5000"}`, false, true},
		{"broken NPM export", `[{"domain_names":["nas.example.com"],"forward_host":"192.0.2.40"`, false, true},
		{"JSON lines", "{\"url\": \"http://nas.lan:5000\"}\n{\"url\": \"http://pi.lan\"}\n", false, true},
		{"Caddyfile", "{\n\temail admin@example.com\n}\nnas.example.com {\n\treverse_proxy 192.0.2.4:5000\n}\n", false, false},
		{"TOML", "[[http.services.wiki.loadBalancer.servers]]\n  url = \"http://192.0.2.31:8080\"\n", false, false},
		{"valid other JSON", `{"apps": {"http": {}}, "url": "http://nas.lan:5000"}`, false, false},
	} {
		ex := ExtractAddresses(tc.text)
		if ex.CaddyUnreadable != tc.caddy || ex.JSONUnreadable != tc.json {
			t.Errorf("%s: caddy %v json %v, want %v %v", tc.name, ex.CaddyUnreadable, ex.JSONUnreadable, tc.caddy, tc.json)
		}
	}
}

// Fix round (review 3): a route's names are capped after the ones that
// aren't names (wildcards) are dropped, and names past the cap are counted.
func TestProxyNamesCappedAfterDroppingNonNames(t *testing.T) {
	hosts := func(n int, f string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, `"`+f+`",`, i)
		}
		return b.String()
	}
	route := func(h string) string {
		return `{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":[` + h +
			`"last.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.1:80"}]}]}]}}}}}`
	}
	ex := ExtractAddresses(route(hosts(maxProxyPerBlock, "*.w%d.example.com")))
	if !slices.Contains(pairTexts(ex.Proxies), "last.example.com -> http://192.0.2.1:80") || ex.ProxyNotPaired != 0 {
		t.Errorf("after %d wildcards: %q, not paired %d", maxProxyPerBlock, pairTexts(ex.Proxies), ex.ProxyNotPaired)
	}
	ex = ExtractAddresses(route(hosts(maxProxyPerBlock+4, "n%d.example.com")))
	if len(ex.Proxies) != maxProxyPerBlock || ex.ProxyNotPaired != 5 {
		t.Errorf("%d pairs, not paired %d; want %d and 5", len(ex.Proxies), ex.ProxyNotPaired, maxProxyPerBlock)
	}
}

// Phase 3.7c d3b: a site name forwarded only to container names, localhost,
// placeholders or unix sockets is counted (ProxyNoAddress: checked by its name
// only), in a Caddyfile and in Caddy JSON alike; one that also forwards to an
// address HOPS can open is paired instead, never counted.
func TestNamesForwardedOnlyToContainersOrThisComputerAreCounted(t *testing.T) {
	caddyfile := `sonarr.example.com {
	reverse_proxy sonarr:8989
}
films.example.com {
	reverse_proxy /api/* @local {
		to http://radarr:7878 localhost:7879 unix//run/radarr.sock {http.request.host}:80
	}
}
again.example.com {
	reverse_proxy sonarr:8989 192.0.2.5:80
}
`
	if ex := ExtractAddresses(caddyfile); ex.ProxyNoAddress != 2 || len(ex.Proxies) != 1 {
		t.Errorf("Caddyfile: by name only %d, pairs %q; want 2 (sonarr, films), 1 pair (again)", ex.ProxyNoAddress, pairTexts(ex.Proxies))
	}
	caddyJSON := `{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":["a.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[
		{"dial":"sonarr:8989"},{"dial":"localhost:9000"},{"dial":"{http.request.host}:80"},{"dial":"unix//run/x.sock"},{"dial":"192.0.2.6:80"}]}]},
		{"match":[{"host":["b.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"sonarr:8989"},{"dial":"localhost:9000"}]}]}]}}}}}`
	if ex := ExtractAddresses(caddyJSON); ex.ProxyNoAddress != 1 || len(ex.Proxies) != 1 {
		t.Errorf("Caddy JSON: by name only %d, pairs %q; want 1 (b), 1 pair (a)", ex.ProxyNoAddress, pairTexts(ex.Proxies))
	}
	if ex := ExtractAddresses(readFixture(t, "sources/caddy.json")); ex.ProxyNoAddress != 0 {
		t.Errorf("fixture: by name only %d", ex.ProxyNoAddress)
	}
}

// Fix round (review 6): the results page says a JSON file couldn't be read
// in the same words as the upload's answer (tenet 12).
func TestJSONUnreadableWordsMatchThePage(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "settings", "fileSites.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{FileCaddyUnreadableText, FileJSONUnreadableText} {
		if !strings.Contains(string(b), w) {
			t.Errorf("fileSites.ts doesn't say, word for word: %q", w)
		}
	}
}

// readOnlyBytes (c2b) lets the JSON reader look at the text's own bytes, never a copy (a file may be 200 MB). c2c:
// that is safe only while nothing writes to them. Here the text is a constant, which Go keeps in memory the process
// may not write: a write by json.Valid, json.Unmarshal or jsonTooBig would stop the test binary, not pass. The
// escapes make the decoder unquote strings, the one place it might have worked in place. A text built at run time is
// compared before and after.
const readOnlyCaddyJSON = `{"apps":{"http":{"servers":{"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["café.example.com","a\"b.example.com"]}],` +
	`"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.1:80"}]}],"note":"tab\there\nline \\ slash \/ 😀"}]}}}}}`

const readOnlyNPMJSON = `[{"domain_names":["nas.example.com","xé.example.com"],"forward_host":"192.0.2.5","forward_port":5000,` +
	`"advanced_config":"location / {\n\tproxy_set_header \"X\" 1;\n}"}]`

func TestReadJSONDocNeverWritesTheText(t *testing.T) {
	for _, text := range []string{readOnlyCaddyJSON, readOnlyNPMJSON, `{"apps":{"http":{"servers":{"a":"é" broken`} {
		doc := readJSONDoc(text)
		if doc.refused != "" {
			t.Fatalf("refused: %s", doc.refused)
		}
		built := strings.Clone(text)
		readJSONDoc(built)
		if built != text {
			t.Errorf("the text changed while it was read as JSON:\n%q\n%q", built, text)
		}
	}
	if doc := readJSONDoc(readOnlyCaddyJSON); doc.v == nil || !doc.caddy {
		t.Errorf("Caddy's JSON wasn't decoded: %+v", doc)
	}
	if doc := readJSONDoc(readOnlyNPMJSON); doc.v == nil {
		t.Errorf("the Nginx Proxy Manager export wasn't decoded: %+v", doc)
	}
}
