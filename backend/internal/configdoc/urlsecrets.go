package configdoc

import (
	"net/url"
	"slices"
	"strings"
	"unicode"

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
// others in order and as written. It returns the names it dropped (as written; never a value).
func stripSecretParams(q string) (string, []string) {
	if q == "" {
		return q, nil
	}
	parts := strings.Split(q, "&")
	kept := parts[:0:0]
	var dropped []string
	for _, p := range parts {
		name, _, _ := strings.Cut(p, "=")
		if name != "" && isSecretParam(name) {
			if n, err := url.QueryUnescape(name); err == nil {
				name = n
			}
			// Only a short plain name is shown; one that could hold a key glued onto it is "a key" (S2).
			if !logbuf.IsPlainParamName(name) {
				name = UnnamedKey
			}
			dropped = append(dropped, name)
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, "&"), dropped
}

// LoginPart is how a removed `user:password@` is named (StripURLSecretsNamed).
const LoginPart = "the login part"

// UnnamedKey is how a removed parameter whose name isn't plain is named (it could hold the key itself).
const UnnamedKey = "a key"

// StripURLSecrets returns raw without a `user:password@` (a user name alone, such as ssh://admin@host,
// is kept: it is no secret) and without the query parameters that carry a key, token or password. It
// reports whether anything was removed; when nothing was, raw comes back exactly as it was.
func StripURLSecrets(raw string) (string, bool) {
	s, removed := StripURLSecretsNamed(raw)
	return s, len(removed) > 0
}

// StripURLSecretsNamed is StripURLSecrets, naming what it removed: LoginPart for a `user:password@`,
// then each parameter's name as written (never its value), each once. A name isn't a secret, and the
// import result gives it so a parameter taken out by mistake can be put back by hand.
func StripURLSecretsNamed(raw string) (string, []string) {
	var removed []string
	add := func(names ...string) {
		for _, n := range names {
			if !slices.Contains(removed, n) {
				removed = append(removed, n)
			}
		}
	}

	// The fragment: "#section" stays; "#access_token=…&…" or "#/page?token=…" loses the secret.
	base, frag, hasFrag := strings.Cut(raw, "#")
	var fragDropped []string
	if hasFrag {
		if before, q, ok := strings.Cut(frag, "?"); ok {
			if clean, d := stripSecretParams(q); len(d) > 0 {
				frag = before
				if clean != "" {
					frag += "?" + clean
				}
				fragDropped = d
			}
		} else if strings.Contains(frag, "=") {
			if clean, d := stripSecretParams(frag); len(d) > 0 {
				frag, fragDropped = clean, d
			}
		}
	}

	// The query.
	pre, query, hasQuery := strings.Cut(base, "?")
	var queryDropped []string
	if hasQuery {
		query, queryDropped = stripSecretParams(query)
	}

	// The user and password: before the first "/" of the host, which starts the address when it has no "scheme://", as a
	// tile's may not (after "//", or with nothing before it: ValidTileURL). In an e-mail, phone or chat address (mailto:, sip:,
	// sips:, xmpp:) the name before the @ is who it reaches; it is taken out only with a password (sip:name:password@host).
	// An e-mail address never has one.
	start := len(pre) - len(strings.TrimLeftFunc(pre, unicode.IsSpace))
	if strings.HasPrefix(pre[start:], "//") {
		start += 2
	}
	clean, had := pre, false
	scheme, _, _ := strings.Cut(strings.ToLower(pre[start:]), ":")
	if slices.Contains([]string{"sip", "sips", "xmpp"}, scheme) {
		start += len(scheme) + 1
	}
	if scheme != "mailto" {
		clean, had = withoutLogin(pre, start)
	}
	if i := strings.Index(pre, "://"); i >= 0 && !had {
		clean, had = withoutLogin(pre, i+3)
	}
	if had {
		pre = clean
		add(LoginPart)
	}
	add(queryDropped...)
	add(fragDropped...) // in the order they appear in the address

	if len(removed) == 0 {
		return raw, nil
	}
	out := pre
	if hasQuery && query != "" {
		out += "?" + query
	}
	if hasFrag && frag != "" {
		out += "#" + frag
	}
	return out, removed
}

// withoutLogin is address without the `user:password@` of the host that begins at start, and whether it had one.
func withoutLogin(address string, start int) (string, bool) {
	host := address[start:]
	if end := strings.IndexAny(host, "/\\"); end >= 0 {
		host = host[:end]
	}
	at := strings.LastIndex(host, "@")
	if at < 0 || !strings.Contains(host[:at], ":") {
		return address, false
	}
	return address[:start] + address[start+at+1:], true
}

// MaskURLSecrets is an address safe to quote in a message: StripURLSecrets' result.
func MaskURLSecrets(raw string) string {
	s, _ := StripURLSecrets(raw)
	return s
}
