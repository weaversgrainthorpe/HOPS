package discovery

import (
	"fmt"
	"slices"
	"testing"
)

// Phase 3.7c d5: a made-up, homelab-like sample of every kind of file Sites from a file reads (testdata/files/
// samples: comments, setting names that look like names, upstreams, wildcards, IPv6, e-mails, versions, file
// names, code, copies, a redirect-only root), each pinned to exactly what HOPS reads from it: every address,
// every name paired with the address it forwards to, and the counts the check says. A setting name, file name,
// version, piece of code or non-web port read as a site, or a web address missed, fails here.
//
// What is still read on purpose though it may not be one of your sites is named in a comment on its row.
//
// The samples are for reading only: never run a file check on them, as some name this computer (127.0.0.1) and a
// check would open what listens there.

type sampleWant struct {
	file  string
	addrs []string // scheme|host|port|path, in the order found
	pairs []string // name>scheme|host|port, in order; nil: none
	paths []string // the path words tried on an address whose main page is no use; nil: none
	favs  int      // listed, not checked: favourites that aren't a website, and ranges of addresses (192.168.50.0/24)
	off   []string // a proxy's sites that are turned off (Extracted.TurnedOff)
	// The counts the check says (Extracted's fields of the same names).
	nmapOther, proxySites, patterns, noAddress int
}

func sampleGot(ex Extracted) sampleWant {
	var got sampleWant
	got.addrs = hostPorts(ex)
	for _, p := range ex.Proxies {
		got.pairs = append(got.pairs, fmt.Sprintf("%s>%s|%s|%d", p.Name, p.Upstream.Scheme, p.Upstream.Host, p.Upstream.Port))
	}
	got.paths = ex.Paths
	got.favs = len(ex.Favourites)
	got.off = ex.TurnedOff
	got.nmapOther, got.proxySites, got.patterns, got.noAddress = ex.NmapOther, ex.ProxySites, ex.ProxyPatterns, ex.ProxyNoAddress
	return got
}

func checkSample(t *testing.T, want sampleWant) {
	t.Helper()
	got := sampleGot(ExtractAddresses(readFixture(t, "samples/"+want.file)))
	if !slices.Equal(got.addrs, want.addrs) {
		t.Errorf("%s: addresses\n got %q\nwant %q", want.file, got.addrs, want.addrs)
	}
	if !slices.Equal(got.pairs, want.pairs) {
		t.Errorf("%s: pairs\n got %q\nwant %q", want.file, got.pairs, want.pairs)
	}
	if !slices.Equal(got.off, want.off) {
		t.Errorf("%s: turned off got %q, want %q", want.file, got.off, want.off)
	}
	if !slices.Equal(got.paths, want.paths) {
		t.Errorf("%s: path words got %q, want %q", want.file, got.paths, want.paths)
	}
	if got.favs != want.favs || got.nmapOther != want.nmapOther || got.proxySites != want.proxySites ||
		got.patterns != want.patterns || got.noAddress != want.noAddress {
		t.Errorf("%s: counts got favs=%d other services=%d proxy sites=%d patterns=%d no address=%d, want %d %d %d %d %d",
			want.file, got.favs, got.nmapOther, got.proxySites, got.patterns, got.noAddress,
			want.favs, want.nmapOther, want.proxySites, want.patterns, want.noAddress)
	}
}

// Favourites files: only each favourite's own address (d2), whatever its title, folder, note or code says.
func TestSampleBookmarks(t *testing.T) {
	checkSample(t, sampleWant{file: "bookmarks-chrome.html", addrs: []string{
		"https|proxmox.home.arpa|8006|", "http|192.168.50.10|5000|", "https|192.168.50.10|5001|",
		"http|pihole.lan|0|/admin/index.php", "http|homeassistant.lan|8123|/lovelace/0",
		"https|grafana.home.example.com|0|/d/abc123/node-exporter", "https|grafana.home.example.com|0|",
		"http|fd00:50::10|5000|", "http|router.lan|0|", "http|nas|5000|",
		"https|unifi.home.arpa|8443|/manage/site/default/dashboard",
		"https|www.example.com|0|/docs/v1.2.3/install.html",
		"https|github.com|0|/example/homelab/blob/main/docker-compose.yml", "https|shop.example.co.uk|0|",
	}, favs: 9})
	checkSample(t, sampleWant{file: "bookmarks-firefox.html", addrs: []string{
		"https|jellyfin.home.arpa|0|/web/index.html", "http|10.0.0.21|9000|", "https|vaultwarden.home.arpa|0|",
		"http|octopi.local|0|", "https|192.168.50.1|0|/cgi-bin/luci/",
	}, favs: 3})
	checkSample(t, sampleWant{file: "bookmarks-safari.html", addrs: []string{
		"http|nextcloud.home.arpa|0|/apps/files/", "https|paperless.home.arpa|8000|/dashboard",
		"http|192.168.50.40|8080|", "https|blog.example.org|0|/2026/11/caddy-vs-traefik.html",
	}})
	checkSample(t, sampleWant{file: "immich.url", addrs: []string{"https|immich.home.arpa|0|/photos"}})
}

// Reverse proxy settings.
func TestSampleProxies(t *testing.T) {
	// The ACME server (acme_ca) is a web address in the file, so it is checked like any other.
	checkSample(t, sampleWant{file: "Caddyfile", addrs: []string{
		"https|acme-staging-v02.api.letsencrypt.org|0|/directory", "https|hops.home.example.com|0|",
		"https|192.168.50.10|5001|", "http|printer.lan|0|", "|home.example.com|0|", "|hops.home.example.com|0|",
		"|192.168.50.2|8080|", "|jellyfin.home.example.com|0|", "|192.168.50.20|8096|", "|nas.home.example.com|0|",
		"|ha.home.example.com|0|", "|grafana.lan|80|", "|grafana.home.arpa|0|", "|192.168.50.21|3000|", "|wiki.lan|0|",
		"|192.168.50.50|631|",
	}, pairs: []string{
		"hops.home.example.com>|192.168.50.2|8080", "jellyfin.home.example.com>|192.168.50.20|8096",
		"nas.home.example.com>https|192.168.50.10|5001", "grafana.lan>|192.168.50.21|3000",
		"grafana.home.arpa>|192.168.50.21|3000", "printer.lan>|192.168.50.50|631",
	}, paths: []string{"/api/health"}, favs: 1, proxySites: 7, noAddress: 1})
	checkSample(t, sampleWant{file: "caddy.json", addrs: []string{
		"|home.example.com|0|", "|grafana.home.example.com|0|", "http|192.168.50.21|3000|", "|nas.home.example.com|0|",
		"https|192.168.50.10|5001|", "|ha.home.example.com|0|",
	}, pairs: []string{"grafana.home.example.com>http|192.168.50.21|3000", "nas.home.example.com>https|192.168.50.10|5001"},
		proxySites: 3, noAddress: 1})
	// The font address in the security policy header is a web address in the file, so it is checked. wiki.lan's
	// own server (listen 8080, no proxy) is checked at that port.
	checkSample(t, sampleWant{file: "nginx.conf", addrs: []string{
		"https|fonts.example.com|0|", "http|192.168.50.21|3000|", "https|10.0.0.21|9443|", "|127.0.0.11|0|",
		"|192.168.50.20|8096|", "|jellyfin.home.example.com|0|", "|grafana.home.example.com|0|", "|grafana.lan|0|",
		"|wiki.lan|8080|", "|portainer.home.example.com|0|",
	}, pairs: []string{
		"jellyfin.home.example.com>|192.168.50.20|8096", "grafana.home.example.com>http|192.168.50.21|3000",
		"grafana.lan>http|192.168.50.21|3000", "portainer.home.example.com>https|10.0.0.21|9443",
	}, paths: []string{"/api/live"}, proxySites: 5, patterns: 1})
	checkSample(t, sampleWant{file: "traefik-dynamic.yml", addrs: []string{
		"http|192.168.50.21|3000|", "https|192.168.50.10|5001|", "|traefik.home.example.com|0|",
		"|grafana.home.example.com|0|", "|grafana.lan|0|", "|nas.home.example.com|0|",
	}, pairs: []string{
		"grafana.home.example.com>http|192.168.50.21|3000", "grafana.lan>http|192.168.50.21|3000",
		"nas.home.example.com>https|192.168.50.10|5001",
	}, paths: []string{"/api/health"}, favs: 1, proxySites: 4, noAddress: 1})
	checkSample(t, sampleWant{file: "haproxy.cfg", addrs: []string{
		"|fd00:50::21|3000|", "|nas.home.example.com|0|", "|grafana.home.example.com|0|", "|grafana.lan|0|",
		"|192.168.50.10|5001|", "|192.168.50.21|3000|", "|homeassistant.lan|8123|", "|127.0.0.1|48080|",
	}, pairs: []string{
		"nas.home.example.com>https|192.168.50.10|5001", "grafana.home.example.com>|192.168.50.21|3000",
		"grafana.home.example.com>|fd00:50::21|3000", "grafana.lan>|192.168.50.21|3000", "grafana.lan>|fd00:50::21|3000",
	}, paths: []string{"/stats", "/api", "/webman/index.cgi"}, proxySites: 3})
	checkSample(t, sampleWant{file: "apache-sites.conf", addrs: []string{
		"https|wiki.home.example.com|0|", "http|192.168.50.30|3000|", "http|192.168.50.10|5000|",
		"|wiki.home.example.com|0|", "|wiki.lan|0|", "|files.home.example.com|0|",
	}, pairs: []string{"wiki.home.example.com>http|192.168.50.30|3000", "files.home.example.com>http|192.168.50.10|5000"},
		favs: 1, proxySites: 2})
}

// nmap results: the web ports of each machine; the other open ports are counted. A printer's raw printing port
// (jetdirect, 9100) isn't a web page; its CUPS page (ipp, 631) is.
func TestSampleNmap(t *testing.T) {
	checkSample(t, sampleWant{file: "nmap-scan.xml", addrs: []string{
		"http|192.168.50.10|5000|", "https|192.168.50.10|5001|", "|192.168.50.21|3000|", "http|192.168.50.21|9090|",
		"|192.168.50.50|631|",
	}, nmapOther: 7})
	checkSample(t, sampleWant{file: "nmap-scan.gnmap", addrs: []string{
		"http|192.168.50.10|5000|", "https|192.168.50.10|5001|", "|192.168.50.21|3000|", "http|192.168.50.21|9090|",
		"|192.168.50.50|631|",
	}, nmapOther: 4})
}

// Local DNS or DHCP lists, and anything else: every address and name in the text.
func TestSampleLists(t *testing.T) {
	checkSample(t, sampleWant{file: "pihole-custom.list", addrs: []string{
		"|192.168.50.10|0|", "|nas.lan|0|", "|192.168.50.11|0|", "|pve01.lan|0|", "|192.168.50.21|0|", "|grafana.lan|0|",
		"|nas6.lan|0|",
	}})
	// A DHCP list: names without a dot (Johns-iPhone) aren't read; the addresses are.
	checkSample(t, sampleWant{file: "router-dhcp-leases.csv", addrs: []string{
		"|192.168.50.10|0|", "|pve01.lan|0|", "|192.168.50.11|0|", "|192.168.50.123|0|", "|192.168.50.124|0|",
		"|hp-laserjet-m110w.lan|0|", "|192.168.50.50|0|", "|192.168.50.125|0|",
	}})
	// Grafana's first row has its owner's email address after its web address, so nothing before that is read, and "an
	// address" is listed (hideSignIns); its second row gives both addresses.
	checkSample(t, sampleWant{file: "services-inventory.csv", addrs: []string{
		"http|192.168.50.20|8096|", "http|pihole.lan|0|/admin", "https|grafana.home.arpa|0|",
		"|192.168.50.20|0|", "|192.168.50.2|0|", "|192.168.50.40|0|", "|10.0.0.25|0|", "|192.168.50.21|0|",
	}, paths: []string{"/status/home"}, favs: 1})
	// A dashboard's settings: its links (the footer's and the docs' links are web addresses in the file too).
	checkSample(t, sampleWant{file: "homer-config.yml", addrs: []string{
		"https|github.com|0|/bastienwirtz/homer/blob/main/docs/configuration.md", "https|bulma.io|0|",
		"https|vuejs.org|0|", "https|github.com|0|/example/homelab", "https|jellyfin.home.arpa|0|",
		"http|192.168.50.30|8989|", "https|pve01.home.arpa|8006|", "http|pihole.lan|0|/admin", "http|192.168.50.2|0|",
	}})
}

// A setting's name is never a site, though it is written like one (server.port, light.kitchen, log.ftl): a word
// with dots where a setting's name goes (at the start of its line, before ":" or "=", or a [section] of its own).
// A name with a home ending there (nas.lan: 192.168.50.10) is still read.
func TestSampleSettingNamesArentSites(t *testing.T) {
	// light.kitchen, homeassistant.components.mqtt: setting names.
	checkSample(t, sampleWant{file: "homeassistant-configuration.yaml", addrs: []string{
		"http|homeassistant.local|8123|", "https|ha.home.example.com|0|", "https|grafana.home.arpa|0|/d/home",
		"|192.168.50.2|0|",
	}, favs: 1})
	// Pi-hole's settings (pihole.toml) are read only for its local DNS records (dns.hosts, dns.cnameRecords) and its
	// DHCP hosts (dhcp.hosts): never its comments (the docs link, the example's addresses), its
	// upstream DNS servers, its DHCP pool's bounds, its router or its own name (pi.hole).
	checkSample(t, sampleWant{file: "pihole.toml", addrs: []string{
		"|192.168.50.10|0|", "|nas.lan|0|", "|192.168.50.21|0|", "|grafana.lan|0|", "|192.168.50.20|0|", "|jellyfin.lan|0|",
		"|photos.lan|0|", "|192.168.50.40|0|", "|octopi.lan|0|",
	}})
	// [http.routers.jellyfin], [[http.services.jellyfin.loadBalancer.servers]]: sections, not sites.
	checkSample(t, sampleWant{file: "traefik-dynamic.toml", addrs: []string{
		"http|192.168.50.20|8096|", "|jellyfin.home.example.com|0|", "|sonarr.home.example.com|0|",
	}, pairs: []string{"jellyfin.home.example.com>http|192.168.50.20|8096"}, proxySites: 2, noAddress: 1})
}

func TestExtractSettingNamesArentSites(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"server.port: 8080\n", ""},
		{"  spring.datasource.url=jdbc:postgresql://db/app\n", ""},
		{"  - \"traefik.enable=true\"\n", ""},
		{"log.ftl = \"/var/log/pihole/FTL.log\"\n", ""},
		{"[webserver.api]\n", ""},
		{"  [[http.services.web.loadBalancer.servers]]\n", ""},
		{"light.kitchen:\n", ""},
		// Not a setting's name: a name that is a setting's value, or with a home ending, or followed by a port.
		{"host: grafana.example.com\n", "|grafana.example.com|0|"},
		{"nas.lan: 192.168.50.10\n", "|nas.lan|0| |192.168.50.10|0|"},
		{"grafana.example.com:3000\n", "|grafana.example.com|3000|"},
		{"see grafana.example.com: it has the dashboards\n", "|grafana.example.com|0|"},
		{"[grafana.example.com is down]\n", "|grafana.example.com|0|"},
	} {
		got := fmt.Sprint(hostPorts(ExtractAddresses(c.text)))
		if want := "[" + c.want + "]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
	}
}

// A blocked name is never a site: a hosts-file line that answers with no address (0.0.0.0, ::) or with the
// machine the file is on (127.x, ::1), as dnsmasq's blocklist lines already are; and an ad-block filter rule
// (||ads.example.net^, AdGuard's user rules).
func TestSampleBlockedNamesArentSites(t *testing.T) {
	// tracker.example.net (0.0.0.0) and the lines for the file's own machine (localhost, hopsbox) aren't read.
	checkSample(t, sampleWant{file: "hosts", addrs: []string{
		"|192.168.50.10|0|", "|nas.home.arpa|0|", "|192.168.50.11|0|", "|pve01.home.arpa|0|", "|192.168.50.20|0|",
		"|jellyfin.home.arpa|0|", "|192.168.50.21|0|", "|grafana.home.arpa|0|", "|grafana.lan|0|", "|nas6.home.arpa|0|",
		"|10.0.0.21|0|", "|portainer.lan|0|",
	}})
	// ads.example.net and cdn.example.org (user rules) aren't read, nor the DNS servers it asks (upstream_dns,
	// bootstrap_dns, fallback_dns, local_ptr_upstreams) or the DHCP pool's bounds (range_start, range_end).
	// Still read: the filter list's address, and the router (the DHCP gateway).
	checkSample(t, sampleWant{file: "AdGuardHome.yaml", addrs: []string{
		"https|adguardteam.github.io|0|/HostlistsRegistry/assets/filter_1.txt",
		"|nas.lan|0|", "|192.168.50.10|0|", "|grafana.home.arpa|0|", "|192.168.50.21|0|", "|192.168.50.30|0|",
		"|192.168.50.1|0|",
	}})
}

func TestExtractBlockedNamesArentSites(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"0.0.0.0 ads.example.net\n", ""},
		{"0.0.0.0\tads.example.net tracker.example.net # blocked\n", ""},
		{":: ads.example.net\n", ""},
		{"127.0.0.1 ads.example.net\n", ""},
		{"::1 localhost ip6-localhost\n", ""},
		{"||ads.example.net^\n", ""},
		{"@@||cdn.example.org^$important\n", ""},
		// Not blocked: a home record, an address with a port, a name after a single |.
		{"192.168.50.10 nas.lan\n", "|192.168.50.10|0| |nas.lan|0|"},
		{"127.0.0.1:8080 is HOPS\n", "|127.0.0.1|8080|"},
		{"| nas.lan | 192.168.50.10 |\n", "|nas.lan|0| |192.168.50.10|0|"},
	} {
		got := fmt.Sprint(hostPorts(ExtractAddresses(c.text)))
		if want := "[" + c.want + "]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
	}
}

// A local DNS server's own names are never a site: a reverse-lookup name (10.50.168.192.in-addr.arpa), the home
// zone itself (home.arpa), and a spare copy of a settings file (dnsmasq.conf.example).
func TestSampleDNSServerNamesArentSites(t *testing.T) {
	// The 127.0.0.1 it listens on is still read (left to the owner, d5's report).
	checkSample(t, sampleWant{file: "dnsmasq.conf", addrs: []string{
		"|127.0.0.1|0|", "|192.168.50.2|0|", "|192.168.50.1|0|", "|192.168.50.10|0|", "|192.168.50.11|0|", "|nas.lan|0|",
		"|grafana.lan|0|", "|192.168.50.21|0|", "|jellyfin.lan|0|", "|192.168.50.20|0|", "|photos.lan|0|",
	}})
	checkSample(t, sampleWant{file: "unbound.conf", addrs: []string{
		"|127.0.0.1|0|", "|nas.home.arpa|0|", "|192.168.50.10|0|", "|pve01.home.arpa|0|", "|192.168.50.11|0|",
		"|nas6.home.arpa|0|",
	}, favs: 2})
}

func TestExtractDNSServerNamesArentSites(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"ptr-record=10.50.168.192.in-addr.arpa,nas.lan\n", "|nas.lan|0|"},
		{"local-zone: 0.0.d.f.ip6.arpa. static\n", ""},
		{"private-domain: \"home.arpa\"\n", ""},
		{"See dnsmasq.conf.example and nginx.conf.orig\n", ""},
		// Still read: a name under the home zone, a site whose name holds a file-like word.
		{"nas.home.arpa conf.example.com\n", "|nas.home.arpa|0| |conf.example.com|0|"},
	} {
		got := fmt.Sprint(hostPorts(ExtractAddresses(c.text)))
		if want := "[" + c.want + "]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
	}
}

// A Docker Compose file: Traefik's labels pair a router's name with its service's address (the file's own
// services: isn't Traefik's), an image's registry (lscr.io) isn't a site, and extra_hosts' name:address is a name
// and an address (not printer.lan on port 192).
func TestSampleComposeFile(t *testing.T) {
	// host.docker.internal is still read (left to the owner, d5's report).
	checkSample(t, sampleWant{file: "docker-compose.yml", addrs: []string{
		"http|192.168.50.31|7878|", "|printer.lan|0|", "|192.168.50.50|0|", "|host.docker.internal|0|",
		"|sonarr.home.example.com|0|", "|radarr.home.example.com|0|",
	}, pairs: []string{"radarr.home.example.com>http|192.168.50.31|7878"}, proxySites: 2, noAddress: 1})
}

func TestExtractComposeWords(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"    image: ghcr.io/example/app:1.2.3\n", ""},
		{"  - image: nas.lan:5000/myapp:latest\n", ""},
		{"  - \"printer.lan:192.168.50.50\"\n", "|printer.lan|0| |192.168.50.50|0|"},
		{"nas.lan:192.168.50.10:5000\n", "|nas.lan|0| |192.168.50.10|5000|"},
		// Still read: an address with its port.
		{"grafana.lan:3000 and 192.168.50.21:3000\n", "|grafana.lan|3000| |192.168.50.21|3000|"},
	} {
		got := fmt.Sprint(hostPorts(ExtractAddresses(c.text)))
		if want := "[" + c.want + "]"; got != want {
			t.Errorf("%q: got %s, want %s", c.text, got, want)
		}
	}
}

// An Nginx Proxy Manager export (its proxy hosts, as its API gives them): each host's names, and the address it
// forwards to on its port (forward_host and forward_port are written apart, as for nginx's set $upstream_…), so
// the name and that address are one result; a location's address too. A certificate's names (home.example.com,
// *.home.example.com) are neither sites nor names the proxy forwards.
func TestSampleNPMExport(t *testing.T) {
	// ha.home.example.com is turned off ("enabled": false): listed once, not read as a site.
	checkSample(t, sampleWant{file: "npm-proxy-hosts.json", addrs: []string{
		"|nas.home.example.com|0|", "http|192.168.50.10|5000|", "http|192.168.50.10|5080|",
		"|grafana.home.example.com|0|", "|grafana.lan|0|", "http|192.168.50.21|3000|",
	}, pairs: []string{
		"nas.home.example.com>http|192.168.50.10|5000", "grafana.home.example.com>http|192.168.50.21|3000",
		"grafana.lan>http|192.168.50.21|3000",
	}, paths: []string{"/photo"}, off: []string{"ha.home.example.com"}, proxySites: 3})
}

func TestNPMForwardAddressIsCheckedOnItsPort(t *testing.T) {
	ex := ExtractAddresses(`[{"domain_names":["nas.example.com"],"forward_scheme":"http","forward_host":"192.0.2.5","forward_port":5000},` +
		`{"id":3,"provider":"letsencrypt","nice_name":"cert.example.com","domain_names":["cert.example.com","*.example.com"]}]`)
	if got := fmt.Sprint(hostPorts(ex)); got != "[|nas.example.com|0| http|192.0.2.5|5000|]" {
		t.Errorf("addresses %s", got)
	}
	if ex.ProxySites != 1 || ex.ProxyPatterns != 0 || ex.ProxyNoAddress != 0 {
		t.Errorf("proxy sites %d, patterns %d, no address %d: want 1 0 0", ex.ProxySites, ex.ProxyPatterns, ex.ProxyNoAddress)
	}
}

// An address written without http:// on a port that is never a web page (SSH's 22, DNS's 53, PostgreSQL's 5432…)
// isn't checked: it is counted with the other services that aren't web pages, as an nmap file's are. A path word
// that names a file of settings or data (/letsencrypt/acme.json) isn't tried as a page.
func TestSampleNonWebPortsArentSites(t *testing.T) {
	// nas.lan:22 and db01.lan:5432 are counted, not checked. Still read: the code words window.location.hostname
	// and http.server, a label's app.kubernetes.io, the time servers, and the DNS servers 1.1.1.1 and 9.9.9.9
	// (left to the owner, d5's report). Not read, but listed as "an address": Proxmox's, with "(root@pam)" after it on
	// its line (hideSignIns).
	checkSample(t, sampleWant{file: "notes.txt", addrs: []string{
		"http|192.168.50.12|32400|/web", "http|wiki.lan|0|", "https|wiki.home.arpa|0|",
		"|fd00:50::20|5000|", "|192.168.50.10|5000|", "|nas.lan|0|", "|grafana.home.arpa|3000|",
		"|homeassistant.local|8123|", "|printer.lan|0|", "|192.168.50.1|0|", "|pool.ntp.org|0|", "|time.cloudflare.com|0|",
		"|1.1.1.1|0|", "|9.9.9.9|0|", "|172.18.0.1|0|", "|window.location.hostname|0|", "|app.kubernetes.io|0|",
		"|http.server|0|",
	}, favs: 2, nmapOther: 2})
	// The DNS resolvers 1.1.1.1:53 and 9.9.9.9:53 are counted, not checked; the ACME server is a web address.
	checkSample(t, sampleWant{file: "traefik.yml", addrs: []string{
		"https|acme-staging-v02.api.letsencrypt.org|0|/directory",
	}, nmapOther: 2})
}

// The note about these addresses (Task 7.26, the browser's nmapCountLines) gives http://nas.lan:3306 as one HOPS does
// check when it is written so, and port 22 as one it never opens: both stay true.
func TestNonWebPortNoteExamplesAreTrue(t *testing.T) {
	ex := ExtractAddresses("http://nas.lan:3306\n")
	if got := fmt.Sprint(hostPorts(ex)); got != "[http|nas.lan|3306|]" || ex.NmapOther != 0 {
		t.Errorf("http://nas.lan:3306: got %s and %d other", got, ex.NmapOther)
	}
	if ex := ExtractAddresses("nas.lan:3306\n"); len(ex.Addresses) != 0 || ex.NmapOther != 1 {
		t.Errorf("nas.lan:3306: got %+v, want it counted, not checked", ex)
	}
	if fileBadPorts["3306"] || !fileBadPorts["22"] {
		t.Errorf("never opened: 3306 %v, 22 %v; want false, true", fileBadPorts["3306"], fileBadPorts["22"])
	}
}

func TestExtractNonWebPortsCountedNotRead(t *testing.T) {
	for _, c := range []struct {
		text, want string
		other      int
	}{
		{"nas.lan:22 192.168.50.5:53 [fd00::5]:5432\n", "", 3},
		{"nas.lan:22 and again nas.lan:22\n", "", 1},
		// Still read: a web address on that port, written so, and a web port.
		{"http://nas.lan:22/ nas.lan:5000\n", "http|nas.lan|22| |nas.lan|5000|", 0},
	} {
		ex := ExtractAddresses(c.text)
		got := fmt.Sprint(hostPorts(ex))
		if want := "[" + c.want + "]"; got != want || ex.NmapOther != c.other {
			t.Errorf("%q: got %s and %d other, want %s and %d", c.text, got, ex.NmapOther, want, c.other)
		}
	}
	if got := ExtractAddresses("/letsencrypt/acme.json /config/settings.yml /admin/index.php /grafana\n").Paths; !slices.Equal(got, []string{"/admin/index.php", "/grafana"}) {
		t.Errorf("path words %q", got)
	}
}
