package discovery

import (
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
// Icon fingerprints list). Failing that, the page's tidied <title>, then the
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
// Reached true with NameSource "host" means the page was fetched but nothing
// in it was recognised.
type LookupResult struct {
	Host       string `json:"host"`
	Reached    bool   `json:"reached"`
	Name       string `json:"name,omitempty"`
	NameSource string `json:"nameSource,omitempty"`
	// App is the recognised app's name (NameSource "app").
	App string `json:"app,omitempty"`
	// Icon is an Iconify name, IconURL a packaged dashboard icon; at most one
	// is set, routed like a promoted discovery result (resultToTile).
	Icon    string `json:"icon,omitempty"`
	IconURL string `json:"iconUrl,omitempty"`
	Error   string `json:"error,omitempty"`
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
}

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
	res := lookupIdentify(ctx, u, deps)
	// A public site that is not a recognised app (google.com, youtube.co.uk)
	// may still have a shipped icon named after it.
	if res.Reached && res.Icon == "" && res.IconURL == "" && deps.HasPackagedIcon != nil {
		if name := PackagedIconForHost(u.Hostname(), deps.HasPackagedIcon); name != "" {
			res.IconURL = DashboardIconPrefix + name + ".svg"
		}
	}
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

// lookupIdentify is the fetch and the name/app identification.
func lookupIdentify(ctx context.Context, u *url.URL, deps LookupDeps) LookupResult {
	res := LookupResult{Host: u.Hostname()}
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
		return res
	}
	res.Reached = true

	// 1. A known app: content signatures first (what a scan matches on).
	for _, d := range deps.Detectors {
		hp, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		if content, _ := hp.matchKinds(snap); content {
			res.setApp(hp.name, hp.icon)
			return res
		}
	}
	// ... then the favicon: a detector's declared hash, then the fingerprints list.
	if hash, ok := lookupFavicon(ctx, client, final); ok {
		if d := matchUserDetectorByFavicon(hash, deps.Detectors); d != nil {
			res.setApp(d.Name(), detectorIcon(d))
			return res
		}
		if deps.Fingerprint != nil {
			f, found, ferr := deps.Fingerprint(hash)
			switch {
			case ferr != nil:
				slog.Warn("address lookup: icon fingerprints could not be read", "component", "discovery", "error", ferr)
				res.Warnings = append(res.Warnings, "Icon fingerprints could not be read, so the icon was not checked against them")
			case found:
				res.setApp(f.Name, f.Icon)
				return res
			}
		}
	}
	// 2. The page's own title, tidied, else 3. the host name (PageName).
	res.Name, res.NameSource = PageName(snap, u.Hostname())
	return res
}

// PageName is the name of a page no app was recognised on, by the one rule
// every "new tile from an address" route uses (the lookup and Discovery's
// results): the page's own title, tidied (TidyTitle); else the host name
// (NameFromHostname). An error page's title ("502 Bad Gateway") is not the
// app's name: only a page that answered, or asked for a sign-in (401/403),
// counts. Returns the name and its source (NameFromTitle or NameFromHost).
func PageName(snap *HTTPSnapshot, host string) (string, string) {
	if snap != nil && (snap.Status < 400 || snap.Status == 401 || snap.Status == 403) {
		if t := TidyTitle(extractHTMLTitle(snap.Body)); t != "" {
			return t, NameFromTitle
		}
	}
	return NameFromHostname(host), NameFromHost
}

func (r *LookupResult) setApp(name, icon string) {
	r.Name, r.NameSource, r.App = name, NameFromApp, name
	r.Icon, r.IconURL = RouteTileIcon(icon)
}

// lookupClient: the SSRF-safe dialer, no environment proxy, no cookie jar (no
// credentials), at most LookupMaxRedirects http(s) redirects, each hop's host
// re-checked (a literal here; a name at dial time). TLS verification off, as
// for discovery and status checks: self-signed certificates are the homelab
// norm and the lookup only reads.
func lookupClient(lookup netguard.LookupFunc) *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > LookupMaxRedirects {
				return lookupSaid(fmt.Sprintf("more than %d redirects", LookupMaxRedirects))
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return lookupSaid("a redirect to a non-http(s) address was refused")
			}
			req.URL.User = nil
			req.Header.Del("Authorization")
			return netguard.CheckHost(req.URL.Hostname())
		},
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "HOPS-Lookup/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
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
	for k, v := range resp.Header {
		if len(v) > 0 {
			snap.Headers[strings.ToLower(k)] = v[0]
		}
	}
	return snap, resp.Request.URL, nil
}

// lookupFavicon hashes /favicon.ico on the final page's origin, as a scan
// does. Best effort, inside the lookup's time: no icon is no hash.
func lookupFavicon(ctx context.Context, client *http.Client, final *url.URL) (int32, bool) {
	if final == nil {
		return 0, false
	}
	fu := url.URL{Scheme: final.Scheme, Host: final.Host, Path: "/favicon.ico"}
	snap, _, err := lookupFetch(ctx, client, fu.String(), faviconReadCap)
	if err != nil || snap.Status < 200 || snap.Status >= 300 || len(snap.Body) < 32 {
		return 0, false
	}
	ct := snap.Headers["content-type"]
	if ct == "" {
		ct = guessFaviconContentType(snap.Body)
	}
	if !strings.HasPrefix(strings.TrimSpace(ct), "image/") {
		return 0, false
	}
	return faviconHashOf(snap.Body), true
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
// is only a sign-in word ("Login") is no name at all. At most 100 characters.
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
	if titleOnlySignIn.MatchString(t) {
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
