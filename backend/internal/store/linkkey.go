package store

import (
	"context"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// LinkKey is THE "same address" rule (tenet 12, R15; 3.7c review S3): two web addresses are the same when their
// keys match. The scheme and the name in lower case (a final dot dropped), the usual port (80 for http, 443 for
// https) dropped, final slashes ignored, the path compared as written (after "." and ".." are worked out), the part
// after "?" and "#" ignored. "" when raw isn't an http(s) address. A row of the latest scan is Added when a tile's
// address has its own address's key; Already a tile (the browser) matches by it too. Twin of the browser's linkKey
// (frontend/src/lib/settings/onDashboards.ts); shared cases: backend/internal/store/testdata/link_key_cases.json.
func LinkKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Opaque != "" || u.Host == "" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return ""
	}
	if a, err := netip.ParseAddr(host); err == nil && a.Is6() {
		host = "[" + a.String() + "]"
	}
	port := ""
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return ""
		}
		if !(scheme == "http" && n == 80 || scheme == "https" && n == 443) {
			port = ":" + strconv.Itoa(n)
		}
	}
	// "." and ".." worked out, as a browser does (a reference resolved against the address itself).
	path := u.ResolveReference(&url.URL{Path: u.Path, RawPath: u.RawPath}).EscapedPath()
	return scheme + "://" + host + port + strings.TrimRight(path, "/")
}

// tileLinkKeys is the key (LinkKey) of every tile's address, on any dashboard.
func tileLinkKeys(ctx context.Context, q querier) (map[string]bool, error) {
	keys := map[string]bool{}
	err := eachRow(ctx, q, `SELECT url FROM link_tiles WHERE url IS NOT NULL`, func(sc scanner) error {
		var u string
		if err := sc.Scan(&u); err != nil {
			return err
		}
		if k := LinkKey(u); k != "" {
			keys[k] = true
		}
		return nil
	})
	return keys, err
}

// isTileAddress reports whether a tile has address (by LinkKey): a row with that address is Added.
func isTileAddress(keys map[string]bool, address string) bool {
	k := LinkKey(address)
	return k != "" && keys[k]
}
