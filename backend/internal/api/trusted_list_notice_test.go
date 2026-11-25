package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A saved Trusted proxy addresses list that can't be read: HOPS trusts no proxy, and the admin is told
// so, with where to fix it (R2, R5). A readable list says nothing.
func TestTrustedListNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, map[string]string{settings.KeyProxyTrustedCIDRs: "10.0.0.0/8"}, t.TempDir())
	n, ok := r.trustedListNotice()
	if !ok || !strings.Contains(n.Text, "trusts no proxy") || !strings.Contains(n.Text, "Settings › Global settings › Sign-in & security") {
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
