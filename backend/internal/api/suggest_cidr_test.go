package api

import (
	"errors"
	"net"
	"testing"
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
}
