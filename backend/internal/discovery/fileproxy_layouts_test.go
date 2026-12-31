package discovery

import (
	"slices"
	"strings"
	"testing"
)

// Task 161: the common proxy layouts that paired nothing before (so every
// site showed twice, once by name and once by address) now pair, and the
// rest of each file (its names) is all that is left as rows. A recognised
// layout whose address can't be read (a container name or localhost among
// them) says how many names (ProxyNoAddress), for every proxy.
func TestProxyLayoutsPairAndLeaveOnlyNames(t *testing.T) {
	cases := []struct {
		name, text string
		pairs      []string // want, in order
		rest       []string // the addresses left as rows after pairing, in order
		noAddr     int
	}{
		{"SWAG nginx (set $upstream_app)", `
server {
    listen 443 ssl;
    server_name nas.example.com;
    include /config/nginx/ssl.conf;
    location / {
        include /config/nginx/proxy.conf;
        include /config/nginx/resolver.conf;
        set $upstream_app 192.0.2.5;
        set $upstream_port 5000;
        set $upstream_proto http;
        proxy_pass $upstream_proto://$upstream_app:$upstream_port;
    }
}
server {
    listen 443 ssl;
    server_name sonarr.example.com;
    location / {
        set $upstream_app sonarr;
        set $upstream_port 8989;
        set $upstream_proto http;
        proxy_pass $upstream_proto://$upstream_app:$upstream_port;
    }
}
server {
    server_name odd.example.com;
    location / { proxy_pass $upstream_proto://$somewhere; }
}
`, []string{"nas.example.com -> http://192.0.2.5:5000"}, []string{"nas.example.com", "sonarr.example.com", "odd.example.com"}, 2},
		{"Nginx Proxy Manager .conf on disk", `
# ------------------------------------------------------------
# nas.example.com
# ------------------------------------------------------------
server {
  set $forward_scheme http;
  set $server         "192.0.2.20";
  set $port           8080;

  listen 80;
  listen [::]:80;
  server_name nas.example.com;
  location / {
    # Proxy!
    include conf.d/include/proxy.conf;
  }
}
`, []string{"nas.example.com -> http://192.0.2.20:8080"}, []string{"nas.example.com"}, 0},
		{"Caddyfile wildcard site with host matchers", `
*.example.com {
	tls {
		dns cloudflare {env.CF_API_TOKEN}
	}
	@nas host nas.example.com
	handle @nas {
		reverse_proxy 192.0.2.5:5000
	}
	@media {
		host jellyfin.example.com films.example.com
	}
	handle @media {
		reverse_proxy {
			to 192.0.2.6:8096
		}
	}
	@wiki host wiki.example.com
	reverse_proxy @wiki 192.0.2.7:3000
	handle {
		abort
	}
}
`, []string{"nas.example.com -> 192.0.2.5:5000", "jellyfin.example.com -> 192.0.2.6:8096", "films.example.com -> 192.0.2.6:8096", "wiki.example.com -> 192.0.2.7:3000"},
			[]string{"nas.example.com", "jellyfin.example.com", "films.example.com", "wiki.example.com"}, 0},
		{"Caddyfile snippets with arguments", `
(proxy) {
	reverse_proxy {args[0]}
}
(proxy2) {
	reverse_proxy {
		to {args.0}
	}
}
nas.example.com {
	import proxy 192.0.2.5:5000
}
wiki.example.com {
	import proxy2 192.0.2.7:3000
}
other.example.com {
	import elsewhere 192.0.2.8:80
}
`, []string{"nas.example.com -> 192.0.2.5:5000", "wiki.example.com -> 192.0.2.7:3000"}, []string{"nas.example.com", "wiki.example.com", "other.example.com", "192.0.2.8:80"}, 1},
		{"IPv6 upstreams", "nas.example.com {\n\treverse_proxy [fd00::5]:8080\n}\nserver { server_name wiki.example.com; location / { proxy_pass http://[fd00::6]:3000; } }\n",
			[]string{"nas.example.com -> [fd00::5]:8080", "wiki.example.com -> http://[fd00::6]:3000"}, []string{"nas.example.com", "wiki.example.com"}, 0},
		{"Traefik service from another provider", "http:\n  routers:\n    wiki:\n      rule: Host(`wiki.example.com`)\n      service: wiki@docker\n    nas:\n      rule: Host(`nas.example.com`)\n      service: nas@file\n  services:\n    nas:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.5:5000\n",
			[]string{"nas.example.com -> http://192.0.2.5:5000"}, []string{"wiki.example.com", "nas.example.com"}, 1},
		{"HAProxy", `
global
    log /dev/log local0
defaults
    mode http
frontend https-in
    bind *:443 ssl crt /etc/haproxy/certs/
    acl host_nas hdr(host) -i nas.example.com
    acl host_wiki hdr(host),lower -m str wiki.example.com
    use_backend be_nas if host_nas
    use_backend be_wiki if host_wiki
    use_backend be_media if { hdr(host) -i jellyfin.example.com }
    use_backend be_gone if { req.ssl_sni -i gone.example.com }
    default_backend be_nas
backend be_nas
    server nas1 192.0.2.5:5000 check
backend be_wiki
    server wiki1 192.0.2.7:3000 check ssl verify none
backend be_media
    server media1 jellyfin:8096
`, []string{"nas.example.com -> 192.0.2.5:5000", "wiki.example.com -> https://192.0.2.7:3000"}, []string{"nas.example.com", "wiki.example.com", "jellyfin.example.com", "gone.example.com"}, 2},
		{"Apache", `
<VirtualHost *:443>
    ServerName nas.example.com
    ServerAlias storage.example.com
    SSLEngine on
    ProxyPreserveHost On
    ProxyPass / http://192.0.2.5:5000/
    ProxyPassReverse / http://192.0.2.5:5000/
</VirtualHost>
<VirtualHost *:443>
    ServerName lb.example.com
    ProxyPass / balancer://mycluster/
</VirtualHost>
<VirtualHost *:80>
    ServerName static.example.com
    DocumentRoot /var/www/html
</VirtualHost>
`, []string{"nas.example.com -> http://192.0.2.5:5000", "storage.example.com -> http://192.0.2.5:5000"}, []string{"nas.example.com", "storage.example.com", "lb.example.com", "static.example.com"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ex := ExtractAddresses(c.text)
			if got := pairTexts(ex.Proxies); strings.Join(got, "|") != strings.Join(c.pairs, "|") {
				t.Errorf("pairs = %q, want %q", got, c.pairs)
			}
			rest, _, _ := splitBehind(ex.Addresses, ex.Proxies)
			var got []string
			for _, a := range rest {
				got = append(got, FileAddressText(a))
			}
			if !slices.Equal(got, c.rest) {
				t.Errorf("left as rows = %q, want %q (all addresses %q)", got, c.rest, hostPorts(ex))
			}
			if ex.ProxyNoAddress != c.noAddr {
				t.Errorf("not matched %d, want %d", ex.ProxyNoAddress, c.noAddr)
			}
		})
	}
}

// Task 161: the address a SWAG / Nginx Proxy Manager site forwards to is put
// together from its settings, so the bare host in the file is replaced by it:
// when the name gives no row, the address checked is the one the proxy uses
// (with its port), and the file's count doesn't grow.
func TestAssembledUpstreamReplacesItsBareHost(t *testing.T) {
	text := "server {\n server_name nas.example.com;\n set $upstream_app 192.0.2.5;\n set $upstream_port 5000;\n set $upstream_proto https;\n location / { proxy_pass $upstream_proto://$upstream_app:$upstream_port; }\n}\n"
	ex := ExtractAddresses(text)
	got := hostPorts(ex)
	if !slices.Contains(got, "https|192.0.2.5|5000|") || slices.Contains(got, "|192.0.2.5|0|") || len(got) != 2 {
		t.Errorf("addresses = %q, want nas.example.com and https://192.0.2.5:5000", got)
	}
	// Two sites on one host, two ports: both assembled, one bare host replaced by both.
	text2 := text + "server {\n server_name wiki.example.com;\n set $upstream_app 192.0.2.5;\n set $upstream_port 3000;\n set $upstream_proto http;\n location / { proxy_pass $upstream_proto://$upstream_app:$upstream_port; }\n}\n"
	ex = ExtractAddresses(text2)
	rest, behind, _ := splitBehind(ex.Addresses, ex.Proxies)
	if len(rest) != 2 || len(behind) != 2 {
		t.Errorf("rest %v behind %v (addresses %q)", rest, behind, hostPorts(ex))
	}
}

// Task 161: Traefik keys nested past the most HOPS follows are counted (said
// with the Caddy routes nested too deep), never dropped without a word.
func TestTraefikTooDeepCounted(t *testing.T) {
	var b strings.Builder
	b.WriteString("http:\n  routers:\n    a:\n      rule: Host(`a.example.com`)\n")
	for i := 0; i < maxTraefikDepth+3; i++ {
		b.WriteString(strings.Repeat("  ", i) + "k" + "x:\n")
	}
	ex := ExtractAddresses(b.String())
	if ex.ProxyTooDeep == 0 {
		t.Errorf("ProxyTooDeep = 0, want the keys past %d counted", maxTraefikDepth)
	}
}

// Task 161 (M1, M2, L6, L1, H1): what a recognised proxy file held that HOPS
// couldn't read is flagged, never left to look like an ordinary empty file.
func TestRecognisedProxyFileFlags(t *testing.T) {
	// M1: an Nginx Proxy Manager export cut short.
	ex := ExtractAddresses(`[{"domain_names":["nas.example.com"],"forward_host":"192.0.2.5","forward_port":5000}`)
	if !ex.NPMUnreadable || !ex.JSONUnreadable || ex.CaddyUnreadable {
		t.Errorf("NPM cut short: npm %v json %v caddy %v", ex.NPMUnreadable, ex.JSONUnreadable, ex.CaddyUnreadable)
	}
	if ex := ExtractAddresses(`{"url": "http://192.0.2.5:80"`); ex.NPMUnreadable || !ex.JSONUnreadable {
		t.Errorf("other JSON cut short read as NPM: %+v", ex)
	}
	// M2: valid Caddy JSON whose routes match only by remote_ip and forward to a placeholder.
	ex = ExtractAddresses(`{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"remote_ip":{"ranges":["192.0.2.0/24"]}}],
 "handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"{http.request.host}:80"}]}]}]}}}}}`)
	if !ex.CaddyNoSites || len(ex.Addresses) != 0 {
		t.Errorf("Caddy JSON with no site: no sites %v, addresses %q", ex.CaddyNoSites, hostPorts(ex))
	}
	// Container names only, with no site name: no site HOPS can read, so said as "no site".
	ex = ExtractAddresses(`{"apps":{"http":{"servers":{"s":{"routes":[{"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"sonarr:8989"}]}]}]}}}}}`)
	if !ex.CaddyNoSites || ex.ProxyNoAddress != 0 {
		t.Errorf("container names only: no sites %v, by name only %d", ex.CaddyNoSites, ex.ProxyNoAddress)
	}
	// A site name forwarded only to a container name: counted as checked by its name only, not "no site".
	ex = ExtractAddresses(`{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":["sonarr.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"sonarr:8989"}]}]}]}}}}}`)
	if ex.CaddyNoSites || ex.ProxyNoAddress != 1 {
		t.Errorf("a name and a container name: no sites %v, by name only %d", ex.CaddyNoSites, ex.ProxyNoAddress)
	}
	// L6: Caddy's markers, but no apps › http › servers at the top.
	ex = ExtractAddresses(`{"apps":{"layer4":{"servers":{"x":{"routes":[]}}},"other":{"http":{"servers":{}}}}}`)
	if !ex.CaddyNoSites {
		t.Errorf("Caddy JSON with no web servers not flagged")
	}
	// A Caddy config with a site is not flagged.
	if ex := ExtractAddresses(`{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"host":["nas.example.com"]}],"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"192.0.2.5:80"}]}]}]}}}}}`); ex.CaddyNoSites || ex.ProxySites != 1 {
		t.Errorf("Caddy JSON with a site: no sites %v, proxy sites %d", ex.CaddyNoSites, ex.ProxySites)
	}
	// H1: the site names a proxy file forwards are counted (paired or not); a plain list has none.
	if ex := ExtractAddresses("a.example.com {\n\treverse_proxy sonarr:8989\n}\nb.example.com {\n\treverse_proxy 192.0.2.5:80\n}\n"); ex.ProxySites != 2 {
		t.Errorf("proxy sites = %d, want 2", ex.ProxySites)
	}
	if ex := ExtractAddresses("http://192.0.2.5:80\nnas.example.com\n"); ex.ProxySites != 0 {
		t.Errorf("a plain list counted as a proxy file: %d", ex.ProxySites)
	}
	// L1: an nginx upstream block with no "}" HOPS looks that far for is counted, never dropped quietly.
	ex = ExtractAddresses("upstream big {\n server 192.0.2.5:80;\n" + strings.Repeat("# filler\n", maxNginxUpstreamBytes/8) + "server { server_name a.example.com; location / { proxy_pass http://big; } }\n")
	if ex.ProxyNotPaired == 0 {
		t.Errorf("upstream with no end not counted")
	}
}

// Fix round (M-b, M-c, N7): SWAG's own default "server_name sonarr.*" is
// counted as a pattern (never dropped quietly) and its address is checked at
// the port it forwards to; SWAG's subfolder confs (a location block on its
// own) are put together too; an Nginx Proxy Manager host with a custom
// location keeps its main address; HAProxy's "req.hdr(host)" is never an
// address.
func TestProxyLayoutsFixRound(t *testing.T) {
	addrs := func(ex Extracted) []string {
		var out []string
		for _, a := range ex.Addresses {
			out = append(out, FileAddressText(a))
		}
		return out
	}
	swag := `server {
    listen 443 ssl;
    server_name sonarr.*;
    location / {
        include /config/nginx/proxy.conf;
        set $upstream_app 192.0.2.5;
        set $upstream_port 8989;
        set $upstream_proto http;
        proxy_pass $upstream_proto://$upstream_app:$upstream_port;
    }
}
`
	ex := ExtractAddresses(swag)
	if ex.ProxyPatterns != 1 || ex.ProxySites != 1 || len(ex.Proxies) != 0 {
		t.Errorf("SWAG sonarr.*: patterns %d, sites %d, pairs %q", ex.ProxyPatterns, ex.ProxySites, pairTexts(ex.Proxies))
	}
	if got := addrs(ex); !slices.Equal(got, []string{"http://192.0.2.5:8989"}) {
		t.Errorf("SWAG sonarr.*: addresses %q", got)
	}

	sub := `location ^~ /sonarr {
    include /config/nginx/proxy.conf;
    set $upstream_app 192.0.2.6;
    set $upstream_port 8989;
    set $upstream_proto http;
    proxy_pass $upstream_proto://$upstream_app:$upstream_port;
}
`
	if got := addrs(ExtractAddresses(sub)); !slices.Equal(got, []string{"http://192.0.2.6:8989"}) {
		t.Errorf("SWAG subfolder: addresses %q", got)
	}

	npm := `server {
  set $forward_scheme http;
  set $server         "192.0.2.20";
  set $port           8080;
  server_name nas.example.com;
  location /api {
    proxy_pass http://192.0.2.21:9000;
  }
  location / {
    include conf.d/include/proxy.conf;
  }
}
`
	ex = ExtractAddresses(npm)
	if got := pairTexts(ex.Proxies); !slices.Equal(got, []string{"nas.example.com -> http://192.0.2.21:9000", "nas.example.com -> http://192.0.2.20:8080"}) {
		t.Errorf("NPM custom location: pairs %q", got)
	}
	if got := addrs(ex); slices.Contains(got, "192.0.2.20") {
		t.Errorf("NPM custom location: bare main address left: %q", got)
	}

	ha := "frontend f\n use_backend b if { req.hdr(host) -i nas.example.com }\nbackend b\n server s 192.0.2.5:80\n"
	for _, a := range addrs(ExtractAddresses(ha)) {
		if strings.Contains(a, "hdr") {
			t.Errorf("HAProxy: %q made an address", a)
		}
	}
}

// Task 9.12, A12-7: an nginx "upstream" block named by an https:// proxy_pass (Proxmox, UniFi) is followed like one named
// by http://: the name is paired with the block's servers, reached over https, and none is said to be unusable.
func TestNginxUpstreamBehindHTTPS(t *testing.T) {
	ex := ExtractAddresses(`upstream proxmox {
	server 192.0.2.10:8006;
	server 192.0.2.11:8006;
}
server {
	server_name pve.example.com;
	location / { proxy_pass https://proxmox; }
}
`)
	want := []string{"pve.example.com -> https://192.0.2.10:8006", "pve.example.com -> https://192.0.2.11:8006"}
	if got := pairTexts(ex.Proxies); !slices.Equal(got, want) || ex.ProxyNoAddress != 0 {
		t.Errorf("pairs %q, %d names without an address; want %q and none", got, ex.ProxyNoAddress, want)
	}
	if rest, _, _ := splitBehind(ex.Addresses, ex.Proxies); len(rest) != 1 || rest[0].Host != "pve.example.com" {
		t.Errorf("checked as themselves: %+v, want the name alone", rest)
	}
}

// Task 9.12, A12-8: a setting in a comment isn't a setting, with or without a space after the "#".
func TestNginxCommentsInAServerBlockAreNotRead(t *testing.T) {
	ex := ExtractAddresses(`server {
	listen 80;
	# listen 8080;
	server_name wiki.example.lan; # server_name old.example.lan;
	root /srv/wiki;
}
server {
	listen 80;
	server_name nas.example.lan;
	location / {
		# proxy_pass http://192.0.2.9:5000;
		proxy_pass http://192.0.2.10:5000;
	}
}
`)
	if hasAddr(ex, FileAddress{Host: "wiki.example.lan", Port: 8080}) || !hasAddr(ex, FileAddress{Host: "wiki.example.lan"}) {
		t.Errorf("addresses %q, want wiki.example.lan at its own port, not the commented one", hostPorts(ex))
	}
	if got, want := pairTexts(ex.Proxies), []string{"nas.example.lan -> http://192.0.2.10:5000"}; !slices.Equal(got, want) {
		t.Errorf("pairs %q, want %q", got, want)
	}
}

// The same, for comments of other shapes: one that ends in the setting's own word, one between a setting's names, one
// with a brace of its own, and a "#" inside quotes.
func TestNginxCommentsOfOtherShapes(t *testing.T) {
	ex := ExtractAddresses(`server {
	# the server_name
	server_name films.example.lan # the main one
		series.example.lan;
	# location /old {
	location / {
		proxy_pass http://192.0.2.10:5000; # proxy_pass http://192.0.2.9:5000;
		set $note "a # b";
	}
}
server {
	server_name last.example.lan;
	proxy_pass http://192.0.2.11:5000;
	# }
}
`)
	want := []string{"films.example.lan -> http://192.0.2.10:5000", "series.example.lan -> http://192.0.2.10:5000", "last.example.lan -> http://192.0.2.11:5000"}
	if got := pairTexts(ex.Proxies); !slices.Equal(got, want) {
		t.Errorf("pairs %q, want %q", got, want)
	}
	for _, p := range ex.Proxies {
		if p.PathOnly {
			t.Errorf("%+v is said to be forwarded from a path only", p)
		}
	}
}
