package discovery

import (
	"slices"
	"strings"
	"testing"
)

// Task 161: the common proxy layouts that paired nothing before (so every
// site showed twice, once by name and once by address) now pair, and the
// rest of each file (its names) is all that is left as rows. A recognised
// layout whose address can't be read says how many names (ProxyNoAddress),
// and a container name or localhost is counted (ProxyLocal), for every proxy.
func TestProxyLayoutsPairAndLeaveOnlyNames(t *testing.T) {
	cases := []struct {
		name, text string
		pairs      []string // want, in order
		rest       []string // the addresses left as rows after pairing, in order
		noAddr     int
		local      int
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
`, []string{"nas.example.com -> http://192.0.2.5:5000"}, []string{"nas.example.com", "sonarr.example.com", "odd.example.com"}, 2, 1},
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
`, []string{"nas.example.com -> http://192.0.2.20:8080"}, []string{"nas.example.com"}, 0, 0},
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
			[]string{"nas.example.com", "jellyfin.example.com", "films.example.com", "wiki.example.com"}, 0, 0},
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
`, []string{"nas.example.com -> 192.0.2.5:5000", "wiki.example.com -> 192.0.2.7:3000"}, []string{"nas.example.com", "wiki.example.com", "other.example.com", "192.0.2.8:80"}, 1, 0},
		{"IPv6 upstreams", "nas.example.com {\n\treverse_proxy [fd00::5]:8080\n}\nserver { server_name wiki.example.com; location / { proxy_pass http://[fd00::6]:3000; } }\n",
			[]string{"nas.example.com -> [fd00::5]:8080", "wiki.example.com -> http://[fd00::6]:3000"}, []string{"nas.example.com", "wiki.example.com"}, 0, 0},
		{"Traefik service from another provider", "http:\n  routers:\n    wiki:\n      rule: Host(`wiki.example.com`)\n      service: wiki@docker\n    nas:\n      rule: Host(`nas.example.com`)\n      service: nas@file\n  services:\n    nas:\n      loadBalancer:\n        servers:\n          - url: http://192.0.2.5:5000\n",
			[]string{"nas.example.com -> http://192.0.2.5:5000"}, []string{"wiki.example.com", "nas.example.com"}, 1, 0},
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
`, []string{"nas.example.com -> 192.0.2.5:5000", "wiki.example.com -> https://192.0.2.7:3000"}, []string{"nas.example.com", "wiki.example.com", "jellyfin.example.com", "gone.example.com"}, 2, 1},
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
`, []string{"nas.example.com -> http://192.0.2.5:5000", "storage.example.com -> http://192.0.2.5:5000"}, []string{"nas.example.com", "storage.example.com", "lb.example.com", "static.example.com"}, 1, 0},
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
			if ex.ProxyNoAddress != c.noAddr || ex.ProxyLocal != c.local {
				t.Errorf("not matched %d, container/own machine %d; want %d, %d", ex.ProxyNoAddress, ex.ProxyLocal, c.noAddr, c.local)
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
