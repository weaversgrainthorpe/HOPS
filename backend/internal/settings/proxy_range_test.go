package settings

import (
	"strings"
	"testing"
)

// One rule for a trusted proxy entry: the settings page's check (CheckList), the upgrade and the
// running HOPS all read an entry with ProxyRange, so what one keeps the others trust.
func TestProxyRangeIsTheOneRule(t *testing.T) {
	longest := "ffff:ffff:ffff:ffff:ffff:ffff:255.255.255.255/128"
	if len(longest) != ProxyRangeMaxChars {
		t.Fatalf("the longest range written in full is %d characters, the bound says %d", len(longest), ProxyRangeMaxChars)
	}
	for _, ok := range []string{"192.168.1.5/32", "172.17.0.0/16", "::/0", "2001:db8::/32", "::ffff:1.2.3.0/120", longest} {
		if _, good := ProxyRange(ok); !good {
			t.Errorf("ProxyRange(%q) refused", ok)
		}
		if err := CheckList(KeyProxyTrustedCIDRs, []string{ok}); err != nil {
			t.Errorf("CheckList(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1/1", "192.168.1.5", "192.168.1.0/33", "example.lan/24", "fe80::1%eth0/64",
		" 192.168.1.0/24", strings.Repeat("0", 46) + "::/0"} {
		if _, good := ProxyRange(bad); good {
			t.Errorf("ProxyRange(%q) accepted", bad)
		}
		if err := CheckList(KeyProxyTrustedCIDRs, []string{bad}); err == nil {
			t.Errorf("CheckList(%q) accepted", bad)
		}
	}
}
