package settings

import (
	"strings"
	"testing"
)

// Task 138: Your domain (discovery.domain) is a bare domain, stored
// lower-cased; empty is off; a bad value says what is wrong and how to fix it.
func TestDiscoveryDomainSetting(t *testing.T) {
	svc := newTestService(t)
	if got := svc.Get(KeyDiscoveryDomain); got != "" {
		t.Fatalf("default = %q, want empty (off)", got)
	}
	if err := svc.Set(KeyDiscoveryDomain, "  Example.COM. "); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := svc.Get(KeyDiscoveryDomain); got != "example.com" {
		t.Fatalf("stored %q, want example.com (trimmed, lower-cased, no final dot)", got)
	}
	if err := svc.Set(KeyDiscoveryDomain, ""); err != nil {
		t.Fatalf("emptying it (off): %v", err)
	}
	if got := svc.Get(KeyDiscoveryDomain); got != "" {
		t.Fatalf("after emptying: %q", got)
	}
	for _, ok := range []string{"example.com", "home.example.org", "my-lab.internal", "lan"} {
		if err := svc.Validate(KeyDiscoveryDomain, ok); err != nil {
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
		"example..com":                   "two dots together",
		".example.com":                   "start with a dot",
		"-bad.example.com":               "hyphen",
		"exa_mple.com":                   `"_" can't be in it`,
		"admin@example.com":              "@ in front",
		strings.Repeat("a", 64) + ".com": "63 characters",
	}
	for v, want := range bad {
		err := svc.Validate(KeyDiscoveryDomain, v)
		if err == nil {
			t.Errorf("%q accepted, want refused", v)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %q, want it to say %q", v, err, want)
		}
		if err := svc.Set(KeyDiscoveryDomain, v); err == nil {
			t.Errorf("Set(%q) saved a bad value", v)
		}
	}
}
