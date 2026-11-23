package discovery

// Sites from a file (Task 142): which names in a reverse proxy's settings
// forward to which address. Behind a proxy the name is the working link; the
// address it forwards to gives certificate warnings and skips the proxy. So a
// name and the address it forwards to become ONE row using the name, with the
// address said as a note ("behind your proxy: 192.0.2.10:8003").
//
// Read from the forms HOPS already reads: a Caddyfile (site blocks with
// reverse_proxy), nginx (server blocks with server_name and proxy_pass, and
// upstream blocks), Traefik rules (YAML, TOML or labels: a router's
// Host(`…`) rule and its service's url) and an Nginx Proxy Manager export
// (domain_names with forward_host and forward_port). Read in memory only.

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ProxyPair is one name a proxy answers for, and one address it forwards to.
type ProxyPair struct {
	Name     string      // the site's name, lower case
	Upstream FileAddress // the address it forwards to (Scheme may be "", Port 0 when none was written)
}

// Fixed limits on reading proxy pairs (not settings), so a crafted file can't
// make the work grow with the square of its size: at most maxProxyPairs pairs,
// maxProxyPerBlock names and forwarded-to addresses looked at in one site
// block (the rest are ignored), and at most maxProxyWork name × address steps
// in all, after which reading pairs stops. A real Caddyfile or nginx file uses
// a tiny part of each.
const (
	maxProxyPairs    = 10000
	maxProxyPerBlock = 1000
	maxProxyWork     = 2_000_000
	// maxNginxUpstreamBytes: how far an nginx upstream block's "}" is looked for.
	maxNginxUpstreamBytes = 64 << 10
	// maxTraefikDepth: the deepest a Traefik YAML key is followed (real ones nest about 6 deep).
	maxTraefikDepth = 32
)

// proxyPairs finds the name → forwarded-to address pairs in text.
func proxyPairs(text string) []ProxyPair {
	var out []ProxyPair
	seen := map[ProxyPair]bool{}
	work := 0
	add := func(names []string, ups []FileAddress) {
		if len(names) > maxProxyPerBlock {
			names = names[:maxProxyPerBlock]
		}
		if len(ups) > maxProxyPerBlock {
			ups = ups[:maxProxyPerBlock]
		}
		if len(ups) == 0 {
			return
		}
		for _, n := range names {
			work++ // each name looked at counts too
			if len(out) >= maxProxyPairs || work >= maxProxyWork {
				return
			}
			n = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
			if !validFileHost(n) {
				continue
			}
			if _, err := netip.ParseAddr(n); err == nil {
				continue // an address is not a name
			}
			for _, u := range ups {
				work++
				if len(out) >= maxProxyPairs || work >= maxProxyWork {
					return
				}
				p := ProxyPair{Name: n, Upstream: u}
				if seen[p] {
					continue
				}
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	caddyPairs(text, add)
	nginxPairs(text, add)
	traefikPairs(text, add)
	npmPairs(text, add)
	return out
}

// parseUpstream reads one forwarded-to address: "10.0.0.9:8003",
// "http://10.0.0.9:8003", "https://nas.lan". ok is false for anything else
// (a placeholder, a unix socket, a one-word container name).
func parseUpstream(tok string) (FileAddress, bool) {
	tok = strings.Trim(strings.TrimSpace(tok), `"';,`)
	if tok == "" || strings.ContainsAny(tok, "{}$") {
		return FileAddress{}, false
	}
	if strings.Contains(tok, "://") {
		a, ok := parseFileURL(tok)
		if !ok || (a.Scheme != "http" && a.Scheme != "https") {
			return FileAddress{}, false
		}
		a.Path = ""
		return a, true
	}
	b := []byte(tok)
	m := fileHostRe.FindIndex(b)
	if m == nil || m[0] != 0 || m[1] != len(b) {
		return FileAddress{}, false
	}
	host, port := tok, 0
	if k := strings.LastIndexByte(tok, ':'); k >= 0 {
		if port = parsePort(tok[k+1:]); port == 0 {
			return FileAddress{}, false
		}
		host = tok[:k]
	}
	host = strings.ToLower(host)
	if !validFileHost(host) {
		return FileAddress{}, false
	}
	return FileAddress{Host: host, Port: port}, true
}

// siteNames reads the names of a site address list ("a.example.com, http://b.example.com:443").
func siteNames(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if strings.Contains(f, "://") {
			if a, ok := parseFileURL(f); ok {
				out = append(out, a.Host)
			}
			continue
		}
		if k := strings.LastIndexByte(f, ':'); k >= 0 {
			f = f[:k]
		}
		out = append(out, f)
	}
	return out
}

// stripComment cuts a "#" comment off a line.
func stripComment(line string) string {
	if k := strings.IndexByte(line, '#'); k >= 0 {
		return line[:k]
	}
	return line
}

// caddyPairs reads Caddyfile site blocks: "names {" at the top, and every
// reverse_proxy (and its "to" lines) inside.
func caddyPairs(text string, add func([]string, []FileAddress)) {
	depth := 0
	var names []string
	inProxy := -1 // depth of an open reverse_proxy { block
	for line := range strings.Lines(text) {
		l := strings.TrimSpace(stripComment(line))
		if l == "" {
			continue
		}
		opens := strings.Count(l, "{")
		closes := strings.Count(l, "}")
		if depth == 0 && strings.HasSuffix(l, "{") && opens == 1 {
			head := strings.TrimSpace(strings.TrimSuffix(l, "{"))
			names = nil
			if head != "" && !strings.HasPrefix(head, "(") {
				names = siteNames(head)
			}
		} else if depth > 0 && len(names) > 0 {
			fields := strings.Fields(l)
			switch {
			case fields[0] == "reverse_proxy":
				var ups []FileAddress
				for _, f := range fields[1:] {
					if f == "{" {
						inProxy = depth + 1
						continue
					}
					if u, ok := parseUpstream(f); ok {
						ups = append(ups, u)
					}
				}
				add(names, ups)
			case fields[0] == "to" && inProxy == depth:
				var ups []FileAddress
				for _, f := range fields[1:] {
					if u, ok := parseUpstream(f); ok {
						ups = append(ups, u)
					}
				}
				add(names, ups)
			}
		}
		depth += opens - closes
		if depth < 0 {
			depth = 0
		}
		if inProxy > depth {
			inProxy = -1
		}
		if depth == 0 {
			names = nil
		}
	}
}

var (
	nginxServerNameRe = regexp.MustCompile(`(?:^|[\s{;])server_name\s+([^;]+);`)
	nginxProxyPassRe  = regexp.MustCompile(`(?:^|[\s{;])proxy_pass\s+([^;\s]+)\s*;`)
	nginxUpstreamRe   = regexp.MustCompile(`(?m)^\s*upstream\s+([A-Za-z0-9_.-]+)\s*\{`)
	nginxUpServerRe   = regexp.MustCompile(`^\s*server\s+([^;\s]+)`)
)

// nginxPairs reads nginx server blocks: their server_name and every
// proxy_pass in them (an upstream block's servers when it names one).
func nginxPairs(text string, add func([]string, []FileAddress)) {
	if !strings.Contains(text, "proxy_pass") {
		return
	}
	// upstream name { server a; server b; }
	upstreams := map[string][]FileAddress{}
	for _, m := range nginxUpstreamRe.FindAllStringSubmatchIndex(text, -1) {
		name := text[m[2]:m[3]]
		window := text[m[1]:min(len(text), m[1]+maxNginxUpstreamBytes)]
		end := strings.IndexByte(window, '}')
		if end < 0 {
			continue
		}
		for line := range strings.Lines(text[m[1] : m[1]+end]) {
			if s := nginxUpServerRe.FindStringSubmatch(stripComment(line)); s != nil {
				if u, ok := parseUpstream(s[1]); ok && len(upstreams[name]) < maxProxyPerBlock {
					upstreams[name] = append(upstreams[name], u)
				}
			}
		}
	}
	// Each "server {" block, cut by brace depth.
	depth, start := 0, -1
	serverAt := -1
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '#':
			if nl := strings.IndexByte(text[i:], '\n'); nl >= 0 {
				i += nl
			} else {
				i = len(text)
			}
		case '{':
			if serverAt < 0 && isServerOpen(text, i) {
				serverAt, start = depth, i+1
			}
			depth++
		case '}':
			depth--
			if depth == serverAt && serverAt >= 0 {
				nginxServerBlock(text[start:i], upstreams, add)
				serverAt = -1
			}
			if depth < 0 {
				depth = 0
			}
		}
	}
}

// isServerOpen: the "{" at i follows the word "server".
func isServerOpen(text string, i int) bool {
	head := strings.TrimRight(text[max(0, i-16):i], " \t\r\n")
	return strings.HasSuffix(head, "server") && (len(head) == 6 || !isWordByte(head[len(head)-7]))
}

func isWordByte(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func nginxServerBlock(block string, upstreams map[string][]FileAddress, add func([]string, []FileAddress)) {
	var names []string
	for _, m := range nginxServerNameRe.FindAllStringSubmatch(block, -1) {
		names = append(names, strings.Fields(m[1])...)
	}
	var ups []FileAddress
	for _, m := range nginxProxyPassRe.FindAllStringSubmatch(block, -1) {
		target := m[1]
		if rest, ok := strings.CutPrefix(target, "http://"); ok {
			name := rest
			if k := strings.IndexAny(name, "/:"); k >= 0 {
				name = name[:k]
			}
			if us, ok := upstreams[name]; ok {
				ups = append(ups, us[:min(len(us), max(0, maxProxyPerBlock-len(ups)))]...)
				continue
			}
		}
		if u, ok := parseUpstream(target); ok {
			if len(ups) < maxProxyPerBlock {
				ups = append(ups, u)
			}
		}
	}
	add(names, ups)
}

var (
	traefikHostRe  = regexp.MustCompile("Host(?:SNI)?\\(([^)]*)\\)")
	traefikQuoteRe = regexp.MustCompile("[`\"']([^`\"']+)[`\"']")
	tomlTableRe    = regexp.MustCompile(`^\s*\[\[?\s*([^\]]+?)\s*\]\]?\s*$`)
)

// traefikPairs reads Traefik routers (a Host rule and a service) and services
// (a server url), in YAML, TOML or as labels ("traefik.http.routers.x.rule=…").
func traefikPairs(text string, add func([]string, []FileAddress)) {
	if !strings.Contains(text, "Host(") && !strings.Contains(text, "HostSNI(") {
		return
	}
	routerHosts := map[string][]string{}
	routerService := map[string]string{}
	serviceURLs := map[string][]FileAddress{}
	var order []string
	handle := func(path []string, key, value string) {
		full := append(append([]string{}, path...), strings.Split(key, ".")...)
		key = full[len(full)-1]
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		for i := 0; i+1 < len(full)-1; i++ {
			switch strings.ToLower(full[i]) {
			case "routers":
				name := full[i+1]
				switch strings.ToLower(key) {
				case "rule":
					if _, ok := routerHosts[name]; !ok {
						order = append(order, name)
					}
					for _, m := range traefikHostRe.FindAllStringSubmatch(value, -1) {
						for _, q := range traefikQuoteRe.FindAllStringSubmatch(m[1], -1) {
							if len(routerHosts[name]) < maxProxyPerBlock {
								routerHosts[name] = append(routerHosts[name], q[1])
							}
						}
					}
				case "service":
					routerService[name] = value
				}
				return
			case "services":
				name := full[i+1]
				if strings.EqualFold(key, "url") {
					if u, ok := parseUpstream(value); ok && len(serviceURLs[name]) < maxProxyPerBlock {
						serviceURLs[name] = append(serviceURLs[name], u)
					}
				}
				return
			}
		}
	}
	type level struct {
		indent int
		key    string
	}
	var stack []level
	var tomlPath []string
	for line := range strings.Lines(text) {
		raw := strings.TrimRight(stripComment(line), " \t\r\n")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if m := tomlTableRe.FindStringSubmatch(raw); m != nil {
			tomlPath = strings.Split(strings.ReplaceAll(m[1], `"`, ""), ".")
			stack = nil
			continue
		}
		trim := strings.TrimLeft(raw, " \t")
		indent := len(raw) - len(trim)
		for strings.HasPrefix(trim, "- ") {
			trim = strings.TrimLeft(trim[2:], " ")
			indent += 2
		}
		trim = strings.TrimLeft(trim, "-\"' ")
		// key: value (YAML), key = value (TOML), key=value (labels)
		sep := strings.IndexAny(trim, ":=")
		if sep <= 0 {
			continue
		}
		key := strings.Trim(strings.TrimSpace(trim[:sep]), `"'`)
		value := strings.TrimSpace(trim[sep+1:])
		if strings.Contains(key, " ") {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if value == "" || value == "{" {
			if len(stack) < maxTraefikDepth {
				stack = append(stack, level{indent, key})
			}
			continue
		}
		path := append([]string{}, tomlPath...)
		for _, l := range stack {
			path = append(path, l.key)
		}
		handle(path, key, value)
	}
	for _, r := range order {
		svc := routerService[r]
		if svc == "" {
			svc = r
		}
		svc = strings.TrimSuffix(svc, "@file")
		add(routerHosts[r], serviceURLs[svc])
	}
}

// npmPairs reads an Nginx Proxy Manager export: every object with
// domain_names, forward_host and forward_port.
func npmPairs(text string, add func([]string, []FileAddress)) {
	if !strings.Contains(text, "forward_host") || !strings.Contains(text, "domain_names") {
		return
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return
	}
	var walk func(any, int)
	walk = func(x any, depth int) {
		if depth > 32 {
			return
		}
		switch t := x.(type) {
		case []any:
			for _, e := range t {
				walk(e, depth+1)
			}
		case map[string]any:
			if dn, ok := t["domain_names"].([]any); ok {
				host, _ := t["forward_host"].(string)
				port := 0
				switch p := t["forward_port"].(type) {
				case float64:
					port = int(p)
				case string:
					port, _ = strconv.Atoi(p)
				}
				scheme, _ := t["forward_scheme"].(string)
				tok := host
				if port > 0 {
					tok = host + ":" + strconv.Itoa(port)
				}
				if scheme == "http" || scheme == "https" {
					tok = scheme + "://" + tok
				}
				if u, ok := parseUpstream(tok); ok {
					var names []string
					for _, n := range dn {
						if s, ok := n.(string); ok {
							names = append(names, s)
						}
					}
					add(names, []FileAddress{u})
				}
			}
			for _, e := range t {
				walk(e, depth+1)
			}
		}
	}
	walk(v, 0)
}

// upstreamPort is a's port, or its scheme's usual one (http when none was written).
func upstreamPort(a FileAddress) int {
	if a.Port != 0 {
		return a.Port
	}
	if a.Scheme == "https" {
		return 443
	}
	return 80
}

// splitBehind takes out of addrs every address a name of the file forwards
// to (pairs), when that name is in the file too. It gives the rest, in
// order; behind: each taken address and the names it may be behind; notes: each
// name's forwarded-to addresses, as shown ("192.0.2.10:8003").
func splitBehind(addrs []FileAddress, pairs []ProxyPair) (rest []FileAddress, behind map[FileAddress][]string, notes map[string][]string) {
	behind = map[FileAddress][]string{}
	notes = map[string][]string{}
	if len(pairs) == 0 {
		return addrs, behind, notes
	}
	inFile := map[string]bool{}
	for _, a := range addrs {
		inFile[a.Host] = true
	}
	type hp struct {
		host string
		port int
	}
	// Every name of the file that forwards to a host and port (at most
	// maxProxyPerBlock each): the address is behind whichever of them gives a row.
	upTo := map[hp][]string{}
	for _, p := range pairs {
		if !inFile[p.Name] {
			continue
		}
		k := hp{p.Upstream.Host, upstreamPort(p.Upstream)}
		if len(upTo[k]) < maxProxyPerBlock && !slices.Contains(upTo[k], p.Name) {
			upTo[k] = append(upTo[k], p.Name)
		}
	}
	noted := map[string]map[string]bool{}
	for _, a := range addrs {
		var names []string
		for _, n := range upTo[hp{a.Host, upstreamPort(a)}] {
			if n != a.Host {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			rest = append(rest, a)
			continue
		}
		behind[a] = names
		text := FileAddressText(FileAddress{Host: a.Host, Port: a.Port})
		for _, name := range names {
			if noted[name] == nil {
				noted[name] = map[string]bool{}
			}
			if !noted[name][text] {
				noted[name][text] = true
				notes[name] = append(notes[name], text)
			}
		}
	}
	return rest, behind, notes
}
