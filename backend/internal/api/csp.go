package api

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Browser security headers.
//
// The Content-Security-Policy for the app's own pages and API responses. Each
// directive is a deliberate decision:
//
//   - script-src 'self' + the sha256 hash of each inline <script> in the SPA's
//     index.html (SvelteKit's hydration bootstrap). No 'unsafe-inline', no
//     'unsafe-eval': an injected <script> or event-handler attribute does not
//     run. The hash is computed from the index.html actually served, so a
//     rebuild of the UI can never leave the policy out of step with it.
//   - style-src 'self' 'unsafe-inline': Svelte renders style="" attributes
//     (and the icon library's SVGs carry them), which CSP cannot hash. Inline
//     style cannot run script; this is the accepted residual risk.
//   - img-src 'self' data: (+ this HOPS's own host at another port, below):
//     the owner's ruling (Task 166): every picture HOPS draws is HOPS's own
//     copy, and "there is to be no linking to urls for image of any kind
//     other than when the url is specified to download from". An icon or
//     background HOPS couldn't copy is drawn as a placeholder by the page; this
//     is the backstop that blocks any address that slips through. From address
//     previews are data: pictures the HOPS server fetched, and Iconify icons
//     load through connect-src, so neither needs an outside image source. No
//     blob: (the app never renders blob images; blobs are only downloaded).
//     The one other source (owner, 2026-11-25): the host the page was opened
//     at, on HOPS's port in use and, only while a port change waits for its
//     restart, the saved new port (http and https), never any other port:
//     Settings › Global's Restart HOPS waits for the new start's restart probe
//     picture at the new port (restartHops.ts waitForAddress). That is this
//     HOPS's own machine. A port saved after the page loaded isn't in that
//     page's policy, and neither is any port for an IPv6 or unusual host: then
//     Restart HOPS restarts without checking and says to open the new address,
//     with the link (never "hasn't been seen answering").
//   - connect-src 'self' + the Iconify API and its two fallback hosts (the
//     online icon fallback in @iconify/svelte). SSH script tiles go through
//     HOPS itself ('self'), never to the viewer's own computer, so nothing on
//     127.0.0.1 is allowed. Nothing else may be fetched, so injected markup cannot exfiltrate data
//     by XHR/fetch to any other host.
//   - frame-src http: https: — iframe tiles open the admin's own service URLs,
//     on any host, http or https. data:, blob: and javascript: frames are not
//     allowed.
//   - frame-ancestors 'self' (and X-Frame-Options SAMEORIGIN for old
//     browsers): HOPS may frame itself but no other site may frame HOPS
//     (clickjacking).
//   - object-src 'none', base-uri 'self', form-action 'self'.
//
// Asset routes (uploaded icons/backgrounds, presets, dashboard icons) replace
// this with the much stricter setAssetCSP sandbox policy.
const (
	cspImgSrc        = "img-src 'self' data:"
	cspScriptSrcBase = "script-src 'self'"
	cspRest          = "; style-src 'self' 'unsafe-inline'" +
		"; " + cspImgSrc +
		"; font-src 'self' data:" +
		"; connect-src 'self' https://api.iconify.design https://api.simplesvg.com https://api.unisvg.com" +
		"; frame-src http: https:" +
		"; worker-src 'self'" +
		"; manifest-src 'self'" +
		"; object-src 'none'" +
		"; base-uri 'self'" +
		"; form-action 'self'" +
		"; frame-ancestors 'self'"
)

// inlineScriptRe matches <script ...>body</script>; group 1 is the attribute
// text, group 2 the body.
var inlineScriptRe = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)

// scriptSrcAttrRe spots a src attribute (an external script, not hashed).
var scriptSrcAttrRe = regexp.MustCompile(`(?i)(^|\s)src\s*=`)

// inlineScriptHashes returns the CSP source expression ('sha256-...') for
// every inline script (no src attribute) in html.
func inlineScriptHashes(html []byte) []string {
	var out []string
	for _, m := range inlineScriptRe.FindAllSubmatch(html, -1) {
		if scriptSrcAttrRe.Match(m[1]) {
			continue
		}
		sum := sha256.Sum256(m[2])
		out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return out
}

// appContentSecurityPolicy builds the app CSP, allowing exactly the inline
// scripts present in indexHTML.
func appContentSecurityPolicy(indexHTML []byte) string {
	script := cspScriptSrcBase
	if hashes := inlineScriptHashes(indexHTML); len(hashes) > 0 {
		script += " " + strings.Join(hashes, " ")
	}
	return "default-src 'self'; " + script + cspRest
}

// cspHostRe is a host name or IPv4 address that may be written into a CSP source as it is.
var cspHostRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,62})(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,62}))*$`)

// withOwnHostImages adds, to csp's img-src, the host the request was made to on each of ports (http
// and https; see the img-src note above). A host that isn't a plain name or IPv4 address (IPv6,
// anything odd), or a port that isn't 1–65535, adds nothing.
func withOwnHostImages(csp string, req *http.Request, ports []int) string {
	host := req.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if len(host) > 253 || !cspHostRe.MatchString(host) {
		return csp
	}
	var add []string
	seen := map[int]bool{}
	for _, p := range ports {
		if p < 1 || p > 65535 || seen[p] {
			continue
		}
		seen[p] = true
		add = append(add, fmt.Sprintf("http://%s:%d https://%s:%d", host, p, host, p))
	}
	if len(add) == 0 {
		return csp
	}
	return strings.Replace(csp, cspImgSrc, cspImgSrc+" "+strings.Join(add, " "), 1)
}

// imgSrcPorts are the ports withOwnHostImages allows: the one HOPS listens on now and, while a saved
// port change waits for its restart, the saved one.
func (r *Router) imgSrcPorts() []int {
	saved := r.settings.GetInt(settings.KeyServerPort)
	ports := []int{}
	if v, ok := r.inUseValue(settings.KeyServerPort); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			ports = append(ports, n)
		}
	}
	return append(ports, saved)
}

// restartPortWaiting is the saved port when it differs from the one in use (a change waiting for its
// restart), else 0.
func (r *Router) restartPortWaiting() int {
	saved := r.settings.GetInt(settings.KeyServerPort)
	if v, ok := r.inUseValue(settings.KeyServerPort); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n != saved {
			return saved
		}
	}
	return 0
}

// imgSrcDirective is csp's img-src directive ("" when it has none).
func imgSrcDirective(csp string) string {
	for _, d := range strings.Split(csp, ";") {
		if f := strings.Fields(d); len(f) > 0 && f[0] == "img-src" {
			return strings.TrimSpace(d)
		}
	}
	return ""
}

// setSecurityHeaders sets every browser security header on a response.
//
// Referrer-Policy is same-origin: HOPS's own requests keep the referrer, but
// nothing (dashboard names in the URL, the admin paths) leaks to the services
// tiles link to, nor to the Iconify CDN. Permissions-Policy turns off the
// powerful features HOPS never uses, for HOPS and for anything it frames.
func setSecurityHeaders(w http.ResponseWriter, csp string) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-XSS-Protection", "0")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), serial=(), hid=(), bluetooth=()")
}

// spaIndexHTML reads the index.html the router will serve (the embedded build; in a
// -tags dev build, the --frontend directory when set). A missing
// index.html (a Go test build without the UI) yields an empty policy hash
// list; that is logged, not hidden, since a real build would then fail to
// boot its UI.
func (r *Router) spaIndexHTML() []byte {
	if b, ok := devSPAIndexHTML(); ok {
		return b
	}
	b, err := fs.ReadFile(spaFS, "index.html")
	if err != nil {
		slog.Warn("CSP: embedded UI has no index.html; inline scripts will be blocked", "component", "http", "error", err)
	}
	return b
}
