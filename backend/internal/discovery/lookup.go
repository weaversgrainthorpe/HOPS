package discovery

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	htmlpkg "html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// Address lookup (batch T): the tile dialog's "fill in Name and Icon from the
// Address". One admin-typed http(s) address is fetched once, server-side, and
// identified with discovery's own rules: the specific detectors' content
// signatures (body / title / header, exact and pattern; never a certificate
// name alone), then the favicon hash (a detector's declared hashes, then the
// Icon fingerprints list), then how the favicon looks (matched against the
// shipped icons, looks.go). Failing that, the page's tidied <title>, then the
// host name.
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
	// from ("nas.home.lan" for "Nas"), so the dialog can show it.
	NameDetail string `json:"nameDetail,omitempty"`
	// App is the recognised app's name (NameSource "app").
	App string `json:"app,omitempty"`
	// Icon is an Iconify name, IconURL a packaged dashboard icon; at most one
	// is set, routed like a promoted discovery result (resultToTile).
	Icon    string `json:"icon,omitempty"`
	IconURL string `json:"iconUrl,omitempty"`
	// IconSource says where the icon came from: IconFromApp (a recognised
	// app's), IconFromLooks (an app recognised only by how its favicon looks:
	// less sure than a detector), IconFromSite (a shipped icon named after a
	// public site) or IconFromPage (the page's own favicon, as a data:
	// address: a candidate, saved to the icon library only when a tile is
	// made with it).
	IconSource string `json:"iconSource,omitempty"`
	// IconCheck is what comparing the favicon with the shipped icons found
	// (LooksMatched, LooksNoMatch, LooksUnreadable, LooksUnfetched,
	// LooksNoIcon or LooksUnavailable); "" when it wasn't needed (a detector or fingerprint
	// recognised the app first).
	IconCheck string `json:"iconCheck,omitempty"`
	Error     string `json:"error,omitempty"`
	// Warnings: a part of the identification that could not run (a detector
	// that failed to load, an unreadable fingerprint list), so a "not
	// recognised" is never silently a "could not check".
	Warnings []string `json:"warnings,omitempty"`
}

// LookupDeps is what a lookup identifies with. Fingerprint may be nil.
type LookupDeps struct {
	Detectors   []Detector
	Fingerprint func(int32) (Fingerprint, bool, error)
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
	// IconName is the icon library's display name for a shipped icon id (an
	// appearance match's app name); nil makes it from the icon's name.
	IconName func(id string) string
	// PageIcon is the icon the page itself declares (Add to HOPS's bookmark
	// sends it): fetched, the same way as the page, for the page's own icon.
	// Nil: the best icon the page declares (DeclaredPageIcon), else
	// /favicon.ico.
	PageIcon *url.URL
}

// Where a looked-up or settled icon came from (LookupResult.IconSource).
const (
	IconFromApp   = "app"
	IconFromLooks = "looks"
	IconFromSite  = "site"
	IconFromPage  = "page"
)

// ErrLookupAddress is an address the lookup will not try (a 400).
var ErrLookupAddress = errors.New("lookup address")

// ParseLookupURL accepts an absolute http(s) address with a host. Any
// user:password part is dropped: no credentials are ever sent.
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
// error: a failure is in the result (Reached false, Error).
func LookupURL(ctx context.Context, u *url.URL, deps LookupDeps) LookupResult {
	res, favicon := lookupIdentify(ctx, u, deps)
	if !res.Reached || res.Icon != "" || res.IconURL != "" {
		return res
	}
	// The one icon order of every "new tile from an address" route
	// (SettleResultIcon is the same for Discovery's rows):
	//  1. a recognised app's icon (set above): by a detector, an icon
	//     fingerprint, or how its favicon looks (lookupIdentify's order);
	//  2. a shipped icon named after a public site (google.com, youtube.co.uk);
	if deps.HasPackagedIcon != nil {
		if name := PackagedIconForHost(u.Hostname(), deps.HasPackagedIcon); name != "" {
			res.IconURL, res.IconSource = DashboardIconPrefix+name+".svg", IconFromSite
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
	res := LookupResult{Host: u.Hostname()}
	var favicon string
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = LookupTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := lookupClient(deps.Lookup)
	snap, final, err := lookupFetch(ctx, client, u.String(), LookupMaxBody)
	if err != nil {
		res.Error = lookupErrorText(err)
		slog.Info("address lookup: not reached", "component", "discovery", "host", res.Host, "error", err)
		return res, favicon
	}
	res.Reached = true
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
			return res, favicon
		}
	}
	// ... then the favicon: a detector's declared hash, then the fingerprints
	// list. The icon shown and saved is the page's own by the one favicon
	// rule (pageIconDataURL): the icon Add to HOPS's bookmark sent, else the
	// best one the page declares, else /favicon.ico. The hash is its icon
	// number, as a scan makes it (iconNumber). When /favicon.ico has no hash,
	// the number is the shown icon's, so it can differ from a scan's when the
	// bookmark sent another icon than the page's best declared one, or the
	// page looked up is not the one a scan reads (its root, or where the root
	// redirects on the same host): matching the scan's then would cost an
	// extra icon request.
	declared := deps.PageIcon
	if declared == nil {
		declared = DeclaredPageIcon(snap, final, rev.hostNames)
	}
	icon := lookupPageIcon(ctx, client, deps.Lookup, final, declared)
	fav, iconFailed := icon.favicon, icon.failed
	favicon = icon.dataURL
	if hash, ok := iconNumber(fav, favicon); ok {
		if d := matchUserDetectorByFavicon(hash, deps.Detectors); d != nil {
			res.setApp(d.Name(), detectorIcon(d))
			return res, favicon
		}
		if deps.Fingerprint != nil {
			f, found, ferr := deps.Fingerprint(hash)
			switch {
			case ferr != nil:
				slog.Warn("address lookup: icon fingerprints could not be read", "component", "discovery", "error", ferr)
				res.Warnings = append(res.Warnings, "Icon fingerprints could not be read, so the icon was not checked against them")
			case found:
				res.setApp(f.Name, f.Icon)
				return res, favicon
			}
		}
	}
	// ... then how the favicon looks: the page's own icon, else /favicon.ico,
	// compared with the shipped icons. Less sure than a detector, so it is
	// said (IconFromLooks), and it only runs when nothing above recognised it.
	in := looksInput{pictures: [][]byte{dataURLBytes(favicon)}, fetchFailed: iconFailed}
	if _, body, _, iok := iconImage(fav); iok && !bytes.Equal(body, in.pictures[0]) {
		in.pictures = append(in.pictures, body)
	}
	hit, check, lerr := matchByLooks(ctx, in, deps.Detectors, deps.IconName)
	res.IconCheck = check
	switch {
	case lerr != nil:
		res.Warnings = append(res.Warnings, LooksUnavailableWarning)
	case check == LooksMatched:
		res.setApp(hit.Name, hit.Icon)
		if res.IconSource == IconFromApp {
			res.IconSource = IconFromLooks
		}
		slog.Debug("address lookup: recognised by its icon", "component", "discovery", "host", res.Host, "icon", hit.Icon, "score", hit.Score)
		return res, favicon
	}
	// 2. The page's own title, 3. a host name, 4. the address (TileName).
	res.Name, res.NameSource, res.NameDetail = TileName(NameInputs{Page: snap, Host: u.Hostname(), ReverseNames: func() []string {
		names, warn := rev.get()
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		return names
	}})
	return res, favicon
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
// re-checked (a literal here; a name at dial time). TLS verification off, as
// for discovery and status checks: self-signed certificates are the homelab
// norm and the lookup only reads.
func lookupClient(lookup netguard.LookupFunc) *http.Client {
	c := lookupClientNoRedirect(lookup)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > LookupMaxRedirects {
			return lookupSaid(fmt.Sprintf("more than %d redirects", LookupMaxRedirects))
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return lookupSaid("a redirect to a non-http(s) address was refused")
		}
		req.URL.User = nil
		req.Header.Del("Authorization")
		return netguard.CheckHost(req.URL.Hostname())
	}
	return c
}

// lookupClientNoRedirect is lookupClient that never follows a redirect: the
// redirect answer itself is returned (the caller decides, as for /favicon.ico).
func lookupClientNoRedirect(lookup netguard.LookupFunc) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:       nil,
			DialContext: (&netguard.Dialer{Lookup: lookup}).DialContext,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, // #nosec G402 -- homelab self-signed certs are the norm; the lookup only reads and sends no credentials
			},
			DisableKeepAlives: true,
		},
	}
}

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
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, max))
	if err != nil {
		return nil, nil, fmt.Errorf("the page could not be read: %w", err) // worded by lookupErrorText
	}
	snap := &HTTPSnapshot{Status: resp.StatusCode, Headers: make(map[string]string, len(resp.Header)), Body: body}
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

// lookupIcon is a looked-up page's site icon: the /favicon.ico answer, the
// picture shown (pageIconDataURL) and what went wrong reading it.
type lookupIcon struct {
	favicon *HTTPSnapshot
	dataURL string
	// failed: an icon request failed (iconFetchFailed); unusable: the icon the
	// page declares answered but can't be used (not an image, or too big to
	// keep whole). Both as a scan's pageIconRead says them.
	failed, unusable bool
}

// lookupPageIcon reads the site icon of the page fetched from final by the one
// favicon rule: declared (when not nil) through client, else /favicon.ico.
// /favicon.ico is read as a scan reads it (Probe.iconHTTP): a redirect is
// followed once, and only to the same host and port, so the lookup and a scan
// hash the same bytes (a redirect elsewhere is a failed icon request).
func lookupPageIcon(ctx context.Context, client *http.Client, lookup netguard.LookupFunc, final, declared *url.URL) lookupIcon {
	var out lookupIcon
	fav, favErr := lookupGetFavicon(ctx, lookup, final)
	out.failed = iconFetchFailed(fav, favErr)
	out.favicon = fav
	out.dataURL = pageIconDataURL(declared, func(at *url.URL) *HTTPSnapshot {
		snap, err := lookupGetIcon(ctx, client, at)
		out.failed = out.failed || iconFetchFailed(snap, err)
		if snap != nil && snap.Status >= 200 && snap.Status < 300 {
			if _, _, whole, ok := iconImage(snap); !ok || !whole {
				out.unusable = true
			}
		}
		return snap
	}, fav)
	return out
}

// lookupGetFavicon fetches /favicon.ico on final's origin without following
// redirects, then follows one redirect to the same host and port
// (localRedirectPath, as Probe.iconHTTP). A redirect to anywhere else is
// returned as it is.
func lookupGetFavicon(ctx context.Context, lookup netguard.LookupFunc, final *url.URL) (*HTTPSnapshot, error) {
	client := lookupClientNoRedirect(lookup)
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

// Why a site's icon couldn't be got (SiteIconResult.Problem).
const (
	SiteIconNoAnswer   = "no-answer"
	SiteIconNone       = "no-icon"
	SiteIconUnreadable = "unreadable"
	// SiteIconElsewhere: the site's main page sends visitors to another host
	// or port (Elsewhere names it); a scan of this port can't see that icon.
	SiteIconElsewhere = "elsewhere"
)

// SiteIconResult is a site's icon as a scan sees it: the picture shown
// (a data: address, at most faviconReadCap) and its icon number, the internal
// key fingerprints and detectors match on. Problem says why there is none.
type SiteIconResult struct {
	Reached bool   `json:"reached"`
	Error   string `json:"error,omitempty"`
	DataURL string `json:"dataUrl,omitempty"`
	Hash    *int32 `json:"hash,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Elsewhere is the host:port the main page redirects to (Problem
	// SiteIconElsewhere).
	Elsewhere string `json:"elsewhere,omitempty"`
	// UsedRoot: the address typed had a path or query; the site's main page
	// was read instead, as a scan reads it.
	UsedRoot bool `json:"usedRoot,omitempty"`
}

// SiteIconAt reads the site icon of u's site exactly as a scan of that port
// does, so the number it gives is the number a scan makes: the main page "/"
// of u's scheme, host and port (any path or query typed is not used), a
// redirect followed only to the same host and port, then the scan's own
// Probe.siteIcon (the one favicon rule and iconNumber). Every request is made
// the lookup's way (lookupClientNoRedirect: the SSRF policy, no credentials,
// never following a redirect by itself; LookupTimeout in all). It never returns
// an error: a failure is in the result.
func SiteIconAt(ctx context.Context, u *url.URL, deps LookupDeps) SiteIconResult {
	res := SiteIconResult{UsedRoot: (u.Path != "" && u.Path != "/") || u.RawQuery != ""}
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = LookupTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	port, err := strconv.Atoi(originPort(u))
	if err != nil {
		res.Problem, res.Error = SiteIconNoAnswer, "the address has no port HOPS can use"
		return res
	}
	client := lookupClientNoRedirect(deps.Lookup)
	origin := u.Scheme + "://" + u.Host
	probe := &Probe{Host: u.Hostname(), HTTPResponses: map[int]*HTTPSnapshot{}, plainHTTP: map[int]bool{}}
	// The typed scheme is the one spoken (a scan picks it from the port; here
	// the admin has already said it).
	probe.HTTP = cachedProbeHTTP(func(c context.Context, _ int, path string, _ bool) (*HTTPSnapshot, error) {
		snap, _, err := lookupFetch(c, client, origin+path, httpBodyReadCap)
		return snap, err
	}, probe.tlsFor)
	root, err := probe.HTTP(ctx, port, "/")
	if err != nil {
		slog.Info("site icon: not reached", "component", "discovery", "host", u.Hostname(), "error", err)
		res.Problem, res.Error = SiteIconNoAnswer, lookupErrorText(err)
		return res
	}
	res.Reached = true
	probe.HTTPResponses[port] = root
	if ip := strings.Trim(u.Hostname(), "[]"); net.ParseIP(ip) != nil && deps.ReverseLookup != nil {
		if names, rerr := deps.ReverseLookup(ctx, ip); rerr == nil && len(names) > 0 {
			probe.Hostname = sanitiseHostname(names[0])
		}
	}
	// This port's own site icon first, as a scan reads it (its /favicon.ico
	// counts whatever the main page says).
	si := probe.siteIcon(ctx, port)
	if si.hasNumber {
		n := si.number
		res.Hash, res.DataURL = &n, si.dataURL
		return res
	}
	// No icon on this port, and its main page sends visitors to another host
	// or port: say where, so the admin can type that address.
	if root.Status >= 300 && root.Status < 400 {
		if loc := strings.TrimSpace(root.Headers["location"]); loc != "" && localRedirectPath(loc, probe.Host, port) == "" {
			if to, perr := u.Parse(loc); perr == nil && to.Host != "" {
				res.Problem, res.Elsewhere = SiteIconElsewhere, to.Hostname()+":"+originPort(to)
				return res
			}
		}
	}
	if si.failed {
		res.Problem = SiteIconUnreadable
	} else {
		res.Problem = SiteIconNone
	}
	return res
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

// lookupErrorText says why an address could not be reached, in words. Raw Go
// error text is never shown: what is not recognised here is "the server did
// not answer properly" (the raw error is logged by the caller).
func lookupErrorText(err error) string {
	var said lookupSaid
	var dnsErr *net.DNSError
	var recErr tls.RecordHeaderError
	var certErr *tls.CertificateVerificationError
	var alert tls.AlertError
	switch {
	case errors.As(err, &said):
		return string(said)
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return fmt.Sprintf("no answer within %d seconds", int(LookupTimeout/time.Second))
	case errors.As(err, &dnsErr):
		return "the name could not be found"
	case errors.Is(err, netguard.ErrBlocked):
		return "HOPS does not connect to that kind of address"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing answered on that port (connection refused)"
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return "the address is not reachable from the HOPS server"
	case errors.Is(err, syscall.ECONNRESET):
		return "the server closed the connection"
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return "the server closed the connection without an answer"
	case strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return "it answers plain http://, not https://"
	case errors.As(err, &recErr) || errors.As(err, &certErr) || errors.As(err, &alert) || strings.Contains(err.Error(), "tls: "):
		return "the secure (https) connection could not be set up"
	}
	return "the server did not answer properly"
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
	t = strings.ToValidUTF8(htmlpkg.UnescapeString(t), "")
	t = strings.Join(strings.FieldsFunc(t, unicode.IsSpace), " ")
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

// NameFromHostname: an IP address as it is; otherwise the first label after a
// leading "www.", capitalised ("nas.lan" → "Nas", "www.google.com" → "Google").
func NameFromHostname(host string) string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if _, ok := netguard.ParseIP(h); ok || strings.Contains(h, ":") {
		return host
	}
	h = strings.TrimPrefix(h, "www.")
	label, _, _ := strings.Cut(h, ".")
	if label == "" {
		return host
	}
	r, n := utf8.DecodeRuneInString(label)
	return string(unicode.ToUpper(r)) + label[n:]
}
