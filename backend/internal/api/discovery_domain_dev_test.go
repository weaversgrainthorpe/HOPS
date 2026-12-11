//go:build dev

package api

import (
	"database/sql"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A new scan sent with a home domain (a page from before Task 110) is
// started without it: the field is ignored, like any field the API doesn't
// know, and the stored scan has no home domain. Dev build only: it starts a
// real scan of 127.0.0.1, which asks the LAN nothing (TestMain's stand-ins,
// lan_off_test.go).
func TestCreateScan_IgnoresHomeDomain(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "127.0.0.1", "intensity": "passive", "internalDomain": "example.lan"})
	if code != 201 && code != 200 {
		t.Fatalf("create: %d %v", code, resp)
	}
	id, _ := resp["id"].(string)
	if id == "" {
		t.Fatalf("no scan id in %v", resp)
	}
	if v, ok := resp["internalDomain"]; ok {
		t.Errorf("answer has internalDomain %v, want none", v)
	}
	sc, err := discovery.NewStore(db).GetScan(id)
	if err != nil || sc.InternalDomain != "" {
		t.Fatalf("stored scan %+v %v, want no home domain", sc, err)
	}
	endScan(t, r, db, id)
}

// endScan cancels a test scan and waits for it to end, freeing the slot.
func endScan(t *testing.T, r *Router, db *sql.DB, id string) {
	t.Helper()
	r.discoveryOrch.Cancel(id)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if s, _ := discovery.NewStore(db).GetScan(id); s != nil && s.State != discovery.StatePending && s.State != discovery.StateRunning {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("scan did not end")
}

// Task 140: a scan started with Your domain keeps it (normalised) and the
// domain is remembered for the next New scan form. A re-scan sends the
// scan's own domain again and gets it. A scan started with the box empty
// has none and clears the memory. Dev build only: real scans of 127.0.0.1,
// which ask the LAN nothing (TestMain's stand-ins, lan_off_test.go).
func TestCreateScan_KeepsAndRemembersItsDomain(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	start := func(domain string) *discovery.Scan {
		t.Helper()
		code, resp := c.do("POST", "/api/discovery/scans", map[string]any{"cidr": "127.0.0.1", "intensity": "passive", "domain": domain})
		if code != 201 {
			t.Fatalf("create with %q: %d %v", domain, code, resp)
		}
		if v, ok := resp["domainNotRemembered"]; ok {
			t.Errorf("domainNotRemembered %v, want none", v)
		}
		id, _ := resp["id"].(string)
		sc, err := discovery.NewStore(db).GetScan(id)
		if err != nil {
			t.Fatal(err)
		}
		if resp["domainLinks"] != nil && resp["domainLinks"] != sc.DomainLinks {
			t.Errorf("answer domainLinks %v, stored %q", resp["domainLinks"], sc.DomainLinks)
		}
		endScan(t, r, db, id)
		return sc
	}

	first := start("  Lab.Example.COM. ")
	if first.DomainLinks != "lab.example.com" {
		t.Fatalf("scan keeps %q, want lab.example.com", first.DomainLinks)
	}
	if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "lab.example.com" {
		t.Errorf("remembered %q, want lab.example.com", got)
	}

	// Re-scan: the page sends the scan's own domain with its other options.
	again := start(first.DomainLinks)
	if again.DomainLinks != "lab.example.com" {
		t.Errorf("re-scan keeps %q, want lab.example.com", again.DomainLinks)
	}

	// The box cleared: the scan has none, and the memory is cleared too.
	none := start("")
	if none.DomainLinks != "" {
		t.Errorf("scan keeps %q, want none", none.DomainLinks)
	}
	if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "" {
		t.Errorf("remembered %q after an empty box, want none", got)
	}
}
