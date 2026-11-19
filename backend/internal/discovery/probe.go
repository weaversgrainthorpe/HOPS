package discovery

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// httpBodyReadCap is the maximum body bytes captured for fingerprinting.
// Detectors that need to match strings should fit within this window;
// anything longer is silently truncated.
const httpBodyReadCap = 64 * 1024

// portsForIntensity returns the TCP allowlist to probe at the given
// intensity. Passive doesn't probe TCP at all (the orchestrator skips
// the active loop for it); light is the curated detector-port list;
// full extends light with a wider set of well-known web/admin ports
// that no bundled detector matches but where a generic HTTP fingerprint
// might still find something useful.
func portsForIntensity(intensity string) []int {
	switch intensity {
	case IntensityFull:
		return fullActivePorts
	case IntensityPassive:
		return nil
	default:
		return lightActivePorts
	}
}

// lightActivePorts is the base TCP allowlist for the "light active" scan
// intensity: the default ports of the most common homelab services.
//
// Policy: this is NOT the whole light scan. effectivePortsForScan (in
// orchestrator.go) adds every port declared by every specific detector —
// bundled and admin-defined — to every non-passive scan, light included.
// So a bundled detector's port is probed in a light scan whether or not
// it is listed here; listing it only documents that it's a common one.
// Each extra port inflates worst-case scan time linearly (Pi Zero
// tenet), so keep both this list and bundled detectors' port lists
// tight.
var lightActivePorts = []int{
	80,    // generic HTTP — Pi-hole, NPM (admin alt), Vaultwarden, TrueNAS, …
	81,    // Nginx Proxy Manager admin
	443,   // generic HTTPS
	1880,  // Node-RED — near-universal companion to Home Assistant setups
	2283,  // Immich
	3000,  // Grafana, Uptime Kuma, AdGuard Home (and many others — body match disambiguates)
	3001,  // Uptime Kuma (alt)
	3100,  // Loki / Grafana Loki
	5000,  // Synology DSM / Frigate
	5001,  // Synology DSM (HTTPS)
	5050,  // pgAdmin default
	5055,  // Overseerr / Jellyseerr
	5800,  // noVNC / VNC-over-web consoles (generic HTTP fallback)
	6052,  // ESPHome dashboard — the standard HA add-on/container for ESP devices
	6767,  // Bazarr
	7575,  // homepage / homarr
	7878,  // Radarr
	8000,  // Paperless-ngx (also generic)
	8006,  // Proxmox VE
	8080,  // Dozzle, MinIO console alt, qBittorrent — many web UIs
	8083,  // Calibre-web default
	8090,  // qBittorrent alt
	8096,  // Jellyfin
	8123,  // Home Assistant
	8181,  // Tautulli
	8384,  // Syncthing
	8443,  // generic HTTPS alt (UniFi Controller, Portainer HTTPS, …)
	8581,  // Homebridge UI — the common HomeKit bridge, own port
	8686,  // Lidarr
	8765,  // Audiobookshelf alt
	8971,  // Frigate (https alt)
	8989,  // Sonarr
	9000,  // Portainer, MinIO (console moves to 9001 in recent builds)
	9001,  // MinIO console
	9090,  // Cockpit, Prometheus
	9091,  // Transmission
	9093,  // Alertmanager (default)
	9100,  // node_exporter (Prometheus — fingerprint via body)
	9696,  // Prowlarr
	13378, // Audiobookshelf default
	15178, // ViewPower (UPS monitoring)
	19999, // Netdata
	32400, // Plex
}

// tlsExpectedPorts is the set of ports that speak HTTPS by default
// (not just self-signed: services that flat-out refuse plain HTTP on
// this port — Proxmox 8006 returns 301, …). The root fetch still falls
// back to plain HTTP when the TLS handshake fails (an unclaimed Plex on
// 32400 has no certificate yet), and that port then stays http:// for
// the rest of the host probe.
// Adding a port here makes the active probe, favicon fetch, and
// detector URL emission all use https:// uniformly. Don't add a port
// where plain HTTP also works — the probe would lose the option to
// fall back.
var tlsExpectedPorts = map[int]bool{
	443:   true,
	8006:  true, // Proxmox VE
	8443:  true, // generic HTTPS alt (UniFi, Portainer HTTPS, …)
	8971:  true, // Frigate HTTPS
	9443:  true, // Portainer
	8043:  true, // TP-Link Omada controller (8088 is its plain-HTTP port)
	10443: true, // Scrypted (11080 is its plain-HTTP port)
	32400: true, // Plex
}

func isTLSExpectedPort(p int) bool { return tlsExpectedPorts[p] }

// tlsFor reports whether this probe talks HTTPS to port: the port's TLS
// expectation, unless the root fetch found that the port only speaks
// plain HTTP. Real case: a fresh (unclaimed) Plex has no certificate yet
// and only answers http:// on 32400, so HTTPS-only probing never saw it.
func (p *Probe) tlsFor(port int) bool {
	return isTLSExpectedPort(port) && !p.plainHTTP[port]
}

// fullActivePorts widens the sweep to catch services that no bundled
// detector covers but where the generic HTTP fallback might still
// produce a useful "Web service on X" entry. Order doesn't matter; the
// per-host probe loop runs them in parallel.
var fullActivePorts = []int{
	22, // SSH banner (admin-curated note tile)
	53, // DNS — TCP probe just confirms presence
	80, 81, 88, 110, 111, 139, 143, 389, 443, 445, 465, 514, 515, 587, 631,
	993, 995, 1080, 1194, 1433, 1521, 1880, // node-RED
	2049, 2375, 2376, 2812, // monit
	3000, 3001, 3306, 3478, 3479, // turn
	5000, 5001, 5055, 5432, 5800, 5900, 5984, // CouchDB
	6379, 6443, // Kubernetes API
	6767, 7000, 7878, 7575, // homepage
	8000, 8006, 8008, 8009, 8010, 8043, 8080, 8086, 8088, 8096, 8123, 8181,
	8200, 8443, 8500, 8686, 8765, 8800, 8888, 8989,
	9000, 9090, 9091, 9100, 9117, 9200, 9443, 9696, 9981,
	10000, 11434, // ollama
	// Web-UI detector ports (v3 batch): Technitium, ESPHome, SD WebUI,
	// ComfyUI, Tdarr, Homebridge, Readarr, Stash, Scrypted, Komga, wg-easy.
	5380, 6052, 7860, 8188, 8265, 8581, 8787, 9999, 10443, 11080, 25600, 51821,
	19999, 25565, // minecraft
	27017, // mongo
	32400, 32469,
	51820, // wireguard (probably won't answer TCP but doesn't hurt)
}

// isBlockedIP applies the shared SSRF policy (internal/netguard): link-local
// (cloud metadata), known metadata addresses, multicast, unspecified and
// reserved are refused in any spelling; RFC 1918 and loopback are allowed
// because homelab dashboards point at them.
func isBlockedIP(ip net.IP) bool { return netguard.BlockedIP(ip) }

// dialer returns the SSRF-safe dialer with the configured timeout. Every
// outbound connection the discovery scanner makes goes through it: it
// resolves once, refuses the host if any resolved address is blocked, and
// connects to the vetted IP (no DNS-rebinding window). Built per probe so
// timeout settings can change live.
func dialer(timeout time.Duration) *netguard.Dialer {
	return &netguard.Dialer{Timeout: timeout}
}

// httpClient returns an HTTP client for probes. TLS verification is
// disabled because homelab services overwhelmingly use self-signed certs;
// the alternative would silently miss every HTTPS-on-private-IP service.
// Redirects are NOT followed — we want to see the first response, not
// chase a login page. Reuses the dialer so SSRF guard applies.
func httpClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy:       nil, // never via an environment proxy: the guard must see the real target
			DialContext: dialer(timeout).DialContext,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true, // #nosec G402 -- homelab self-signed certs are the norm; discovery/status probes only read and send no credentials
			},
			ResponseHeaderTimeout: timeout,
		},
	}
}

// tcpConnectProbe attempts a single TCP connection to host:port within
// the configured timeout. Returns true if the dial completed without
// error. Used as the "is anything listening here?" check that replaces a
// dedicated ICMP ping.
func tcpConnectProbe(ctx context.Context, host string, port int, timeout time.Duration) bool {
	d := dialer(timeout)
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// httpFollowRedirects fetches a URL and follows up to `maxRedirects`
// 3xx redirects, but ONLY to URLs whose host matches the original
// host (i.e. internal redirects within the same FQDN). Used by the
// forward-enum probe so a host that 302s `/` → `/app/login` is
// fingerprinted on the actual app body, not on the empty redirect
// stub. Same SSRF-safe dialer as httpGetProbe; TLS verification off
// because reverse-proxied homelab services overwhelmingly use
// self-signed or LE-on-private-IP certs.
//
// Returns the HTTPSnapshot of the final response plus its full URL
// string. A redirect to a different host stops the follow chain and
// returns the redirect response itself (with empty body and the
// Location intact in headers) so the caller can still inspect it.
func httpFollowRedirects(ctx context.Context, startURL string, _ bool, timeout time.Duration, maxRedirects int) (*HTTPSnapshot, string, error) {
	u, err := url.Parse(startURL)
	if err != nil {
		return nil, "", err
	}
	origHost := u.Hostname()
	if err := netguard.CheckHost(origHost); err != nil {
		return nil, startURL, err
	}
	currentURL := startURL
	visited := make(map[string]bool)

	transport := &http.Transport{
		Proxy:       nil,
		DialContext: dialer(timeout).DialContext,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // #nosec G402 -- homelab self-signed certs are the norm; discovery/status probes only read and send no credentials
		},
		ResponseHeaderTimeout: timeout,
	}
	client := &http.Client{
		Timeout: timeout,
		// Don't auto-follow — we want to inspect each hop manually so
		// we can refuse cross-host redirects.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: transport,
	}

	for hops := 0; hops <= maxRedirects; hops++ {
		if visited[currentURL] {
			break
		}
		visited[currentURL] = true

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return nil, currentURL, err
		}
		req.Header.Set("User-Agent", "HOPS-Discovery/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, currentURL, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, httpBodyReadCap))
		resp.Body.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written

		snap := &HTTPSnapshot{
			Status:  resp.StatusCode,
			Headers: make(map[string]string, len(resp.Header)),
			Body:    body,
		}
		for k, v := range resp.Header {
			if len(v) > 0 {
				snap.Headers[strings.ToLower(k)] = v[0]
			}
		}
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			leaf := resp.TLS.PeerCertificates[0]
			snap.TLSCertCN = leaf.Subject.CommonName
			if len(leaf.DNSNames) > 0 {
				snap.TLSCertSANs = append([]string(nil), leaf.DNSNames...)
			}
		}

		// Not a redirect — final response.
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			return snap, currentURL, nil
		}
		loc := resp.Header.Get("Location")
		if loc == "" {
			return snap, currentURL, nil
		}
		next, err := url.Parse(loc)
		if err != nil {
			return snap, currentURL, nil
		}
		// Resolve relative redirects against the current URL.
		cur, _ := url.Parse(currentURL)
		next = cur.ResolveReference(next)
		// Refuse cross-host redirects — return the redirect response
		// so the caller still has something to inspect.
		if next.Hostname() != origHost {
			return snap, currentURL, nil
		}
		// SSRF guard via dialer applies to the next request too.
		currentURL = next.String()
	}
	return nil, currentURL, fmt.Errorf("redirect loop exceeded %d hops", maxRedirects)
}

// httpGetProbe issues a single HTTP GET against host:port/path and
// returns a frozen HTTPSnapshot. tls=true selects https://. Returns nil
// if the request fails for any reason (closed connection, timeout,
// non-HTTP responder, etc.) — callers treat that as "not HTTP".
func httpGetProbe(ctx context.Context, host string, port int, path string, tlsOn bool, timeout time.Duration) (*HTTPSnapshot, error) {
	scheme := "http"
	if tlsOn {
		scheme = "https"
	}
	url := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "HOPS-Discovery/1.0")
	resp, err := httpClient(timeout).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, httpBodyReadCap))
	if err != nil {
		// Body read may fail partway through; the headers and status we
		// already have are still useful to detectors.
		body = nil
	}
	snap := &HTTPSnapshot{
		Status:  resp.StatusCode,
		Headers: make(map[string]string, len(resp.Header)),
		Body:    body,
	}
	for k, v := range resp.Header {
		if len(v) > 0 {
			snap.Headers[strings.ToLower(k)] = v[0]
		}
	}
	// Capture the leaf-cert Subject CN + SAN DNS names on HTTPS probes.
	// Many self-hosted apps put their hostname in the cert subject; for
	// apps that serve a generic JS shell, the cert is the most reliable
	// identifying signal we have. Self-signed certs land here too — that's
	// fine, we're not validating, just reading the subject text.
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		leaf := resp.TLS.PeerCertificates[0]
		snap.TLSCertCN = leaf.Subject.CommonName
		if len(leaf.DNSNames) > 0 {
			snap.TLSCertSANs = append([]string(nil), leaf.DNSNames...)
		}
	}
	return snap, nil
}

// fetchRoot does a port's GET / in the scheme the port is expected to
// speak. On a TLS-expected port whose TLS handshake fails it retries in
// plain HTTP (an unclaimed Plex has no certificate yet and only answers
// http:// on 32400) and reports plain=true so the rest of the probe
// stays on http://. The plain answer only counts when it's a real page:
// an HTTPS-only server that merely complains about plain HTTP (nginx's
// "400 The plain HTTP request was sent to HTTPS port") keeps the TLS
// failure — the port is open but there's nothing to show.
func fetchRoot(tlsExpected bool, get func(tlsOn bool) (*HTTPSnapshot, error)) (snap *HTTPSnapshot, plain bool, err error) {
	snap, err = get(tlsExpected)
	if err == nil || !tlsExpected {
		return snap, false, err
	}
	p, perr := get(false)
	if perr != nil || p == nil || (p.Status >= 400 && p.Status != 401 && p.Status != 403) {
		return nil, false, err
	}
	return p, true, nil
}

// cachedProbeHTTP wraps a single-host fetch so each (port, scheme, path)
// is requested at most once per host probe. The cache lives in the
// returned closure, so it is scoped to one Probe and discarded with it.
// A failed fetch is cached as that same failure (error, nil snapshot) —
// never as an empty success — so every detector asking for the path
// sees the failure, and nothing outlives the probe.
func cachedProbeHTTP(fetch func(ctx context.Context, port int, path string, tlsOn bool) (*HTTPSnapshot, error), tlsFor func(port int) bool) func(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
	type entry struct {
		once sync.Once
		snap *HTTPSnapshot
		err  error
	}
	var mu sync.Mutex
	cache := map[string]*entry{}
	return func(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
		tlsOn := tlsFor(port)
		scheme := "http"
		if tlsOn {
			scheme = "https"
		}
		key := fmt.Sprintf("%d|%s|%s", port, scheme, path)
		mu.Lock()
		e, ok := cache[key]
		if !ok {
			e = &entry{}
			cache[key] = e
		}
		mu.Unlock()
		e.once.Do(func() {
			e.snap, e.err = fetch(ctx, port, path, tlsOn)
			if e.err == nil && e.snap == nil {
				e.err = fmt.Errorf("discovery: no response for %s %d%s", scheme, port, path)
			}
		})
		return e.snap, e.err
	}
}

// siteIcon is what a scan records about a port's site icon: the picture
// (pageIcon), its icon number, and whether it couldn't be read.
type siteIcon struct {
	dataURL   string
	number    int32
	hasNumber bool
	failed    bool
}

// iconNumber is a site's icon number, the one rule for every hash a scan or
// the address lookup stores or matches: /favicon.ico's hash when it has one
// (Shodan-compatible; the built-in fingerprints rely on it), else the hash of
// the page icon the user sees (pageIconDataURL), else none.
func iconNumber(favicon *HTTPSnapshot, pageIcon string) (int32, bool) {
	if h, ok := faviconHash(favicon); ok {
		return h, true
	}
	if b := dataURLBytes(pageIcon); len(b) > 0 {
		return faviconHashOf(b), true
	}
	return 0, false
}

// siteIcon is port's site icon (pageIconRead) and its icon number
// (iconNumber). /favicon.ico is read as the icon rule reads it (iconHTTP: a
// same-host redirect followed once), so the scan, the look match and the
// address lookup hash the same bytes. Every request is the probe's cached
// one: no extra request, and the same answer however often it is asked.
func (p *Probe) siteIcon(ctx context.Context, port int) siteIcon {
	if p.HTTP == nil {
		return siteIcon{}
	}
	dataURL, failed, unusable := p.pageIconRead(ctx, port)
	fav, ferr := p.iconHTTP(ctx, port, "/favicon.ico")
	if ferr != nil {
		fav = nil
	}
	n, ok := iconNumber(fav, dataURL)
	return siteIcon{dataURL: dataURL, number: n, hasNumber: ok, failed: failed || unusable}
}

// stamp writes the icon into a result's raw_fingerprint: favicon_data_url
// (when there is a picture), favicon_mmh3 (the icon number, when there is
// one) and favicon_failed (when there is no number because an icon request
// failed, or the icon the page declares can't be used, so the row can say
// its icon couldn't be read).
func (s siteIcon) stamp(fp map[string]interface{}) {
	if s.dataURL != "" {
		fp["favicon_data_url"] = s.dataURL
	}
	if s.hasNumber {
		fp["favicon_mmh3"] = s.number
	} else if s.failed {
		fp["favicon_failed"] = true
	}
}

// pageIcon is port's page icon as a data: address by the one favicon rule
// (pageicon.go), or "". The page is the root page, or the page a same-host
// root redirect leads to (the probe's cached request, the one the generic
// web-page check makes for every port that answered: one fixed page per
// port, whatever ran first, so the icon number never depends on the order
// of the checks). At most one
// extra request, the declared icon, and only on the service's own host and
// port; an icon request that redirects is followed once, and only to the same
// host and port (iconHTTP).
func (p *Probe) pageIcon(ctx context.Context, port int) string {
	dataURL, _ := p.pageIconFetched(ctx, port)
	return dataURL
}

// pageIconFetched is pageIcon, and whether an icon request failed (no answer,
// or an answer other than the icon or "not found": see iconFetchFailed). The
// requests are the probe's cached ones, so asking again costs nothing.
func (p *Probe) pageIconFetched(ctx context.Context, port int) (string, bool) {
	dataURL, failed, _ := p.pageIconRead(ctx, port)
	return dataURL, failed
}

// pageIconRead is pageIconFetched, and whether the icon the page declares
// was answered but can't be used (not an image, or too big to keep whole).
func (p *Probe) pageIconRead(ctx context.Context, port int) (dataURL string, failed, unusable bool) {
	if p.HTTP == nil {
		return "", false, false
	}
	page, at := p.HTTPResponses[port], "/"
	if page != nil && page.Status >= 300 && page.Status < 400 {
		if lp := localRedirectPath(page.Headers["location"], p.Host, port); lp != "" {
			if f, err := p.HTTP(ctx, port, lp); err == nil && f != nil {
				page, at = f, lp
			}
		}
	}
	var declared *url.URL
	if pu := scanPageURL(p.Host, port, p.tlsFor(port), at); pu != nil {
		declared = DeclaredPageIcon(page, pu, func() []string {
			if p.Hostname == "" {
				return nil
			}
			return []string{p.Hostname} // the address's name: still fetched from the address
		})
	}
	fetch := func(u *url.URL) *HTTPSnapshot {
		s, err := p.iconHTTP(ctx, port, u.RequestURI())
		failed = failed || iconFetchFailed(s, err)
		if err != nil {
			return nil
		}
		if s != nil && s.Status >= 200 && s.Status < 300 {
			if _, _, whole, ok := iconImage(s); !ok || !whole {
				unusable = true
			}
		}
		return s
	}
	fav, ferr := p.iconHTTP(ctx, port, "/favicon.ico")
	failed = failed || iconFetchFailed(fav, ferr)
	if ferr != nil {
		fav = nil
	}
	return pageIconDataURL(declared, fetch, fav), failed, unusable
}

// iconHTTP fetches an icon path on port (the probe's cached request) and,
// when it answers with a redirect to the same host and port
// (localRedirectPath), fetches that path too: one hop, never another host.
// A redirect elsewhere is returned as it is (a failed icon request).
func (p *Probe) iconHTTP(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
	snap, err := p.HTTP(ctx, port, path)
	if err != nil || snap == nil || snap.Status < 300 || snap.Status >= 400 {
		return snap, err
	}
	if lp := localRedirectPath(snap.Headers["location"], p.Host, port); lp != "" && lp != path {
		return p.HTTP(ctx, port, lp)
	}
	return snap, err
}
