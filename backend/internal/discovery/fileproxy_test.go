package discovery

import (
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

func pairTexts(ps []ProxyPair) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name+" -> "+FileAddressText(p.Upstream))
	}
	return out
}

func TestProxyPairsFromEachForm(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"Caddyfile", `
{
	email admin@example.com
}
(common) {
	encode gzip
}
sonarr.example.com {
	import common
	reverse_proxy 192.0.2.10:8003
}
http://radarr.example.com, films.example.com:443 {
	reverse_proxy /api/* {
		to http://192.0.2.10:8004
	}
}
`, []string{"sonarr.example.com -> 192.0.2.10:8003", "radarr.example.com -> http://192.0.2.10:8004", "films.example.com -> http://192.0.2.10:8004"}},
		{"nginx", `
upstream media_backend {
	server 192.0.2.20:8096;
}
server {
	listen 443 ssl;
	server_name jellyfin.example.com;
	location / { proxy_pass http://media_backend; }
}
server {
	server_name grafana.example.com;
	location / {
		proxy_pass http://192.0.2.21:3000/;
	}
}
`, []string{"jellyfin.example.com -> 192.0.2.20:8096", "grafana.example.com -> http://192.0.2.21:3000"}},
		{"Traefik YAML", "http:\n  routers:\n    wiki:\n      rule: \"Host(`wiki.example.com`)\"\n      service: wiki-svc\n  services:\n    wiki-svc:\n      loadBalancer:\n        servers:\n          - url: \"http://192.0.2.30:8080\"\n",
			[]string{"wiki.example.com -> http://192.0.2.30:8080"}},
		{"Traefik TOML", "[http.routers.wiki]\n  rule = \"Host(`wiki.example.com`)\"\n  service = \"wiki\"\n[[http.services.wiki.loadBalancer.servers]]\n  url = \"http://192.0.2.31:8080\"\n",
			[]string{"wiki.example.com -> http://192.0.2.31:8080"}},
		{"Nginx Proxy Manager", `[{"id":1,"domain_names":["nas.example.com"],"forward_scheme":"https","forward_host":"192.0.2.40","forward_port":5001}]`,
			[]string{"nas.example.com -> https://192.0.2.40:5001"}},
		{"bookmarks have no pairs", `<A HREF="https://nas.example.com/">NAS</A> <A HREF="http://192.0.2.40:5000/">NAS</A>`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := pairTexts(proxyPairs(tc.text))
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("pairs = %q, want %q", got, tc.want)
			}
		})
	}
}

// Two sites forwarding to two addresses on one host: each forwarded-to
// address is taken out and noted on its own name, never on the other.
func TestSplitBehindTwoSitesOneHost(t *testing.T) {
	ex := ExtractAddresses("sonarr.example.com {\n\treverse_proxy 192.0.2.10:8003\n}\nradarr.example.com {\n\treverse_proxy 192.0.2.10:8004\n}\n")
	rest, behind, notes := splitBehind(ex.Addresses, ex.Proxies)
	var hosts []string
	for _, a := range rest {
		hosts = append(hosts, FileAddressText(a))
	}
	if strings.Join(hosts, ",") != "sonarr.example.com,radarr.example.com" {
		t.Errorf("rest = %v", hosts)
	}
	if len(behind) != 2 || strings.Join(behind[FileAddress{Host: "192.0.2.10", Port: 8003}], ",") != "sonarr.example.com" || strings.Join(behind[FileAddress{Host: "192.0.2.10", Port: 8004}], ",") != "radarr.example.com" {
		t.Errorf("behind = %v", behind)
	}
	if strings.Join(notes["sonarr.example.com"], ",") != "192.0.2.10:8003" || strings.Join(notes["radarr.example.com"], ",") != "192.0.2.10:8004" {
		t.Errorf("notes = %v", notes)
	}
	// A forwarded-to address whose name isn't in the file stays.
	rest, behind, _ = splitBehind([]FileAddress{{Host: "192.0.2.10", Port: 8003}}, ex.Proxies)
	if len(rest) != 1 || len(behind) != 0 {
		t.Errorf("no name in the file: rest %v behind %v", rest, behind)
	}
}

// Task 142, the brief's case: a Caddyfile with two sites forwarding to two
// addresses on one host gives one row per name, using the name's link, each
// with a "behind your proxy" note; no row for either address.
func TestFileCheckNameWinsOverForwardedAddress(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "<title>%s</title>", strings.Split(r.Host, ".")[0])
	}))
	withFakeFileDNS(t, map[string][]string{"sonarr.home.example": {"127.0.0.1"}, "radarr.home.example": {"127.0.0.1"}})
	text := fmt.Sprintf("http://sonarr.home.example:%[1]d {\n\treverse_proxy 192.0.2.77:8003\n}\nhttp://radarr.home.example:%[1]d {\n\treverse_proxy 192.0.2.77:8004\n}\n", port)
	ex := testSitesAt(ExtractAddresses(text))
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, PlanFromExtracted(ex))
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if !strings.Contains(r.URL, ".home.example:") {
			t.Errorf("row uses %q, want the name's link", r.URL)
		}
		behind := r.Behind
		want := "127.0.0.1:8003"
		if strings.HasPrefix(r.Host, "radarr") {
			want = "127.0.0.1:8004"
		}
		if len(behind) != 1 || behind[0] != want {
			t.Errorf("%s: behind = %v, want [%s]", r.Host, r.Behind, want)
		}
	}
	n := notesOf(t, o)
	if n.Summary.BehindProxy != 2 || n.Summary.Rows != 2 || n.Summary.Found != 4 {
		t.Errorf("summary = %+v", n.Summary)
	}
	addsUp(t, n.Summary)
	if why, _ := reasonIn(t, o, FileGroupBehind, "127.0.0.1:8003"); why.Name != "sonarr.home.example" {
		t.Errorf("behind group: %+v", why)
	}
}

// Fix round 1 (I3): a forwarded-to address is "behind your proxy" only when
// its name became a row. When the name gives no row (here it leads only to an
// address HOPS never opens), the address is checked as one of its own, saying
// what happened to its name; it is never dropped.
func TestFileCheckForwardedAddressCheckedWhenNameGivesNoRow(t *testing.T) {
	up := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Sonarr</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"sonarr.example.com": {"169.254.169.254"}})
	text := fmt.Sprintf("sonarr.example.com {\n\treverse_proxy 192.0.2.77:%d\n}\n", up)
	ex := testSitesAt(ExtractAddresses(text))
	if len(ex.Proxies) != 1 {
		t.Fatalf("pairs = %v", ex.Proxies)
	}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, PlanFromExtracted(ex))
	if len(rows) != 1 || rows[0].Name != "Sonarr" || rows[0].NoSiteName != "sonarr.example.com" {
		t.Fatalf("rows = %+v", rows)
	}
	n := notesOf(t, o)
	if s := n.Summary; s.BehindProxy != 0 || s.LookupFailed != 1 || s.Rows != 1 || s.Found != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if g := n.Groups[FileGroupBehind]; len(g) != 0 {
		t.Errorf("behind group claims a row: %+v", g)
	}

	// The forwarded-to address doesn't answer either: listed, with what happened to its name.
	closed := closedPort(t)
	ex = testSitesAt(ExtractAddresses(fmt.Sprintf("sonarr.example.com {\n\treverse_proxy 192.0.2.77:%d\n}\n", closed)))
	_, _, _, rows = submitPlanAndWait(t, o, PlanFromExtracted(ex))
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	why, ok := reasonIn(t, o, FileGroupNoAnswer, fmt.Sprintf("127.0.0.1:%d", closed))
	if !ok || why.NoSiteName != "sonarr.example.com" || why.NoAnswer != scanfacts.NoAnswerRefused {
		t.Errorf("no answer = %+v (%v)", why, ok)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// Fix round 1 (I4): reading proxy pairs is bounded: crafted Caddyfile, nginx
// and Traefik files of 5 MB finish quickly, and the work grows in step with
// the size, never with its square (a file 4 times bigger takes well under 16
// times as long; the time limit is loose, as -race slows every step).
// maxCraftedAllocPerMB: the most reading pairs may allocate in all for each MB of a crafted file (was 256 MB for
// a 5 MB file). It is collected as it goes: what is in use at once, for the files up to 200 MB that HOPS now reads
// (Largest import file, phase 3.7c c2b), is TestReadAddressesMemoryInStepWithTheFile's.
const maxCraftedAllocPerMB = 52 << 20

// craftedFiles are proxy files built to make reading slow or big, each made at a given size.
func craftedFiles() map[string]func(size int) string {
	build := func(size int, head, line string) string {
		var b strings.Builder
		b.WriteString(head)
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, line, i)
		}
		return b.String()
	}
	names := func(size int) string { return build(size, "", "n%d.example.com ") }
	return map[string]func(size int) string{
		"caddy, many names and upstreams in one block": func(n int) string {
			return names(n/2) + "{\n" + build(n/2, "", "\treverse_proxy 192.0.2.%d:80\n") + "}\n"
		},
		"caddy, many names, an upstream repeated": func(n int) string {
			return names(n/2) + "{\n" + build(n/2, "", "\treverse_proxy 192.0.2.1:80 # %d\n") + "}\n"
		},
		"nginx, open upstreams": func(n int) string {
			return build(n, "server { server_name a.example.com; proxy_pass http://u0; }\n", "upstream u%d {\n server 192.0.2.1:80;\n")
		},
		"nginx, one big upstream used many times": func(n int) string {
			return "upstream big {\n" + build(n/2, "", " server 192.0.2.%d:80;\n") + "}\nserver { server_name " + names(n/4) + ";\n" + build(n/4, "", " proxy_pass http://big; # %d\n") + "}\n"
		},
		// Task 161's readers.
		"caddy, a big snippet imported many times": func(n int) string {
			return "(p) {\n" + build(n/2, "", "\treverse_proxy {args[0]} # %d\n") + "}\n" + build(n/2, "", "s%d.example.com {\n\timport p 192.0.2.1:80\n}\n")
		},
		"caddy, one host matcher with many names used many times": func(n int) string {
			return "*.example.com {\n\t@m host " + names(n/2) + "\n" + build(n/2, "", "\treverse_proxy @m 192.0.2.%d:80\n") + "}\n"
		},
		"haproxy, one acl with many names used many times": func(n int) string {
			return "frontend f\n acl h hdr(host) -i " + names(n/2) + "\n" + build(n/2, "", " use_backend b%d if h\n") + "backend b0\n server s 192.0.2.1:80\n"
		},
		"haproxy, two acls with many names used many times": func(n int) string {
			return "frontend f\n acl h hdr(host) -i " + names(n/2) + "\n acl g hdr(host) -i x.example.com\n" + build(n/2, "", " use_backend b%d if h or g\n") + "backend b0\n server s 192.0.2.1:80\n"
		},
		"nginx, many set values": func(n int) string {
			return "server { server_name a.example.com;\n" + build(n, "", " set $v%d 192.0.2.1; proxy_pass http://$v1:80;\n") + "}\n"
		},
		// Comments that name a setting without a ";" (Task 9.12, R12-2).
		"nginx, many comments naming server_name": func(n int) string {
			return "server {\n" + build(n, "", " # server_name wiki%d.example.lan\n") + " server_name a.example.com;\n proxy_pass http://192.0.2.1:80;\n}\n"
		},
		"nginx, many comments naming listen": func(n int) string {
			return "server {\n" + build(n, "", " # listen %d ssl\n") + " listen 8080;\n server_name a.example.com;\n}\n"
		},
		"apache, many virtual hosts": func(n int) string {
			return build(n, "", "<VirtualHost *:80>\n ServerName s%d.example.com\n ProxyPass / http://192.0.2.1:80/\n</VirtualHost>\n")
		},
		// Fix round (I1, I2): what a reader puts together can't grow past the file.
		"caddy, one snippet line with many {args[:]}": func(n int) string {
			return "(p) {\n\treverse_proxy " + strings.Repeat("{args[:]} ", n/20) + "\n}\ns.example.com {\n\timport p " + build(n/2, "", "192.0.2.%d:80 ") + "\n}\n"
		},
		"caddy, one import with many arguments": func(n int) string {
			return "(p) {\n" + build(n/2, "", "\treverse_proxy {args[:]} # %d\n") + "}\ns.example.com {\n\timport p " + build(n/2, "", "192.0.2.%d:80 ") + "\n}\n"
		},
		// Follow-up (R1): many small imports of a line with many placeholders.
		"caddy, 1,000 {args[:]} imported many times with short arguments": func(n int) string {
			return "(p) {\n\treverse_proxy " + strings.Repeat("{args[:]} ", 1000) + "\n}\n" + build(n, "", "s%d.example.com {\n\timport p 192.0.2.1:80 192.0.2.2:80 192.0.2.3:80 192.0.2.4:80\n}\n")
		},
		"caddy, 7,000 {args[0]} imported many times": func(n int) string {
			// Each import inside a site block, where caddyPairs reads it (N13).
			return "(p) {\n\treverse_proxy " + strings.Repeat("{args[0]} ", 7000) + "\n}\n" + build(n, "", "s%d.example.com {\n\timport p a\n}\n")
		},
		"caddy, 64 {args[:]}, each import with 200 arguments": func(n int) string {
			// Each import grows a line past its 64 KiB limit: charged the limit (N12).
			args := strings.TrimSpace(strings.Repeat("192.0.2.1:8080 ", 200))
			return "(p) {\n\treverse_proxy " + strings.Repeat("{args[:]} ", 64) + "\n}\n" + build(n, "", "s%d.example.com {\n\timport p "+args+"\n}\n")
		},
		"caddy, 64 {args[:]} imported many times with short arguments": func(n int) string {
			return "(p) {\n\treverse_proxy " + strings.Repeat("{args[:]} ", 64) + "\n}\n" + build(n, "", "s%d.example.com {\n\timport p 192.0.2.1:80 192.0.2.2:80 192.0.2.3:80 192.0.2.4:80\n}\n")
		},
		"nginx, one target with many values": func(n int) string {
			return "server { server_name a.example.com;\n set $v " + strings.Repeat("a", n/2) + ";\n set $w " + strings.Repeat("b", 200) + ";\n proxy_pass http://" + strings.Repeat("$w", n/4) + ";\n}\n"
		},
		"nginx, many targets with values": func(n int) string {
			return "server { server_name a.example.com;\n set $w " + strings.Repeat("b", 250) + ";\n" + build(n, "", " proxy_pass http://$w$w$w$w$w$w$w$w:80/%d;\n") + "}\n"
		},
		// c2c: each list or map a reader keeps is capped, the rest counted.
		"traefik, one rule with many names": func(n int) string {
			return "http:\n  routers:\n    r:\n      rule: Host(" + build(n, "", "`n%d.example.com`, ") + "`a.example.com`)\n      service: s\n" +
				"  services:\n    s:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.1:80\n"
		},
		"traefik, one label with many dots": func(n int) string {
			return "traefik.http.routers.r.rule=Host(`a.example.com`)\ntraefik" + strings.Repeat(".a", n/2) + "=1\n"
		},
		"haproxy, many backends": func(n int) string {
			return build(n, "frontend f\n acl h hdr(host) -i a.example.com\n use_backend b0 if h\n", "backend b%d\n server s 192.0.2.1:80\n")
		},
		"caddy, many blocks with a matcher": func(n int) string {
			return build(n, "", "s%[1]d.example.com {\n\t@m host n%[1]d.example.com\n\treverse_proxy @m 192.0.2.1:80\n}\n")
		},
		"caddy json, one value as big as the file": func(n int) string {
			return `{"apps":{"http":{"servers":{"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["a.example.com"]}],` +
				`"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.1:80"}]}]}]}}}},"x":"` + strings.Repeat("a", n) + `"}`
		},
		"traefik, keys nested deeper and deeper": func(n int) string {
			var b strings.Builder
			b.WriteString("rule: Host(`a.example.com`)\n")
			for i := 0; b.Len() < n; i++ {
				b.WriteString(strings.Repeat(" ", i%2000) + "k:\n")
			}
			return b.String()
		},
	}
}

func TestProxyPairsBoundedOnCraftedFiles(t *testing.T) {
	files := craftedFiles()
	var alloc uint64
	timeOf := func(text string) (time.Duration, int) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		pairs := proxyPairs(text)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		alloc = after.TotalAlloc - before.TotalAlloc
		return took, len(pairs)
	}
	const size = 5 << 20
	for name, mk := range files {
		small, _ := timeOf(mk(size / 4))
		big, pairs := timeOf(mk(size))
		t.Logf("%s: %v, %d MB allocated", name, big, alloc>>20)
		if pairs > maxProxyPairs {
			t.Errorf("%s: %d pairs, over the limit", name, pairs)
		}
		// Memory (fix round): what reading allocates stays in step with the
		// file, never its square (a Pi Zero has 512 MB in all).
		if limit := uint64(size>>20) * maxCraftedAllocPerMB * raceAllocation; alloc > limit {
			t.Errorf("%s: %d MB allocated reading a %d MB file, over %d MB", name, alloc>>20, size>>20, limit>>20)
		}
		if big > 16*small/2+200*time.Millisecond || big > 10*time.Second*raceSlowdown { // a few seconds here; a Pi Zero is about 10 times slower
			t.Errorf("%s: %v for 5 MB, %v for a quarter of it: more than in step with the size", name, big, small)
		}
	}
}

// Fix round 2 (r3): two names forwarding to one address. The first leads only
// to an address HOPS never opens (no row), the second gives a row: the address is
// behind the second, never checked as a duplicate row of its own, and the
// second name's row says what it forwards to.
func TestFileCheckTwoNamesOneForwardedAddress(t *testing.T) {
	site := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Sonarr</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"old.example.com": {"169.254.169.254"}, "sonarr.home.example": {"127.0.0.1"}})
	text := fmt.Sprintf("old.example.com {\n\treverse_proxy 192.0.2.77:%[1]d\n}\nhttp://sonarr.home.example:%[1]d {\n\treverse_proxy 192.0.2.77:%[1]d\n}\n", site)
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, PlanFromExtracted(testSitesAt(ExtractAddresses(text))))
	if len(rows) != 1 || rows[0].Host != "sonarr.home.example" {
		t.Fatalf("rows = %+v", rows)
	}
	if b := rows[0].Behind; len(b) != 1 || b[0] != fmt.Sprintf("127.0.0.1:%d", site) {
		t.Errorf("behind note = %v", rows[0].Behind)
	}
	if why, _ := reasonIn(t, o, FileGroupBehind, fmt.Sprintf("127.0.0.1:%d", site)); why.Name != "sonarr.home.example" {
		t.Errorf("behind group: %+v", why)
	}
	n := notesOf(t, o)
	if s := n.Summary; s.BehindProxy != 2 || s.Rows != 1 || s.LookupFailed != 1 || s.SamePage != 0 {
		t.Errorf("summary = %+v", s)
	}
	// The file names the forwarded-to address twice: the second time is listed with the first, behind your proxy,
	// saying the file has it more than once.
	var copies int
	for _, e := range n.Groups[FileGroupBehind] {
		if e.Reason == scanfacts.FileCopy && e.Address == fmt.Sprintf("127.0.0.1:%d", site) && e.Name == "sonarr.home.example" {
			copies++
		}
	}
	if copies != 1 {
		t.Errorf("behind group = %+v, want the copy there once", n.Groups[FileGroupBehind])
	}
	addsUp(t, n.Summary)
}

// testSitesAt points the forwarded-to address testUpstreamHost at the test
// sites on 127.0.0.1. A real proxy's 127.x.x.x or ::1 is its own machine and
// never checked (Task 164), so the file names a documentation address, read
// as any home address is, and the test sends it to where its test site listens.
const testUpstreamHost = "192.0.2.77"

func testSitesAt(ex Extracted) Extracted {
	for i := range ex.Addresses {
		if ex.Addresses[i].Host == testUpstreamHost {
			ex.Addresses[i].Host = "127.0.0.1"
		}
	}
	for i := range ex.Proxies {
		if ex.Proxies[i].Upstream.Host == testUpstreamHost {
			ex.Proxies[i].Upstream.Host = "127.0.0.1"
		}
	}
	return ex
}

// Task 164: an address a proxy forwards to on 127.x.x.x or ::1 is the proxy's
// own machine, exactly like localhost: never paired and never checked from
// HOPS, so a name forwarded only there is counted (ProxyNoAddress). Text that
// isn't proxy settings keeps it.
func TestProxyOwnMachineUpstreamsCountedNeverChecked(t *testing.T) {
	has := func(ex Extracted, host string) bool {
		for _, a := range ex.Addresses {
			if a.Host == host {
				return true
			}
		}
		return false
	}
	caddy := "a.example.com {\n\treverse_proxy 127.0.0.1:8080\n}\nb.example.com {\n\treverse_proxy [::1]:9000\n}\nc.example.com {\n\treverse_proxy 127.0.0.5 localhost:81 192.0.2.4:80\n}\n"
	ex := ExtractAddresses(caddy)
	if ex.ProxyNoAddress != 2 {
		t.Errorf("Caddyfile: ProxyNoAddress = %d, want 2 (a.example.com, b.example.com)", ex.ProxyNoAddress)
	}
	if got := pairTexts(ex.Proxies); len(got) != 1 {
		t.Errorf("Caddyfile: pairs = %q, want only c.example.com → 192.0.2.4:80", got)
	}
	for _, h := range []string{"127.0.0.1", "::1", "127.0.0.5"} {
		if has(ex, h) {
			t.Errorf("Caddyfile: %s is checked: %q", h, hostPorts(ex))
		}
	}
	if !has(ex, "192.0.2.4") || !has(ex, "a.example.com") {
		t.Errorf("Caddyfile: a usable address or a name went missing: %q", hostPorts(ex))
	}

	js := `{"apps":{"http":{"servers":{"s":{"routes":[
 {"match":[{"host":["a.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"127.0.0.1:8080"}]}]},
 {"match":[{"host":["b.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"[::1]:8080"}]}]}
]}}}}}`
	ex = ExtractAddresses(js)
	if ex.ProxyNoAddress != 2 || len(ex.Proxies) != 0 || has(ex, "127.0.0.1") || has(ex, "::1") {
		t.Errorf("Caddy JSON: by name only %d, pairs %q, addresses %q", ex.ProxyNoAddress, pairTexts(ex.Proxies), hostPorts(ex))
	}

	ex = ExtractAddresses("my notes: the test page is at http://127.0.0.1:8080/")
	if ex.ProxyNoAddress != 0 || !has(ex, "127.0.0.1") {
		t.Errorf("a notes file: by name only %d, addresses %q", ex.ProxyNoAddress, hostPorts(ex))
	}
}

// Task 164: a recognised proxy file that paired fewer names than it has
// always says how many (ProxyNoAddress), whatever the proxy; a file that
// isn't proxy settings never does.
func TestRecognisedProxyFileSaysNamesNotPaired(t *testing.T) {
	cases := []struct {
		name, text    string
		pairs, noAddr int
	}{
		{"Caddyfile", "a.example.com {\n\treverse_proxy 192.0.2.4:80\n}\nb.example.com {\n\treverse_proxy sonarr:8989\n}\nc.example.com {\n\treverse_proxy 127.0.0.1:80\n}\nd.example.com {\n\tfile_server\n}\n", 1, 2},
		{"Caddyfile, all paired", "a.example.com {\n\treverse_proxy 192.0.2.4:80\n}\n", 1, 0},
		{"Caddy JSON", `{"apps":{"http":{"servers":{"s":{"routes":[
 {"match":[{"host":["a.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.4:80"}]}]},
 {"match":[{"host":["b.example.com","c.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"jellyfin:8096"}]}]}
]}}}}}`, 1, 2},
		{"nginx", "server { server_name a.example.com; location / { proxy_pass http://192.0.2.4:80; } }\nserver { server_name b.example.com; location / { proxy_pass http://backend; } }\nserver { server_name c.example.com; root /srv; }\n", 1, 1},
		{"Traefik", "http:\n  routers:\n    a:\n      rule: Host(`a.example.com`)\n      service: a\n    b:\n      rule: Host(`b.example.com`)\n      service: b\n  services:\n    a:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.4:80\n    b:\n      loadBalancer:\n        servers:\n          - url: http://whoami:80\n", 1, 1},
		{"Nginx Proxy Manager", `[{"domain_names":["a.example.com"],"forward_host":"192.0.2.4","forward_port":80},{"domain_names":["b.example.com"],"forward_host":"sonarr","forward_port":8989}]`, 1, 1},
		{"notes", "a.example.com is at 192.0.2.4, b.example.com somewhere else", 0, 0},
	}
	for _, c := range cases {
		ex := ExtractAddresses(c.text)
		if len(ex.Proxies) != c.pairs || ex.ProxyNoAddress != c.noAddr {
			t.Errorf("%s: pairs %q, not paired %d; want %d pairs, %d not paired", c.name, pairTexts(ex.Proxies), ex.ProxyNoAddress, c.pairs, c.noAddr)
		}
	}
}

// Task 164: a check of a Caddyfile whose site forwards to 127.0.0.1: one row
// for the name, the forwarded-to address isn't found or checked, and the
// groups add up.
func TestFileCheckProxyOwnMachineGroupsAddUp(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Sonarr</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"sonarr.home.example": {"127.0.0.1"}})
	ex := ExtractAddresses(fmt.Sprintf("http://sonarr.home.example:%d {\n\treverse_proxy 127.0.0.1:8003\n}\n", port))
	if ex.ProxyNoAddress != 1 {
		t.Fatalf("by name only %d, want 1", ex.ProxyNoAddress)
	}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, PlanFromExtracted(ex))
	if len(rows) != 1 || rows[0].Host != "sonarr.home.example" {
		t.Fatalf("rows = %+v", rows)
	}
	n := notesOf(t, o)
	if s := n.Summary; s.Found != 1 || s.Rows != 1 || s.BehindProxy != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}

// proxyPairs finds the name → forwarded-to address pairs in text, as the file
// check reads them (readProxies over the text and its JSON).
func proxyPairs(text string) []ProxyPair {
	return readProxies(text, readJSONDoc(text).v).pairs
}

// c2c: what a proxy reader leaves out past its limits (1,000 names or addresses for one site, 10,000 in all) is
// counted in ProxyNotPaired, never dropped quietly, so the page says so.
func TestProxyReadersCountWhatTheirLimitsLeaveOut(t *testing.T) {
	list := func(n int, format, sep string) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = fmt.Sprintf(format, i+1)
		}
		return strings.Join(parts, sep)
	}
	const over = maxProxyPerBlock + 7
	cases := map[string]string{
		"caddy names":     list(over, "n%d.example.com", ", ") + " {\n\treverse_proxy 192.0.2.1:80\n}\n",
		"caddy matcher":   "*.example.com {\n\t@m host " + list(over, "n%d.example.com", " ") + "\n\treverse_proxy @m 192.0.2.1:80\n}\n",
		"caddy upstreams": "a.example.com {\n\treverse_proxy " + list(over, "192.0.2.1:%d", " ") + "\n}\n",
		"nginx names":     "server {\n server_name " + list(over, "n%d.example.com", " ") + ";\n proxy_pass http://192.0.2.1:80;\n}\n",
		"nginx targets":   "server {\n server_name a.example.com;\n" + list(over, " location /%[1]d { proxy_pass http://192.0.2.1:%[1]d; }", "\n") + "\n}\n",
		"nginx upstream":  "upstream big {\n" + list(over, " server 192.0.2.1:%d;", "\n") + "\n}\nserver {\n server_name a.example.com;\n proxy_pass http://big;\n}\n",
		"haproxy acl":     "frontend f\n acl h hdr(host) -i " + list(over, "n%d.example.com", " ") + "\n use_backend b if h\nbackend b\n server s 192.0.2.1:80\n",
		"haproxy servers": "frontend f\n acl h hdr(host) -i a.example.com\n use_backend b if h\nbackend b\n" + list(over, " server s%[1]d 192.0.2.1:%[1]d", "\n") + "\n",
		"apache names":    "<VirtualHost *:80>\n ServerName a.example.com\n ServerAlias " + list(over, "n%d.example.com", " ") + "\n ProxyPass / http://192.0.2.1:80/\n</VirtualHost>\n",
		"traefik names":   "http:\n  routers:\n    r:\n      rule: Host(" + list(over, "`n%d.example.com`", ", ") + ")\n      service: s\n  services:\n    s:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.1:80\n",
	}
	for name, text := range cases {
		ex := ExtractAddresses(text)
		if ex.ProxyNotPaired < over-maxProxyPerBlock {
			t.Errorf("%s: %d counted past the limits, want at least %d", name, ex.ProxyNotPaired, over-maxProxyPerBlock)
		}
		if len(ex.Proxies) == 0 {
			t.Errorf("%s: nothing paired", name)
		}
	}
}

// eachMatch finds what FindAllStringSubmatchIndex lists, one at a time, also where a pattern's ^ would match at
// the point the search resumed.
func TestEachMatchListsWhatFindAllDoes(t *testing.T) {
	texts := []string{
		"server { server_name a.example.com; set $a 1;set $b 2; set $c 3;\nproxy_pass http://$a:80;proxy_pass x;\n}",
		"set $a 1; set $b 2;",
		"upstream a { server 192.0.2.1; }upstream b {\nupstream c {\n  upstream d { upstream e {",
		"<VirtualHost *:80>\n ServerName a.example.com\n ServerAlias b.example.com\nProxyPass / http://192.0.2.1/\n</VirtualHost><VirtualHost *:80>\nServerName c\n</VirtualHost >",
		"Host(`a`, `b`) || HostSNI(`c`)Host(`d`)",
		"", "server_name", ";server_name a;server_name b;",
	}
	pats := []struct {
		re *regexp.Regexp
		at func(string, int) bool
	}{
		{nginxUpstreamRe, atLineStart}, {apacheVHostRe, nil}, {apacheLineRe, atLineStart},
		{traefikHostRe, nil}, {traefikQuoteRe, nil},
	}
	for _, p := range pats {
		for _, text := range texts {
			var got [][]int
			eachMatch(p.re, text, p.at, func(m []int) bool { got = append(got, slices.Clone(m)); return true })
			if want := p.re.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
				t.Errorf("%s in %q:\n got %v\nwant %v", p.re, text, got, want)
			}
		}
	}
}

// Every setting of an nginx block is read, wherever its word stands, and none in a comment, without a value or as the
// end of another word.
func TestEachNginxSetting(t *testing.T) {
	const block = "server_name a;server_name b c; # server_name d;\n#server_name e;\n{server_name\n f; my_server_name g;" +
		" server_name; server_names h; set $x 1;set $y '2;3'; set z 4;\n# server_name i\nserver_name j # k\n l; server_name m"
	for name, c := range map[string]struct {
		set  nginxSetting
		want []string
	}{
		"server_name": {nginxServerName, []string{"a", "b c", "f", "j # k\n l"}},
		"set":         {nginxSet, []string{"x", "y"}},
		"listen":      {nginxListen, nil},
	} {
		var got []string
		eachNginxSetting(c.set, block, func(m []int) bool { got = append(got, block[m[2]:m[3]]); return true })
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
