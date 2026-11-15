package discovery

import (
	"net"
	"strings"
)

// One name order for every "new tile from an address" route (the tile
// dialog's lookup, Add to HOPS, Discovery's results):
//  1. a recognised app's name (a detector's or an icon fingerprint's);
//  2. the page's own title, tidied (TidyTitle), unless it is an error page or
//     a placeholder (IsPlaceholderTitle: "Loading..", "React App");
//  3. a host name: the address's own DNS name, else its reverse-DNS name,
//     else a name on its TLS certificate, in a readable form (the first
//     label, capitalised: nas.home.lan → "Nas"; the full name is kept as the
//     detail, for routes that show it);
//  4. only then the address itself.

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
}

// TileName is the name by the order above, its source (NameFromApp,
// NameFromTitle, NameFromHost or NameFromAddress) and, for a host name, the
// full DNS name it was made from.
func TileName(in NameInputs) (name, source, full string) {
	if a := strings.TrimSpace(in.App); a != "" {
		return a, NameFromApp, ""
	}
	if p := in.Page; p != nil && (p.Status < 400 || p.Status == 401 || p.Status == 403) {
		if t := TidyTitle(extractHTMLTitle(p.Body)); t != "" {
			return t, NameFromTitle, ""
		}
	}
	host := strings.TrimSuffix(strings.Trim(strings.TrimSpace(in.Host), "[]"), ".")
	if host != "" && net.ParseIP(host) == nil {
		return NameFromHostname(host), NameFromHost, host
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
			return NameFromHostname(dns), NameFromHost, dns
		}
	}
	return host, NameFromAddress, ""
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
