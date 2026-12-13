package discovery

import (
	"fmt"
	"slices"
	"testing"
)

// Phase 3.7c d6 (controller 2026-12-13, D3–D5, D7, D9, D10): what a DNS server's, a proxy's or nmap's file holds
// that is never one of your sites isn't read: the DNS servers a DNS server asks, a DHCP pool's bounds, a Pi-hole's
// settings beyond its local records and DHCP hosts, a proxy's site that is turned off, a printer's raw printing
// port. A site a proxy serves itself on its own port is read at that port.

func extractedHosts(text string) string { return fmt.Sprint(hostPorts(ExtractAddresses(text))) }

// D3 and D5: the DNS servers AdGuard Home (and Pi-hole's older setupVars.conf) asks, and the DHCP pool's bounds.
func TestExtractDNSServersAndDHCPBoundsArentSites(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"dns:\n  upstream_dns:\n    - https://dns10.quad9.net/dns-query\n    - 192.0.2.53\n  port: 53\nnas.lan\n", "[|nas.lan|0|]"},
		{"dns:\n  bootstrap_dns:\n  - 9.9.9.10\n  - 149.112.112.10\n  fallback_dns: [1.0.0.1, 8.8.4.4]\n", "[]"},
		{"  local_ptr_upstreams:\n    - 192.168.50.1\n  cache_size: 4\n", "[]"},
		{"  dhcpv4:\n    gateway_ip: 192.168.50.1\n    range_start: 192.168.50.100\n    range_end: 192.168.50.200\n",
			"[|192.168.50.1|0|]"},
		{"PIHOLE_DNS_1=1.1.1.1\nPIHOLE_DNS_2=9.9.9.9\nDHCP_START=192.168.50.100\nDHCP_END=192.168.50.200\nDHCP_ROUTER=192.168.50.1\n",
			"[|192.168.50.1|0|]"},
		// The list ends where the next setting at its own depth starts.
		{"upstream_dns:\n  - 192.0.2.53\nrewrites:\n  - domain: nas.lan\n", "[|nas.lan|0|]"},
	} {
		if got := extractedHosts(c.text); got != c.want {
			t.Errorf("%q: got %s, want %s", c.text, got, c.want)
		}
	}
}

// D3 across the line where the text is read in two pieces: a DNS server list that starts in one piece and goes on
// in the next is still left out whole.
func TestExtractDNSServerListAcrossPieces(t *testing.T) {
	pad := ""
	for len(pad) < fileScanChunk-40 {
		pad += "# a comment line that holds no address at all\n"
	}
	text := pad + "upstream_dns:\n" + "  - 192.0.2.53\n  - 192.0.2.54\n  - 192.0.2.55\n  - 192.0.2.56\nnas.lan\n"
	if got := extractedHosts(text); got != "[|nas.lan|0|]" {
		t.Errorf("got %s", got)
	}
}

// D4: a Pi-hole's settings file is read only for dns.hosts, dns.cnameRecords and dhcp.hosts.
func TestExtractPiholeTOMLReadsOnlyItsRecords(t *testing.T) {
	text := "# Pi-hole configuration file (v6.0)\n[dns]\n  upstreams = [\"1.1.1.1\"]\n" +
		"  # Example: hosts = [ \"127.0.0.1 mylocal\" ]\n  hosts = [ \"192.168.50.10 nas.lan\", # the NAS\n" +
		"    \"192.168.50.11 pve.lan\" ]\n  cnameRecords = [\"photos.lan,nas.lan\"]\n  domain = \"lan\"\n" +
		"[dns.cache]\n  hosts = [\"192.0.2.9 not.lan\"]\n" +
		"[dhcp]\n  start = \"192.168.50.100\"\n  router = \"192.168.50.1\"\n  hosts = [\"12:34:56:78:9a:bc,192.168.50.40,octopi.lan\"]\n" +
		"[webserver]\n  domain = \"pi.hole\"\n  # see https://docs.pi-hole.net/\n"
	want := "[|192.168.50.10|0| |nas.lan|0| |192.168.50.11|0| |pve.lan|0| |photos.lan|0| |192.168.50.40|0| |octopi.lan|0|]"
	if got := extractedHosts(text); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	// Not Pi-hole's (no [dns] section of its own): read as any other text.
	if got := extractedHosts("[server]\nhosts = [\"nas.lan\"]\nrouter = \"192.168.50.1\"\n"); got != "[|nas.lan|0| |192.168.50.1|0|]" {
		t.Errorf("not a Pi-hole file: got %s", got)
	}
}

// D7: an nginx server that serves a site itself (no proxy_pass) on a port of its own is checked at that port.
func TestExtractNginxOwnSiteOnItsPort(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"server {\n  listen 8080;\n  server_name wiki.lan;\n  root /var/www/wiki;\n}\n", "[|wiki.lan|8080|]"},
		{"server {\n  listen 8443 ssl;\n  listen [::]:8443 ssl;\n  server_name docs.lan;\n  root /srv;\n}\n", "[https|docs.lan|8443|]"},
		{"server {\n  listen 192.168.50.5:81;\n  server_name a.lan b.lan;\n  root /srv;\n}\n", "[|192.168.50.5|81| |a.lan|81| |b.lan|81|]"},
		// The usual ports: the name alone, as before.
		{"server {\n  listen 80;\n  server_name plain.lan;\n  root /srv;\n}\n", "[|plain.lan|0|]"},
		{"server {\n  listen 443 ssl;\n  server_name secure.lan;\n  root /srv;\n}\n", "[|secure.lan|0|]"},
	} {
		if got := extractedHosts(c.text); got != c.want {
			t.Errorf("%q: got %s, want %s", c.text, got, c.want)
		}
	}
}

// D9: an Nginx Proxy Manager proxy host that is turned off is listed once, by its names, and none of what it holds
// (its names, the address it forwards to, its locations) is read; its certificate's names still aren't sites.
func TestExtractNPMTurnedOffHosts(t *testing.T) {
	ex := ExtractAddresses(`[{"domain_names":["on.example.com"],"forward_scheme":"http","forward_host":"192.0.2.5","forward_port":5000,"enabled":true},` +
		`{"domain_names":["off.example.com","off.lan"],"forward_scheme":"http","forward_host":"192.0.2.6","forward_port":8080,"enabled":false,` +
		`"locations":[{"path":"/x","forward_scheme":"http","forward_host":"192.0.2.7","forward_port":81}],` +
		`"certificate":{"provider":"letsencrypt","nice_name":"cert.example.com","domain_names":["cert.example.com"]}},` +
		`{"domain_names":["zero.example.com"],"forward_host":"192.0.2.8","forward_port":80,"enabled":0}]`)
	if got := fmt.Sprint(hostPorts(ex)); got != "[|on.example.com|0| http|192.0.2.5|5000|]" {
		t.Errorf("addresses %s", got)
	}
	if want := []string{"off.example.com, off.lan", "zero.example.com"}; !slices.Equal(ex.TurnedOff, want) {
		t.Errorf("turned off %q, want %q", ex.TurnedOff, want)
	}
	if ex.ProxySites != 1 || ex.ProxyNoAddress != 0 || ex.ProxyLocal != 0 {
		t.Errorf("proxy sites %d, no address %d, local %d: want 1 0 0", ex.ProxySites, ex.ProxyNoAddress, ex.ProxyLocal)
	}
	// The address a turned-off host forwards to is still read when a host that is on forwards there too.
	ex = ExtractAddresses(`[{"domain_names":["a.example.com"],"forward_host":"192.0.2.5","forward_port":5000,"enabled":false},` +
		`{"domain_names":["b.example.com"],"forward_host":"192.0.2.5","forward_port":5000,"enabled":true}]`)
	if got := fmt.Sprint(hostPorts(ex)); got != "[http|192.0.2.5|5000| |b.example.com|0|]" && got != "[|192.0.2.5|5000| |b.example.com|0|]" {
		t.Errorf("shared forward: %s", got)
	}
}

// D10: nmap's jetdirect (a printer's raw printing port) isn't a web page; ipp (CUPS's page) is.
func TestExtractNmapPrinterPorts(t *testing.T) {
	ex := ExtractAddresses("# Nmap 7.95 scan initiated as: nmap -sV -oG x 192.0.2.0/24\nHost: 192.0.2.50 ()\tPorts: 631/open/tcp//ipp//CUPS 2.4/, 9100/open/tcp//jetdirect///\n")
	if got := fmt.Sprint(hostPorts(ex)); got != "[|192.0.2.50|631|]" || ex.NmapOther != 1 {
		t.Errorf("got %s and %d other", got, ex.NmapOther)
	}
}
