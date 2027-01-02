package discovery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	htmlpkg "html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Address lookup (batch T): the tile dialog's "fill in Name and Icon from the
// Address". One admin-typed http(s) address is fetched once, server-side, and
// identified with discovery's own rules: the specific detectors' content
// signatures (body / title / header, exact and pattern; never a certificate
// name alone). Failing that, the page's tidied <title>, then the host name.
// The page's own icon is fetched for the tile picture; it never identifies an
// app (apps are not recognised by their icon).
//
// SSRF stance: HOPS is a LAN dashboard that already probes LAN addresses for
// status checks and discovery. The lookup uses the same shared policy
// (internal/netguard): every connection is dialled through the pinning
// Dialer (link-local, metadata, multicast, reserved refused in any spelling;
// RFC 1918 and loopback allowed), never via an environment proxy, each
// redirect hop re-checked, http(s) only. No new policy.

const (
	// LookupTimeout bounds the whole lookup (page, redirects and favicon).
	LookupTimeout = 5 * time.Second
	// LookupMaxBody is the most of the page read.
	LookupMaxBody = 512 * 1024
	// LookupMaxRedirects is the most redirects followed.
	LookupMaxRedirects = 3
)

// Name sources, best first.
const (
	NameFromApp   = "app"
	NameFromTitle = "title"
	NameFromHost  = "host"
)

// LookupResult is what the dialog is told. Reached false means the address
// could not be fetched at all (Error says why) and nothing is suggested;
// Reached true with NameSource "host" or "address" means the page was fetched
// but no app was recognised and it had no title (TileName's order).
type LookupResult struct {
	Host       string `json:"host"`
	Reached    bool   `json:"reached"`
	Name       string `json:"name,omitempty"`
	NameSource string `json:"nameSource,omitempty"`
	// NameDetail is the full DNS name a host name (NameFromHost) was made
	// from ("nas.home.lan" for "nas (port 80)"), so the dialog can show it.
	NameDetail string `json:"nameDetail,omitempty"`
	// App is the recognised app's name (NameSource "app").
	App string `json:"app,omitempty"`
	// Icon is an Iconify name, IconURL a packaged dashboard icon; at most one
	// is set.
	Icon    string `json:"icon,omitempty"`
	IconURL string `json:"iconUrl,omitempty"`
	// IconSource says where the icon came from: IconFromApp (a recognised
	// app's), IconFromSite (a shipped icon named after a
	// public site) or IconFromPage (the page's own favicon, as a data:
	// address: a candidate, saved to the icon library only when a tile is
	// made with it).
	IconSource string `json:"iconSource,omitempty"`
	// IconRef is the icon as the pointer a tile holds (the dashboard model's Look.Icon): a set icon's name
	// ("mdi:server"), a shipped Dashboard Icon by its key ("app:plex"), or absent when the only icon is the
	// page's own (a tile can hold that only as one of your icons, which the lookup doesn't make). The tile
	// dialogs hold it as sent.
	IconRef string `json:"iconRef,omitempty"`
	// IconProblem says why there is no picture of the page's own icon when
	// that was not "the site has none": IconUnfetched (an icon request got no
	// answer, or an error answer) or IconUnreadable (the icon the page names
	// answered but can't be used). Absent when the icon was read, the site has
	// no icon, or another icon (a recognised app's, a shipped one) is used.
	IconProblem string `json:"iconProblem,omitempty"`
	Error       string `json:"error,omitempty"`
	// Address is the address's host with its port as typed ("127.0.0.1:5000"), so "Couldn't reach X" names the
	// port the advice is about (Task 5.A8b, W1).
	Address string `json:"address,omitempty"`
	// Answered (with Reached false): the address answered, but HOPS couldn't read a page from it, and Error is a
	// sentence of its own saying so: it sends visitors on to a place that doesn't answer, or it answers plain
	// http:// where https:// was asked (Task 5.A8b, W1 and W3). Never said as "Couldn't reach".
	Answered bool `json:"answered,omitempty"`
	// Warnings: a part of the identification that could not run (a detector
	// that failed to load, a reverse-DNS question unanswered), so a "not
	// recognised" is never silently a "could not check".
	Warnings []string `json:"warnings,omitempty"`
}

// LookupDeps is what a lookup identifies with.
type LookupDeps struct {
	Detectors []Detector
	// Lookup resolves host names (tests); nil uses the system resolver.
	Lookup netguard.LookupFunc
	// Timeout overrides LookupTimeout (tests); zero keeps it.
	Timeout time.Duration
	// HasPackagedIcon says whether a Dashboard Icon of that bare name ships
	// with HOPS; nil skips the host-name icon guess.
	HasPackagedIcon func(name string) bool
	// ReverseLookup gives an IP address's reverse-DNS names (step 3 of the
	// name order); nil skips it.
	ReverseLookup func(ctx context.Context, ip string) ([]string, error)
	// PageIcon is the icon the page itself declares (Add to HOPS's bookmark
	// sends it): fetched, the same way as the page, for the page's own icon.
	// Nil: the best icon the page declares (DeclaredPageIcon), else
	// /favicon.ico.
	PageIcon *url.URL
}

// Where a looked-up or settled icon came from (LookupResult.IconSource).
const (
	IconFromApp  = "app"
	IconFromSite = "site"
	IconFromPage = "page"
)

// Why the page's own icon couldn't be had (LookupResult.IconProblem).
const (
	IconUnfetched  = "unfetched"
	IconUnreadable = "unreadable"
)

// ErrLookupAddress is an address the lookup will not try (a 400).
var ErrLookupAddress = errors.New("lookup address")

// ParseLookupURL accepts an absolute http(s) address with a host. Any
// user:password part is dropped: no credentials are ever sent. A key after the
// "?" stays: a picture's address (FetchImage, StreamPicture) may need the one
// it was given with. LookupURL leaves it out (withoutKeys).
func ParseLookupURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 2048 {
		return nil, fmt.Errorf("%w: give an http:// or https:// address", ErrLookupAddress)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: only http:// and https:// addresses with a host can be looked up", ErrLookupAddress)
	}
	u.User = nil
	u.Fragment = ""
	return u, nil
}

// LookupURL fetches u and suggests a name and icon. It never returns an
// error: a failure is in the result (Reached false, Error). A password or key
// in u, or in the icon address it was given (deps.PageIcon), is never sent
// (R17; withoutKeys); where the site itself sends HOPS on to, and the icon its
// page declares, are the site's own addresses and are asked for as it wrote them.
func LookupURL(ctx context.Context, u *url.URL, deps LookupDeps) LookupResult {
	if deps.PageIcon != nil {
		deps.PageIcon = withoutKeys(deps.PageIcon)
	}
	res := lookupURL(ctx, withoutKeys(u), deps)
	res.IconRef = iconRef(res.Icon, res.IconURL)
	return res
}

// withoutKeys is the address the lookup asks for: u without a password or key typed into it
// (configdoc.StripURLSecrets, THE rule, which imports and status checks use too), nor its user name or "#…" part, as
// ParseLookupURL. u itself is unchanged.
func withoutKeys(u *url.URL) *url.URL {
	ask := *u
	ask.User, ask.Fragment, ask.RawFragment = nil, "", ""
	if clean, removed := configdoc.StripURLSecrets(ask.String()); removed {
		_, ask.RawQuery, _ = strings.Cut(clean, "?") // only parameters can have been removed: no user or "#…" is left
	}
	return &ask
}

// iconRef is the pointer a tile holds for a lookup's icon: a set icon's name, a shipped Dashboard Icon's
// "app:<file>", or "" (none, or a picture that is no built-in: the page's own).
func iconRef(icon, iconURL string) string {
	if icon != "" {
		return icon
	}
	if slug, ok := strings.CutPrefix(iconURL, DashboardIconPrefix); ok {
		if name, ok := strings.CutSuffix(slug, ".svg"); ok && name != "" && !strings.ContainsAny(name, "/?#") {
			return "app:" + name
		}
	}
	return ""
}

func lookupURL(ctx context.Context, u *url.URL, deps LookupDeps) LookupResult {
	res, favicon := lookupIdentify(ctx, u, deps)
	if !res.Reached || res.Icon != "" || res.IconURL != "" {
		return res
	}
	// The icon order of a new tile from an address (the tile dialog, Add to HOPS):
	//  1. a recognised app's icon (set above, by a detector);
	//  2. a shipped icon named after a public site (google.com, youtube.co.uk);
	if deps.HasPackagedIcon != nil {
		if name := PackagedIconForHost(u.Hostname(), deps.HasPackagedIcon); name != "" {
			res.IconURL, res.IconSource = DashboardIconPrefix+name+".svg", IconFromSite
			res.IconProblem = "" // a shipped icon is used: the page's own isn't needed
			return res
		}
	}
	//  3. the page's own icon, as a candidate (saved to the library only when a
	//     tile is made with it);
	if favicon != "" {
		res.IconURL, res.IconSource = favicon, IconFromPage
	}
	//  4. else none: the default icon.
	return res
}

// PackagedIconForHost guesses a shipped Dashboard Icon from a public internet
// host name: for photos.google.com it tries google-photos, photos-google and
// googlephotos, then google. Only ICANN suffixes count (.com, .co.uk), so a
// LAN name (nas.home.lan) or an IP address never gets a guessed icon.
func PackagedIconForHost(host string, has func(string) bool) string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if h == "" || net.ParseIP(h) != nil {
		return ""
	}
	if _, icann := publicsuffix.PublicSuffix(h); !icann {
		return ""
	}
	site, err := publicsuffix.EffectiveTLDPlusOne(h)
	if err != nil {
		return ""
	}
	brand, _, _ := strings.Cut(site, ".")
	var candidates []string
	if sub := strings.TrimSuffix(strings.TrimSuffix(h, site), "."); sub != "" {
		labels := strings.Split(sub, ".")
		if s := labels[len(labels)-1]; s != "www" && s != "m" {
			candidates = append(candidates, brand+"-"+s, s+"-"+brand, brand+s)
		}
	}
	candidates = append(candidates, brand)
	for _, c := range candidates {
		if c != "" && has(c) {
			return c
		}
	}
	return ""
}

// lookupIdentify is the fetch and the name/app identification. It also
// returns the page's own icon as a data: address ("" when it has none).
func lookupIdentify(ctx context.Context, u *url.URL, deps LookupDeps) (LookupResult, string) {
	res := LookupResult{Host: u.Hostname(), Address: u.Host}
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = LookupTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := lookupClient(deps.Lookup)
	snap, final, err := lookupFetch(ctx, client, u.String(), LookupMaxBody)
	if err != nil {
		res.Error = lookupFailWords(err)
		var sent sentOnNoAnswer
		switch {
		case errors.As(err, &sent):
			res.Answered = true
			res.Error = sentOnWords(u.Host, sent)
		case errors.Is(err, ErrCertNotValid):
			res.Answered = true
			res.Error = u.Host + " answered, but its security certificate isn't valid, so HOPS didn't use its name or icon; " +
				NoAnswerNext(causeCertNotValid)
		case errors.Is(err, ErrCertNotChecked):
			res.Answered = true
			res.Error = u.Host + " answered, but " + lookupFailWords(err)
		case answersPlainHTTP(ctx, err, u, deps.Lookup):
			res.Answered = true
			res.Error = u.Host + " answered, but not over https; " + NoAnswerNext(scanfacts.NoAnswerPlainHTTP)
		}
		slog.Info("address lookup: not reached", "component", "discovery", "host", res.Host, "error", err)
		return res, ""
	}
	res.Reached = true
	icon, _ := identifyPage(ctx, &res, u, snap, final, client, lookupClientNoRedirect(deps.Lookup), deps)
	return res, icon.DataURL()
}

// identifyPage names a fetched page (snap, fetched from u and answered at
// final) into res: a detector's content signature first, else the page's own
// icon and TileName's order. client follows redirects and noRedirect never
// does; both are used for the page's icon requests. It returns the page's own
// icon (its address and picture; none when the page has none, or a detector
// recognised the page) and the detector that recognised the
// page (nil when none). Shared by the lookup and the file check, which passes
// clients that open only the site's own zone (home or internet).
func identifyPage(ctx context.Context, res *LookupResult, u *url.URL, snap *HTTPSnapshot, final *url.URL, client, noRedirect *http.Client, deps LookupDeps) (FoundIcon, *httpFingerprintDetector) {
	// The address's reverse-DNS names, asked at most once: for the name
	// order's step 3, and for an icon the page links on its own host name.
	rev := &onceNames{lookup: func() ([]string, string) { return reverseNames(ctx, deps.ReverseLookup, u.Hostname()) }}

	// 1. A known app: content signatures first (what a scan matches on).
	for _, d := range deps.Detectors {
		hp, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		if content, _ := hp.matchKinds(snap); content {
			res.setApp(hp.name, hp.icon)
			return FoundIcon{}, &hp
		}
	}
	// The icon shown and saved is the page's own by the one favicon rule
	// (pagePicture): the icon Add to HOPS's bookmark sent, else the best
	// one the page declares, else /favicon.ico.
	declared := deps.PageIcon
	if declared == nil {
		declared = DeclaredPageIcon(snap, final, rev.hostNames)
	}
	icon := lookupPageIcon(ctx, client, noRedirect, final, declared)
	if len(icon.found.Body) == 0 {
		// "Couldn't get it" is said, never shown as "the site has no icon".
		switch {
		case icon.failed:
			res.IconProblem = IconUnfetched
		case icon.unusable:
			res.IconProblem = IconUnreadable
		}
	}
	// 2. The page's own title, 3. a host name, 4. the address (TileName).
	res.Name, res.NameSource, res.NameDetail = TileName(NameInputs{Page: snap, Host: u.Hostname(), Port: URLPort(u), ReverseNames: func() []string {
		names, warn := rev.get()
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		return names
	}})
	return icon.found, nil
}

// reverseNames is the address's reverse-DNS names. "Asked, there is none"
// gives no names; "couldn't ask" (a timeout, no answer, no resolver) gives
// no names AND a warning, so the dialog never claims there is no host name
// when it couldn't find out.
func reverseNames(ctx context.Context, lookup func(context.Context, string) ([]string, error), host string) ([]string, string) {
	ip := strings.Trim(host, "[]")
	if lookup == nil || net.ParseIP(ip) == nil {
		return nil, ""
	}
	names, err := lookup(ctx, ip)
	if err == nil {
		return names, ""
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return nil, ""
	}
	slog.Info("address lookup: reverse DNS failed", "component", "discovery", "host", host, "error", err)
	why := "DNS didn't answer"
	if errors.As(err, &dnsErr) && dnsErr.IsTimeout || errors.Is(err, context.DeadlineExceeded) {
		why = "DNS didn't answer in time"
	}
	return nil, ReverseDNSWarning + " (" + why + ")"
}

// onceNames asks lookup once and keeps the answer.
type onceNames struct {
	lookup func() ([]string, string)
	done   bool
	names  []string
	warn   string
}

func (o *onceNames) get() ([]string, string) {
	if !o.done {
		o.names, o.warn = o.lookup()
		o.done = true
	}
	return o.names, o.warn
}

// hostNames is the names alone (a failure is said by the name order, not here).
func (o *onceNames) hostNames() []string { n, _ := o.get(); return n }

// ReverseDNSWarning starts the warning for a reverse-DNS lookup that could not
// be done (the dialog then doesn't say "no host name").
const ReverseDNSWarning = "The address's host name couldn't be looked up"

func (r *LookupResult) setApp(name, icon string) {
	r.Name, r.NameSource, r.App = name, NameFromApp, name
	r.Icon, r.IconURL = RouteTileIcon(icon)
	if r.Icon != "" || r.IconURL != "" {
		r.IconSource = IconFromApp
	}
}

// lookupClient: the SSRF-safe dialer, no environment proxy, no cookie jar (no
// credentials), at most LookupMaxRedirects http(s) redirects, each hop's host
// re-checked (a literal here; a name at dial time). The security certificate of
// an address on the internet is checked, at each hop; a home address's isn't
// (Ruling R17; zoneTLSDial).
func lookupClient(lookup netguard.LookupFunc) *http.Client {
	return lookupClientDial(netguardDial(lookup))
}

// dialFunc dials one connection (a Transport's DialContext).
type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// netguardDial is the shared SSRF-safe dial (netguard.Dialer) with lookup (nil: this computer's own). It marks the name it
// is asking about, so a fetch whose time runs out before the answer can say so (namePendingKey).
func netguardDial(lookup netguard.LookupFunc) dialFunc {
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	return (&netguard.Dialer{Lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
		pending, marked := ctx.Value(namePendingKey{}).(*atomic.Value)
		if marked {
			pending.Store(host)
		}
		ips, err := lookup(ctx, host)
		if marked && err == nil {
			pending.Store("")
		}
		return atHome(ips), err
	}}).DialContext
}

// atHome is the addresses of one name that HOPS opens: only the home ones when it has any (zoneOfName's rule, as Sites
// from a file opens it: a NAS with a home and an internet address stays home), else all. The ones HOPS never connects to
// are left out first, as the dial leaves them out; a name with no others keeps them, so the dial refuses it.
func atHome(ips []netip.Addr) []netip.Addr {
	open := slices.DeleteFunc(slices.Clone(ips), netguard.Blocked)
	if len(open) == 0 {
		return ips
	}
	if ips = open; len(ips) < 2 {
		return ips
	}
	fr := newFileResolver()
	if slices.ContainsFunc(ips, func(a netip.Addr) bool { return fr.zoneOfIP(a) == FileZoneInternet }) {
		// Unreadable: only the private ones are known to be home; the certificate rule says so itself (zoneOfConn).
		fr.own, _ = ownNetworks()
	}
	var home []netip.Addr
	for _, a := range ips {
		if fr.zoneOfIP(a) == FileZoneHome {
			home = append(home, a)
		}
	}
	if len(home) == 0 {
		return ips
	}
	return home
}

// namePendingKey holds, in a request's context, the name HOPS is asking the address of, "" once it has it (*atomic.Value
// of a string; netguardDial, doFollowing).
type namePendingKey struct{}

// lookupClientDial is lookupClient over dial (which must itself apply the
// netguard policy, as netguardDial does).
func lookupClientDial(dial dialFunc) *http.Client {
	c := lookupClientNoRedirectDial(dial)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// Go puts the whole address asked before here, a key typed after its ? included: never told to the next site.
		req.Header.Del("Referer")
		if sent, ok := req.Context().Value(redirectedKey{}).(*atomic.Bool); ok {
			sent.Store(true) // any refusal from here on is on the way (doFollowing)
		}
		if to, ok := req.Context().Value(sentToKey{}).(*atomic.Value); ok {
			to.Store(req.URL)
		}
		if len(via) > LookupMaxRedirects {
			return lookupSaid(plainerr.SentOnTooOften)
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return lookupSaid(plainerr.SentOnNotWeb)
		}
		req.URL.User = nil
		req.Header.Del("Authorization")
		return netguard.CheckHost(req.URL.Hostname())
	}
	return c
}

// ErrSentOnBlocked: a fetch was refused on the way: the address asked for answered with a redirect to a kind of
// address HOPS never connects to (netguard), refused at that hop (Task 5.A4c). The address asked for was fine, so it
// is said as having sent HOPS on (causeSentOnBlocked), never as itself being that kind. Such an error is
// netguard.ErrBlocked too.
var ErrSentOnBlocked = errors.New("sent on to an address HOPS never connects to")

// sentOnBlocked is a refusal (netguard.ErrBlocked) at a redirect's hop: errors.Is it ErrSentOnBlocked.
type sentOnBlocked struct{ err error }

func (e sentOnBlocked) Error() string        { return e.err.Error() }
func (e sentOnBlocked) Unwrap() error        { return e.err }
func (e sentOnBlocked) Is(target error) bool { return target == ErrSentOnBlocked }

// redirectedKey marks a request's context with the flag lookupClientDial's CheckRedirect sets once the fetch has
// followed a redirect (doFollowing).
type redirectedKey struct{}

// sentToKey holds, in a request's context, the address the last redirect sent the fetch to (*atomic.Value of a
// *url.URL; doFollowing).
type sentToKey struct{}

// sentOnNoAnswer is a fetch that followed a redirect and then got no answer where it was sent (to: that place),
// Task 5.A8b, W1: the address asked for did answer, so it is said as sending visitors on, never as "Couldn't reach"
// it. errors.Is/As see the cause through it (noAnswerCause).
type sentOnNoAnswer struct {
	err error
	to  *url.URL
}

func (e sentOnNoAnswer) Error() string { return e.err.Error() }
func (e sentOnNoAnswer) Unwrap() error { return e.err }

// sentOnCauses are the no-answer causes that, after a redirect, are the place it sent the fetch to not opening, each as
// the shared words' cause (sentOnWords).
var sentOnCauses = map[string]plainerr.SentOnCause{
	scanfacts.NoAnswerTimeout:        plainerr.SentOnTimeout,
	scanfacts.NoAnswerNameNotFound:   plainerr.SentOnNameNotFound,
	causeNameNotLookedUp:             plainerr.SentOnNameNotLookedUp,
	scanfacts.NoAnswerRefused:        plainerr.SentOnRefused,
	scanfacts.NoAnswerUnreachable:    plainerr.SentOnUnreachable,
	scanfacts.NoAnswerClosed:         plainerr.SentOnCutOff,
	scanfacts.NoAnswerClosedNoAnswer: plainerr.SentOnClosedNoAnswer,
	scanfacts.NoAnswerPlainHTTP:      plainerr.SentOnPlainHTTP,
	scanfacts.NoAnswerTLS:            plainerr.SentOnNotSecure,
	causeCertNotValid:                plainerr.SentOnCertNotValid,
}

// sentOnCause: cause is one of sentOnCauses.
func sentOnCause(cause string) bool {
	_, ok := sentOnCauses[cause]
	return ok
}

// sentOnWords is Look up's sentence for an address that sends visitors to a place that couldn't be opened: the tile's
// status words for the same site (plainerr.SentOnWords), with the address itself in front.
func sentOnWords(address string, e sentOnNoAnswer) string {
	to := (&url.URL{Scheme: e.to.Scheme, Host: e.to.Host}).String()
	kind := noAnswerCause(e.err)
	waited, _ := NoAnswerWords(kind)
	return address + " " + plainerr.SentOnWords(to, sentOnCauses[kind], waited)
}

// plainHTTPWait bounds Look up's second try over http:// (answersPlainHTTP).
const plainHTTPWait = 3 * time.Second

// answersPlainHTTP: an https:// address whose secure connection failed (or that hung up) answers over plain
// http:// at the same host and port, asked once for its first page ("/"), never following a redirect (Task 5.A8b, W3). Many services
// answer a secure hello with something that isn't one, or hang up, rather than with an http answer Go can name
// (scanfacts.NoAnswerPlainHTTP), so asking is the one way to tell "answered, but not over https" from "couldn't
// set up a secure connection". false when the address was http:// already, the failure was another kind, or the
// http:// answer is a secure server's "that was http" (400).
func answersPlainHTTP(ctx context.Context, err error, u *url.URL, lookup netguard.LookupFunc) bool {
	if u.Scheme != "https" {
		return false
	}
	switch noAnswerCause(err) {
	case scanfacts.NoAnswerPlainHTTP:
		return true
	case scanfacts.NoAnswerTLS, scanfacts.NoAnswerClosed, scanfacts.NoAnswerClosedNoAnswer:
	default:
		return false
	}
	if u.Port() == "" {
		return false // https's own port 443: http:// would ask port 80, another service
	}
	// It goes out in the clear, so nothing of the address goes with it but its host and port: a key typed into its
	// path or after its ? was meant for a secure connection.
	plain := url.URL{Scheme: "http", Host: u.Host, Path: "/"}
	ctx, cancel := context.WithTimeout(ctx, plainHTTPWait)
	defer cancel()
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, plain.String(), nil)
	if rerr != nil {
		return false
	}
	req.Header.Set("User-Agent", "HOPS-Lookup/1.0")
	resp, rerr := lookupClientNoRedirect(lookup).Do(req)
	if rerr != nil {
		slog.Info("address lookup: no answer over http:// either", "component", "discovery", "host", u.Hostname(), "error", rerr)
		return false
	}
	_ = resp.Body.Close()
	// A secure server asked over http:// answers 400 ("Client sent an HTTP request to an HTTPS server", nginx's
	// "The plain HTTP request was sent to HTTPS port"): that is a secure service that refused the handshake.
	return resp.StatusCode != http.StatusBadRequest
}

// doFollowing is client.Do(req) that tells a refusal at a redirect's hop (an IP literal refused by CheckRedirect, or
// a name refused at the dial; sentOnBlocked) from a refusal of req's own address, which keeps its error as it is, and a
// name that couldn't be looked up in time from a site that didn't answer in time.
func doFollowing(client *http.Client, req *http.Request) (*http.Response, error) {
	var sent atomic.Bool
	var to, pending atomic.Value
	ctx := context.WithValue(context.WithValue(req.Context(), redirectedKey{}, &sent), sentToKey{}, &to)
	resp, err := client.Do(req.WithContext(context.WithValue(ctx, namePendingKey{}, &pending)))
	if name, _ := pending.Load().(string); name != "" && errors.Is(err, context.DeadlineExceeded) {
		// The time ran out while the name's address was still being asked for: the site itself was never asked.
		err = &net.DNSError{UnwrapErr: err, Err: err.Error(), Name: name, IsTimeout: true}
	}
	if err != nil && sent.Load() && errors.Is(err, netguard.ErrBlocked) {
		return resp, sentOnBlocked{err}
	}
	if target, ok := to.Load().(*url.URL); err != nil && sent.Load() && ok && sentOnCause(noAnswerCause(err)) {
		return resp, sentOnNoAnswer{err: err, to: target}
	}
	return resp, err
}

// lookupClientNoRedirect is lookupClient that never follows a redirect: the
// redirect answer itself is returned (the caller decides, as for /favicon.ico).
func lookupClientNoRedirect(lookup netguard.LookupFunc) *http.Client {
	return lookupClientNoRedirectDial(netguardDial(lookup))
}

func lookupClientNoRedirectDial(dial dialFunc) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       dial,
			DialTLSContext:    zoneTLSDial(dial),
			DisableKeepAlives: true,
		},
	}
}

// ErrCertNotValid: an address on the internet (the one asked for, or one it sent HOPS on to) answered with a security
// certificate that isn't valid, so nothing was asked of it (Ruling R17; owner, 2026-12-30).
var ErrCertNotValid = errors.New("the site's security certificate isn't valid")

// ErrCertNotChecked: HOPS couldn't check such a certificate, so nothing was asked of the site: this computer has no
// certificate authorities it trusts, or its own network addresses can't be read (ErrOwnNetworks too), so HOPS can't tell
// your home network from the internet.
var ErrCertNotChecked = errors.New("the site's security certificate couldn't be checked")

// zoneTLSDial is the lookup's secure dial over dial: the certificate rule (fileTLS) is the one of the zone the address
// really connected to is in, so each hop of a redirect has its own.
func zoneTLSDial(dial dialFunc) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		zone, err := zoneOfConn(conn)
		if err != nil {
			_ = conn.Close() // nothing was sent; the reason returned says why
			return nil, fmt.Errorf("%w: %w", ErrCertNotChecked, err)
		}
		cfg := fileTLS(zone)
		cfg.ServerName = host
		secure := tls.Client(conn, cfg)
		err = secure.HandshakeContext(ctx)
		if err == nil {
			return secure, nil
		}
		_ = conn.Close() // nothing was asked; the reason returned says why
		switch {
		case certNotValid(err) && noAuthorities():
			return nil, fmt.Errorf("%w: no certificate authorities on this computer: %v", ErrCertNotChecked, err)
		case certNotValid(err):
			return nil, fmt.Errorf("%w: %w", ErrCertNotValid, err)
		}
		return nil, err
	}
}

// zoneOfConn is the zone (zoneOfIP) of the address conn is connected to. This computer's own networks are read only
// when the address needs them, as CheckHomeTargets does.
func zoneOfConn(conn net.Conn) (FileZone, error) {
	to, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return FileZoneNever, err
	}
	fr := newFileResolver()
	if zone := fr.zoneOfIP(to.Addr()); zone != FileZoneInternet {
		return zone, nil
	}
	if fr.own, err = ownNetworks(); err != nil {
		return FileZoneNever, err
	}
	return fr.zoneOfIP(to.Addr()), nil
}

// noAuthorities: this computer has no certificate authorities to check a certificate against (a small Linux without its
// ca-certificates package), so every certificate would look like one that isn't valid.
func noAuthorities() bool {
	roots := internetRoots
	if roots == nil {
		var err error
		if roots, err = x509.SystemCertPool(); err != nil {
			return true
		}
	}
	return roots.Equal(x509.NewCertPool())
}

// lookupClientNoRedirectTLS is lookupClientNoRedirectDial with one certificate rule for all it opens (a file check's
// clients, which open only one zone: fileTLS).
func lookupClientNoRedirectTLS(dial dialFunc, cfg *tls.Config) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       dial,
			TLSClientConfig:   cfg,
			DisableKeepAlives: true,
		},
	}
}

// verifiedTLS is the certificate rule of an internet site (owner ruling N1, 2026-12-12): its certificate must be
// valid for its name, by this computer's certificate authorities (internetRoots in tests).
func verifiedTLS() *tls.Config {
	return &tls.Config{RootCAs: internetRoots, MinVersion: tls.VersionTLS12}
}

// certNotValid: err is a site's security certificate that isn't valid (not trusted, expired, or for another
// name), as a verified fetch says it.
func certNotValid(err error) bool {
	var certErr *tls.CertificateVerificationError
	return errors.As(err, &certErr)
}

// internetRoots: the certificate authorities an internet site's certificate is checked against (owner ruling N1,
// 2026-12-12); nil is this computer's own. Only tests set it, to an authority made on this computer.
var internetRoots *x509.CertPool

// lookupFetch GETs raw and returns the final response's snapshot (body capped
// at max) and its URL.
func lookupFetch(ctx context.Context, client *http.Client, raw string, max int64) (*HTTPSnapshot, *url.URL, error) {
	return lookupFetchAccept(ctx, client, raw, max, acceptPage)
}

// What a fetch asks for: a page (the lookup) or a picture (FetchImage).
const (
	acceptPage    = "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5"
	acceptPicture = "image/*,*/*;q=0.5"
)

// lookupFetchAccept is lookupFetch with the Accept header given.
func lookupFetchAccept(ctx context.Context, client *http.Client, raw string, max int64, accept string) (*HTTPSnapshot, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "HOPS-Lookup/1.0")
	req.Header.Set("Accept", accept)
	resp, err := doFollowing(client, req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, max))
	var bodyErr error
	if err != nil {
		// A page that stopped partway keeps what arrived, with the failure
		// (BodyErr), so it is judged on that and never called empty. A
		// picture must arrive whole.
		if accept != acceptPage || len(body) == 0 {
			return nil, nil, fmt.Errorf("the page could not be read: %w", err) // worded by lookupErrorText
		}
		bodyErr = err
	}
	snap := &HTTPSnapshot{Status: resp.StatusCode, Headers: make(map[string]string, len(resp.Header)), Body: body, BodyErr: bodyErr}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		snap.TLSCertCN, snap.TLSCertSANs = cert.Subject.CommonName, cert.DNSNames
	}
	for k, v := range resp.Header {
		if len(v) > 0 {
			snap.Headers[strings.ToLower(k)] = v[0]
		}
	}
	return snap, resp.Request.URL, nil
}

// lookupIcon is a looked-up page's site icon: the picture shown (pagePicture) and what went wrong reading it.
type lookupIcon struct {
	found FoundIcon
	// failed: an icon request failed (iconFetchFailed); unusable: the icon the
	// page declares answered but can't be used (not an image, or too big to
	// keep whole).
	failed, unusable bool
}

// lookupPageIcon reads the site icon of the page fetched from final by the one
// favicon rule: declared (when not nil) through client, else /favicon.ico
// through noRedirect.
// /favicon.ico is read as a scan reads it (Probe.iconHTTP): a redirect is
// followed once, and only to the same host and port, so the lookup and a scan
// hash the same bytes (a redirect elsewhere is a failed icon request).
func lookupPageIcon(ctx context.Context, client, noRedirect *http.Client, final, declared *url.URL) lookupIcon {
	var out lookupIcon
	fav, favErr := lookupGetFavicon(ctx, noRedirect, final)
	out.failed = iconFetchFailed(fav, favErr)
	out.found = pagePicture(declared, func(at *url.URL) *HTTPSnapshot {
		snap, err := lookupGetIcon(ctx, client, at)
		out.failed = out.failed || iconFetchFailed(snap, err)
		if snap != nil && snap.Status >= 200 && snap.Status < 300 {
			if _, _, whole, ok := iconImage(snap); !ok || !whole {
				out.unusable = true
			}
		}
		return snap
	}, faviconURLFor(final), fav)
	return out
}

// lookupGetFavicon fetches /favicon.ico on final's origin without following
// redirects, then follows one redirect to the same host and port
// (localRedirectPath, as Probe.iconHTTP). A redirect to anywhere else is
// returned as it is.
func lookupGetFavicon(ctx context.Context, client *http.Client, final *url.URL) (*HTTPSnapshot, error) {
	at := faviconURLFor(final)
	snap, err := lookupGetIcon(ctx, client, at)
	if err != nil || snap == nil || snap.Status < 300 || snap.Status >= 400 {
		return snap, err
	}
	port, perr := strconv.Atoi(originPort(final))
	if perr != nil {
		return snap, nil
	}
	lp := localRedirectPath(snap.Headers["location"], final.Hostname(), port)
	if lp == "" || lp == at.Path {
		return snap, nil
	}
	next, err := url.Parse(final.Scheme + "://" + final.Host + lp)
	if err != nil {
		return snap, nil
	}
	return lookupGetIcon(ctx, client, next)
}

// lookupGetIcon fetches an icon address the lookup's way (SSRF-guarded,
// bounded redirects, inside the lookup's time), reading at most one byte
// more than faviconReadCap so an oversized icon is seen as cut off. The error
// is kept: "couldn't fetch the icon" (iconFetchFailed) is not "no icon".
func lookupGetIcon(ctx context.Context, client *http.Client, at *url.URL) (*HTTPSnapshot, error) {
	if at == nil {
		return nil, nil
	}
	snap, _, err := lookupFetch(ctx, client, at.String(), faviconReadCap+1)
	if err != nil {
		slog.Debug("address lookup: icon not fetched", "component", "discovery", "url", at.String(), "error", err)
		return nil, err
	}
	return snap, nil
}

// lookupSaid is a reason the lookup itself gives, already in words.
type lookupSaid string

func (e lookupSaid) Error() string { return string(e) }

// lookupErrorText says why an address could not be reached, in words: the reason the lookup itself gave
// (lookupSaid), else the words of its cause (noAnswerCause, NoAnswerWords), the one classification Look up and
// a scan share. Raw Go error text is never shown: what is not recognised is "the server did not answer
// properly" (the raw error is logged by the caller).
func lookupErrorText(err error) string {
	var said lookupSaid
	if errors.As(err, &said) {
		return string(said)
	}
	if sentOnCertNotValid(err) {
		return "it sent HOPS on to a site whose security certificate isn't valid"
	}
	w, _ := NoAnswerWords(noAnswerCause(err))
	return w
}

// sentOnCertNotValid: the address was fine; one it sent HOPS on to has a security certificate that isn't valid.
func sentOnCertNotValid(err error) bool {
	var sent sentOnNoAnswer
	return errors.As(err, &sent) && certNotValid(err)
}

// lookupFailWords is Look up's reason for an address it couldn't reach: the cause's words, then what to check about
// it (NoAnswerNext; Task 4.3, R29), when there is anything.
func lookupFailWords(err error) string {
	w := lookupErrorText(err)
	var said lookupSaid
	if errors.As(err, &said) {
		return w
	}
	if next := NoAnswerNext(noAnswerCause(err)); next != "" {
		return w + "; " + next
	}
	return w
}

// NoAnswerNext is what to check after a no-answer cause's words (NoAnswerWords), in Look up's words: about the
// address typed or the service at it. "" when the words already say it all: a name HOPS chose not to open, or a
// cause it can't name.
func NoAnswerNext(cause string) string {
	switch cause {
	case scanfacts.NoAnswerBadPort:
		return "use the address of its web page"
	case scanfacts.NoAnswerTimeout, scanfacts.NoAnswerClosed:
		return "check that the service is running"
	case scanfacts.NoAnswerNameNotFound:
		return "check the name in the address"
	case causeNameNotLookedUp:
		return plainerr.LookupNext
	case scanfacts.NoAnswerBlocked:
		return "use the service's own address"
	case causeSentOnBlocked:
		return "use the address the service itself answers on"
	case scanfacts.NoAnswerRefused:
		return "check that the service is running, and the port in the address"
	case scanfacts.NoAnswerUnreachable:
		return plainerr.ReachNext
	case scanfacts.NoAnswerClosedNoAnswer:
		return "check the port in the address"
	case scanfacts.NoAnswerPlainHTTP:
		return "start the address with http://"
	case scanfacts.NoAnswerTLS:
		return "check whether the address should start with http:// or https://"
	case causeCertNotValid:
		return "check the address"
	case causeCertNotChecked:
		return "install the ca-certificates package on that computer, then restart HOPS (Settings › Global settings › Restart HOPS)"
	}
	return ""
}

// causeSentOnBlocked is Look up's own no-answer cause beside scanfacts.NoAnswerBlocked (Task 5.A4c): the address
// answered with a redirect to a kind of address HOPS never connects to (ErrSentOnBlocked), said as the status check
// says it (status shownRedirectBlock, "it sent HOPS on to ..."). Never stored: no scan's client follows a redirect by
// itself (a file check follows its redirects one at a time and says a refused one as scanfacts.FileRedirectNoAnswer),
// so it is not one of scanfacts.NoAnswerCauses.
const causeSentOnBlocked = "sent-on-blocked"

// Look up's own causes for a certificate (ErrCertNotValid, ErrCertNotChecked; the last is ErrOwnNetworks). Never stored
// either: a file check says a certificate that isn't valid on the site's own row, and a scan checks none.
const (
	causeCertNotValid   = "cert-not-valid"
	causeCertNotChecked = "cert-not-checked"
	causeOwnNetworks    = "own-networks"
)

// causeNameNotLookedUp is Look up's own cause too: the name's address couldn't be asked for (the name server didn't
// answer, or answered with a fault), so the site was never asked. Never stored: a file check lists such an address with
// the names it couldn't look up, whatever the name's ending (checkSite, scanfacts.FileLookupFailed).
const causeNameNotLookedUp = "name-not-looked-up"

// causeThisComputer is the file check's own cause: a name with a home ending that leads only to HOPS's own computer
// (errThisComputer). Never stored: checkSite lists its address as not checked, with why (scanfacts.FileThisComputer).
const causeThisComputer = "this-computer"

// noAnswerCause is why a fetch got no answer, as its kind (scanfacts.NoAnswerCauses): what a scan writes into
// the tables, and what Look up words at once (lookupErrorText).
func noAnswerCause(err error) string {
	var dnsErr *net.DNSError
	var recErr tls.RecordHeaderError
	var alert tls.AlertError
	switch {
	case errors.Is(err, ErrOwnNetworks):
		return causeOwnNetworks
	case errors.Is(err, ErrCertNotChecked):
		return causeCertNotChecked
	case certNotValid(err):
		return causeCertNotValid
	case errors.Is(err, errOutsideHome):
		return scanfacts.NoAnswerNameOutside
	case errors.Is(err, errThisComputer):
		return causeThisComputer
	case errors.Is(err, errBadPort):
		return scanfacts.NoAnswerBadPort
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return scanfacts.NoAnswerNameNotFound
	case errors.As(err, &dnsErr):
		// Before the timeout: a name server that didn't answer in time is no answer of the site's, which was never asked.
		return causeNameNotLookedUp
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return scanfacts.NoAnswerTimeout
	case errors.Is(err, ErrSentOnBlocked):
		return causeSentOnBlocked
	case errors.Is(err, netguard.ErrBlocked):
		return scanfacts.NoAnswerBlocked
	case plainerr.ConnRefused(err):
		return scanfacts.NoAnswerRefused
	case plainerr.HostUnreachable(err) || plainerr.NetUnreachable(err):
		return scanfacts.NoAnswerUnreachable
	case plainerr.ConnReset(err) || errors.Is(err, syscall.EPIPE) || serverHungUp(err):
		// EPIPE, or net/http's "server closed idle connection": the server
		// hung up before it answered, while the request was still being sent.
		return scanfacts.NoAnswerClosed
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return scanfacts.NoAnswerClosedNoAnswer
	case strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return scanfacts.NoAnswerPlainHTTP
	case errors.As(err, &recErr) || errors.As(err, &alert) || strings.Contains(err.Error(), "tls: "):
		return scanfacts.NoAnswerTLS
	}
	return scanfacts.NoAnswerOther
}

// NoAnswerWords are the words of a no-answer cause (noAnswerCause), the one place they are written: Look up
// shows them at once, the store when it reads a scan's rows. false: a cause this HOPS doesn't know (the
// caller says so).
func NoAnswerWords(cause string) (string, bool) {
	switch cause {
	case scanfacts.NoAnswerBadPort:
		return "HOPS doesn't open that port: it isn't for web pages", true
	case scanfacts.NoAnswerTimeout:
		return "no answer within " + hopstime.DurationWords(LookupTimeout), true
	case scanfacts.NoAnswerNameNotFound:
		return plainerr.NetNameNotFound, true
	case causeNameNotLookedUp:
		return plainerr.NetNameNotLookedUp, true
	case scanfacts.NoAnswerBlocked:
		return "HOPS does not connect to that kind of address", true
	case causeSentOnBlocked:
		return "it sent HOPS on to a kind of address HOPS never connects to, for safety", true
	case scanfacts.NoAnswerRefused:
		return plainerr.NetNothingListening, true
	case scanfacts.NoAnswerUnreachable:
		return plainerr.NetCantReach, true
	case scanfacts.NoAnswerClosed:
		return "the server " + plainerr.NetCutOff, true
	case scanfacts.NoAnswerClosedNoAnswer:
		return "the server closed the connection without an answer", true
	case scanfacts.NoAnswerPlainHTTP:
		return "it answers plain http://, not https://", true
	case scanfacts.NoAnswerTLS:
		return "the secure (https) connection could not be set up", true
	case scanfacts.NoAnswerOther:
		return "the server did not answer properly", true
	case scanfacts.NoAnswerNameOutside:
		return "its name now leads outside your home network, so HOPS didn't open it", true
	case causeCertNotValid:
		return CertNotValidIconReason, true
	case causeCertNotChecked:
		return "HOPS couldn't check the site's security certificate, because the computer HOPS runs on has no list of the " +
			"certificate authorities it trusts", true
	case causeOwnNetworks:
		return OwnNetworksIconReason, true
	}
	return "the server did not answer properly", false
}

// serverHungUp: net/http's "server closed idle connection", which it also
// gives a new connection the server closed before answering (its error type
// isn't exported, so it is known by its words).
func serverHungUp(err error) bool {
	return err != nil && strings.Contains(err.Error(), "server closed idle connection")
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// signIn is the words of a sign-in step, the only thing the title tidy removes.
const signIn = `(?:log\s?in|log\s?on|sign\s?in|sign\s?on|login page)`

// titleSuffix is the conservative tidy rule for page titles: one trailing
// " - Login" style part, after a dash, en/em dash, pipe, colon or middle dot,
// naming a sign-in step. Only these words; anything else in a title is kept.
var titleSuffix = regexp.MustCompile(`(?i)\s*[-–—|:·]\s*` + signIn + `\s*$`)

// titlePrefix is the same rule at the start ("Login - Grafana", "Sign in · GitLab").
var titlePrefix = regexp.MustCompile(`(?i)^\s*` + signIn + `\s*[-–—|:·]\s*`)

// titleOnlySignIn is a title that is nothing but a sign-in word: no name.
var titleOnlySignIn = regexp.MustCompile(`(?i)^` + signIn + `$`)

// TidyTitle: HTML entities decoded, trimmed, whitespace collapsed, then one
// sign-in suffix or prefix dropped (titleSuffix / titlePrefix). A title that
// is only a sign-in word ("Login") or a placeholder (IsPlaceholderTitle:
// "Loading..", "React App") is no name at all. At most 100 characters.
func TidyTitle(t string) string {
	t = decodedTitle(t)
	if t == "" {
		return ""
	}
	if s := strings.TrimSpace(titleSuffix.ReplaceAllString(t, "")); s != "" {
		t = s
	}
	if s := strings.TrimSpace(titlePrefix.ReplaceAllString(t, "")); s != "" {
		t = s
	}
	if titleOnlySignIn.MatchString(t) || IsPlaceholderTitle(t) {
		return ""
	}
	if utf8.RuneCountInString(t) > 100 {
		t = string([]rune(t)[:100])
	}
	return t
}

// decodedTitle is a page's title as a person reads it: its codes ("&amp;") turned into characters, each run of white
// space one space.
func decodedTitle(t string) string {
	t = strings.ToValidUTF8(htmlpkg.UnescapeString(t), "")
	return strings.Join(strings.FieldsFunc(t, unicode.IsSpace), " ")
}

// NameFromHostname: an IP address as it is; otherwise the first label after a
// leading "www.", spelt as the host spells it ("home_assistant.internal" →
// "home_assistant", "www.google.com" → "google"; Task 114).
func NameFromHostname(host string) string {
	h := strings.TrimSuffix(host, ".")
	if _, ok := netguard.ParseIP(strings.ToLower(h)); ok || strings.Contains(h, ":") {
		return host
	}
	if len(h) > 4 && strings.EqualFold(h[:4], "www.") {
		h = h[4:]
	}
	label, _, _ := strings.Cut(h, ".")
	if label == "" {
		return host
	}
	return label
}
