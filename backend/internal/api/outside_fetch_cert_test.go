package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 9.13s (Ruling R17): the one-time picture copy copies nothing from an internet site whose certificate isn't valid, or
// that it couldn't check: listed as "HOPS couldn't copy it", never as "couldn't reach the website" (it answered), with
// why in its detail for the log. At a home address the same site's picture is copied. The test server's certificate is one this computer doesn't trust, and nothing leaves this computer.
func TestThePictureCopyChecksAnInternetSitesCertificate(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nrest")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(png) }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes are the test, not news
	srv.StartTLS()
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	copyIt := func() (*store.FetchFailed, []byte) {
		var b bytes.Buffer
		err := fetchOutsidePicture(context.Background(), "https://pictures.example.invalid:"+port+"/a.png", &b, lookup)
		var ff *store.FetchFailed
		if err != nil && !errors.As(err, &ff) {
			t.Fatalf("%v isn't a named failure", err)
		}
		return ff, b.Bytes()
	}
	if ff, got := copyIt(); ff != nil || !bytes.Equal(got, png) {
		t.Errorf("a home address: %v, %d bytes, want the picture", ff, len(got))
	}

	oldZone, oldNets := fileZoneOf, ownNetworksOf
	t.Cleanup(func() { fileZoneOf, ownNetworksOf = oldZone, oldNets })
	fileZoneOf = func(netip.Addr, discovery.FileZone) discovery.FileZone { return discovery.FileZoneInternet }
	if ff, got := copyIt(); ff == nil || ff.Reason != "other" || ff.Detail != discovery.CertNotValidIconReason || len(got) != 0 {
		t.Errorf("an internet address: %v, %d bytes, want refused for its certificate and nothing copied", ff, len(got))
	}
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	if ff, got := copyIt(); ff == nil || ff.Reason != "other" || ff.Detail != discovery.OwnNetworksIconReason || len(got) != 0 {
		t.Errorf("couldn't tell home from the internet: %v, %d bytes, want refused as couldn't check and nothing copied", ff, len(got))
	}
	if why := store.RemovalWhy("other"); why != "HOPS couldn't copy it" {
		t.Errorf("Settings › Database › Removed pictures says %q", why)
	}
}
