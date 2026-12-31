package discovery

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// What a scan suggests for the devices no port check found (emitPassiveResults): the tile Add makes of each.

// Task 9.13, A13-02: whatever a device announces, the address HOPS gives its row is one a tile can have. A NAS's shared
// folders gave smb://192.0.2.20/, which Add refuses: with Tick all, none of the ticked rows was added.
func TestEveryAnnouncedDeviceHasAnAddressAddTakes(t *testing.T) {
	for _, service := range commonMDNSTypes {
		for _, port := range []int{0, 445} {
			_, _, link := mdnsSuggest("192.0.2.20", "nas", mdnsInstance{Service: service, Instance: "nas", Port: port})
			if !configdoc.ValidTileURL(link) {
				t.Errorf("%s, port %d: %q, which a tile can't have", service, port, link)
			}
		}
	}
	if _, _, link := mdnsSuggest("192.0.2.20", "nas", mdnsInstance{Service: "_smb._tcp.local.", Port: 445}); link != "http://192.0.2.20" {
		t.Errorf("a NAS's shared folders: %q, want its address, as for the other announced devices", link)
	}
}

// Task 9.13, A13-06: a tile's description is shown to visitors, so a device's row has none made of how HOPS found it
// ("mDNS: _googlecast._tcp.local.") or of its raw system text; what a TV says of its maker and model is kept.
func TestADevicesDescriptionIsNeverTechnical(t *testing.T) {
	hints := newPassiveHints()
	for _, service := range append([]string{"_other._tcp.local."}, commonMDNSTypes...) {
		hints.putMDNS("192.0.2.1", mdnsInstance{Host: "192.0.2.1", Service: service, Instance: "Speaker", Port: 8009})
	}
	hints.putSSDP("192.0.2.2", ssdpDevice{Host: "192.0.2.2", FriendlyName: "Player"})
	hints.putSSDP("192.0.2.3", ssdpDevice{Host: "192.0.2.3", FriendlyName: "TV", Manufacturer: "Sample Corp", ModelName: "TV-55"})
	hints.putSNMP("192.0.2.4", snmpResult{Host: "192.0.2.4", SysName: "switch", SysDescr: "Linux 3.10.70 #1 SMP armv7l"})
	o, _ := newLimitsOrchestrator(t)
	scan := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/29", Intensity: IntensityPassive})
	for _, ip := range hints.AllIPs() {
		o.emitPassiveResults(scan, ip, hints)
	}
	rows := sinkResults(t, o)
	if len(rows) != 1+len(commonMDNSTypes)+3 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	for _, r := range rows {
		want := ""
		if r.Host == "192.0.2.3" {
			want = "Sample Corp TV-55"
		}
		if r.Description != want {
			t.Errorf("%s (%s): description %q, want %q", r.Name, r.Host, r.Description, want)
		}
	}
}

// Task 9.13, A13-09: a server that announces SSH on a port of its own keeps it, so its tile doesn't open port 22.
func TestAnAnnouncedSSHPortIsKept(t *testing.T) {
	for port, want := range map[int]string{2222: "ssh://192.0.2.30:2222", 22: "ssh://192.0.2.30", 0: "ssh://192.0.2.30"} {
		_, _, link := mdnsSuggest("192.0.2.30", "server", mdnsInstance{Service: "_ssh._tcp.local.", Instance: "server", Port: port})
		if link != want {
			t.Errorf("SSH announced on port %d: %q, want %q", port, link, want)
		}
	}
}
