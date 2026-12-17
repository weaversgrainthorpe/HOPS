package configdoc

import (
	"fmt"
	"net/url"
	"strings"
)

// AwayURLKey is a tile's optional away address: the URL a browser set to Away
// opens instead of url (e.g. a Tailscale or public address). Absent means the
// tile has none and opens url everywhere. Status checks always use url.
const AwayURLKey = "awayUrl"

// TileSafeSchemes is the scheme allow-list, written once here: the browser's
// isValidUrl (frontend/src/lib/utils/url.ts) uses the generated copy
// (frontend/src/lib/generated/lists.ts TILE_SAFE_SCHEMES). The rule itself,
// ValidTileURL, is a twin of isValidUrl; shared cases:
// backend/internal/configdoc/testdata/tile_url_cases.json.
var TileSafeSchemes = []string{"http://", "https://", "ftp://", "ftps://", "ssh://", "mailto:"}

// ValidTileURL reports whether u is a tile address HOPS will open: an
// allow-listed scheme that parses, a protocol-relative or root-relative path,
// or a bare host (opened as https). Any other scheme (javascript:, data:,
// file:, …) is refused. Twin of the browser's isValidUrl
// (frontend/src/lib/utils/url.ts); shared cases:
// backend/internal/configdoc/testdata/tile_url_cases.json.
func ValidTileURL(u string) bool {
	s := strings.TrimSpace(u)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	for _, p := range []string{"javascript:", "data:", "vbscript:"} {
		if strings.HasPrefix(lower, p) {
			return false
		}
	}
	for _, p := range TileSafeSchemes {
		if strings.HasPrefix(lower, p) {
			u, err := url.Parse(s)
			// "http://" with no host can never open (the browser refuses it too).
			return err == nil && (!strings.HasSuffix(p, "://") || u.Host != "")
		}
	}
	// A scheme with its colon missing ("http//host") is a typo, not a host
	// called "http".
	for _, p := range TileSafeSchemes {
		if name, ok := strings.CutSuffix(p, "://"); ok && strings.HasPrefix(lower, name+"//") {
			return false
		}
	}
	if strings.HasPrefix(s, "//") {
		_, err := url.Parse("https:" + s)
		return err == nil
	}
	if strings.HasPrefix(s, "/") {
		return true
	}
	// A bare host. Anything that already carries some other scheme is refused.
	if i := strings.Index(s, ":"); i > 0 && !strings.ContainsAny(s[:i], "./") {
		if _, err := url.Parse("https://" + s); err != nil || !looksLikeHostPort(s) {
			return false
		}
	}
	p, err := url.Parse("https://" + s)
	return err == nil && p.Host != ""
}

// looksLikeHostPort is true for "host:8080" style input, so a bare host with a
// port is not mistaken for a foreign scheme such as "chrome:".
func looksLikeHostPort(s string) bool {
	i := strings.Index(s, ":")
	rest := s[i+1:]
	j := strings.IndexAny(rest, "/?#")
	if j >= 0 {
		rest = rest[:j]
	}
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// tileLabel names a tile for a problem: its name (when it has one) and id.
func tileLabel(n Obj) string {
	if name, ok := n["name"].(string); ok && strings.TrimSpace(name) != "" {
		return fmt.Sprintf("%q (%s)", trunc(name), show(n["id"]))
	}
	return show(n["id"])
}

// checkTileURLs requires every tile's url, when present and not blank, to be
// a string that ValidTileURL accepts (url was once never checked, so
// "javascript:" was stored and served). An absent or blank url is a tile with
// nothing to open (a note tile has none). Run by VerifyDashboard.
func (v *verifier) checkTileURLs(d Obj) {
	Walk(Obj{"dashboards": []any{d}}, func(_, _ Obj, _ []Obj, n Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		raw, has := n["url"]
		if !has || raw == nil {
			return true
		}
		s, ok := raw.(string)
		if ok && (strings.TrimSpace(s) == "" || ValidTileURL(s)) {
			return true
		}
		v.add("tile %s: url is %s, want an http(s), ftp(s), ssh or mailto address (javascript:, data: and other schemes are refused)", tileLabel(n), trunc(show(raw)))
		return true
	})
}

// checkAwayURLs requires every tile's awayUrl, when present, to be a non-empty
// string that ValidTileURL accepts. Run by VerifyDashboard.
func (v *verifier) checkAwayURLs(d Obj) {
	Walk(Obj{"dashboards": []any{d}}, func(_, _ Obj, _ []Obj, n Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		raw, has := n[AwayURLKey]
		if !has {
			return true
		}
		if s, ok := raw.(string); !ok || !(ValidTileURL(s)) {
			v.add("tile %s: awayUrl is %s, want an http(s), ftp(s), ssh or mailto address (or absent)", tileLabel(n), trunc(show(raw)))
		}
		return true
	})
}
