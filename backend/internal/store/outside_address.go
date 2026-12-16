package store

import (
	"net/url"
	"regexp"
	"strings"
)

// The one rule for "is this picture address at another website", read as a browser reads it (Task 195; phase 3.9
// b12t: one rule for the upgrade, a restore, an import and its preview, and the old copy's pass). "Outside picture"
// means an icon or a background picture whose stored address is not HOPS's own: a web address on another site written
// in any form (http://, HTTPS://, //host, https:\\host, https:host, …) or anything else that isn't a HOPS path or a
// picture inside the page (an unknown scheme, a non-image data: address). PICTURES ONLY: a tile's address (where it
// goes) is never judged here. frontend/src/lib/utils/hopsPicture.ts reads them the same way.

// CleanAddr is a stored address as a browser reads it (the WHATWG URL rule): tabs and line breaks dropped anywhere,
// and U+0000–U+0020 dropped at both ends. Nothing else is trimmed (U+FEFF and U+0085 are kept, as a browser keeps
// them).
func CleanAddr(s string) string {
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	return strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 })
}

// hostLike: the ways of starting an address that a browser reads as "another host" (//host, /\host, \\host, \/host).
var hostLike = []string{"//", `/\`, `\\`, `\/`}

func startsHostLike(c string) bool {
	for _, p := range hostLike {
		if strings.HasPrefix(c, p) {
			return true
		}
	}
	return false
}

// IsOutsidePicture reports whether a stored picture address (an iconUrl, a background picture, the icon library's or
// the backgrounds list's picture) points outside HOPS: one written with a scheme (http:, HTTPS:, https:host, ftp:,
// javascript:, …) other than a picture inside the page (data:image/…), or one that starts like a host. A path on
// HOPS ("/pictures/…", a release's "/icons/…", or a relative one a browser reads on HOPS) isn't. An unrecognised outside form counts as outside:
// removed and listed, never ignored.
func IsOutsidePicture(s string) bool {
	c := CleanAddr(s)
	if c == "" {
		return false
	}
	if startsHostLike(c) {
		return true
	}
	if m := schemePrefix.FindString(c); m != "" {
		return !strings.HasPrefix(strings.ToLower(c), "data:image/")
	}
	return false
}

// schemePrefix is an address's scheme ("https:"), as a browser reads one.
var schemePrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// iconNameShape is an icon set's name (mdi:server, fa-brands:github) or a picture reference HOPS gives (yours:12,
// app:jellyfin): never an address.
var iconNameShape = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*:[a-z0-9]+(-[a-z0-9]+)*$`)

// IsOutsideIconName reports whether a field that may hold an icon NAME (mdi:server) or a picture path holds an outside
// picture address instead (IsOutsidePicture), and not a name.
func IsOutsideIconName(s string) bool {
	c := CleanAddr(s)
	if !IsOutsidePicture(c) {
		return false
	}
	low := strings.ToLower(c)
	if strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:") {
		return true
	}
	return !iconNameShape.MatchString(c)
}

// FetchableAddr turns any way of writing a web address into one HOPS can fetch (http:// or https://, a host, forward
// slashes), or false when it isn't a web address at all. One written without a scheme is given http, as the browser
// read it on a HOPS page (most are served over http on a home network); FetchForms gives the fetch's tries.
func FetchableAddr(s string) (string, bool) {
	c := CleanAddr(s)
	low := strings.ToLower(c)
	var scheme, rest string
	switch {
	case strings.HasPrefix(low, "https:"):
		scheme, rest = "https", c[len("https:"):]
	case strings.HasPrefix(low, "http:"):
		scheme, rest = "http", c[len("http:"):]
	case startsHostLike(c):
		scheme, rest = "http", c
	default:
		return "", false
	}
	rest = strings.ReplaceAll(rest, `\`, "/") // browsers read a backslash as a slash in a web address
	rest = strings.TrimLeft(rest, "/")
	u := scheme + "://" + rest
	p, err := url.Parse(u)
	if err != nil || p.Hostname() == "" {
		return "", false
	}
	return u, true
}

// fetchForms are the addresses the one-time copy asks the fetch for, in order: one written without a scheme
// (//host) as https, then as http, in the same try; any other as FetchableAddr reads it. None: not a web address.
func fetchForms(address string) []string {
	f, ok := FetchableAddr(address)
	if !ok {
		return nil
	}
	if startsHostLike(CleanAddr(address)) {
		return []string{"https" + strings.TrimPrefix(f, "http"), f}
	}
	return []string{f}
}
