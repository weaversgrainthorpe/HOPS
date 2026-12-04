package api

import (
	"context"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// At the API: forbidden or oversized targets are 400
// server-side, and a second scan while one holds the slot is 409.
func TestCreateScan_RefusesForbiddenTargetsAndConcurrentScans(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	for _, cidr := range []string{
		"0.0.0.0/0", "10.0.0.0/15", "1.0.0.0-255.255.255.255", "169.254.169.254", "169.253.255.250-169.254.0.5",
		"224.0.0.0/24", "255.255.255.255", "240.0.0.0/24", "100.100.100.0/24", "0xa9fea9fe", "::ffff:169.254.169.254",
	} {
		code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": cidr, "intensity": "passive"})
		if code != 400 {
			t.Errorf("%s: %d %v, want 400", cidr, code, resp)
		}
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "172.16.0.0/24", "intensity": "passive"})
	if code != 409 || !strings.Contains(resp["error"].(string), "already running") {
		t.Fatalf("concurrent scan: %d %v, want 409", code, resp)
	}
	r.discoveryOrch.Release()
}

// Task 140: a new scan's Your domain is checked with the setting's rules
// before anything starts. A bad one is refused under its field (the form
// shows it there) and changes nothing: no scan, the remembered domain kept.
// A good one passes the check (here it then meets the 409 of a held slot,
// so no real scan runs).
func TestCreateScan_ChecksItsDomain(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	if _, err := r.settings.Set(context.Background(), settings.KeyDiscoveryDomain, "example.org"); err != nil {
		t.Fatal(err)
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	defer r.discoveryOrch.Release()
	for _, bad := range []string{"https://example.com", "example.com/x", "192.0.2.5", "example .com", "example.com:443", "ex_ample.com"} {
		code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "192.0.2.0/24", "intensity": "passive", "domain": bad})
		if code != 400 || resp["field"] != "domain" || !strings.Contains(resp["error"].(string), "example.com") {
			t.Errorf("%q: %d %v, want 400 on the domain field, saying how to fix it", bad, code, resp)
		}
	}
	for _, good := range []string{"", "example.com", "  Example.COM. ", "lab.example.com"} {
		code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "192.0.2.0/24", "intensity": "passive", "domain": good})
		if code != 409 {
			t.Errorf("%q: %d %v, want past the domain check (409: slot held)", good, code, resp)
		}
	}
	if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "example.org" {
		t.Errorf("remembered domain %q, want example.org kept (no scan started)", got)
	}
	if scans, err := r.discoveryStore.ListScans(); err != nil || len(scans) != 0 {
		t.Errorf("scans %v %v, want none", scans, err)
	}
}
