package discovery

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// Task 9.13s (Ruling R17; owner, 2026-12-30: "check the certificate of internet addresses"): Look up, From address and
// the one-time copying of old pictures check the security certificate of an address on the internet, at each hop, and
// use nothing from one that isn't valid; a home address isn't checked. 127.0.0.2 stands for the internet
// (withInternetAt), and an authority made here for the ones a computer trusts: nothing leaves this computer.

// at127002 answers every name with 127.0.0.2.
func at127002(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.2")}, nil
}

// certUses is what the 3 uses made of one address.
type certUses struct {
	look    LookupResult
	img     *FetchedImage
	imgErr  *ImageFetchError
	copied  int
	copyErr error
}

func useAll3(t *testing.T, raw string, lookup netguard.LookupFunc) certUses {
	t.Helper()
	page, err := ParseLookupURL(raw + "/")
	if err != nil {
		t.Fatal(err)
	}
	pic, err := ParseLookupURL(raw + "/i.png")
	if err != nil {
		t.Fatal(err)
	}
	var got certUses
	got.look = LookupURL(context.Background(), page, LookupDeps{Lookup: lookup})
	got.img, err = FetchImage(context.Background(), pic, 1<<20, lookup)
	got.imgErr, _ = IsImageFetchError(err)
	if err != nil && got.imgErr == nil {
		t.Errorf("From address: %v isn't a worded refusal", err)
	}
	var b bytes.Buffer
	_, got.copyErr = StreamPicture(context.Background(), pic.String(), &b, lookup)
	got.copied = b.Len()
	return got
}

// wantNothingUsed: none of the 3 uses took anything from the site.
func (g certUses) wantNothingUsed(t *testing.T, what string) {
	t.Helper()
	if l := g.look; l.Reached || l.Name != "" || l.Icon != "" || l.IconURL != "" || l.App != "" {
		t.Errorf("%s: Look up used the page: %+v", what, l)
	}
	if g.img != nil || g.imgErr == nil {
		t.Errorf("%s: From address: picture %v, refusal %v, want refused", what, g.img != nil, g.imgErr)
	}
	if g.copyErr == nil || g.copied != 0 {
		t.Errorf("%s: the one-time copy: %v with %d bytes written, want refused with none", what, g.copyErr, g.copied)
	}
}

func (g certUses) wantAllWork(t *testing.T, what string) {
	t.Helper()
	if !g.look.Reached || g.look.Name != "Example Cloud" || !strings.HasPrefix(g.look.IconURL, "data:image/png") {
		t.Errorf("%s: Look up: %+v", what, g.look)
	}
	if g.img == nil || g.copyErr != nil || g.copied != len(pngIcon) {
		t.Errorf("%s: From address %v, the one-time copy %v (%d bytes)", what, g.imgErr, g.copyErr, g.copied)
	}
}

// plainPage is a page with a title and an icon, and no app HOPS knows.
func plainPage(hits *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>Example Cloud</title><link rel="icon" href="/i.png"></head><body>Hello</body></html>`))
	})
}

func onPort(host string, port int) string { return host + ":" + strconv.Itoa(port) }

const (
	certFromAddressWords = "Couldn't get the picture from that address: its site's security certificate isn't valid. " +
		"Check the address, or save the picture and upload it instead."
	certSentOnFromAddressWords = "Couldn't get the picture from that address: it sent HOPS on to a site whose security " +
		"certificate isn't valid. Save the picture and upload it instead."
)

func TestAnInternetAddressHasItsCertificateChecked(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	var goodHits, badHits atomic.Int32
	good := tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "cloud.example.com"), plainPage(&goodHits))
	useAll3(t, "https://"+onPort("cloud.example.com", good), at127002).wantAllWork(t, "a valid certificate")

	for what, cert := range map[string]tls.Certificate{
		"home-made":        leaf(t, nil, "bank.example.com"),
		"for another name": leaf(t, ca, "other.example.com"),
	} {
		at := onPort("bank.example.com", tlsSiteAt(t, "127.0.0.2", cert, plainPage(&badHits)))
		got := useAll3(t, "https://"+at, at127002)
		got.wantNothingUsed(t, what)
		if want := at + " answered, but its security certificate isn't valid, so HOPS didn't use its name or icon; check the address"; !got.look.Answered || got.look.Error != want {
			t.Errorf("%s: Look up says %q (answered %v), want %q", what, got.look.Error, got.look.Answered, want)
		}
		if e := got.imgErr; e != nil && (e.Words != certFromAddressWords || e.Reason != CertNotValidIconReason || e.Unreached) {
			t.Errorf("%s: From address says %q / %q (unreached %v)", what, e.Words, e.Reason, e.Unreached)
		}
		if !errors.Is(got.copyErr, ErrCertNotValid) {
			t.Errorf("%s: the one-time copy: %v, want ErrCertNotValid", what, got.copyErr)
		}
	}
	if n := badHits.Load(); n != 0 {
		t.Errorf("a site whose certificate isn't valid was asked for %d pages or pictures", n)
	}
}

// The same home-made certificate on a home address: every use works, as home sites mostly have one they made.
func TestAHomeAddressKeepsItsHomeMadeCertificate(t *testing.T) {
	withInternetRoots(t, newTestCA(t))
	var hits atomic.Int32
	port := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), plainPage(&hits))
	useAll3(t, "https://"+onPort("bank.example.com", port), at127002).wantAllWork(t, "a home address")
}

// The zone is the one of the address dialled at each hop: a home address that sends HOPS on to an internet one has
// that one checked, and an internet page that sends HOPS on to a home address is followed there as before, unchecked.
func TestEachHopOfARedirectHasItsOwnZonesRule(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	sendOn := func(to string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to+r.URL.Path, http.StatusFound)
		})
	}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if strings.HasSuffix(host, ".home.example") {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return at127002(context.Background(), host)
	}
	var badHits, homeHits atomic.Int32
	bad := onPort("bank.example.com", tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), plainPage(&badHits)))
	start := onPort("nas.home.example", tlsSiteAt(t, "127.0.0.1", leaf(t, nil, "nas.home.example"), sendOn("https://"+bad)))
	got := useAll3(t, "https://"+start, lookup)
	got.wantNothingUsed(t, "home to internet")
	if want := start + " sends visitors to https://" + bad + " (port " + strings.Split(bad, ":")[1] + "), which has a security " +
		"certificate that isn't valid, so HOPS didn't use its name or icon; check the address the site sends visitors to, in the " +
		"site's own settings"; !got.look.Answered || got.look.Error != want {
		t.Errorf("Look up says %q, want %q", got.look.Error, want)
	}
	if e := got.imgErr; e != nil && e.Words != certSentOnFromAddressWords {
		t.Errorf("From address says %q, want %q", e.Words, certSentOnFromAddressWords)
	}
	if !errors.Is(got.copyErr, ErrCertNotValid) {
		t.Errorf("the one-time copy: %v, want ErrCertNotValid", got.copyErr)
	}
	if badHits.Load() != 0 {
		t.Error("the site whose certificate isn't valid was asked for a page or picture")
	}

	home := onPort("nas.home.example", tlsSiteAt(t, "127.0.0.1", leaf(t, nil, "nas.home.example"), plainPage(&homeHits)))
	from := onPort("cloud.example.com", tlsSiteAt(t, "127.0.0.2", leaf(t, ca, "cloud.example.com"), sendOn("https://"+home)))
	useAll3(t, "https://"+from, lookup).wantAllWork(t, "internet to home")
}

// Couldn't check is never said as "isn't valid": a computer with no list of trusted authorities at all, and one whose
// own network addresses can't be read (HOPS can't tell home from the internet). A home address needs neither.
func TestACertificateHOPSCouldntCheckIsSaidAsThat(t *testing.T) {
	var hits atomic.Int32
	at := onPort("cloud.example.com", tlsSiteAt(t, "127.0.0.2", leaf(t, newTestCA(t), "cloud.example.com"), plainPage(&hits)))
	oldRoots, oldNets := internetRoots, ownNetworksOf
	t.Cleanup(func() { internetRoots, ownNetworksOf = oldRoots, oldNets })

	internetRoots = x509.NewCertPool()
	useAll3(t, "https://"+at, at127002).wantAllWork(t, "a home address, no authorities")
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	useAll3(t, "https://"+at, at127002).wantAllWork(t, "a home address, own networks unreadable")

	withInternetAt(t, "127.0.0.2")
	hits.Store(0)
	const install = "install the ca-certificates package on that computer, then restart HOPS (Settings › Global settings › Restart HOPS)"
	const upload = "Save the picture and upload it instead"
	for what, want := range map[string]struct {
		reason, look, from string
		nets               func() ([]net.Addr, error)
	}{
		"no authorities": {"HOPS couldn't check the site's security certificate, because the computer HOPS runs on has no list of the " +
			"certificate authorities it trusts", "; " + install, upload + ", or " + install + ".", testsOwnNetworks},
		"own networks unreadable": {OwnNetworksIconReason, "", upload + ".",
			func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }},
	} {
		ownNetworksOf = want.nets
		got := useAll3(t, "https://"+at, at127002)
		got.wantNothingUsed(t, what)
		if look := at + " answered, but " + want.reason + want.look; !got.look.Answered || got.look.Error != look {
			t.Errorf("%s: Look up says %q, want %q", what, got.look.Error, look)
		}
		if e := got.imgErr; e != nil && (e.Reason != want.reason || e.Words != "Couldn't get the picture from that address: "+want.reason+". "+want.from) {
			t.Errorf("%s: From address says %q / %q", what, e.Reason, e.Words)
		}
		if !errors.Is(got.copyErr, ErrCertNotChecked) || errors.Is(got.copyErr, ErrCertNotValid) {
			t.Errorf("%s: the one-time copy: %v, want ErrCertNotChecked", what, got.copyErr)
		}
	}
	if hits.Load() != 0 {
		t.Error("a site HOPS couldn't check was asked for a page or picture")
	}
}

// A page's icon on another site is fetched under that site's own rule: Look up keeps the page and says the icon
// couldn't be got.
func TestLookUpChecksTheCertificateOfAnIconOnTheInternet(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	withInternetRoots(t, newTestCA(t))
	var hits atomic.Int32
	at := onPort("bank.example.com", tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "bank.example.com"), plainPage(&hits)))
	home := loopSiteAt(t, "127.0.0.1", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>My NAS</title></head><body>Hello</body></html>`))
	}))
	u, _ := url.Parse("http://" + onPort("127.0.0.1", home) + "/")
	icon, _ := url.Parse("https://" + at + "/i.png")
	got := LookupURL(context.Background(), u, LookupDeps{Lookup: at127002, PageIcon: icon})
	if !got.Reached || got.Name != "My NAS" || got.IconURL != "" || got.IconProblem != IconUnfetched || hits.Load() != 0 {
		t.Errorf("%+v, icon asked for %d times", got, hits.Load())
	}
}

// Task 9.13s, R13s-4: a name with both a home and an internet address is a home site's, as in Sites from a file
// (zoneOfName): only its home addresses are tried, so its home-made certificate is fine whichever comes first. A home
// address that doesn't answer is said as that: HOPS never goes on to the internet one. The certificate rule is still the
// one of the address really connected to.
func TestANameWithAHomeAddressIsOpenedAtHomeOnly(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	ca := newTestCA(t)
	withInternetRoots(t, ca)
	both := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.2"), netip.MustParseAddr("127.0.0.1")}, nil
	}
	var homeHits, outHits atomic.Int32
	port := tlsSiteAt(t, "127.0.0.1", leaf(t, nil, "nas.example.com"), plainPage(&homeHits))
	ln, err := net.Listen("tcp", onPort("127.0.0.2", port)) // the same port on the internet: whoever answers there
	if err != nil {
		t.Fatal(err)
	}
	out := &http.Server{Handler: plainPage(&outHits)}
	var conns atomic.Int32
	out.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	go func() { _ = out.Serve(ln) }()
	t.Cleanup(func() { _ = out.Close() })
	at := onPort("nas.example.com", port)
	useAll3(t, "https://"+at, both).wantAllWork(t, "a home address after an internet one")
	if n := conns.Load(); n != 0 {
		t.Errorf("its internet address was opened %d times", n)
	}

	// Its home address doesn't answer: nothing is asked at the internet one, over https or http.
	quiet, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := quiet.Addr().(*net.TCPAddr).Port
	_ = quiet.Close()
	ln2, err := net.Listen("tcp", onPort("127.0.0.2", dead))
	if err != nil {
		t.Fatal(err)
	}
	out2 := &http.Server{Handler: out.Handler, ConnState: out.ConnState}
	go func() { _ = out2.Serve(ln2) }()
	t.Cleanup(func() { _ = out2.Close() })
	for _, scheme := range []string{"https", "http"} {
		got := useAll3(t, scheme+"://"+onPort("nas.example.com", dead), both)
		got.wantNothingUsed(t, scheme+", home address not answering")
		if want := "nothing is listening at that address; check that the service is running, and the port in the address"; got.look.Error != want {
			t.Errorf("%s: Look up says %q, want %q", scheme, got.look.Error, want)
		}
	}
	if n := conns.Load(); n != 0 {
		t.Errorf("its internet address was opened %d times", n)
	}

	// An address HOPS never connects to beside them, wherever it comes, changes nothing of that (Task 9.95, B-1).
	never := netip.MustParseAddr("169.254.10.1")
	for i := range 3 {
		withNever := func(ctx context.Context, name string) ([]netip.Addr, error) {
			ips, err := both(ctx, name)
			return slices.Insert(ips, i, never), err
		}
		useAll3(t, "https://"+at, withNever).wantAllWork(t, "with an address HOPS never connects to")
		useAll3(t, "http://"+onPort("nas.example.com", dead), withNever).wantNothingUsed(t, "with one, home address not answering")
	}
	if n := conns.Load(); n != 0 {
		t.Errorf("with an address HOPS never connects to, its internet address was opened %d times", n)
	}
	// Nothing but such addresses: all are kept, so the dial still refuses the name as it did.
	if all := []netip.Addr{never, netip.MustParseAddr("169.254.10.2")}; !slices.Equal(atHome(all), all) {
		t.Errorf("only addresses HOPS never connects to: %v, want both", atHome(all))
	}

	// Only internet addresses: checked, as before.
	bad := tlsSiteAt(t, "127.0.0.2", leaf(t, nil, "cloud.example.com"), plainPage(&outHits))
	got := useAll3(t, "https://"+onPort("cloud.example.com", bad), at127002)
	got.wantNothingUsed(t, "only an internet address")
	if !errors.Is(got.copyErr, ErrCertNotValid) {
		t.Errorf("only an internet address: %v, want its certificate refused", got.copyErr)
	}
}
