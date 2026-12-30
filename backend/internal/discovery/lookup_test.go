package discovery

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Batch T: the tile dialog's address lookup. Local test servers only, never
// a real site.

func lookupOf(t *testing.T, raw string, deps LookupDeps) LookupResult {
	t.Helper()
	u, err := ParseLookupURL(raw)
	if err != nil {
		t.Fatalf("ParseLookupURL(%q): %v", raw, err)
	}
	return LookupURL(context.Background(), u, deps)
}

func page(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// A fake favicon: a PNG signature and enough bytes to count as an icon.
var fakeIcon = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("hops-icon", 8))...)

func siteWithFavicon(root http.HandlerFunc) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(fakeIcon)
	})
	mux.HandleFunc("/", root)
	return httptest.NewServer(mux)
}

// resolveTo makes every host name resolve to the test server's loopback address.
func resolveTo(ip string) func(context.Context, string) ([]netip.Addr, error) {
	return func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr(ip)}, nil }
}

func TestLookup_TitleParse(t *testing.T) {
	srv := httptest.NewServer(page(200, "<html><head><title>\n  Grafana &amp;   Co - Login </title></head></html>"))
	defer srv.Close()
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: nil})
	if !r.Reached || r.NameSource != NameFromTitle || r.Name != "Grafana & Co" {
		t.Fatalf("got %+v, want the tidied title", r)
	}
	if r.Icon != "" || r.IconURL != "" {
		t.Errorf("a title gives no icon: %+v", r)
	}
}

func TestLookup_AppMatchByContent(t *testing.T) {
	srv := httptest.NewServer(page(200, "<html><head><title>Pi-hole - raspberrypi</title></head><body>Pi-hole admin</body></html>"))
	defer srv.Close()
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
	if r.NameSource != NameFromApp || r.Name != "Pi-hole" || r.App != "Pi-hole" {
		t.Fatalf("got %+v, want Pi-hole recognised", r)
	}
	if r.IconURL != "/api/icons/dashboard/pi-hole.svg" || r.Icon != "" {
		t.Errorf("icon routed wrongly: %+v", r)
	}
	if r.IconRef != "app:pi-hole" {
		t.Errorf("iconRef %q, want app:pi-hole (the pointer a tile holds)", r.IconRef)
	}
}

// Apps are no longer recognised by their icon (3.2): a site with a favicon
// is named by its title, and nothing is said about icons.
func TestLookup_FaviconNeverNamesTheApp(t *testing.T) {
	srv := siteWithFavicon(page(200, "<html><head><title>Something</title></head></html>"))
	defer srv.Close()
	r := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
	if r.NameSource != NameFromTitle || r.Name != "Something" || r.App != "" {
		t.Fatalf("got %+v, want named from its title", r)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("warnings: %+v", r.Warnings)
	}
}

func TestLookup_HostFallback(t *testing.T) {
	srv := httptest.NewServer(page(200, "<html><body>no title here</body></html>"))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	r := lookupOf(t, "http://nas.lan:"+port+"/", LookupDeps{Lookup: resolveTo("127.0.0.1")})
	if !r.Reached || r.NameSource != NameFromHost || r.Name != "nas (port "+port+")" || r.Host != "nas.lan" {
		t.Fatalf("got %+v, want reached, named from the host", r)
	}
}

func TestLookup_UnreachableIsNotEmpty(t *testing.T) {
	// Reached, nothing there: an empty 200.
	empty := httptest.NewServer(page(200, ""))
	defer empty.Close()
	r := lookupOf(t, empty.URL, LookupDeps{})
	if !r.Reached || r.Error != "" || r.NameSource != NameFromAddress {
		t.Errorf("empty page: %+v, want reached, named by its address (no title, no host name)", r)
	}

	// Not reached: nothing listening.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	r = lookupOf(t, "http://"+addr+"/", LookupDeps{})
	if r.Reached || r.Error != "nothing is listening at that address; check that the service is running, and the port in the address" || r.Name != "" || r.NameSource != "" {
		t.Errorf("closed port: %+v, want not reached, the reason in words and no suggestion", r)
	}
}

func TestLookup_ErrorPageTitleIsNotAName(t *testing.T) {
	srv := httptest.NewServer(page(502, "<title>502 Bad Gateway</title>"))
	defer srv.Close()
	r := lookupOf(t, srv.URL, LookupDeps{})
	if !r.Reached || r.NameSource != NameFromAddress {
		t.Fatalf("got %+v, want the address (an error page's title is no name)", r)
	}
	// A sign-in page (401) still names it.
	auth := httptest.NewServer(page(401, "<title>Sign in · Gitea</title>"))
	defer auth.Close()
	if r := lookupOf(t, auth.URL, LookupDeps{}); r.NameSource != NameFromTitle || r.Name != "Gitea" {
		t.Errorf("401: %+v, want Gitea from the title", r)
	}
	// But never a sign-in page's status phrase (Task 110), nor a 404's title.
	for _, c := range []struct {
		status int
		title  string
	}{{401, "401 Authorization Required"}, {401, "Unauthorized"}, {403, "403 Forbidden"}, {403, "Forbidden"}, {404, "Gitea"}, {500, "Gitea"}} {
		srv := httptest.NewServer(page(c.status, "<title>"+c.title+"</title>"))
		if r := lookupOf(t, srv.URL, LookupDeps{}); r.NameSource != NameFromAddress {
			t.Errorf("%d %q: %+v, want the address", c.status, c.title, r)
		}
		srv.Close()
	}
}

func TestLookup_SizeLimit(t *testing.T) {
	// The title past the first 512 KB is never read.
	far := httptest.NewServer(page(200, strings.Repeat(" ", LookupMaxBody+10)+"<title>Too far</title>"))
	defer far.Close()
	if r := lookupOf(t, far.URL, LookupDeps{}); !r.Reached || r.NameSource != NameFromAddress {
		t.Errorf("title past the cap: %+v, want the address", r)
	}
	near := httptest.NewServer(page(200, strings.Repeat(" ", LookupMaxBody-100)+"<title>Near</title>"))
	defer near.Close()
	if r := lookupOf(t, near.URL, LookupDeps{}); r.Name != "Near" {
		t.Errorf("title inside the cap: %+v", r)
	}
}

func TestLookup_TimeLimit(t *testing.T) {
	stop := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	defer close(stop)
	start := time.Now()
	r := lookupOf(t, slow.URL, LookupDeps{Timeout: 300 * time.Millisecond})
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v, want the time limit to stop it", took)
	}
	if r.Reached || !strings.Contains(r.Error, "no answer") {
		t.Errorf("got %+v, want not reached: no answer", r)
	}
	if LookupTimeout != 5*time.Second {
		t.Errorf("LookupTimeout = %v, want 5 s", LookupTimeout)
	}
}

func TestLookup_RedirectsBounded(t *testing.T) {
	mux := http.NewServeMux()
	for i := 0; i < 5; i++ {
		next := fmt.Sprintf("/r%d", i+1)
		mux.HandleFunc(fmt.Sprintf("/r%d", i), func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, next, http.StatusFound) })
	}
	mux.HandleFunc("/r5", page(200, "<title>End</title>"))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if r := lookupOf(t, srv.URL+"/r2", LookupDeps{}); r.Name != "End" {
		t.Errorf("3 redirects: %+v, want followed", r)
	}
	if r := lookupOf(t, srv.URL+"/r1", LookupDeps{}); r.Reached || r.Error != "it kept sending HOPS on to another page, too many times" {
		t.Errorf("4 redirects: %+v, want refused", r)
	}
}

func TestLookup_SendsNoCredentials(t *testing.T) {
	var gotAuth, gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotCookie = r.Header.Get("Authorization"), r.Header.Get("Cookie")
		_, _ = w.Write([]byte("<title>x</title>"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	u.User = url.UserPassword("admin", "secret")
	lookupOf(t, u.String(), LookupDeps{})
	if gotAuth != "" || gotCookie != "" {
		t.Errorf("sent Authorization %q Cookie %q, want none", gotAuth, gotCookie)
	}
}

func TestLookup_RefusedAddresses(t *testing.T) {
	for _, raw := range []string{"http://169.254.169.254/latest/meta-data/", "http://[fd00:ec2::254]/", "http://0x7f000001.invalid/"} {
		u, err := ParseLookupURL(raw)
		if err != nil {
			continue // refused before any request
		}
		r := LookupURL(context.Background(), u, LookupDeps{Timeout: time.Second, Lookup: resolveTo("169.254.169.254")})
		if r.Reached {
			t.Errorf("%s: reached, want refused", raw)
		}
	}
	// A redirect into a refused range is not followed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()
	if r := lookupOf(t, srv.URL, LookupDeps{Timeout: time.Second}); r.Reached {
		t.Errorf("redirect to metadata: %+v, want not followed", r)
	}
	for _, bad := range []string{"", "ftp://x/", "javascript:alert(1)", "nas.lan", "http:///nohost", "file:///etc/passwd"} {
		if _, err := ParseLookupURL(bad); !errors.Is(err, ErrLookupAddress) {
			t.Errorf("ParseLookupURL(%q) = %v, want refused", bad, err)
		}
	}
}

func TestTidyTitle(t *testing.T) {
	for in, want := range map[string]string{
		"  Proxmox   Virtual\tEnvironment ": "Proxmox Virtual Environment",
		"Grafana - Login":                   "Grafana",
		"Portainer | Sign in":               "Portainer",
		"Sign in · Gitea":                   "Gitea",
		"Login - Jellyfin":                  "Jellyfin",
		"Router: Log in":                    "Router",
		"Login":                             "",
		"Sign In":                           "",
		"Home Assistant":                    "Home Assistant",
		"Sign in to GitLab":                 "Sign in to GitLab", // no separator: kept
		"Tom &amp; Jerry":                   "Tom & Jerry",
		"Plex - Dashboard":                  "Plex - Dashboard", // only sign-in words are dropped
		"":                                  "",
	} {
		if got := TidyTitle(in); got != want {
			t.Errorf("TidyTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNameFromHostname(t *testing.T) {
	for in, want := range map[string]string{
		"nas.lan":                 "nas",
		"www.google.com":          "google",
		"pihole":                  "pihole",
		"192.168.1.10":            "192.168.1.10",
		"fd00::1":                 "fd00::1",
		"NAS.LAN.":                "NAS",
		"home_assistant.internal": "home_assistant",
		"WWW.Example.lan":         "Example",
	} {
		if got := NameFromHostname(in); got != want {
			t.Errorf("NameFromHostname(%q) = %q, want %q", in, got, want)
		}
	}
}

// Review fix 1: no raw Go error text reaches the dialog.
func TestLookup_ErrorsInWords(t *testing.T) {
	// The server hangs up without an answer.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	r := lookupOf(t, "http://"+l.Addr().String()+"/", LookupDeps{})
	// A hang-up reaches the client as EOF ("…without an answer") or, when the close
	// races the request write, as a reset ("the server cut the connection off before it answered"): both
	// are true words for it, so either is right (it was ~1 in 30 the reset).
	if r.Reached || (r.Error != "the server closed the connection without an answer; check the port in the address" &&
		r.Error != "the server cut the connection off before it answered; check that the service is running") {
		t.Errorf("hang-up: %+v", r)
	}
	// When the close lands while the request is still being written, it is a
	// broken pipe: the same hang-up, said the same way.
	pipe := &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}
	if got := lookupErrorText(pipe); got != "the server cut the connection off before it answered" {
		t.Errorf("broken pipe: lookup says %q", got)
	}
	if got := fetchFailure(pipe); got != scanfacts.FetchClosed {
		t.Errorf("broken pipe: scan says %q", got)
	}
	// net/http's own words for a hang-up before any answer (seen about 1 in
	// 4 under -race): the same.
	idle := &url.Error{Op: "Get", URL: "http://127.0.0.1/", Err: errors.New("http: server closed idle connection")}
	if got := lookupErrorText(idle); got != "the server cut the connection off before it answered" {
		t.Errorf("closed idle connection: lookup says %q", got)
	}
	if got := fetchFailure(idle); got != scanfacts.FetchClosed {
		t.Errorf("closed idle connection: scan says %q", got)
	}
	// https:// to a plain-HTTP server.
	plain := httptest.NewServer(page(200, "<title>x</title>"))
	defer plain.Close()
	r = lookupOf(t, strings.Replace(plain.URL, "http://", "https://", 1), LookupDeps{})
	if r.Reached || !r.Answered || r.Error != strings.TrimPrefix(plain.URL, "http://")+" answered, but not over https; start the address with http://" {
		t.Errorf("https to http: %+v", r)
	}
	// A TLS server that refuses the handshake (it asks for a client certificate HOPS never sends).
	strict := httptest.NewUnstartedServer(page(200, "x"))
	strict.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	strict.StartTLS()
	defer strict.Close()
	r = lookupOf(t, strict.URL, LookupDeps{})
	if r.Reached || r.Error != "the secure (https) connection could not be set up; check whether the address should start with http:// or https://" {
		t.Errorf("tls: %+v", r)
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("x: %w", syscall.ECONNRESET), "the server cut the connection off before it answered"},
		{&url.Error{Op: "Get", URL: "http://x", Err: io.ErrUnexpectedEOF}, "the server closed the connection without an answer"},
		{&url.Error{Op: "Get", URL: "http://x", Err: lookupSaid("more than 3 redirects")}, "more than 3 redirects"},
		{errors.New("net/http: some internal thing: 0xdeadbeef"), "the server did not answer properly"},
		{fmt.Errorf("the page could not be read: %w", errors.New("stream error: stream ID 1; INTERNAL_ERROR")), "the server did not answer properly"},
	} {
		if got := lookupErrorText(c.err); got != c.want {
			t.Errorf("lookupErrorText(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// One classification (tenet 12): every no-answer cause a scan writes is the cause Look up words, with the same
// words, from the one place they are written (NoAnswerWords).
func TestEveryNoAnswerCauseIsLookUpsWordsToo(t *testing.T) {
	cases := []struct {
		err   error
		cause string
		words string
	}{
		{errBadPort, scanfacts.NoAnswerBadPort, "HOPS doesn't open that port: it isn't for web pages"},
		{&url.Error{Op: "Get", URL: "http://x", Err: context.DeadlineExceeded}, scanfacts.NoAnswerTimeout,
			"no answer within " + hopstime.DurationWords(LookupTimeout)},
		{&net.DNSError{Err: "no such host", Name: "nas.invalid", IsNotFound: true}, scanfacts.NoAnswerNameNotFound, plainerr.NetNameNotFound},
		// Task 9.12: the name server didn't answer, or answered with a fault: Look up's own cause.
		{&net.DNSError{Err: "server misbehaving", Name: "nas.invalid", IsTemporary: true}, causeNameNotLookedUp, plainerr.NetNameNotLookedUp},
		{&net.DNSError{Err: "i/o timeout", Name: "nas.invalid", IsTimeout: true}, causeNameNotLookedUp, plainerr.NetNameNotLookedUp},
		{fmt.Errorf("dial: %w", netguard.ErrBlocked), scanfacts.NoAnswerBlocked, "HOPS does not connect to that kind of address"},
		// Task 5.A4c: refused on the way (a redirect's address), Look up's own cause: no scan's client follows a
		// redirect by itself, so no scan writes it.
		{sentOnBlocked{fmt.Errorf("dial: %w", netguard.ErrBlocked)}, causeSentOnBlocked, sentOnReason},
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), scanfacts.NoAnswerRefused, plainerr.NetNothingListening},
		{fmt.Errorf("dial: %w", syscall.EHOSTUNREACH), scanfacts.NoAnswerUnreachable, plainerr.NetCantReach},
		{fmt.Errorf("x: %w", syscall.ECONNRESET), scanfacts.NoAnswerClosed, "the server " + plainerr.NetCutOff},
		{&url.Error{Op: "Get", URL: "http://x", Err: io.ErrUnexpectedEOF}, scanfacts.NoAnswerClosedNoAnswer,
			"the server closed the connection without an answer"},
		{errors.New("http: server gave HTTP response to HTTPS client"), scanfacts.NoAnswerPlainHTTP, "it answers plain http://, not https://"},
		{errors.New("remote error: tls: handshake failure"), scanfacts.NoAnswerTLS, "the secure (https) connection could not be set up"},
		{errors.New("net/http: some internal thing: 0xdeadbeef"), scanfacts.NoAnswerOther, "the server did not answer properly"},
		{fmt.Errorf("dial: %w", errOutsideHome), scanfacts.NoAnswerNameOutside,
			"its name now leads outside your home network, so HOPS didn't open it"},
	}
	covered := map[string]bool{}
	for _, c := range cases {
		covered[c.cause] = true
		if got := noAnswerCause(c.err); got != c.cause {
			t.Errorf("noAnswerCause(%v) = %q, want %q", c.err, got, c.cause)
		}
		if got := lookupErrorText(c.err); got != c.words {
			t.Errorf("lookupErrorText(%v) = %q, want %q", c.err, got, c.words)
		}
		if got, ok := NoAnswerWords(c.cause); !ok || got != c.words {
			t.Errorf("NoAnswerWords(%q) = %q, %v", c.cause, got, ok)
		}
	}
	for _, cause := range scanfacts.NoAnswerCauses {
		if !covered[cause] {
			t.Errorf("no-answer cause %q has no case here", cause)
		}
	}
	if _, ok := NoAnswerWords("gremlins"); ok {
		t.Error("an unknown cause was known")
	}
}

// Task 4.3 (R29): Look up says the cause, then what to check (the scan's rows and a picture's address keep the cause
// alone: each says what to do in its own place). A cause whose words already say it all has none.
func TestLookUpSaysWhatToCheckAfterTheCause(t *testing.T) {
	alone := map[string]bool{scanfacts.NoAnswerNameOutside: true, scanfacts.NoAnswerOther: true}
	for _, cause := range scanfacts.NoAnswerCauses {
		if next := NoAnswerNext(cause); (next == "") != alone[cause] {
			t.Errorf("%s: what to check %q", cause, next)
		}
	}
	refused := fmt.Errorf("dial: %w", syscall.ECONNREFUSED)
	if got := lookupFailWords(refused); got != plainerr.NetNothingListening+"; check that the service is running, and the port in the address" {
		t.Errorf("refused: %q", got)
	}
	if got := lookupFailWords(errors.New("net/http: some internal thing")); got != "the server did not answer properly" {
		t.Errorf("unknown: %q", got)
	}
}

func TestPackagedIconForHost(t *testing.T) {
	shipped := map[string]bool{"google": true, "google-photos": true, "youtube": true, "youtube-music": true, "home": true, "example": true}
	has := func(n string) bool { return shipped[n] }
	cases := map[string]string{
		"www.google.com":    "google",
		"www.google.co.uk":  "google",
		"photos.google.com": "google-photos",
		"mail.google.com":   "google",
		"www.youtube.co.uk": "youtube",
		"music.youtube.com": "youtube-music",
		"YouTube.com.":      "youtube",
		"nas.home.lan":      "", // not an ICANN suffix: never guessed
		"home.arpa":         "",
		"192.0.2.10":        "",
		"intranet":          "",
		"unknown-site.org":  "",
	}
	for host, want := range cases {
		if got := PackagedIconForHost(host, has); got != want {
			t.Errorf("PackagedIconForHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestLookup_PackagedIconOnlyWhenReachedAndNoAppIcon(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<title>Plain page</title>"))
	}))
	defer srv.Close()
	called := false
	// 127.0.0.1 is not a public name: no guess, and nothing crashes.
	r := lookupOf(t, srv.URL, LookupDeps{HasPackagedIcon: func(string) bool { called = true; return true }})
	if r.IconURL != "" || called {
		t.Fatalf("an IP address got a guessed icon: %+v (called %v)", r, called)
	}
}

func TestLookup_PublicNameGetsShippedIcon(t *testing.T) {
	srv := httptest.NewServer(page(200, "<title>Example Domain</title>"))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	has := func(n string) bool { return n == "example" }
	r := lookupOf(t, "http://www.example.com:"+port+"/", LookupDeps{Lookup: resolveTo("127.0.0.1"), HasPackagedIcon: has})
	if !r.Reached || r.Name != "Example Domain" || r.IconURL != "/api/icons/dashboard/example.svg" {
		t.Fatalf("got %+v, want the title and the shipped icon", r)
	}
	if r.IconRef != "app:example" {
		t.Errorf("iconRef %q, want app:example", r.IconRef)
	}
}

// iconSite is a page that names /icon.png, with /icon.png and /favicon.ico
// served by the given handlers (nil: 404).
func iconSite(icon, favicon http.HandlerFunc) *httptest.Server {
	mux := http.NewServeMux()
	notFound := func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	if icon == nil {
		icon = notFound
	}
	if favicon == nil {
		favicon = notFound
	}
	mux.HandleFunc("/icon.png", icon)
	mux.HandleFunc("/favicon.ico", favicon)
	mux.HandleFunc("/", page(200, `<html><head><title>Something</title><link rel="icon" href="/icon.png"></head></html>`))
	return httptest.NewServer(mux)
}

func servePNGIcon(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(fakeIcon)
}

// The lookup says when it couldn't get or read the page's own icon, and
// says nothing when the site has no icon or its icon was read.
func TestLookup_IconProblem(t *testing.T) {
	failing := func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }
	notAnImage := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>not an icon</html>"))
	}
	for _, c := range []struct {
		name          string
		icon, favicon http.HandlerFunc
		want          string
		wantPicture   bool
	}{
		{"failed", failing, failing, IconUnfetched, false},
		{"unreadable", notAnImage, nil, IconUnreadable, false},
		{"no icon", nil, nil, "", false},
		{"fine", servePNGIcon, nil, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := iconSite(c.icon, c.favicon)
			defer srv.Close()
			r := lookupOf(t, srv.URL, LookupDeps{})
			if !r.Reached {
				t.Fatalf("not reached: %+v", r)
			}
			if r.IconProblem != c.want {
				t.Errorf("iconProblem %q, want %q", r.IconProblem, c.want)
			}
			if got := r.IconSource == IconFromPage && strings.HasPrefix(r.IconURL, "data:image/png"); got != c.wantPicture {
				t.Errorf("picture %v (%q %.30q), want %v", got, r.IconSource, r.IconURL, c.wantPicture)
			}
		})
	}
	// On the wire: absent when there is no problem.
	b, _ := json.Marshal(LookupResult{Reached: true})
	if strings.Contains(string(b), "iconProblem") {
		t.Errorf("iconProblem sent when empty: %s", b)
	}
}

// The lookup answers the icon as the pointer a tile holds (review of R3.2b piece 3, #3: no converter in the browser):
// a set icon's name, a shipped Dashboard Icon's "app:<file>", and nothing for the page's own picture.
func TestLookupIconRef(t *testing.T) {
	for _, c := range []struct{ icon, iconURL, want string }{
		{"mdi:server", "", "mdi:server"},
		{"", DashboardIconPrefix + "plex.svg", "app:plex"},
		{"", DashboardIconPrefix + "home-assistant.svg", "app:home-assistant"},
		{"", "data:image/png;base64,AAAA", ""},
		{"", DashboardIconPrefix + "a/b.svg", ""},
		{"", DashboardIconPrefix + "x.png", ""},
		{"", "", ""},
	} {
		if got := iconRef(c.icon, c.iconURL); got != c.want {
			t.Errorf("iconRef(%q, %q) = %q, want %q", c.icon, c.iconURL, got, c.want)
		}
	}
	// The answer itself carries it, whatever route set the icon (a detector names it by its pointer).
	r := LookupResult{}
	r.setApp("Plex", "app:plex")
	if got := iconRef(r.Icon, r.IconURL); got != "app:plex" {
		t.Errorf("a recognised app: iconRef %q, want app:plex", got)
	}
}
