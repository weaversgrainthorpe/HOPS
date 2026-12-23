package discovery

import (
	"errors"
	"net"
	"testing"
)

// A network scan is only for the home network and the networks HOPS's own computer is on (owner, 2026-12-23): an
// address on the internet is refused, named as it was typed, with what to do instead.
func TestCheckHomeTargetsRefusesTheInternet(t *testing.T) {
	const todo = " Check it for a typing mistake. To add internet sites, use Settings › Discovery › Sites from a file."
	withOwnNetworks(t, "127.0.0.1/8", "192.168.1.10/24", "198.51.100.10/28")
	for in, want := range map[string]string{
		"192.168.1.0/24":                "",
		"10.0.0.0/16":                   "",
		"172.16.5.1-50":                 "",
		"100.64.3.0/24":                 "", // Tailscale
		"127.0.0.1":                     "",
		"192.168.77.0/24":               "", // private, on another network
		"198.51.100.0/28":               "", // public, but this computer is on it
		"10.0.0.5, !8.8.8.8":            "", // only skipped
		"8.8.8.8, !8.8.8.8, 10.0.0.5":   "",
		"203.0.113.0/24":                "203.0.113.0/24 is on the internet, not your home network, so HOPS won't scan it." + todo,
		"192.186.1.7":                   "192.186.1.7 is on the internet, not your home network, so HOPS won't scan it." + todo,
		"192.168.1.0/24, 203.0.113.4-9": "203.0.113.4-9 is on the internet, not your home network, so HOPS won't scan it." + todo,
		"192.168.255.250-192.169.0.5":   "192.168.255.250-192.169.0.5 includes addresses on the internet, such as 192.169.0.0, so HOPS won't scan it." + todo,
		"198.51.100.0/24":               "198.51.100.0/24 includes addresses on the internet, such as 198.51.100.16, so HOPS won't scan it." + todo,
	} {
		got := ""
		if err := CheckHomeTargets(in); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}

// When this computer's own networks can't be read, a public address can't be told from one of them: refused as that,
// never as "on the internet". A home address needs no such check.
func TestCheckHomeTargetsWhenOwnNetworksCantBeRead(t *testing.T) {
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	t.Cleanup(func() { ownNetworksOf = old })
	if err := CheckHomeTargets("192.168.1.0/24"); err != nil {
		t.Errorf("home: %v", err)
	}
	if err := CheckHomeTargets("203.0.113.0/24"); !errors.Is(err, ErrOwnNetworks) {
		t.Errorf("public: %v, want ErrOwnNetworks", err)
	}
}
