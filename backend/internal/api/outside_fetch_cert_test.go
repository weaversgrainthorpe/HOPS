package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

// Task 9.13s, R13s-2: an old picture address written //host/a.png is asked over https, then over http for a site that
// has only http. Once the site's certificate was refused, or couldn't be checked, HOPS never asks for it over http:
// someone in between could answer that. Any other https failure still goes on to http.
func TestAPictureRefusedForItsCertificateIsNeverAskedOverHTTP(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	var httpAsked atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpAsked.Add(1)
		_, _ = w.Write(png)
	}))
	t.Cleanup(plain.Close)
	secure := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	secure.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes are the test, not news
	secure.StartTLS()
	t.Cleanup(secure.Close)
	oldZone, oldNets := fileZoneOf, ownNetworksOf
	t.Cleanup(func() { fileZoneOf, ownNetworksOf = oldZone, oldNets })
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	// The address has no port, so each form goes to its own local server: https to secure, http to plain.
	const address = "//pictures.example.invalid/a.png"
	fetch := func(ctx context.Context, a string, w io.Writer) error {
		srv := plain
		if strings.HasPrefix(a, "https:") {
			srv = secure
		}
		_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			return err
		}
		return fetchOutsidePicture(ctx, strings.Replace(a, "example.invalid/", "example.invalid:"+port+"/", 1), w, lookup)
	}
	home := func(netip.Addr, discovery.FileZone) discovery.FileZone { return discovery.FileZoneHome }
	internet := func(netip.Addr, discovery.FileZone) discovery.FileZone { return discovery.FileZoneInternet }
	unreadable := func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	for _, c := range []struct {
		name   string
		zone   func(netip.Addr, discovery.FileZone) discovery.FileZone
		nets   func() ([]net.Addr, error)
		copied bool
	}{
		{"the certificate isn't valid", internet, oldNets, false},
		{"the certificate couldn't be checked", internet, unreadable, false},
		{"https says it isn't there", home, oldNets, true},
	} {
		httpAsked.Store(0)
		fileZoneOf, ownNetworksOf = c.zone, c.nets
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "hops.db"))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		copies, err := store.CopyOutsideOnce(context.Background(), db, dir, store.OutsideAddresses{Icons: []string{address}}, fetch)
		if err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(files) == 1; got != c.copied || (httpAsked.Load() == 1) != c.copied {
			t.Errorf("%s: copied %v, asked over http %d times; want copied and asked: %v", c.name, got, httpAsked.Load(), c.copied)
		}
		_ = copies.Close()
		_ = db.Close()
	}
}
