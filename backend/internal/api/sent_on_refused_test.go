package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// sentOnSite answers every address with a redirect to target (Task 5.A4c: an allowed address that sends HOPS on to a
// kind of address HOPS never connects to).
func sentOnSite(t *testing.T, target string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// refusedLookup resolves every name to the cloud-metadata address, an address HOPS never connects to.
func refusedLookup(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
}

// Task 5.A4c: the one-time picture copy (an upgrade, a restore, an import) records a picture whose website sent HOPS
// on to a kind of address HOPS never connects to as that ("refused-redirect"), not as an address typed that way
// ("refused", kept for one).
func TestThePictureCopySaysAWebsiteThatSentHOPSOnToARefusedAddress(t *testing.T) {
	for _, target := range []string{"http://169.254.169.254/icon.png", "http://meta.example.invalid/icon.png"} {
		srv := sentOnSite(t, target)
		var b bytes.Buffer
		err := fetchOutsidePicture(context.Background(), srv.URL+"/icon.png", &b, refusedLookup)
		var ff *store.FetchFailed
		if !errors.As(err, &ff) || ff.Reason != "refused-redirect" || b.Len() != 0 {
			t.Errorf("a redirect to %s: %v (%d bytes), want refused-redirect", target, err, b.Len())
		}
	}
	for _, direct := range []string{"http://169.254.169.254/icon.png", "http://meta.example.invalid/icon.png"} {
		var b bytes.Buffer
		err := fetchOutsidePicture(context.Background(), direct, &b, refusedLookup)
		var ff *store.FetchFailed
		if !errors.As(err, &ff) || ff.Reason != "refused" {
			t.Errorf("%s itself: %v, want refused", direct, err)
		}
	}
}

// Task 5.A4c: Discovery's Add, getting a page's icon again, says a picture address that sent HOPS on to a kind of
// address HOPS never connects to as that, in the tile's note; an icon address that is itself that kind keeps its words.
func TestAddSaysAPageIconThatSentHOPSOnToARefusedAddress(t *testing.T) {
	note := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		_, err = discovery.FetchImage(context.Background(), u, 1<<20, refusedLookup)
		if err == nil {
			t.Fatalf("%s: fetched, want refused", raw)
		}
		o := fetchFailure(err, uploadIcon.largest, 1<<20)
		return pageIconNote("Media server", lowerFirst(strings.TrimSuffix(o.Reason, ".")))
	}
	srv := sentOnSite(t, "http://169.254.169.254/icon.png")
	want := `Added "Media server" without its icon: HOPS couldn't get the picture from its page again (it sent HOPS on to ` +
		"a kind of address HOPS never connects to, for safety). To give it one, edit the tile on its dashboard and choose " +
		"an icon in its Edit…."
	if got := note(srv.URL + "/icon.png"); got != want {
		t.Errorf("a redirect to a refused address:\n got %q\nwant %q", got, want)
	}
	// Its own words, HOPS's name as written (never "hOPS").
	if got := note("http://169.254.169.254/icon.png"); strings.Contains(got, "sent HOPS on") ||
		!strings.Contains(got, "again (HOPS does not connect to that kind of address).") {
		t.Errorf("a refused address itself: %q, want its own words", got)
	}
}
