package discovery

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// Task 5.A4b §1: every discovery client that follows redirects (the tile dialog's look-up, From address and the
// one-time picture copy, all lookupClient) refuses a redirect from an allowed address to a refused one at that
// hop: an IP literal in any spelling by CheckRedirect, a name that resolves to one at the dial. The refused
// address is never connected to (the stub resolver is asked once, for the name, and nothing answers it), and
// the refusal keeps its kind (netguard.ErrBlocked). Task 5.A4c: it is said as the address having sent HOPS on to a
// kind of address HOPS never connects to (ErrSentOnBlocked), never as the typed address being that kind: the typed
// address was fine.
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
		if r.Name != "" || r.Error != sentOnLookUpWords {
			t.Errorf("look-up via a redirect to %s: %+v, want refused, saying the address sent HOPS on (%q)", target, r, sentOnLookUpWords)
		}
		// From address.
		if _, err := FetchImage(context.Background(), start, 1<<20, lookup); err == nil {
			t.Errorf("From address via a redirect to %s: fetched, want refused", target)
		} else if fe, ok := IsImageFetchError(err); !ok {
			t.Errorf("From address via a redirect to %s: %v, want a worded refusal", target, err)
		} else if fe.Reason != sentOnReason || fe.Words != sentOnFromAddressWords || fe.Unreached {
			t.Errorf("From address via a redirect to %s: %q / %q (unreached %v), want %q / %q", target, fe.Reason, fe.Words,
				fe.Unreached, sentOnReason, sentOnFromAddressWords)
		}
		// The one-time picture copy.
		var b bytes.Buffer
		if _, err := StreamPicture(context.Background(), start.String(), &b, lookup); !errors.Is(err, netguard.ErrBlocked) ||
			!errors.Is(err, ErrSentOnBlocked) || err.Error() != sentOnReason {
			t.Errorf("picture copy via a redirect to %s: %v, want netguard.ErrBlocked and ErrSentOnBlocked, said %q", target, err, sentOnReason)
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

// Task 5.A4c: the words of a refusal on the way (a redirect from an allowed address to a refused one), the status
// check's idea (status shownRedirectBlock, "it sent HOPS on to ..."): the address the admin typed was fine.
const (
	sentOnReason           = "it sent HOPS on to a kind of address HOPS never connects to, for safety"
	sentOnLookUpWords      = sentOnReason + "; use the address the service itself answers on"
	sentOnFromAddressWords = "Couldn't get the picture from that address: " + sentOnReason + ". Save the picture and upload it instead."
)

// Task 5.A4c: an address that is itself a kind HOPS never connects to keeps its own words (the typed address is the
// problem, so they say to use the service's own address, or to check it), and is never said as sent on.
func TestARefusedAddressTypedItselfKeepsItsWords(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
	}
	for _, raw := range []string{"http://169.254.169.254/latest/meta-data/", "http://meta.example.invalid/x.png"} {
		u, _ := url.Parse(raw)
		r := LookupURL(context.Background(), u, LookupDeps{Timeout: 2 * time.Second, Lookup: lookup})
		if want := "HOPS does not connect to that kind of address; use the service's own address"; r.Error != want {
			t.Errorf("look-up of %s: %q, want %q", raw, r.Error, want)
		}
		_, err := FetchImage(context.Background(), u, 1<<20, lookup)
		fe, ok := IsImageFetchError(err)
		if want := "Couldn't get the picture from that address: HOPS does not connect to that kind of address. Check the address, " +
			"or save the picture and upload it instead."; !ok || fe.Reason != "HOPS does not connect to that kind of address" || fe.Words != want {
			t.Errorf("From address of %s: %v, want %q", raw, err, want)
		}
		var b bytes.Buffer
		if _, err := StreamPicture(context.Background(), raw, &b, lookup); !errors.Is(err, netguard.ErrBlocked) || errors.Is(err, ErrSentOnBlocked) {
			t.Errorf("picture copy of %s: %v, want netguard.ErrBlocked and not sent on", raw, err)
		}
	}
}
