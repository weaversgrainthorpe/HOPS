package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	5001:  true, // Synology DSM
	8006:  true, // Proxmox VE
	8443:  true, // generic HTTPS alt (UniFi, Portainer HTTPS, …)
	8971:  true, // Frigate HTTPS
	9443:  true, // Portainer
	8043:  true, // TP-Link Omada controller (8088 is its plain-HTTP port)
	10443: true, // Scrypted (11080 is its plain-HTTP port)
	444:   true, // a router's https page beside a reverse proxy on 443 (gatewayPorts)
	4443:  true, // the same (gatewayPorts)
	32400: true, // Plex
}

func isTLSExpectedPort(p int) bool { return tlsExpectedPorts[p] }

// tlsFor reports whether this probe talks HTTPS to port: the port's TLS
// expectation, unless the root fetch found that the port speaks the other
// scheme. Real cases: a fresh (unclaimed) Plex has no certificate yet and
// only answers http:// on 32400, so HTTPS-only probing never saw it; Cockpit
// on 9090 answers http:// only to send visitors to https:// on 9090.
func (p *Probe) tlsFor(port int) bool {
	return isTLSExpectedPort(port) != p.otherScheme[port]
}

// toHTTPSHere: snap, port's plain-HTTP answer, sends visitors to https on
// this same machine and port.
func (p *Probe) toHTTPSHere(snap *HTTPSnapshot, port int) bool {
	if snap == nil || snap.Status < 300 || snap.Status >= 400 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(snap.Headers["location"]))
	return err == nil && u.Scheme == "https" && p.isThisHost(u.Hostname(), port) && originPort(u) == strconv.Itoa(port)
}

// isThisHost: h, a redirect's host, is this machine: its address, its name,
// or the name port answered by.
func (p *Probe) isThisHost(h string, port int) bool {
	h = strings.TrimSuffix(h, ".")
	for _, name := range []string{p.Host, p.Hostname, p.byName[port]} {
		if name != "" && strings.EqualFold(h, strings.TrimSuffix(name, ".")) {
			return true
		}
	}
	return false
}

// fullActivePorts widens the sweep to catch services that no bundled
// detector covers but where the generic HTTP fallback might still
// produce a useful "Web service on X" entry: every port of the light
// scan, then these. Order doesn't matter; the per-host probe loop runs
// them in parallel.
var fullActivePorts = append(slices.Clone(lightActivePorts),
	22, // SSH banner (admin-curated note tile)
	53, // DNS — TCP probe just confirms presence
	88, 110, 111, 139, 143, 389, 445, 465, 514, 515, 587, 631,
	993, 995, 1080, 1194, 1433, 1521,
	2049, 2375, 2376, 2812, // monit
	3306, 3478, 3479, // turn
	5432, 5900, 5984, // CouchDB
	6379, 6443, // Kubernetes API
	7000, 8008, 8009, 8010, 8043, 8086, 8088,
	8200, 8500, 8800, 8888,
	9117, 9200, 9443, 9981,
	10000, 11434, // ollama
	// Web-UI detector ports (v3 batch): Technitium, SD WebUI, ComfyUI,
	// Tdarr, Readarr, Stash, Scrypted, Komga, wg-easy.
	5380, 7860, 8188, 8265, 8787, 9999, 10443, 11080, 25600, 51821,
	25565, // minecraft
	27017, // mongo
	32469,
	51820, // wireguard (probably won't answer TCP but doesn't hurt)
)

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
	return httpClientNamed(timeout, "")
}

// httpClientNamed is httpClient asking for serverName over https (SNI), for
// a server that answers only by name (a reverse proxy on a router); "" asks
// by address, as httpClient does.
func httpClientNamed(timeout time.Duration, serverName string) *http.Client {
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
				ServerName:         serverName,
			},
			ResponseHeaderTimeout: timeout,
		},
	}
}

// tcpConnectProbe attempts a single TCP connection to host:port within
// the configured timeout. Returns true if the dial completed without
// error. Used as the "is anything listening here?" check that replaces a
// dedicated ICMP ping. A variable for tests (a port that never answers).
var tcpConnectProbe = func(ctx context.Context, host string, port int, timeout time.Duration) bool {
	d := dialer(timeout)
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// httpGetProbe issues a single HTTP GET against host:port/path and
// returns a frozen HTTPSnapshot. tls=true selects https://. Returns nil
// if the request fails for any reason (closed connection, timeout,
// non-HTTP responder, etc.) — callers treat that as "not HTTP".
func httpGetProbe(ctx context.Context, host string, port int, path string, tlsOn bool, timeout time.Duration) (*HTTPSnapshot, error) {
	return httpGetProbeAs(ctx, host, port, path, tlsOn, "", timeout)
}

// httpGetProbeAs is httpGetProbe that, over https, asks for serverName (SNI
// and the Host header) while still connecting to host's address; "" asks by
// address.
func httpGetProbeAs(ctx context.Context, host string, port int, path string, tlsOn bool, serverName string, timeout time.Duration) (*HTTPSnapshot, error) {
	if !tlsOn {
		serverName = ""
	}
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
	if serverName != "" {
		req.Host = serverName
		if port != 443 {
			req.Host = net.JoinHostPort(serverName, strconv.Itoa(port))
		}
	}
	// The request's own context: an idle body read (readUntilIdle) ends the
	// request by cancelling it, which closes the connection.
	rctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	req = req.WithContext(rctx)
	client := httpClientNamed(timeout, serverName)
	// The client is this request's alone: its idle connection is closed when
	// the request is done, never left open (Pi Zero tenet).
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	snap := &HTTPSnapshot{
		Status:  resp.StatusCode,
		Headers: make(map[string]string, len(resp.Header)),
	}
	for k, v := range resp.Header {
		if len(v) > 0 {
			snap.Headers[strings.ToLower(k)] = v[0]
		}
	}
	captureCert(snap, resp)
	// An app check's extra path or a root-redirect follow whose status the
	// check rejects without looking at the body (Task 122): the body isn't
	// waited for. A NAS that sends its 404 with no length and then holds the
	// connection open would otherwise cost the whole timeout per path.
	if skipsRejectedBody(ctx) && rejectedPathStatus(resp.StatusCode) {
		snap.BodyNotRead = true
		return snap, nil
	}

	// The body read may fail partway through: what arrived is kept, and the
	// failure with it (BodyErr), so it is said as a page that didn't finish
	// loading, never as an empty one. A body with no length and no chunks
	// ends only when the server closes the connection: one that stops
	// sending for bodyIdle is taken as complete with what arrived, its
	// BodyErr errBodyStalled (the page may be cut).
	if resp.ContentLength < 0 && !slices.Contains(resp.TransferEncoding, "chunked") {
		snap.Body, snap.BodyErr = readUntilIdle(resp.Body, httpBodyReadCap, bodyIdle(timeout), cancel)
	} else {
		snap.Body, snap.BodyErr = io.ReadAll(io.LimitReader(resp.Body, httpBodyReadCap))
	}
	return snap, nil
}

// captureCert records an https answer's leaf certificate names on snap.
func captureCert(snap *HTTPSnapshot, resp *http.Response) {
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
}

// fetchRoot does a port's GET / in the scheme the port is expected to
// speak. On a TLS-expected port whose TLS handshake fails it retries in
// plain HTTP (an unclaimed Plex has no certificate yet and only answers
// http:// on 32400) and reports other=true so the rest of the probe
// stays on http://. The plain answer only counts when it's a real page:
// an HTTPS-only server that merely complains about plain HTTP (nginx's
// "400 The plain HTTP request was sent to HTTPS port", or a redirect to
// https on this same port, toHTTPS) keeps the TLS failure — the port is open
// but there's nothing to show.
//
// On any other port, a plain answer that only sends visitors to https on
// this same port (toHTTPS) is asked again over https: that answer, or its
// failure, is the port's. other: the port speaks the other scheme than expected.
func fetchRoot(tlsExpected bool, get func(tlsOn bool) (*HTTPSnapshot, error), toHTTPS func(*HTTPSnapshot) bool) (snap *HTTPSnapshot, other bool, err error) {
	snap, err = get(tlsExpected)
	if !tlsExpected {
		if err != nil || !toHTTPS(snap) {
			return snap, false, err
		}
		snap, err = get(true)
		return snap, err == nil, err
	}
	if err == nil {
		return snap, false, nil
	}
	p, perr := get(false)
	if perr != nil || p == nil || (p.Status >= 400 && p.Status != 401 && p.Status != 403) || toHTTPS(p) {
		return nil, false, err
	}
	return p, true, nil
}

// probeCache is the HTTP cache of one host probe: each (port, scheme, path) is
// requested at most once, and the cache is discarded with the probe. A failed
// fetch is cached as that same failure (error, nil snapshot), never as an
// empty success, so every detector asking for the path sees the failure; a
// fetch that failed because the caller's context ended is not kept. Detectors run side by side
// (detectorConcurrency), so it is safe for concurrent use, and a request in
// flight is shared: a second detector asking for the same port and path
// waits for the first one's answer rather than asking again.
type probeCache struct {
	fetch  func(ctx context.Context, port int, path string, tlsOn bool) (*HTTPSnapshot, error)
	tlsFor func(port int) bool
	mu     sync.Mutex
	cache  map[string]*probeCacheEntry
}

type probeCacheEntry struct {
	once sync.Once
	snap *HTTPSnapshot
	err  error
}

// errNotAsked: get with ask=false found no request for this path, so none
// was made.
var errNotAsked = errors.New("discovery: HOPS didn't ask for this page")

func newProbeCache(fetch func(ctx context.Context, port int, path string, tlsOn bool) (*HTTPSnapshot, error), tlsFor func(port int) bool) *probeCache {
	return &probeCache{fetch: fetch, tlsFor: tlsFor, cache: map[string]*probeCacheEntry{}}
}

// get is the answer for (port, path): the cached one, the one in flight,
// or (ask) a new request. With ask false and nothing cached or in flight,
// it makes no request and returns errNotAsked.
func (c *probeCache) get(ctx context.Context, port int, path string, ask bool) (*HTTPSnapshot, error) {
	tlsOn := c.tlsFor(port)
	scheme := "http"
	if tlsOn {
		scheme = "https"
	}
	// The part after "#" never reaches the server ("/guacamole/#/" asks for
	// "/guacamole/"), so it isn't part of the key: one request for both.
	asked, _, _ := strings.Cut(path, "#")
	key := fmt.Sprintf("%d|%s|%s", port, scheme, asked)
	c.mu.Lock()
	e, ok := c.cache[key]
	if !ok {
		if !ask {
			c.mu.Unlock()
			return nil, errNotAsked
		}
		e = &probeCacheEntry{}
		c.cache[key] = e
	}
	c.mu.Unlock()
	// The first caller's context decides how the request is made, and every
	// later caller gets that same answer: a 4xx/5xx an app check asked for
	// with withRejectedBodySkipped has no body (BodyNotRead). Every reader
	// rejects those statuses before looking at a body; a reader that needs a
	// 404's body must check BodyNotRead (Task 122).
	e.once.Do(func() {
		e.snap, e.err = c.fetch(ctx, port, path, tlsOn)
		if e.err == nil && e.snap == nil {
			e.err = fmt.Errorf("discovery: no response for %s %d%s", scheme, port, path)
		}
	})
	// A request cut short because the caller's own time ran out says
	// nothing about the server: it isn't kept, so a later caller with
	// time left (the fallback's own deadline, Task 118) asks again.
	if e.err != nil && ctx.Err() != nil {
		c.mu.Lock()
		if c.cache[key] == e {
			delete(c.cache, key)
		}
		c.mu.Unlock()
	}
	return e.snap, e.err
}

// pageIcon is port's page icon (its address and picture) by the one favicon rule
// (pageicon.go), or none. The page is the root page, or the page a same-host
// root redirect leads to (the probe's cached request, the one the generic
// web-page check makes for every port that answered: one fixed page per
// port, whatever ran first, so the icon never depends on the order of the
// checks). At most one
// extra request, the declared icon, and only on the service's own host and
// port; an icon request that redirects is followed once, and only to the same
// host and port (iconHTTP).
func (p *Probe) pageIcon(ctx context.Context, port int) FoundIcon {
	if p.HTTP == nil {
		return FoundIcon{}
	}
	page, at := p.HTTPResponses[port], "/"
	if page != nil && page.Status >= 300 && page.Status < 400 {
		if lp := p.redirectPath(page.Headers["location"], port); lp != "" {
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
	// A site with no icon, or one HOPS can't read, simply has no picture:
	// the row's placeholder says "This site has no icon" (Task 114).
	fetch := func(u *url.URL) *HTTPSnapshot {
		s, err := p.iconHTTP(ctx, port, u.RequestURI())
		if err != nil {
			return nil // nsf: allow By the owner's ruling (Task 114), a site whose icon can't be read has no picture, and its row says so.
		}
		return s
	}
	fav, ferr := p.iconHTTP(ctx, port, "/favicon.ico")
	if ferr != nil {
		fav = nil
	}
	return pagePicture(declared, fetch, scanPageURL(p.Host, port, p.tlsFor(port), "/favicon.ico"), fav)
}

// redirectPath is localRedirectPath for this probe's host: a Location on
// its address, or on the name the port answered by (byName), with the same
// port.
func (p *Probe) redirectPath(loc string, port int) string {
	if lp := localRedirectPath(loc, p.Host, port); lp != "" {
		return lp
	}
	if name := p.byName[port]; name != "" {
		return localRedirectPath(loc, name, port)
	}
	return ""
}

// iconHTTP fetches an icon path on port (the probe's cached request) and,
// when it answers with a redirect to the same host and port
// (localRedirectPath), fetches that path too: one hop, never another host.
// A redirect elsewhere is returned as it is (a failed icon request).
func (p *Probe) iconHTTP(ctx context.Context, port int, path string) (*HTTPSnapshot, error) {
	snap, err := p.pathHTTP(ctx, port, path)
	if err != nil || snap == nil || snap.Status < 300 || snap.Status >= 400 {
		return snap, err
	}
	if lp := p.redirectPath(snap.Headers["location"], port); lp != "" && lp != path {
		return p.pathHTTP(ctx, port, lp)
	}
	return snap, err
}

// rejectedPathStatus: an answer an app check's extra path or a root-redirect
// follow is rejected on without its body being looked at (matchPort,
// followRootRedirect): a 4xx other than 401/403 (sign-in pages are judged),
// or a 5xx. Many servers echo the path asked for in their 404 page, so its
// body could make any check match.
func rejectedPathStatus(status int) bool {
	return status >= 400 && status != http.StatusUnauthorized && status != http.StatusForbidden
}

type skipRejectedBodyKey struct{}

// withRejectedBodySkipped marks a request as one whose body isn't read when
// its status is rejectedPathStatus (Task 122). The snapshot then has
// BodyNotRead set. Only app checks' extra paths and root-redirect follows
// ask for this; GET /, the generic web-page check and icons read bodies.
func withRejectedBodySkipped(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipRejectedBodyKey{}, true)
}

func skipsRejectedBody(ctx context.Context) bool {
	on, _ := ctx.Value(skipRejectedBodyKey{}).(bool)
	return on
}

// bodyIdleDefault: how long a body with no length may stop sending when no
// per-request timeout is given.
const bodyIdleDefault = 500 * time.Millisecond

// bodyIdle is how long a body with no length may stop sending before what
// arrived is taken as the whole of it (Task 122): half the per-request
// timeout, so 500 ms at the default 1 s. It follows the user's timeout
// setting (Settings › Discovery), so raising the timeout for a slow network
// really gives a slow page more time, as the "it took too long" reason and
// the setting's own advice say.
func bodyIdle(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return bodyIdleDefault
	}
	return timeout / 2
}

// errBodyStalled: a body with no length stopped sending, so HOPS took what
// had arrived as the page. It may be cut: a failure to finish, never an
// empty page (WebPageProblem judges what arrived).
var errBodyStalled = errors.New("discovery: the page stopped arriving before the server ended it")

// readUntilIdle reads r up to max bytes, until it ends or sends nothing for
// idle. When it goes quiet, stop ends the request (its context) and what
// arrived is returned with errBodyStalled. Any other failure is returned as
// it is, with what arrived.
func readUntilIdle(r io.Reader, max int64, idle time.Duration, stop func()) ([]byte, error) {
	var stalled atomic.Bool
	t := time.AfterFunc(idle, func() {
		stalled.Store(true)
		stop()
	})
	defer t.Stop()
	lr := io.LimitReader(r, max)
	var body []byte
	chunk := make([]byte, 4096)
	for {
		// The timer may fire in the instant a Read returns data, or together
		// with the client's own timeout: either way the answer is said as
		// stalled, which is honest ("may be cut"), and a stall isn't counted
		// toward stopping the port.
		n, err := lr.Read(chunk)
		body = append(body, chunk[:n]...)
		if err == io.EOF {
			return body, nil
		}
		if err != nil {
			if stalled.Load() {
				return body, errBodyStalled
			}
			return body, err
		}
		if n > 0 {
			t.Reset(idle)
		}
	}
}
