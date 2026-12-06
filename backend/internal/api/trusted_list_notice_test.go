package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A saved trusted proxy address that can't be read: HOPS doesn't trust it, and the admin is told so, with
// where to fix it (R2, R5). A readable list says nothing.
func TestTrustedListNotice(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, map[string]string{rawSettingPrefix + "trusted_proxies": "not an address"}, t.TempDir())
	n, ok := r.trustedListNotice()
	// Review 3.6c list r7, R7-10: what that does to the admin, and where to fix it.
	if want := `A saved trusted proxy address couldn't be read, so HOPS doesn't trust that proxy: everyone who reaches ` +
		`HOPS through it looks like the proxy itself, and the sign-in limits count them all as one. Open Settings › ` +
		`Global settings › Sign-in & security, check Trusted proxy addresses, click Save, then restart HOPS (Settings › ` +
		`Global settings › Restart HOPS).`; !ok || n.Text != want {
		t.Fatalf("damaged list: notice %v\n got %q\nwant %q", ok, n.Text, want)
	}
	t.Logf("NOTICE a trusted proxy address can't be read: %s", n.Text)
	if len(r.trustedProxies) != 0 {
		t.Errorf("damaged list: trusting %v, want no proxy", r.trustedProxies)
	}
	r2, _, _ := setupTestRouterCore(t, "", nil, map[string]string{settings.KeyProxyTrustedCIDRs: `["192.0.2.0/24"]`}, t.TempDir())
	if _, ok := r2.trustedListNotice(); ok {
		t.Error("a readable list gave a notice")
	}
}
