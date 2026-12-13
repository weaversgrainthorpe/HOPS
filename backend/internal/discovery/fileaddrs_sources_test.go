package discovery

import (
	"slices"
	"testing"
)

// Task 126: Settings › Discovery › Sites from a file lists the sources HOPS
// reads ("What you can use"). One small file per row gives exactly the
// addresses it should, so the list never promises what HOPS can't read. The rows
// for HAProxy, Apache, Traefik labels in a Docker Compose file, a hosts file and
// Pi-hole's settings file (pihole.toml) are pinned by their samples
// (fileaddrs_samples_test.go: TestSampleProxies, TestSampleComposeFile,
// TestSampleBlockedNamesArentSites, TestSampleSettingNamesArentSites).
func TestExtract_SourcesListed(t *testing.T) {
	cases := []struct {
		row, file string
		want      []string // scheme|host|port|path, in the order found
	}{
		// Browser bookmarks: Chrome and Edge write the same file (bookmarks.html,
		// TestExtract_Bookmarks); Firefox adds each bookmark's icon address, not read.
		{"Browser bookmarks (Firefox)", "sources/bookmarks-firefox.html", []string{
			"http|nas.lan|5000|", "https|192.168.1.20|8443|/admin", "https|www.google.com|0|"}},
		// Reverse proxy settings.
		{"Caddyfile", "Caddyfile", []string{
			"|immich.home.example|0|", "|10.20.0.123|2283|", "|postgres.home.example|0|",
			"|10.20.0.124|5050|", "|grafana.home.example|0|", "|10.20.0.125|3000|"}},
		// Caddy's JSON config (Task 159): only its routes' names and the addresses they forward to.
		{"Caddy JSON config", "sources/caddy.json", []string{
			"|proxmox.example.com|0|", "https|192.0.2.3|8006|", "|sonarr.example.com|0|", "|tv.example.com|0|",
			"http|192.0.2.10|8989|", "|wiki.example.com|0|", "http|2001:db8::20|3000|", "http|203.0.113.7|8080|"}},
		{"nginx .conf", "sources/nginx.conf", []string{
			"http|192.168.1.30|3000|", "http|192.168.1.31|8096|", "|grafana.lan|0|", "|jellyfin.lan|0|", "|192.168.1.32|8123|"}},
		{"Traefik rules", "sources/traefik-dynamic.yml", []string{"http|192.168.1.30|3000|", "|grafana.lan|0|"}},
		// Its forwarded-to addresses are checked on their ports (forward_host and forward_port, phase 3.7c d5).
		{"Nginx Proxy Manager export", "sources/npm-export.json", []string{
			"|nas.lan|0|", "|files.lan|0|", "http|192.168.1.20|5000|", "|photos.lan|0|", "http|192.168.1.21|2283|"}},
		// Local DNS or DHCP lists.
		{"Pi-hole local DNS records", "sources/pihole-custom.list", []string{
			"|192.168.1.20|0|", "|nas.lan|0|", "|192.168.1.30|0|", "|grafana.lan|0|"}},
		{"AdGuard rewrites", "sources/adguardhome.yaml", []string{
			"|nas.lan|0|", "|192.168.1.20|0|", "|grafana.lan|0|", "|192.168.1.30|0|"}},
		{"Unbound config", "unbound.conf", []string{
			"|home.example|0|", "|nas.home.example|0|", "|10.20.0.5|0|", "|printer.home.example|0|",
			"|10.20.0.6|0|", "|wiki.home.example|0|", "|10.20.0.7|0|", "|192.0.2.53|0|"}},
		// dnsmasq: address=/name/ip is read when it answers with a home address; blocklist
		// lines (0.0.0.0, 127.x, ::, nothing), server=, local=, ipset= and dhcp-range= are not.
		{"dnsmasq config", "sources/dnsmasq.conf", []string{
			"|nas.lan|0|", "|192.168.1.20|0|", "|grafana.lan|0|", "|192.168.1.30|0|", "|192.168.1.40|0|"}},
		// A router's DHCP list: the addresses, and names with a dot (a bare "nas" isn't one).
		{"Router DHCP list", "sources/router-dhcp.csv", []string{"|192.168.1.20|0|", "|printer.lan|0|", "|192.168.1.40|0|"}},
		// nmap results: TestExtract_NmapXML and TestExtract_NmapGrepable.
		{"nmap -oX", "nmap.xml", []string{"http|10.20.0.5|80|", "https|10.20.0.5|443|", "http|10.20.0.5|8080|"}},
		{"nmap -oG", "nmap.gnmap", []string{"http|10.20.0.5|80|", "https|10.20.0.5|443|", "http|10.20.0.5|8080|"}},
		// Anything else.
		{"Notes file", "sources/notes.txt", []string{"https|192.168.1.10|8006|", "|pihole.lan|0|", "|192.168.1.50|0|"}},
		{"Spreadsheet saved as CSV", "sources/sheet.csv", []string{"|192.168.1.60|0|", "|homeassistant.lan|0|"}},
	}
	for _, c := range cases {
		t.Run(c.row, func(t *testing.T) {
			got := hostPorts(ExtractAddresses(readFixture(t, c.file)))
			want := slices.Clone(c.want)
			if c.file == "nmap.xml" || c.file == "nmap.gnmap" {
				slices.Sort(got)
				slices.Sort(want)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: got %v, want %v", c.file, got, want)
			}
		})
	}
}
