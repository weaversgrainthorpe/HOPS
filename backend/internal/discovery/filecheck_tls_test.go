package discovery

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Owner ruling N1 (2026-12-12): a file check verifies the security certificate of every internet site (this
// computer's own certificate authorities, and the site's name), redirects included; a home site's isn't checked
// (home-made certificates are the homelab norm). An internet site whose certificate isn't valid is still offered,
// named by its address, with nothing taken from its page: no name, no icon, no recognised app. In these tests
// 127.0.0.2 stands for the internet (withInternetAt) and a test certificate authority made here stands for the
// ones a computer trusts (withInternetRoots): nothing leaves this computer.

// testCA is a certificate authority made for one test.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "HOPS test authority"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &testCA{cert: cert, key: key}
}

// leaf is a certificate for names, signed by ca (nil: signed by itself, as a home-made certificate is).
func leaf(t *testing.T, ca *testCA, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: names[0]},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	parent, signer := tmpl, any(key)
	if ca != nil {
		parent, signer = ca.cert, ca.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// withInternetRoots makes ca the only authority an internet site's certificate is checked against, for the test.
func withInternetRoots(t *testing.T, ca *testCA) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)
	old := internetRoots
	internetRoots = pool
	t.Cleanup(func() { internetRoots = old })
}

// tlsSiteAt serves h over TLS with cert on ip (an address of this computer) and returns its port.
func tlsSiteAt(t *testing.T, ip string, cert tls.Certificate, h http.Handler) int {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatalf("this test needs %s on this computer: %v", ip, err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener.Close()
	srv.Listener = l
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes are the test, not news
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return l.Addr().(*net.TCPAddr).Port
}

// appPage is a page HOPS would take a name, an icon and an app from: a title, an icon, and Jellyfin's mark.
func appPage(title string, iconHits *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/i.png", "/favicon.ico":
			iconHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngIcon)
		default:
			fmt.Fprintf(w, `<html><head><title>%s</title><link rel="icon" href="/i.png"></head><body>jellyfin-web</body></html>`, title)
		}
	})
}

func TestFileCheckVerifiesAnInternetSitesCertificate(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var goodIcon, badIcon, wrongIcon atomic.Int32
	good := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "cloud.example.com", "127.0.0.2"), appPage("Example Cloud", &goodIcon))
	bad := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), appPage("Your Bank", &badIcon))
	wrong := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "other.example.com"), appPage("Other", &wrongIcon))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}, "bank.example.com": {"127.0.0.2"},
		"wrong.example.com": {"127.0.0.2"}})
	addrs := []FileAddress{
		{Scheme: "https", Host: "cloud.example.com", Port: good},
		{Scheme: "https", Host: "bank.example.com", Port: bad},
		{Scheme: "https", Host: "wrong.example.com", Port: wrong},
	}
	o, _, d, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
	byHost := map[string]int{}
	for i, r := range rows {
		byHost[r.Host] = i
	}
	r := rows[byHost["cloud.example.com"]]
	if r.Name != "Jellyfin" || r.CertNotValid || r.Detector == FileSiteDetectorID {
		t.Errorf("a valid certificate: row = %+v", r)
	}
	for _, host := range []string{"bank.example.com", "wrong.example.com"} {
		r := rows[byHost[host]]
		name, _, _ := TileName(NameInputs{Host: host, Port: r.Port})
		if !r.CertNotValid || r.Name != name || r.NameSource != NameFromHost || r.Detector != FileSiteDetectorID ||
			r.Icon != "" || r.PageIconURL != "" || !r.Internet {
			t.Errorf("%s: a certificate that isn't valid: row = %+v, want named %q from its address, nothing from its page", host, r, name)
		}
		if _, held := o.FoundIcon(int64(byHost[host] + 1)); held {
			t.Errorf("%s: an icon is held", host)
		}
	}
	if badIcon.Load() != 0 || wrongIcon.Load() != 0 {
		t.Errorf("icons fetched from sites whose certificate isn't valid: %d, %d", badIcon.Load(), wrongIcon.Load())
	}
	addsUp(t, notesOf(t, o).Summary)
}

// A site whose certificate isn't valid gets no icon at all (owner ruling N1; 3.7c re-check R1): not even the
// built-in icon named after its address, which a row with no icon of its own otherwise gets (siteIcon). github.com
// (looked up as 127.0.0.2, here the internet) has a built-in icon.
func TestFileCheckGivesASiteWhoseCertificateIsntValidNoBuiltInIcon(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	if siteIcon("https://github.com/") == "" {
		t.Fatal("github.com has no built-in icon, so this test would prove nothing")
	}
	var hits atomic.Int32
	port := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "github.com"), appPage("GitHub", &hits))
	withFakeFileDNS(t, map[string][]string{"github.com": {"127.0.0.2"}})
	o, _, d, rows := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "github.com", Port: port}}, nil)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
	if r := rows[0]; !r.CertNotValid || !r.Internet || r.Icon != "" || r.PageIconURL != "" {
		t.Errorf("a certificate that isn't valid: row = %+v, want no icon at all", r)
	}
	if _, held := o.FoundIcon(1); held {
		t.Error("an icon is held")
	}
	if hits.Load() != 0 {
		t.Error("the icon was fetched from a site whose certificate isn't valid")
	}
}

// A redirect from an internet site is checked the same way: where it leads must have a valid certificate too, or
// HOPS uses nothing from the page it reaches.
func TestFileCheckVerifiesAnInternetSitesRedirects(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var goodIcon, badIcon atomic.Int32
	good := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "www.cloud.example.com"), appPage("Example Cloud", &goodIcon))
	bad := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "www.bank.example.com"), appPage("Your Bank", &badIcon))
	start := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cloud":
			http.Redirect(w, r, "https://www.cloud.example.com:"+strconv.Itoa(good)+"/", http.StatusFound)
		case "/bank":
			http.Redirect(w, r, "https://www.bank.example.com:"+strconv.Itoa(bad)+"/", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}, "bank.example.com": {"127.0.0.2"},
		"www.cloud.example.com": {"127.0.0.2"}, "www.bank.example.com": {"127.0.0.2"}})
	addrs := []FileAddress{
		{Scheme: "http", Host: "cloud.example.com", Port: start, Path: "/cloud"},
		{Scheme: "http", Host: "bank.example.com", Port: start, Path: "/bank"},
	}
	_, _, d, rows := runFileCheckFor(t, addrs, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
	for _, r := range rows {
		switch r.Host {
		case "cloud.example.com":
			if r.Name != "Jellyfin" || r.CertNotValid {
				t.Errorf("a redirect to a valid certificate: row = %+v", r)
			}
		case "bank.example.com":
			if !r.CertNotValid || strings.Contains(r.Name, "Bank") || r.PageIconURL != "" || r.Detector != FileSiteDetectorID ||
				r.URL != fileURLWith(addrs[1], "http") {
				t.Errorf("a redirect to a certificate that isn't valid: row = %+v", r)
			}
		}
	}
	if badIcon.Load() != 0 {
		t.Errorf("the icon was fetched from a site whose certificate isn't valid")
	}
}

// A home site's certificate isn't checked: a home-made one is the homelab norm, and its page is used as before.
func TestFileCheckHomeSitesKeepHomeMadeCertificates(t *testing.T) {
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var icon atomic.Int32
	port := tlsSiteAt(t, "127.0.0.1", leaf(t, nil, "nas.home.example"), appPage("NAS", &icon))
	_, _, d, rows := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "127.0.0.1", Port: port}}, nil)
	if len(rows) != 1 || rows[0].Name != "Jellyfin" || rows[0].CertNotValid || rows[0].Internet {
		t.Fatalf("rows = %+v, entries = %+v", rows, d.entries)
	}
}

// Add's fetch of an internet site's icon (3.7c review S1) checks the certificate too: one that isn't valid gives
// no picture, said as such.
func TestFetchInternetImageChecksTheCertificate(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var goodHits, badHits atomic.Int32
	good := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "cdn.example.com"), appPage("", &goodHits))
	bad := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "evil.example.com"), appPage("", &badHits))
	withFakeFileDNS(t, map[string][]string{"cdn.example.com": {"127.0.0.2"}, "evil.example.com": {"127.0.0.2"}})
	fetch := func(raw string) (*FetchedImage, error) {
		u, err := ParseLookupURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		return FetchInternetImage(context.Background(), u, 1<<20)
	}
	if img, err := fetch(fmt.Sprintf("https://cdn.example.com:%d/i.png", good)); err != nil || img == nil {
		t.Errorf("a valid certificate: %v, %v", img, err)
	}
	img, err := fetch(fmt.Sprintf("https://evil.example.com:%d/i.png", bad))
	if fe, ok := IsImageFetchError(err); img != nil || !ok || fe.Reason != CertNotValidIconReason {
		t.Errorf("a certificate that isn't valid: %v, %v", img, err)
	}
	if badHits.Load() != 0 {
		t.Errorf("the picture was fetched from a site whose certificate isn't valid")
	}

	// A computer with no list of trusted authorities can't check any certificate: said as that, never as one that isn't
	// valid (R13s-1), and nothing is fetched.
	internetRoots = x509.NewCertPool()
	goodHits.Store(0)
	img, err = fetch(fmt.Sprintf("https://cdn.example.com:%d/i.png", good))
	want := "HOPS couldn't check the site's security certificate, because the computer HOPS runs on has no list of the certificate authorities it trusts"
	if fe, ok := IsImageFetchError(err); img != nil || !ok || fe.Reason != want {
		t.Errorf("a certificate HOPS couldn't check: %v, %v, want %q", img, err, want)
	}
	if goodHits.Load() != 0 {
		t.Errorf("the picture was fetched from a site whose certificate HOPS couldn't check")
	}
}

// Task 9.11, R13-1: with no certificate authorities on HOPS's computer, HOPS can't tell whether any internet site's
// certificate is valid: the check says so, once. "Couldn't check" is never "isn't valid": with its authorities, a site
// whose certificate isn't valid gives no such warning.
func TestFileCheckSaysWhenItCouldntCheckCertificates(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	good := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "cloud.example.com"), appPage("Example Cloud", new(atomic.Int32)))
	bad := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), appPage("Your Bank", new(atomic.Int32)))
	withFakeFileDNS(t, map[string][]string{"cloud.example.com": {"127.0.0.2"}, "bank.example.com": {"127.0.0.2"}})
	for _, c := range []struct {
		what     string
		roots    *x509.CertPool
		marked   int
		warnings int
	}{{"isn't valid", internetRoots, 1, 0}, {"couldn't check", x509.NewCertPool(), 2, 1}} {
		internetRoots = c.roots // withInternetRoots puts it back
		_, _, d, rows := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "cloud.example.com", Port: good}, {Scheme: "https", Host: "bank.example.com", Port: bad}}, nil)
		marked := 0
		for _, r := range rows {
			if r.CertNotValid {
				marked++
			}
		}
		if n := countKind(d.warnings, scanfacts.WarnCertsNotChecked); len(rows) != 2 || marked != c.marked || n != c.warnings {
			t.Errorf("%s: %d rows, %d marked (want %d), %d warnings (want %d)", c.what, len(rows), marked, c.marked, n, c.warnings)
		}
	}
}
