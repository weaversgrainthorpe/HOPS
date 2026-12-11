package discovery

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
)

// One favicon rule for every "new tile from an address" route (the tile
// dialog's lookup, Add to HOPS and Discovery's scan):
//
//  1. the icon the page itself declares (<link rel="icon">, "shortcut icon",
//     "apple-touch-icon", "mask-icon"), the best one for a tile by size and
//     format (bestDeclaredIcon), read from the page already fetched for its
//     title: no second page fetch, and at most one extra request (the icon
//     itself), only when the page declares one;
//  2. else /favicon.ico.
//
// A declared icon is only taken from the page's own origin: the same scheme
// and port, and the page's host or one of its known names (the scan's host
// name for the address, the lookup's reverse-DNS names). The icon is always
// fetched from the address the page came from, never a re-resolved name: the
// scan never leaves the service it probes, and a page cannot point the server
// at another address. Both routes read icons from the same amount of the page
// (the scan's httpBodyReadCap), so they give the same answer. Every icon passes one acceptance test
// (iconImage) and is shown or saved only when whole (at most faviconReadCap).

// maxIconLinks bounds how many <link> tags a page's icons are chosen from.
const maxIconLinks = 64

// declaredIcon is one <link> icon a page declares.
type declaredIcon struct {
	url   *url.URL
	mask  bool // rel="mask-icon": a one-colour pinned-tab shape
	kind  string
	size  int // the largest side in sizes=; 0 unknown; scalableSize for "any"
	order int
}

const scalableSize = 1 << 16

// Icon kinds, by type= or the address's extension.
const (
	iconSVG    = "svg"
	iconICO    = "ico"
	iconRaster = "raster" // PNG, GIF, JPEG, WebP, or an unknown format
)

// DeclaredPageIcon is the best icon the page declares for a tile (rule 1
// above), or nil: the page is not a usable page, declares none on its own
// origin, or declares only /favicon.ico itself (rule 2 fetches that anyway).
// pageURL is the address the page was fetched from (relative links resolve
// against it, or against the page's <base href>).
//
// names gives the other host names the page's address is known by (nil: none);
// it is only asked when the page links an icon on another host name.
func DeclaredPageIcon(page *HTTPSnapshot, pageURL *url.URL, names func() []string) *url.URL {
	if page == nil || pageURL == nil || (page.Status >= 400 && page.Status != 401 && page.Status != 403) {
		return nil
	}
	body := page.Body
	if len(body) > httpBodyReadCap {
		body = body[:httpBodyReadCap] // what a scan reads: the same answer from every route
	}
	icons := pageIconLinks(body, pageURL, newHostMatcher(pageURL, names))
	best := bestDeclaredIcon(icons)
	if best == nil {
		return nil
	}
	if best.url.Path == "/favicon.ico" && best.url.RawQuery == "" {
		return nil
	}
	return best.url
}

// pageIconLinks reads the icon <link>s in a page's head that are on the
// page's own origin, in document order.
func pageIconLinks(body []byte, pageURL *url.URL, sameHost func(string) bool) []declaredIcon {
	base := pageURL
	var out []declaredIcon
	links := 0
	z := xhtml.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			return out
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
		case xhtml.EndTagToken:
			if name, _ := z.TagName(); string(name) == "head" {
				return out
			}
			continue
		default:
			continue
		}
		name, hasAttr := z.TagName()
		switch string(name) {
		case "body":
			return out
		case "base", "link":
		default:
			continue
		}
		attrs := map[string]string{}
		for hasAttr {
			var k, v []byte
			k, v, hasAttr = z.TagAttr()
			if _, seen := attrs[string(k)]; !seen {
				attrs[string(k)] = string(v)
			}
		}
		if string(name) == "base" {
			if b, err := pageURL.Parse(strings.TrimSpace(attrs["href"])); err == nil && attrs["href"] != "" && sameOrigin(b, pageURL, sameHost) {
				base = b
			}
			continue
		}
		if links++; links > maxIconLinks {
			return out
		}
		mask, ok := iconRel(attrs["rel"])
		href := strings.TrimSpace(attrs["href"])
		if !ok || href == "" || strings.HasPrefix(strings.ToLower(href), "data:") {
			continue
		}
		u, err := base.Parse(href)
		if err != nil || !sameOrigin(u, pageURL, sameHost) {
			continue
		}
		u.Fragment, u.User = "", nil
		u.Host = pageURL.Host // fetched from the page's own address, never a re-resolved name
		out = append(out, declaredIcon{
			url:   u,
			mask:  mask,
			kind:  iconKind(attrs["type"], u.Path),
			size:  iconSize(attrs["sizes"], attrs["rel"]),
			order: len(out),
		})
	}
}

// iconRel: whether rel names an icon, and whether it is only a mask-icon.
func iconRel(rel string) (mask, ok bool) {
	plain := false
	for _, tok := range strings.Fields(strings.ToLower(rel)) {
		switch tok {
		case "icon", "apple-touch-icon", "apple-touch-icon-precomposed":
			plain = true
		case "mask-icon":
			mask = true
		}
	}
	return mask && !plain, plain || mask
}

func iconKind(typ, p string) string {
	t := strings.ToLower(strings.TrimSpace(typ))
	switch {
	case strings.Contains(t, "svg"):
		return iconSVG
	case strings.Contains(t, "icon"): // image/x-icon, image/vnd.microsoft.icon
		return iconICO
	case t != "":
		return iconRaster
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".svg":
		return iconSVG
	case ".ico":
		return iconICO
	}
	return iconRaster
}

// iconSize is the largest side sizes= names ("32x32 192x192" → 192, "any" →
// scalable), else an apple-touch-icon's usual 180, else 0 (unknown).
func iconSize(sizes, rel string) int {
	best := 0
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		if s == "any" {
			return scalableSize
		}
		w, h, ok := strings.Cut(s, "x")
		if !ok {
			continue
		}
		wi, err1 := strconv.Atoi(w)
		hi, err2 := strconv.Atoi(h)
		if err1 != nil || err2 != nil || wi <= 0 || hi <= 0 {
			continue
		}
		best = max(best, wi, hi)
	}
	if best == 0 && strings.Contains(strings.ToLower(rel), "apple-touch-icon") {
		return 180
	}
	return best
}

// iconTier ranks an icon for a tile, best first: an SVG or a raster of at
// least 64 px; a raster of unknown size; an ICO; a small raster; a mask-icon
// (one colour, last).
func iconTier(d declaredIcon) int {
	switch {
	case d.mask:
		return 4
	case d.kind == iconSVG, d.kind == iconRaster && d.size >= 64:
		return 0
	case d.kind == iconRaster && d.size == 0:
		return 1
	case d.kind == iconICO:
		return 2
	default:
		return 3
	}
}

// bestDeclaredIcon picks the icon for a tile: the best tier; inside the top
// tier an SVG, then the smallest raster of at least 64 px (enough for a tile,
// least to fetch); a small raster, the largest; else the first declared.
func bestDeclaredIcon(icons []declaredIcon) *declaredIcon {
	var best *declaredIcon
	better := func(a, b declaredIcon) bool {
		ta, tb := iconTier(a), iconTier(b)
		if ta != tb {
			return ta < tb
		}
		switch ta {
		case 0:
			if (a.kind == iconSVG) != (b.kind == iconSVG) {
				return a.kind == iconSVG
			}
			if a.size != b.size {
				return a.size < b.size
			}
		case 3:
			if a.size != b.size {
				return a.size > b.size
			}
		}
		return a.order < b.order
	}
	for i := range icons {
		if best == nil || better(icons[i], *best) {
			best = &icons[i]
		}
	}
	return best
}

// sameOrigin: same scheme and port (default ports filled in), and a host
// sameHost accepts.
func sameOrigin(a, b *url.URL, sameHost func(string) bool) bool {
	if a == nil || b == nil || (a.Scheme != "http" && a.Scheme != "https") {
		return false
	}
	return a.Scheme == b.Scheme && originPort(a) == originPort(b) && sameHost(a.Hostname())
}

// newHostMatcher accepts the page's own host, and the names its address is
// known by (asked once, only for another host).
func newHostMatcher(pageURL *url.URL, names func() []string) func(string) bool {
	norm := func(h string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".") }
	own := norm(pageURL.Hostname())
	var known map[string]bool
	return func(h string) bool {
		h = norm(h)
		if h == own {
			return true
		}
		if h == "" || names == nil {
			return false
		}
		if known == nil {
			known = map[string]bool{}
			for _, n := range names() {
				if n = norm(n); n != "" {
					known[n] = true
				}
			}
		}
		return known[h]
	}
}

func originPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// faviconURLFor is /favicon.ico on the page's origin.
func faviconURLFor(pageURL *url.URL) *url.URL {
	return &url.URL{Scheme: pageURL.Scheme, Host: pageURL.Host, Path: "/favicon.ico"}
}

// iconImage is the one acceptance test for a fetched icon: a 2xx answer of at
// least 32 bytes that is an image (by Content-Type; sniffed when that is
// missing or application/octet-stream) whose bytes are no picture of a kind
// an icon can't be (iconKindBytes). body is cut to faviconReadCap (what
// is hashed); whole says the icon fit, and only a whole icon is shown or
// saved.
func iconImage(snap *HTTPSnapshot) (contentType string, body []byte, whole, ok bool) {
	if snap == nil || snap.Status < 200 || snap.Status >= 300 || len(snap.Body) < 32 {
		// An empty or 1-byte 200 is a placeholder, not an icon.
		return "", nil, false, false
	}
	body, whole = snap.Body, len(snap.Body) <= faviconReadCap
	if !whole {
		body = body[:faviconReadCap]
	}
	ct := snap.Headers["content-type"]
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "" || ct == "application/octet-stream" {
		ct = guessFaviconContentType(body)
	}
	if !strings.HasPrefix(ct, "image/") {
		// Probably an HTML 404 page served with a 200.
		return "", nil, false, false
	}
	if !iconKindBytes(body) {
		// Its bytes are a picture no icon can be (a BMP, say), whatever its type says: not the page's icon, so
		// never held for Add (which would have to leave it out) nor offered.
		return "", nil, false, false
	}
	return ct, body, whole, true
}

// iconKindBytes is false for bytes that are a picture of a kind no icon can be (a BMP, a TIFF…), told from the
// bytes; a PNG, JPEG, GIF, WebP or ICO is true, and so is text (an SVG is text: Add's door checks it is one).
func iconKindBytes(b []byte) bool {
	switch t := http.DetectContentType(b); {
	case t == "image/png", t == "image/jpeg", t == "image/gif", t == "image/webp", t == "image/x-icon",
		t == "image/vnd.microsoft.icon":
		return true
	case strings.HasPrefix(t, "image/"), strings.HasPrefix(t, "video/"), strings.HasPrefix(t, "audio/"):
		return false
	}
	return true
}

// FoundIcon is a page's own icon a scan fetched: the address it came from, and its picture (empty: none).
type FoundIcon struct {
	URL         string
	ContentType string
	Body        []byte
}

// DataURL is the picture as a data: address ("" when there is none).
func (f FoundIcon) DataURL() string {
	if len(f.Body) == 0 {
		return ""
	}
	return FaviconDataURL(f.ContentType, f.Body)
}

// pagePicture is the page's own icon by the rule above: declared (when not
// nil) is fetched with fetch (one request) and used when it is a whole image;
// else the /favicon.ico answer favicon, fetched from faviconAt; else none.
// A declared icon that is not used is logged with why (at Debug), so "why the
// generic glyph?" can be answered from the log.
func pagePicture(declared *url.URL, fetch func(*url.URL) *HTTPSnapshot, faviconAt *url.URL, favicon *HTTPSnapshot) FoundIcon {
	if declared != nil && fetch != nil {
		snap := fetch(declared)
		if ct, body, whole, ok := iconImage(snap); ok && whole {
			return FoundIcon{URL: declared.String(), ContentType: ct, Body: body}
		}
		slog.Debug("discovery: declared icon not used", "component", "discovery", "url", declared.String(), "reason", iconRejection(snap))
	}
	if ct, body, whole, ok := iconImage(favicon); ok && whole {
		at := ""
		if faviconAt != nil {
			at = faviconAt.String()
		}
		return FoundIcon{URL: at, ContentType: ct, Body: body}
	}
	return FoundIcon{}
}

// iconRejection says why iconImage refused (or would not show) snap.
func iconRejection(snap *HTTPSnapshot) string {
	switch {
	case snap == nil:
		return "it could not be fetched (no answer in time, or the connection failed)"
	case snap.Status < 200 || snap.Status >= 300:
		return "the server answered HTTP " + strconv.Itoa(snap.Status)
	case len(snap.Body) < 32:
		return "it is empty or too small to be an icon"
	}
	if _, _, whole, ok := iconImage(snap); !ok {
		return "it is not an image (content type " + strconv.Quote(snap.Headers["content-type"]) + ")"
	} else if !whole {
		return "it is larger than " + strconv.Itoa(faviconReadCap/1024) + " KB"
	}
	return "it was used"
}

// scanPageURL is the address a scan fetched path from on host:port.
func scanPageURL(host string, port int, tlsOn bool, p string) *url.URL {
	u, err := url.Parse(schemeForPort(tlsOn) + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + p)
	if err != nil {
		return nil // nsf: allow The host and port come from the scan itself, and callers treat nil as no address.
	}
	return u
}
