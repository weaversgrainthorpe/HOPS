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

// KeptURLs is the url and awayUrl of every tile already stored, by tile id. A
// save may keep such an address unchanged even when ValidTileURL refuses it: a
// v2 tile (rdp:, vnc:, smb: …) comes through the startup migration as it was,
// and refusing it on every later save would make its whole dashboard
// unsaveable. A new or changed address is always checked.
//
// It also holds the box (w×h) and the minimum (FolderMinCellsOf) of every
// tab-level folder stored below its minimum, by folder id: such a folder,
// left at that same size with a minimum no larger, is accepted by
// checkFolderMinimums (Task 41: it is drawn at its saved size with an
// edit-mode note offering Fit to contents, and minimums can rise between
// versions). Only a save that made a folder too small is refused: a new
// folder, one whose box changed to a size still below its minimum, or one
// whose new contents raised its minimum (Task 32: a crafted save could keep
// the id and size and fill it with bigger tiles).
type KeptURLs struct {
	url, away map[string]string
	small     map[string]keptBox
}

// keptBox is a folder stored below its minimum: its w×h and that minimum.
type keptBox struct{ w, h, minW, minH float64 }

// StoredTileURLs collects the KeptURLs of the given stored dashboards.
func StoredTileURLs(ds ...Obj) KeptURLs {
	k := KeptURLs{url: map[string]string{}, away: map[string]string{}, small: map[string]keptBox{}}
	for _, d := range ds {
		forTabFolders(d, func(_, f Obj, w, h float64) {
			if id, _ := f["id"].(string); id != "" && belowMinimum(f, w, h) {
				mw, mh := FolderMinCellsOf(f)
				k.small[id] = keptBox{w, h, float64(mw), float64(mh)}
			}
		})
		Walk(Obj{"dashboards": []any{d}}, func(_, _ Obj, _ []Obj, n Obj) bool {
			id, _ := n["id"].(string)
			if n["kind"] != "tile" || id == "" {
				return true
			}
			if s, ok := n["url"].(string); ok {
				k.url[id] = s
			}
			if s, ok := n[AwayURLKey].(string); ok {
				k.away[id] = s
			}
			return true
		})
	}
	return k
}

// KeepCopiedFolders records, for a copy made with fresh ids (a duplicated
// dashboard, a copied tab, tile or folder), that each copied tab-level folder
// below its minimum is kept like its original: copying a folder at its stored
// size does not make it too small. orig and clone have the same shape (the
// clone is a deep copy with only ids changed); their tabs, children and
// folder contents are paired by position.
func (k KeptURLs) KeepCopiedFolders(orig, clone Obj) {
	if k.small == nil || orig == nil || clone == nil {
		return
	}
	if orig["kind"] == "folder" {
		oid, _ := orig["id"].(string)
		cid, _ := clone["id"].(string)
		if s, ok := k.small[oid]; ok && cid != "" {
			k.small[cid] = s
		}
	}
	pairLists := func(key string, o, c Obj) {
		ol, _ := o[key].([]any)
		cl, _ := c[key].([]any)
		for i := 0; i < len(ol) && i < len(cl); i++ {
			om, _ := ol[i].(Obj)
			cm, _ := cl[i].(Obj)
			k.KeepCopiedFolders(om, cm)
		}
	}
	pairLists("tabs", orig, clone)
	for _, key := range []string{"root", "content"} {
		om, _ := orig[key].(Obj)
		cm, _ := clone[key].(Obj)
		if om != nil && cm != nil {
			pairLists("children", om, cm)
		}
	}
}

// keptSmall reports whether folder f, at w×h, is a folder stored below its
// minimum at exactly this size, whose minimum this save did not raise
// (KeptURLs.small).
func (v *verifier) keptSmall(f Obj, w, h float64) bool {
	if v.keep == nil {
		return false
	}
	id, _ := f["id"].(string)
	s, ok := v.keep.small[id]
	if !ok || s.w != w || s.h != h {
		return false
	}
	mw, mh := FolderMinCellsOf(f)
	return float64(mw) <= s.minW && float64(mh) <= s.minH
}

// kept reports whether tile n's address under key is exactly the stored one.
func (v *verifier) kept(n Obj, key, s string) bool {
	if v.keep == nil {
		return false
	}
	id, _ := n["id"].(string)
	m := v.keep.url
	if key == AwayURLKey {
		m = v.keep.away
	}
	old, has := m[id]
	return has && old == s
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
// nothing to open (a note tile has none). A url kept unchanged from the stored
// copy of the same tile passes (KeptURLs). Run on saves, imports and transfers
// (VerifyImportedDashboard), never on the whole stored document.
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
		if ok && (strings.TrimSpace(s) == "" || ValidTileURL(s) || v.kept(n, "url", s)) {
			return true
		}
		v.add("tile %s: url is %s, want an http(s), ftp(s), ssh or mailto address (javascript:, data: and other schemes are refused)", tileLabel(n), trunc(show(raw)))
		return true
	})
}

// checkAwayURLs requires every tile's awayUrl, when present, to be a non-empty
// string that ValidTileURL accepts, or the stored one unchanged. Run on saves
// and imports.
func (v *verifier) checkAwayURLs(d Obj) {
	Walk(Obj{"dashboards": []any{d}}, func(_, _ Obj, _ []Obj, n Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		raw, has := n[AwayURLKey]
		if !has {
			return true
		}
		if s, ok := raw.(string); !ok || !(ValidTileURL(s) || v.kept(n, AwayURLKey, s)) {
			v.add("tile %s: awayUrl is %s, want an http(s), ftp(s), ssh or mailto address (or absent)", tileLabel(n), trunc(show(raw)))
		}
		return true
	})
}
