package settings

import (
	"strings"
	"testing"
)

// Task 138: Your domain (discovery.domain) is a bare domain, stored
// lower-cased; empty is off; a bad value says what is wrong and how to fix it.
func TestDiscoveryDomainSetting(t *testing.T) {
	if got := defByKey[KeyDiscoveryDomain].Default; got != "" {
		t.Fatalf("default = %q, want empty (off)", got)
	}
	if got, err := CheckValue(KeyDiscoveryDomain, "  Example.COM. "); err != nil || got != "example.com" {
		t.Fatalf("kept as %q (%v), want example.com (trimmed, lower-cased, no final dot)", got, err)
	}
	if got, err := CheckValue(KeyDiscoveryDomain, ""); err != nil || got != "" {
		t.Fatalf("emptying it (off): %q, %v", got, err)
	}
	for _, ok := range []string{"example.com", "home.example.org", "my-lab.internal", "lan"} {
		if err := refused(KeyDiscoveryDomain, ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	bad := map[string]string{
		"https://example.com":            "without https:// in front",
		"example.com/":                   "nothing after it",
		"example.com/apps":               "nothing after it",
		"example.com:8443":               "without a port",
		"exa mple.com":                   "no spaces",
		"192.0.2.10":                     "an address, not a domain",
		"*.example.com":                  "without *.",
		"example..com":                   "2 dots together",
		".example.com":                   "start with a dot",
		"-bad.example.com":               "hyphen",
		"exa_mple.com":                   `"_" can't be in it`,
		"admin@example.com":              "@ in front",
		strings.Repeat("a", 64) + ".com": "63 characters",
	}
	for v, want := range bad {
		err := refused(KeyDiscoveryDomain, v)
		if err == nil {
			t.Errorf("%q accepted, want refused", v)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %q, want it to say %q", v, err, want)
		}
	}
}
