package api

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	_ "unsafe" // go:linkname: the file check's DNS question, answered by this test (as lan_off_test.go's senders)

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The file check's DNS question (discovery's own tests swap it the same way, withFakeFileDNS). Test-only.
//
//go:linkname certFileQuery github.com/weaversgrainthorpe/HOPS/internal/discovery.fileQuery
var certFileQuery func(context.Context, string, string) ([]netip.Addr, error)

// An internet site whose security certificate isn't valid gets no icon at all (owner ruling N1; 3.7c re-check R1),
// not even the built-in icon named after its address: github.com has one, and Add makes its tile with no icon.
// github.com is looked up as 127.0.0.2, which this test marks as the internet; its certificate is the test server's
// own, which this computer doesn't trust. Nothing leaves this computer.
func TestAddGivesASiteWhoseCertificateIsntValidNoIcon(t *testing.T) {
	oldZone, oldQuery := fileZoneOf, certFileQuery
	t.Cleanup(func() { fileZoneOf, certFileQuery = oldZone, oldQuery })
	internet := netip.MustParseAddr("127.0.0.2")
	fileZoneOf = func(a netip.Addr, rule discovery.FileZone) discovery.FileZone {
		if a == internet {
			return discovery.FileZoneInternet
		}
		return oldZone(a, rule)
	}
	certFileQuery = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		if host == "github.com" && network == "ip4" {
			return []netip.Addr{internet}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	var hits atomic.Int32
	l, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Fatalf("this test needs 127.0.0.2 on this computer: %v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `<html><head><title>GitHub</title><link rel="icon" href="/i.png"></head></html>`)
	}))
	srv.Listener.Close()
	srv.Listener = l
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes are the test, not news
	srv.StartTLS()
	t.Cleanup(srv.Close)
	port := l.Addr().(*net.TCPAddr).Port

	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	c := newClient(t, h)
	if code, out := uploadCheck(c, "https://github.com:"+strconv.Itoa(port)+"/"); code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	tables := store.ScanSink{DB: r.storeDB}
	waitCheckEnded(t, r, &tables)
	s, err := store.ReadScan(context.Background(), tables.DB)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Results) != 1 {
		t.Fatalf("rows = %+v", s.Results)
	}
	row := s.Results[0]
	if !row.CertNotValid || row.Icon != "" || row.PageIconURL != "" {
		t.Errorf("a certificate that isn't valid: row = %+v, want no icon at all", row)
	}
	if hits.Load() != 0 {
		t.Errorf("HOPS read the page of a site whose certificate isn't valid %d times", hits.Load())
	}
	before := assembled(t, r, "lab")
	code, body := c.do(http.MethodPost, scanAddPath, scanAddBody(labTab, row.ID))
	if code != http.StatusOK || body["promoted"] != float64(1) {
		t.Fatalf("add: %d %v", code, body)
	}
	tiles := newTiles(assembled(t, r, "lab"), before)
	if len(tiles) != 1 {
		t.Fatalf("%d tiles added, want 1", len(tiles))
	}
	if tiles[0].Icon != "" {
		t.Errorf("the tile %q has the icon %q, want none", tiles[0].Name, tiles[0].Icon)
	}
}
