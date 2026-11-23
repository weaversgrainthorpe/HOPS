package discovery

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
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
	if len(behind) != 2 || behind[FileAddress{Host: "192.0.2.10", Port: 8003}] != "sonarr.example.com" || behind[FileAddress{Host: "192.0.2.10", Port: 8004}] != "radarr.example.com" {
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
