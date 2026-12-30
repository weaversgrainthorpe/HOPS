package discovery

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Task 9.12, A12-5: several apps under one name, each from a path of its own. When the name's main page is a result, an
// address forwarded only from a path is checked as an address of its own and offered: that result opens something else, so
// the app would be offered nowhere. An address the main page is forwarded to is behind the name, as before.
func TestFileCheckAppsUnderOneNameAreEachOffered(t *testing.T) {
	app := func(title string) int {
		return loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "<title>%s</title>", title) }))
	}
	start, series, films := app("Start page"), app("My series"), app("My films")
	front := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Start page</title>") }))
	withFakeFileDNS(t, map[string][]string{"home.example.lan": {"127.0.0.1"}})
	name := FileAddress{Scheme: "http", Host: "home.example.lan", Port: front}
	at := func(port int) FileAddress { return FileAddress{Host: "127.0.0.1", Port: port} }
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, &FilePlan{Addresses: []FileAddress{name, at(series), at(films), at(start)},
		Paths: []string{"/series", "/films"},
		Proxies: []ProxyPair{{Name: "home.example.lan", Upstream: at(series), PathOnly: true},
			{Name: "home.example.lan", Upstream: at(films), PathOnly: true}, {Name: "home.example.lan", Upstream: at(start)}}})
	var got []string
	for _, r := range rows {
		got = append(got, r.Name)
		if r.NoSiteName != "" {
			t.Errorf("%s says its name gave no site: %q", r.Name, r.NoSiteName)
		}
	}
	slices.Sort(got)
	if want := []string{"My films", "My series", "Start page"}; !slices.Equal(got, want) {
		t.Errorf("results %q, want %q", got, want)
	}
	if why, _ := reasonIn(t, o, FileGroupBehind, FileAddressText(at(start))); why.Name != "home.example.lan" {
		t.Errorf("the main page's address: %+v, want it behind the name", why)
	}
	if n := notesOf(t, o); n.Summary.BehindProxy != 1 {
		t.Errorf("summary %+v, want 1 behind the proxy", n.Summary)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// A name whose main page is no use, and whose app HOPS found by trying the file's paths: the app is offered at the name's
// working link, so the address stays behind the name and isn't offered twice.
func TestFileCheckAnAppFoundAtItsNamesPathIsOfferedOnce(t *testing.T) {
	front := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/series/" {
			fmt.Fprint(w, "<title>My series</title>")
			return
		}
		http.NotFound(w, r)
	}))
	series := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>My series</title>") }))
	withFakeFileDNS(t, map[string][]string{"home.example.lan": {"127.0.0.1"}})
	up := FileAddress{Host: "127.0.0.1", Port: series}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, &FilePlan{Paths: []string{"/series"},
		Addresses: []FileAddress{{Scheme: "http", Host: "home.example.lan", Port: front}, up},
		Proxies:   []ProxyPair{{Name: "home.example.lan", Upstream: up, PathOnly: true}}})
	if len(rows) != 1 || !rows[0].PathWord {
		t.Errorf("results %+v, want the one at the name's path", rows)
	}
	if why, ok := reasonIn(t, o, FileGroupBehind, FileAddressText(up)); !ok || why != (scanfacts.FileEntry{Group: FileGroupBehind,
		Address: FileAddressText(up), Name: "home.example.lan"}) {
		t.Errorf("the address: %+v (listed %v), want it behind the name", why, ok)
	}
	addsUp(t, notesOf(t, o).Summary)
}

// Which addresses a proxy's settings forward to only from a path.
func TestProxyAddressForwardedOnlyFromAPath(t *testing.T) {
	for name, c := range map[string]struct {
		text       string
		main, path []string
	}{
		"Caddy": {`home.example.com {
	handle_path /sonarr/* {
		reverse_proxy 192.0.2.5:8989
	}
	handle /radarr* {
		reverse_proxy 192.0.2.5:7878
	}
	reverse_proxy /ws/* 192.0.2.5:9001
	handle {
		reverse_proxy 192.0.2.5:3000
	}
}
`, []string{"192.0.2.5:3000"}, []string{"192.0.2.5:8989", "192.0.2.5:7878", "192.0.2.5:9001"}},
		"nginx": {`server {
	server_name home.example.com;
	location /sonarr {
		if ($http_upgrade) { set $x 1; }
		proxy_pass http://192.0.2.5:8989;
	}
	location ^~ /radarr/ { proxy_pass http://192.0.2.5:7878; }
	location ~ ^/ws { proxy_pass http://192.0.2.5:9001; }
	location / { proxy_pass http://192.0.2.5:3000; }
}
`, []string{"http://192.0.2.5:3000"}, []string{"http://192.0.2.5:7878", "http://192.0.2.5:8989", "http://192.0.2.5:9001"}},
		"one address from a path and as the main page, in either order": {`server {
	server_name a.example.com;
	location /api/live/ { proxy_pass http://192.0.2.5:3000; }
	location / { proxy_pass http://192.0.2.5:3000; }
}
server {
	server_name b.example.com;
	location / { proxy_pass http://192.0.2.6:3000; }
	location /api/live/ { proxy_pass http://192.0.2.6:3000; }
}
`, []string{"http://192.0.2.5:3000", "http://192.0.2.6:3000"}, nil},
		"every path is the main page": {`a.example.com {
	handle /* {
		reverse_proxy 192.0.2.5:3000
	}
}
server {
	server_name b.example.com;
	location @app { proxy_pass http://192.0.2.6:3000; }
	location ~ ^/(.*)$ { proxy_pass http://192.0.2.7:3000; }
}
`, []string{"192.0.2.5:3000", "http://192.0.2.6:3000", "http://192.0.2.7:3000"}, nil},
	} {
		ex := ExtractAddresses(c.text)
		var main, path []string
		for _, p := range ex.Proxies {
			if p.PathOnly {
				path = append(path, FileAddressText(p.Upstream))
			} else {
				main = append(main, FileAddressText(p.Upstream))
			}
		}
		for _, l := range [][]string{main, path, c.main, c.path} {
			slices.Sort(l)
		}
		if !slices.Equal(main, c.main) || !slices.Equal(path, c.path) {
			t.Errorf("%s: main page %q, want %q; only from a path %q, want %q", name, main, c.main, path, c.path)
		}
		if ex.ProxyNotPaired != 0 || ex.ProxyNoAddress != 0 {
			t.Errorf("%s: %d not paired, %d without an address: want none", name, ex.ProxyNotPaired, ex.ProxyNoAddress)
		}
	}
}
