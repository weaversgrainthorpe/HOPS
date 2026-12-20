package discovery

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// Task 5.A4b §1: every discovery client that follows redirects (the tile dialog's look-up, From address and the
// one-time picture copy, all lookupClient) refuses a redirect from an allowed address to a refused one at that
// hop: an IP literal in any spelling by CheckRedirect, a name that resolves to one at the dial. The refused
// address is never connected to (the stub resolver is asked once, for the name, and nothing answers it), and
// the refusal keeps its kind (netguard.ErrBlocked) so it is said as "HOPS never connects to that kind of address".
func TestRedirectsToARefusedAddressAreRefusedAtTheHop(t *testing.T) {
	targets := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:a9fe:a9fe]/",
		"http://0xa9fea9fe/",
		"http://2852039166/",
		"http://[fd00:ec2::254]/",
		"http://100.100.100.200/",
		"http://meta.example.invalid/", // a name: resolves to 169.254.169.254 at the dial
	}
	var lookups atomic.Int32
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		lookups.Add(1)
		if host != "meta.example.invalid" {
			t.Errorf("looked up %q", host)
		}
		return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
	}
	for _, target := range targets {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			http.Redirect(w, r, target, http.StatusFound)
		}))
		start, _ := url.Parse(srv.URL + "/start.png")

		// The look-up.
		r := LookupURL(context.Background(), start, LookupDeps{Timeout: 2 * time.Second, Lookup: lookup})
		if r.Name != "" || !strings.HasPrefix(r.Error, "HOPS does not connect to that kind of address") {
			t.Errorf("look-up via a redirect to %s: %+v, want refused, saying HOPS doesn't connect to that kind of address", target, r)
		}
		// From address.
		if _, err := FetchImage(context.Background(), start, 1<<20, lookup); err == nil {
			t.Errorf("From address via a redirect to %s: fetched, want refused", target)
		} else if fe, ok := IsImageFetchError(err); !ok {
			t.Errorf("From address via a redirect to %s: %v, want a worded refusal", target, err)
		} else if fe.Reason != "HOPS does not connect to that kind of address" {
			t.Errorf("From address via a redirect to %s: %q, want it said as an address HOPS never connects to", target, fe.Words)
		}
		// The one-time picture copy.
		var b bytes.Buffer
		if _, err := StreamPicture(context.Background(), start.String(), &b, lookup); !errors.Is(err, netguard.ErrBlocked) {
			t.Errorf("picture copy via a redirect to %s: %v, want netguard.ErrBlocked", target, err)
		}
		if b.Len() != 0 {
			t.Errorf("picture copy via a redirect to %s wrote %d bytes", target, b.Len())
		}
		srv.Close()
		if hits.Load() == 0 {
			t.Errorf("%s: the allowed first address was never asked", target)
		}
	}
	if n := lookups.Load(); n != 3 { // the name, once for each of the 3 clients
		t.Errorf("the resolver was asked %d times, want 3 (only the name hop resolves)", n)
	}
}

// Task 5.A4b §1: the zone transfer (AXFR) dials its resolver through the same guard: a resolver address HOPS
// never connects to (read from the computer's own resolver list, so not typed by anyone) is refused before any
// connection, in every spelling.
func TestAXFRNeverDialsARefusedResolver(t *testing.T) {
	for _, h := range []string{"169.254.169.254", "::ffff:169.254.169.254", "0xa9fea9fe", "fd00:ec2::254", "0.0.0.0", "224.0.0.251"} {
		err := attemptAXFR(context.Background(), h, "home.example.lan", hostAllowlist{}, &PassiveHints{})
		var de *axfrDialError
		if !errors.As(err, &de) || !errors.Is(err, netguard.ErrBlocked) {
			t.Errorf("AXFR to %s: %v, want a dial refused by the guard", h, err)
		}
	}
}
