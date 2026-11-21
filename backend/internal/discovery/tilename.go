package discovery

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// One name order for every "new tile from an address" route (the tile
// dialog's lookup, Add to HOPS, Discovery's results):
//  1. a recognised app's name (a detector's);
//  2. the page's own title, tidied (TidyTitle), unless it is an error page or
//     a placeholder (IsPlaceholderTitle: "Loading..", "React App"). An error
//     page is a 4xx or 5xx answer other than 401 and 403, whose title is never
//     used. A sign-in page (401, 403) keeps a real title ("Sign in · Gitea"),
//     but never one that is only a status phrase (IsStatusPhraseTitle: Task
//     110, sites behind an nginx 401 were named "401 Authorization
//     Required"), and no answer's status-phrase title is ever a name;
//  3. a host name: the address's own DNS name, else its reverse-DNS name,
//     else a name on its TLS certificate: its first label, spelt as the
//     host spells it (home_assistant.internal → "home_assistant"; the full
//     name is kept as the detail, for routes that show it);
//  4. only then the address itself.
//
// A name from the host or the address names the machine, not the app, so it
// says the port too (Task 114): "home_assistant (port 1880)", "172.16.0.11
// (port 8000)". It no longer reads like a claim that the site is that app.

// NameFromAddress: the name is the address (an IP), nothing better was known.
const NameFromAddress = "address"

// NameInputs is what a route knows about an address.
type NameInputs struct {
	// App is a recognised app's name ("" when none).
	App string
	// Page is the page fetched at the address (nil when none).
	Page *HTTPSnapshot
	// Host is the address's host: a DNS name or an IP.
	Host string
	// ReverseNames gives the address's reverse-DNS names; called only when
	// needed (it may do a lookup). Nil: none.
	ReverseNames func() []string
	// Port is the site's port (the scheme's default when the address names
	// none), said after a name from the host or the address; 0: not said.
	Port int
}

// TileName is the name by the order above, its source (NameFromApp,
// NameFromTitle, NameFromHost or NameFromAddress) and, for a host name, the
// full DNS name it was made from.
func TileName(in NameInputs) (name, source, full string) {
	if a := strings.TrimSpace(in.App); a != "" {
		return a, NameFromApp, ""
	}
	if p := in.Page; p != nil && (p.Status < 400 || p.Status == 401 || p.Status == 403) {
		if t := TidyTitle(extractHTMLTitle(p.Body)); t != "" && !IsStatusPhraseTitle(t) {
			return t, NameFromTitle, ""
		}
	}
	host := strings.TrimSuffix(strings.Trim(strings.TrimSpace(in.Host), "[]"), ".")
	if host != "" && net.ParseIP(host) == nil {
		return withPort(NameFromHostname(host), in.Port), NameFromHost, displayHost(host)
	}
	var candidates []string
	if in.ReverseNames != nil {
		candidates = append(candidates, in.ReverseNames()...)
	}
	if p := in.Page; p != nil {
		candidates = append(candidates, p.TLSCertCN)
		candidates = append(candidates, p.TLSCertSANs...)
	}
	for _, c := range candidates {
		if dns := usableDNSName(c, host); dns != "" {
			return withPort(NameFromHostname(dns), in.Port), NameFromHost, displayHost(dns)
		}
	}
	return withPort(host, in.Port), NameFromAddress, ""
}

// displayHost is a host name for showing: punycode labels decoded
// (xn--mnchen-3ya.lan → münchen.lan); a label that can't be decoded stays
// as it is.
func displayHost(h string) string {
	if !strings.Contains(strings.ToLower(h), "xn--") {
		return h
	}
	labels := strings.Split(h, ".")
	for i, l := range labels {
		if len(l) > 4 && strings.EqualFold(l[:4], "xn--") {
			if u, ok := punycodeDecode(strings.ToLower(l[4:])); ok {
				labels[i] = u
			}
		}
	}
	return strings.Join(labels, ".")
}

// punycodeDecode decodes one punycode label (RFC 3492, without "xn--").
// Shown only, never used to connect.
func punycodeDecode(in string) (string, bool) {
	const (
		base, tMin, tMax, skew, damp = 36, 1, 26, 38, 700
		initialBias, initialN        = 72, 128
	)
	if len(in) > 63 {
		return "", false
	}
	var out []rune
	pos := 0
	if i := strings.LastIndexByte(in, '-'); i >= 0 {
		for _, r := range in[:i] {
			if r >= 0x80 {
				return "", false
			}
			out = append(out, r)
		}
		pos = i + 1
	}
	adapt := func(delta, numPoints int, first bool) int {
		if first {
			delta /= damp
		} else {
			delta /= 2
		}
		delta += delta / numPoints
		k := 0
		for delta > ((base-tMin)*tMax)/2 {
			delta /= base - tMin
			k += base
		}
		return k + (base-tMin+1)*delta/(delta+skew)
	}
	n, bias, i := initialN, initialBias, 0
	for pos < len(in) {
		oldi, w := i, 1
		for k := base; ; k += base {
			if pos >= len(in) {
				return "", false
			}
			c := in[pos]
			pos++
			var digit int
			switch {
			case c >= 'a' && c <= 'z':
				digit = int(c - 'a')
			case c >= '0' && c <= '9':
				digit = int(c-'0') + 26
			default:
				return "", false
			}
			i += digit * w
			if i > 1<<24 {
				return "", false
			}
			t := k - bias
			if t < tMin {
				t = tMin
			} else if t > tMax {
				t = tMax
			}
			if digit < t {
				break
			}
			w *= base - t
		}
		bias = adapt(i-oldi, len(out)+1, oldi == 0)
		n += i / (len(out) + 1)
		i %= len(out) + 1
		if n > 0x10FFFF {
			return "", false
		}
		out = append(out[:i], append([]rune{rune(n)}, out[i:]...)...)
		i++
	}
	return string(out), true
}

// withPort is a machine's name with the site's port: "nas (port 8080)".
func withPort(name string, port int) string {
	if port <= 0 || name == "" {
		return name
	}
	return fmt.Sprintf("%s (port %d)", name, port)
}

// URLPort is u's port, or its scheme's default (80, 443).
func URLPort(u *url.URL) int {
	if p, err := strconv.Atoi(u.Port()); err == nil {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return 443
	}
	return 80
}

// usableDNSName is c as a DNS name worth naming a tile after, or "": not an
// IP, not the address itself, not a wildcard (*.example.lan names the
// domain, not the device), not "localhost", not a Kubernetes default.
func usableDNSName(c, ip string) string {
	c = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(c)), ".")
	switch {
	case strings.Contains(c, "*"):
		// A wildcard names a domain, not this device: every device with the
		// homelab's *.home.lan certificate would be called "Home".
		return ""
	case c == "", c == ip, c == "localhost", strings.HasPrefix(c, "localhost."):
		return ""
	case net.ParseIP(c) != nil:
		return ""
	case strings.HasPrefix(c, "kubernetes"), strings.HasPrefix(c, "kube-apiserver"):
		return ""
	}
	return c
}

// placeholderTitles are page titles that name no app: a single-page app's
// title before its script runs, a framework's starter title, a web server's
// default page. Compared lower-case, after trailing dots, "…" and "!" are
// trimmed. The one list for every route (TileName).
var placeholderTitles = map[string]bool{
	"loading":            true,
	"react app":          true,
	"vite app":           true,
	"vue app":            true,
	"svelte app":         true,
	"vite + react":       true,
	"vite + react + ts":  true,
	"vite + vue":         true,
	"vite + vue + ts":    true,
	"vite + svelte":      true,
	"vite + svelte + ts": true,
	"welcome to nginx":   true,
	"document":           true,
	"untitled":           true,
	"untitled document":  true,
	"home":               true,
}

// IsPlaceholderTitle: the title names no app (placeholderTitles, a directory
// listing "Index of /…", or empty or only dots), so a tile is named by the
// next step of the name order instead.
func IsPlaceholderTitle(t string) bool {
	n := strings.ToLower(strings.TrimSpace(t))
	n = strings.TrimRight(n, ".…! \t")
	return n == "" || placeholderTitles[n] || strings.HasPrefix(n, "index of /")
}

// statusCodeTitle: a title that starts with an error status code ("401
// Authorization Required", "404 - Not Found", "Error 502", "HTTP 503").
var statusCodeTitle = regexp.MustCompile(`^(?:http\s*|error\s*)?[45]\d\d(?:\s|$|[-:–—.])`)

// statusPhrases are HTTP reason phrases a page may use alone as its title.
var statusPhrases = map[string]bool{
	"bad request": true, "unauthorized": true, "authorization required": true, "forbidden": true,
	"not found": true, "method not allowed": true, "request timeout": true, "too many requests": true,
	"internal server error": true, "bad gateway": true, "service unavailable": true, "gateway timeout": true,
	"gateway time-out": true, "error": true,
}

// IsStatusPhraseTitle: the title is only an HTTP status ("401 Authorization
// Required", "403 Forbidden", "404 Not Found", "502 Bad Gateway", "Not
// Found"), never an app's name.
func IsStatusPhraseTitle(t string) bool {
	n := strings.ToLower(strings.TrimSpace(t))
	n = strings.TrimRight(n, ".…! \t")
	return statusCodeTitle.MatchString(n) || statusPhrases[n]
}
