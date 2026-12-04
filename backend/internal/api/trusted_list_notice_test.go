package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A saved trusted proxy address that can't be read: HOPS doesn't trust it, and the admin is told so, with
// where to fix it (R2, R5). A readable list says nothing.
func TestTrustedListNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, map[string]string{rawSettingPrefix + "trusted_proxies": "not an address"}, t.TempDir())
	n, ok := r.trustedListNotice()
	if !ok || !strings.Contains(n.Text, "doesn't trust that proxy") || !strings.Contains(n.Text, "Settings › Global settings › Sign-in & security") {
		t.Fatalf("damaged list: notice %v %q, want it said with where to fix it", ok, n.Text)
	}
	if len(r.trustedProxies) != 0 {
		t.Errorf("damaged list: trusting %v, want no proxy", r.trustedProxies)
	}
	r2, _, _ := setupTestRouterCore(t, "", nil, map[string]string{settings.KeyProxyTrustedCIDRs: `["192.0.2.0/24"]`}, t.TempDir())
	if _, ok := r2.trustedListNotice(); ok {
		t.Error("a readable list gave a notice")
	}
}
