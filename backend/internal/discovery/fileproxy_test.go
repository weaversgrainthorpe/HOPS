package discovery

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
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
	text := fmt.Sprintf("http://sonarr.home.example:%[1]d {\n\treverse_proxy 127.0.0.1:8003\n}\nhttp://radarr.home.example:%[1]d {\n\treverse_proxy 127.0.0.1:8004\n}\n", port)
	ex := ExtractAddresses(text)
	o, store, _ := newLimitsOrchestrator(t)
	_, _, sc, rows := submitPlanAndWait(t, o, store, PlanFromExtracted(ex))
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if !strings.Contains(r.SuggestedURL, ".home.example:") {
			t.Errorf("row uses %q, want the name's link", r.SuggestedURL)
		}
		behind, _ := r.RawFingerprint["behind"].([]interface{})
		want := "127.0.0.1:8003"
		if strings.HasPrefix(r.Host, "radarr") {
			want = "127.0.0.1:8004"
		}
		if len(behind) != 1 || behind[0] != want {
			t.Errorf("%s: behind = %v, want [%s]", r.Host, r.RawFingerprint["behind"], want)
		}
	}
	n := notesOf(t, store, sc.ID)
	if n.Summary.BehindProxy != 2 || n.Summary.Rows != 2 || n.Summary.Found != 4 {
		t.Errorf("summary = %+v", n.Summary)
	}
	addsUp(t, n.Summary)
	if why, _ := reasonIn(t, store, sc.ID, FileGroupBehind, "127.0.0.1:8003"); why != "sonarr.home.example" {
		t.Errorf("behind group: %q", why)
	}
}

// Fix round 1 (I3): a forwarded-to address is "behind your proxy" only when
// its name became a row. When the name gives no row (here it leads to a
// public address, so it isn't checked), the address is checked as one of its
// own, saying what happened to its name; it is never dropped.
func TestFileCheckForwardedAddressCheckedWhenNameGivesNoRow(t *testing.T) {
	up := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Sonarr</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"sonarr.example.com": {"203.0.113.5"}})
	text := fmt.Sprintf("sonarr.example.com {\n\treverse_proxy 127.0.0.1:%d\n}\n", up)
	ex := ExtractAddresses(text)
	if len(ex.Proxies) != 1 {
		t.Fatalf("pairs = %v", ex.Proxies)
	}
	o, store, _ := newLimitsOrchestrator(t)
	_, _, sc, rows := submitPlanAndWait(t, o, store, PlanFromExtracted(ex))
	if len(rows) != 1 || rows[0].SuggestedName != "Sonarr" || rows[0].RawFingerprint["nameNoSite"] != "sonarr.example.com" {
		t.Fatalf("rows = %+v", rows)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.BehindProxy != 0 || s.Public != 1 || s.Rows != 1 || s.Found != 2 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if g := n.Groups[FileGroupBehind]; g.Total != 0 {
		t.Errorf("behind group claims a row: %+v", g)
	}

	// The forwarded-to address doesn't answer either: listed, with what happened to its name.
	closed := closedPort(t)
	ex = ExtractAddresses(fmt.Sprintf("sonarr.example.com {\n\treverse_proxy 127.0.0.1:%d\n}\n", closed))
	_, _, sc, rows = submitPlanAndWait(t, o, store, PlanFromExtracted(ex))
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	why, ok := reasonIn(t, store, sc.ID, FileGroupNoAnswer, fmt.Sprintf("127.0.0.1:%d", closed))
	if !ok || !strings.Contains(why, "its name sonarr.example.com gave no site") {
		t.Errorf("no answer = %q (%v)", why, ok)
	}
	addsUp(t, notesOf(t, store, sc.ID).Summary)
}

// Fix round 1 (I4): reading proxy pairs is bounded: crafted Caddyfile, nginx
// and Traefik files of 5 MB finish quickly, and the work grows in step with
// the size, never with its square (a file 4 times bigger takes well under 16
// times as long; the time limit is loose, as -race slows every step).
func TestProxyPairsBoundedOnCraftedFiles(t *testing.T) {
	build := func(size int, head, line string) string {
		var b strings.Builder
		b.WriteString(head)
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, line, i)
		}
		return b.String()
	}
	names := func(size int) string { return build(size, "", "n%d.example.com ") }
	files := map[string]func(size int) string{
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
		"traefik, keys nested deeper and deeper": func(n int) string {
			var b strings.Builder
			b.WriteString("rule: Host(`a.example.com`)\n")
			for i := 0; b.Len() < n; i++ {
				b.WriteString(strings.Repeat(" ", i%2000) + "k:\n")
			}
			return b.String()
		},
	}
	timeOf := func(text string) (time.Duration, int) {
		start := time.Now()
		pairs := proxyPairs(text)
		return time.Since(start), len(pairs)
	}
	const size = 5 << 20
	for name, mk := range files {
		small, _ := timeOf(mk(size / 4))
		big, pairs := timeOf(mk(size))
		if pairs > maxProxyPairs {
			t.Errorf("%s: %d pairs, over the limit", name, pairs)
		}
		if big > 16*small/2+200*time.Millisecond || big > 60*time.Second {
			t.Errorf("%s: %v for 5 MB, %v for a quarter of it: more than in step with the size", name, big, small)
		}
	}
}

// Fix round 2 (r3): two names forwarding to one address. The first leads
// outside the home network (no row), the second gives a row: the address is
// behind the second, never checked as a duplicate row of its own, and the
// second name's row says what it forwards to.
func TestFileCheckTwoNamesOneForwardedAddress(t *testing.T) {
	site := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Sonarr</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"old.example.com": {"203.0.113.5"}, "sonarr.home.example": {"127.0.0.1"}})
	text := fmt.Sprintf("old.example.com {\n\treverse_proxy 127.0.0.1:%[1]d\n}\nhttp://sonarr.home.example:%[1]d {\n\treverse_proxy 127.0.0.1:%[1]d\n}\n", site)
	o, store, _ := newLimitsOrchestrator(t)
	_, _, sc, rows := submitPlanAndWait(t, o, store, PlanFromExtracted(ExtractAddresses(text)))
	if len(rows) != 1 || rows[0].Host != "sonarr.home.example" {
		t.Fatalf("rows = %+v", rows)
	}
	if b, _ := rows[0].RawFingerprint["behind"].([]interface{}); len(b) != 1 || b[0] != fmt.Sprintf("127.0.0.1:%d", site) {
		t.Errorf("behind note = %v", rows[0].RawFingerprint["behind"])
	}
	if why, _ := reasonIn(t, store, sc.ID, FileGroupBehind, fmt.Sprintf("127.0.0.1:%d", site)); why != "sonarr.home.example" {
		t.Errorf("behind group: %q", why)
	}
	n := notesOf(t, store, sc.ID)
	if s := n.Summary; s.BehindProxy != 1 || s.Rows != 1 || s.Public != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
}
