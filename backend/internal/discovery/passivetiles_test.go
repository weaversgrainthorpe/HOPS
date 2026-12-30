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
			_, _, _, link := mdnsSuggest("192.0.2.20", "nas", mdnsInstance{Service: service, Instance: "nas", Port: port})
			if !configdoc.ValidTileURL(link) {
				t.Errorf("%s, port %d: %q, which a tile can't have", service, port, link)
			}
		}
	}
	if _, _, _, link := mdnsSuggest("192.0.2.20", "nas", mdnsInstance{Service: "_smb._tcp.local.", Port: 445}); link != "http://192.0.2.20" {
		t.Errorf("a NAS's shared folders: %q, want its address, as for the other announced devices", link)
	}
}
