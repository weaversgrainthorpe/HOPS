package discovery

// Sites from a file (Task 142): which names in a reverse proxy's settings
// forward to which address. Behind a proxy the name is the working link; the
// address it forwards to gives certificate warnings and skips the proxy. So a
// name and the address it forwards to become ONE row using the name, with the
// address said as a note ("behind your proxy: 192.0.2.10:8003").
//
// Read from the forms HOPS already reads: a Caddyfile (site blocks with
// reverse_proxy), Caddy's JSON config (routes' host matchers and their
// reverse_proxy upstreams, Task 159), nginx (server blocks with server_name and proxy_pass, and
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

// pairCollector gathers unique pairs under the fixed limits above.
type pairCollector struct {
	out  []ProxyPair
	seen map[ProxyPair]bool
	work int
}

// add pairs each name with each forwarded-to address (at most
// maxProxyPerBlock of each). Names that aren't a site's name (an address, a
// wildcard like *.example.com, a word with no dot) are skipped.
func (c *pairCollector) add(names []string, ups []FileAddress) {
	if c.seen == nil {
		c.seen = map[ProxyPair]bool{}
	}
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
		c.work++ // each name looked at counts too
		if len(c.out) >= maxProxyPairs || c.work >= maxProxyWork {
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
			c.work++
			if len(c.out) >= maxProxyPairs || c.work >= maxProxyWork {
				return
			}
			p := ProxyPair{Name: n, Upstream: u}
			if c.seen[p] {
				continue
			}
			c.seen[p] = true
			c.out = append(c.out, p)
		}
	}
}

// proxyPairs finds the name → forwarded-to address pairs in text.
func proxyPairs(text string) []ProxyPair {
	var c pairCollector
	caddyPairs(text, c.add)
	caddyJSONPairs(text, c.add)
	nginxPairs(text, c.add)
	traefikPairs(text, c.add)
	npmPairs(text, c.add)
	return c.out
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

// maxCaddyJSONDepth: the deepest Caddy JSON routes are followed (a route's
// subroute's routes, and so on). Real ones nest two or three deep.
const maxCaddyJSONDepth = 32

// parseCaddyJSON reads text as Caddy's JSON config (what "caddy adapt" gives,
// or the admin API's /config/). looks: the text is a JSON object naming
// "apps" and "servers", so it is meant as one. servers: its apps.http.servers
// (nil when it isn't Caddy's JSON config). unreadable: it looks like one but
// isn't valid JSON, so the caller must say so.
func parseCaddyJSON(text string) (servers map[string]any, unreadable bool) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "{") || !strings.Contains(t, `"apps"`) || !strings.Contains(t, `"servers"`) {
		return nil, false
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(t), &root); err != nil {
		return nil, true
	}
	apps, _ := root["apps"].(map[string]any)
	httpApp, _ := apps["http"].(map[string]any)
	servers, _ = httpApp["servers"].(map[string]any)
	return servers, false
}

// caddyVisitor is told what a Caddy JSON config holds, route by route: each
// route's own host names, each reverse_proxy (the names it answers for and
// the addresses it forwards to), and each path a route matches.
type caddyVisitor struct {
	host  func(name string)
	proxy func(names []string, ups []FileAddress)
	path  func(p string)
}

// walkCaddyJSON goes through every server's routes (and its error routes),
// in server-name order. A nested route with no host of its own uses its
// enclosing route's. Bounded: routes nested deeper than maxCaddyJSONDepth are
// not followed, at most maxProxyPerBlock names of one route are paired
// (pairCollector caps the rest of the pairing work), and every other step is
// one step per part of the parsed file (at most fileSitesMaxBytes).
func walkCaddyJSON(servers map[string]any, v caddyVisitor) {
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		srv, _ := servers[n].(map[string]any)
		walkCaddyRoutes(srv["routes"], nil, 0, v)
		if errs, ok := srv["errors"].(map[string]any); ok {
			walkCaddyRoutes(errs["routes"], nil, 0, v)
		}
	}
}

func walkCaddyRoutes(routes any, hosts []string, depth int, v caddyVisitor) {
	list, _ := routes.([]any)
	if depth >= maxCaddyJSONDepth {
		return
	}
	for _, r := range list {
		route, _ := r.(map[string]any)
		if route == nil {
			continue
		}
		var own []string
		matches, _ := route["match"].([]any)
		for _, m := range matches {
			mm, _ := m.(map[string]any)
			hs, _ := mm["host"].([]any)
			for _, h := range hs {
				s, ok := h.(string)
				if !ok {
					continue
				}
				// Every name is an address (the caller counts any past its
				// limit); at most maxProxyPerBlock are paired.
				if v.host != nil {
					v.host(s)
				}
				if len(own) < maxProxyPerBlock {
					own = append(own, s)
				}
			}
			ps, _ := mm["path"].([]any)
			for _, p := range ps {
				if s, ok := p.(string); ok && v.path != nil {
					v.path(s)
				}
			}
		}
		use := hosts
		if len(own) > 0 {
			use = own
		}
		walkCaddyHandlers(route["handle"], use, depth+1, v)
	}
}

func walkCaddyHandlers(handle any, hosts []string, depth int, v caddyVisitor) {
	list, _ := handle.([]any)
	for _, h := range list {
		hm, _ := h.(map[string]any)
		if hm == nil {
			continue
		}
		if hm["handler"] == "reverse_proxy" && v.proxy != nil {
			if ups := caddyUpstreams(hm); len(ups) > 0 {
				v.proxy(hosts, ups)
			}
		}
		// A subroute (and any other handler with routes of its own).
		if rs, ok := hm["routes"]; ok {
			walkCaddyRoutes(rs, hosts, depth, v)
		}
	}
}

// caddyUpstreams reads a reverse_proxy handler's upstreams[].dial: https when
// its transport speaks TLS ({"protocol":"http","tls":{…}}), else http. A dial
// holding a placeholder ({http.request.host}) or a unix socket is skipped.
func caddyUpstreams(h map[string]any) []FileAddress {
	scheme := "http"
	if tr, ok := h["transport"].(map[string]any); ok && tr["tls"] != nil {
		scheme = "https"
	}
	list, _ := h["upstreams"].([]any)
	var out []FileAddress
	for _, u := range list {
		um, _ := u.(map[string]any)
		dial, _ := um["dial"].(string)
		if a, ok := caddyDial(dial, scheme); ok {
			out = append(out, a)
		}
	}
	return out
}

// caddyDial reads one dial address: "192.0.2.3:8006", "[2001:db8::3]:8006",
// "nas.lan:5000", "tcp/192.0.2.3:80".
func caddyDial(dial, scheme string) (FileAddress, bool) {
	dial = strings.TrimSpace(dial)
	for _, p := range []string{"tcp/", "tcp4/", "tcp6/"} {
		dial = strings.TrimPrefix(dial, p)
	}
	if dial == "" || strings.ContainsAny(dial, "{}$") {
		return FileAddress{}, false
	}
	if strings.HasPrefix(dial, "[") {
		ap, err := netip.ParseAddrPort(dial)
		if err != nil || ap.Port() == 0 {
			return FileAddress{}, false
		}
		return FileAddress{Scheme: scheme, Host: ap.Addr().WithZone("").Unmap().String(), Port: int(ap.Port())}, true
	}
	if strings.Contains(dial, "://") {
		return FileAddress{}, false
	}
	a, ok := parseUpstream(dial)
	if !ok {
		return FileAddress{}, false
	}
	a.Scheme = scheme
	return a, true
}

// caddyJSONPairs reads Caddy's JSON config: each route's host names and the
// reverse_proxy upstreams under it.
func caddyJSONPairs(text string, add func([]string, []FileAddress)) {
	servers, _ := parseCaddyJSON(text)
	if servers == nil {
		return
	}
	walkCaddyJSON(servers, caddyVisitor{proxy: add})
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
