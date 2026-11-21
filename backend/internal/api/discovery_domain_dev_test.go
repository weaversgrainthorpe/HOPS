//go:build dev

package api

import (
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// A new scan sent with a home domain (a page from before Task 110) is
// started without it: the field is ignored, like any field the API doesn't
// know, and the stored scan has no home domain. Dev build only: it starts a
// real scan of 127.0.0.1, with LAN multicast switched off.
func TestCreateScan_IgnoresHomeDomain(t *testing.T) {
	discovery.DisableLANMulticast()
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
