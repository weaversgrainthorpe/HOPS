package api

import (
	"errors"
	"net"
	"net/http"
	"reflect"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 161 (H4): New scan's suggestion is never a made-up range. No
// home-network address (a CGNAT or public address only), or interfaces that
// can't be read, give "" with why.
func TestSuggestLocalCIDRNeverMadeUp(t *testing.T) {
	old := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = old })
	nets := func(cidrs ...string) func() ([]net.Addr, error) {
		return func() ([]net.Addr, error) {
			var out []net.Addr
			for _, c := range cidrs {
				ip, n, err := net.ParseCIDR(c)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
			}
			return out, nil
		}
	}
	interfaceAddrs = nets("127.0.0.1/8", "100.64.3.7/10", "203.0.113.5/24")
	if c, why := suggestLocalCIDR(); c != "" || why != cidrProblemNone {
		t.Errorf("no home network: %q %q", c, why)
	}
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no permission") }
	if c, why := suggestLocalCIDR(); c != "" || why != cidrProblemUnreadable {
		t.Errorf("unreadable: %q %q", c, why)
	}
	interfaceAddrs = nets("100.64.3.7/10", "192.168.7.20/16")
	if c, why := suggestLocalCIDR(); c != "192.168.7.0/24" || why != "" {
		t.Errorf("home network: %q %q", c, why)
	}
	// A /32 (some VPNs and rented servers) is this computer alone: never the suggestion.
	interfaceAddrs = nets("10.8.0.2/32", "192.168.7.20/24")
	if c, why := suggestLocalCIDR(); c != "192.168.7.0/24" || why != "" {
		t.Errorf("a VPN's address before the home network's: %q %q", c, why)
	}
	interfaceAddrs = nets("10.8.0.2/32")
	if c, why := suggestLocalCIDR(); c != "" || why != cidrProblemNone {
		t.Errorf("a VPN's address alone: %q %q", c, why)
	}
}

// Task 5.A8e: New scan's warning names the address other computers see HOPS
// scan from, so the answer lists this computer's own addresses, each with its
// network. Loopback, link-local and IPv6 ones are never what a scan comes from.
// In a container on Docker's own network they are the container's, which no
// other computer sees: it says so and lists none. Unreadable gives none.
func TestSuggestCIDRGivesOwnAddresses(t *testing.T) {
	oldAddrs, oldDocker := interfaceAddrs, inDockerNetwork
	t.Cleanup(func() { interfaceAddrs, inDockerNetwork = oldAddrs, oldDocker })
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	c := newClient(t, h)
	get := func() map[string]interface{} {
		t.Helper()
		code, m := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil)
		if code != http.StatusOK {
			t.Fatalf("suggest-cidr: %d %v", code, m)
		}
		return m
	}
	inDockerNetwork = func() bool { return false }
	interfaceAddrs = func() ([]net.Addr, error) {
		var out []net.Addr
		for _, c := range []string{"127.0.0.1/8", "192.168.7.20/16", "169.254.3.4/16", "fd00::5/64", "203.0.113.5/24"} {
			ip, n, err := net.ParseCIDR(c)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		return out, nil
	}
	want := []interface{}{
		map[string]interface{}{"address": "192.168.7.20", "network": "192.168.0.0/16"},
		map[string]interface{}{"address": "203.0.113.5", "network": "203.0.113.0/24"},
	}
	if m := get(); !reflect.DeepEqual(m["ownAddresses"], want) || m["inDocker"] != nil {
		t.Fatalf("own addresses = %v", m)
	}
	inDockerNetwork = func() bool { return true }
	if m := get(); m["ownAddresses"] != nil || m["inDocker"] != true {
		t.Fatalf("in Docker = %v", m)
	}
	inDockerNetwork = func() bool { return false }
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no permission") }
	if m := get(); m["ownAddresses"] != nil || m["cidrProblem"] != cidrProblemUnreadable {
		t.Fatalf("unreadable = %v", m)
	}
}

// Task 8.38: in a container on Docker's own network the only private network HOPS sees is Docker's, which holds no
// home computer: New scan's box starts empty and says so, whether or not the interfaces can be read. A container on
// the host's network, and HOPS outside Docker, keep the fill-in.
func TestSuggestCIDRInDockerAsksForTheHomeNetwork(t *testing.T) {
	oldAddrs, oldNetworks, oldDocker := interfaceAddrs, ownIPv4Networks, inDockerNetwork
	t.Cleanup(func() { interfaceAddrs, ownIPv4Networks, inDockerNetwork = oldAddrs, oldNetworks, oldDocker })
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "172.18.0.1", nil })
	c := newClient(t, h)
	dockers := func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.IPv4(172, 18, 0, 2), Mask: net.CIDRMask(16, 32)},
		}, nil
	}
	unreadable := func() ([]net.Addr, error) { return nil, errors.New("no permission") }
	ownIPv4Networks = func() ([]string, error) { return []string{"127.0.0.0/8", "172.18.0.0/16"}, nil }
	const why = "HOPS runs in Docker, so it can't see your home network. Type the addresses to scan, e.g. 192.168.1.0/24."
	for _, tc := range []struct {
		name     string
		inDocker bool
		addrs    func() ([]net.Addr, error)
		cidr     string
		problem  interface{} // nil: none sent
	}{
		{"Docker's own network", true, dockers, "", why},
		{"Docker's own network, interfaces unreadable", true, unreadable, "", why},
		{"the host's network, or not in Docker", false, dockers, "172.18.0.0/24", nil},
		{"not in Docker, interfaces unreadable", false, unreadable, "", cidrProblemUnreadable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inDockerNetwork, interfaceAddrs = func() bool { return tc.inDocker }, tc.addrs
			code, m := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil)
			if code != http.StatusOK || m["cidr"] != tc.cidr || m["cidrProblem"] != tc.problem {
				t.Fatalf("suggest-cidr: %d cidr %q, problem %v", code, m["cidr"], m["cidrProblem"])
			}
			// The rest of the answer is as it was.
			if (m["inDocker"] == true) != tc.inDocker || m["gateway"] != "172.18.0.1" ||
				!reflect.DeepEqual(m["ownNetworks"], []interface{}{"127.0.0.0/8", "172.18.0.0/16"}) {
				t.Fatalf("the rest of the answer = %v", m)
			}
		})
	}
}

// Task 116: the New scan page's count includes the gateway, so suggest-cidr
// says which it is; none found gives none (and a link-local one never).
// (Moved here from the old Diagnostics tests, phase 3.7b b18.)
func TestSuggestCIDRGivesGateway(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	c := newClient(t, h)
	get := func() map[string]interface{} {
		t.Helper()
		code, m := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil)
		if code != http.StatusOK {
			t.Fatalf("suggest-cidr: %d %v", code, m)
		}
		return m
	}
	if m := get(); m["gateway"] != nil {
		t.Fatalf("no gateway = %v", m)
	}
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "192.168.1.1", nil })
	if m := get(); m["gateway"] != "192.168.1.1" || m["gatewayKind"] != "router" || m["gatewayUnknown"] != nil {
		t.Fatalf("gateway = %v", m)
	}
	// A public gateway is never checked, so never counted.
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "203.0.113.1", nil })
	if m := get(); m["gateway"] != nil {
		t.Fatalf("public = %v", m)
	}
	// Routes that can't be read: said.
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "", errors.New("permission denied") })
	if m := get(); m["gateway"] != nil || m["gatewayUnknown"] != true {
		t.Fatalf("unreadable = %v", m)
	}
	r.discoveryOrch.LookUpGatewayWith(func() (string, error) { return "169.254.0.1", nil })
	if m := get(); m["gateway"] != nil {
		t.Fatalf("link-local = %v", m)
	}
}

// New scan says a typed address is on the internet before Start scan, so the answer lists the networks this computer
// is on, in Docker too; unreadable ones are left out (Start scan says so), never an empty list.
func TestSuggestCIDRGivesOwnNetworks(t *testing.T) {
	oldNetworks, oldDocker := ownIPv4Networks, inDockerNetwork
	t.Cleanup(func() { ownIPv4Networks, inDockerNetwork = oldNetworks, oldDocker })
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	c := newClient(t, h)
	inDockerNetwork = func() bool { return true }
	ownIPv4Networks = func() ([]string, error) { return []string{"127.0.0.0/8", "172.17.0.0/16"}, nil }
	if _, m := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil); !reflect.DeepEqual(m["ownNetworks"], []interface{}{"127.0.0.0/8", "172.17.0.0/16"}) {
		t.Fatalf("own networks = %v", m)
	}
	ownIPv4Networks = func() ([]string, error) { return nil, discovery.ErrOwnNetworks }
	if _, m := c.do(http.MethodGet, "/api/discovery/suggest-cidr", nil); m["cidr"] == nil {
		t.Fatalf("no answer: %v", m)
	} else if _, sent := m["ownNetworks"]; sent {
		t.Fatalf("unreadable networks sent as %v", m["ownNetworks"])
	}
}
