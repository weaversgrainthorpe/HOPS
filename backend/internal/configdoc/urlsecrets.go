package configdoc

import (
	"net/url"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// Task 166 (owner's ruling, 2026-11-24): an import never keeps an API key or a password. Every address
// an import brings in (a tile's address and away address, an icon's or a background's picture
// address; from Homer, Dashy, Heimdall and HOPS files alike) goes through StripURLSecrets: it loses a
// `user:password@` and each query parameter (also one in a `#…?` or `#a=b&…` fragment) that
// logbuf.IsSensitiveParam names (a key, token or password: apikey, X-Plex-Token, api_token, passwd,
// jwt, access_key, …). Everything else in the address is kept exactly as written. Known limits (owner,
// 2026-11-25, said in USER_GUIDE): a key inside the path itself (/api/webhook/<token>) can't be told
// from a page name and is kept; so is a user name with no password (https://TOKEN@host), as the ruling
// is about `user:password@` and ssh://admin@host must keep its user.

// isSecretParam reports whether a query parameter's name (as written, maybe %-encoded) carries a
// secret: logbuf.IsSensitiveParam, THE rule the log scrubber uses too (tenet 12).
func isSecretParam(raw string) bool {
	name, err := url.QueryUnescape(raw)
	if err != nil {
		name = raw
	}
	return logbuf.IsSensitiveParam(strings.TrimSpace(name))
}

// stripSecretParams drops the secret parameters from a query string ("a=1&token=x"), keeping the
// others in order and as written. It reports whether any was dropped.
func stripSecretParams(q string) (string, bool) {
	if q == "" {
		return q, false
	}
	parts := strings.Split(q, "&")
	kept := parts[:0:0]
	dropped := false
	for _, p := range parts {
		name, _, _ := strings.Cut(p, "=")
		if name != "" && isSecretParam(name) {
			dropped = true
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, "&"), dropped
}

// StripURLSecrets returns raw without a `user:password@` (a user name alone, such as ssh://admin@host,
// is kept: it is no secret) and without the query parameters that carry a key, token or password. It
// reports whether anything was removed; when nothing was, raw comes back exactly as it was.
func StripURLSecrets(raw string) (string, bool) {
	s := raw
	removed := false

	// The fragment: "#section" stays; "#access_token=…&…" or "#/page?token=…" loses the secret.
	base, frag, hasFrag := strings.Cut(s, "#")
	if hasFrag {
		if before, q, ok := strings.Cut(frag, "?"); ok {
			if clean, d := stripSecretParams(q); d {
				removed = true
				frag = before
				if clean != "" {
					frag += "?" + clean
				}
			}
		} else if strings.Contains(frag, "=") {
			if clean, d := stripSecretParams(frag); d {
				removed, frag = true, clean
			}
		}
	}

	// The query.
	pre, query, hasQuery := strings.Cut(base, "?")
	if hasQuery {
		if clean, d := stripSecretParams(query); d {
			removed, query = true, clean
		}
	}

	// The user and password: in the authority after "scheme://", before the first "/", "?" or "#".
	if i := strings.Index(pre, "://"); i >= 0 {
		rest := pre[i+3:]
		end := len(rest)
		if j := strings.IndexAny(rest, "/\\"); j >= 0 {
			end = j
		}
		authority := rest[:end]
		if at := strings.LastIndex(authority, "@"); at >= 0 && strings.Contains(authority[:at], ":") {
			pre = pre[:i+3] + authority[at+1:] + rest[end:]
			removed = true
		}
	}

	if !removed {
		return raw, false
	}
	out := pre
	if hasQuery && query != "" {
		out += "?" + query
	}
	if hasFrag && frag != "" {
		out += "#" + frag
	}
	return out, true
}

// MaskURLSecrets is an address safe to quote in a message: StripURLSecrets' result.
func MaskURLSecrets(raw string) string {
	s, _ := StripURLSecrets(raw)
	return s
}
