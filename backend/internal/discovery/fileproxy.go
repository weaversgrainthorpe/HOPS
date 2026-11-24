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
	"fmt"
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

// pairCollector gathers unique pairs under the fixed limits above, and
// counts what it couldn't use, so the check can say so.
type pairCollector struct {
	out  []ProxyPair
	seen map[ProxyPair]bool
	work int
	// valid: each names list given to add (the same list for every
	// reverse_proxy of one site), its site names worked out once, so a site
	// with many names and many proxies costs no more than its size.
	valid map[namesKey]*siteNameList
	// offeredNames / offeredUps: every site name, and every forwarded-to
	// address, given to add with something to pair it with (at most
	// maxFileOverflowTracked of each; offeredOver counts the rest). The ones
	// in no pair at the end are notPaired.
	offeredNames map[string]bool
	offeredUps   map[FileAddress]bool
	offeredOver  int
	// local: forwarded-to addresses HOPS can't check from here: a container
	// name ("sonarr:8989") or this machine ("localhost:8080"). Each distinct
	// one counted once (as far as maxFileOverflowTracked; then each).
	local     int
	localSeen map[string]bool
	// loopback: forwarded-to addresses on 127.x.x.x or ::1 (Task 164): the
	// proxy's own machine, exactly like localhost. Counted in local, never
	// paired, and taken out of the addresses HOPS checks (dropLoopbackUps).
	loopback map[hostPort]bool
	// forwarding: every site name a proxy setting forwards somewhere (with
	// or without an address HOPS can use; at most maxFileOverflowTracked,
	// forwardingOver counts the rest). The ones never offered with a usable
	// address are noAddress (Task 164: a recognised proxy file that paired
	// fewer names than it has always says so).
	forwarding     map[string]bool
	forwardingOver int
}

// hostPort is an address by host and port (the scheme's usual port when none is written).
type hostPort struct {
	host string
	port int
}

func hostPortOf(a FileAddress) hostPort {
	h := strings.Trim(strings.ToLower(a.Host), "[]")
	if ip, err := netip.ParseAddr(h); err == nil {
		h = ip.WithZone("").Unmap().String()
	}
	return hostPort{h, upstreamPort(a)}
}

// proxyOwnMachine: a forwarded-to host that is the proxy's own machine
// (127.x.x.x or ::1). A variable only so tests whose test sites listen on
// 127.0.0.1 can use them as forwarded-to addresses.
var proxyOwnMachine = loopbackHost

// loopbackHost: a host on 127.x.x.x or ::1, the machine it is written on.
func loopbackHost(h string) bool {
	ip, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil && ip.WithZone("").Unmap().IsLoopback()
}

// namesKey is one names list, by where it is in memory and its length.
type namesKey struct {
	first *string
	n     int
}

type siteNameList struct {
	names     []string // the site names, in order (not capped)
	offered   bool
	forwarded bool
}

// forwardNames: the names, the first time they are given to add (once per
// names list, so many proxies in one site cost no more than its size).
func (e *siteNameList) forwardNames() []string {
	if e.forwarded {
		return nil
	}
	e.forwarded = true
	return e.names
}

// siteNamesOf drops what isn't a site's name (an address, a wildcard like
// *.example.com, a word with no dot): once per names list.
func (c *pairCollector) siteNamesOf(names []string) *siteNameList {
	if len(names) == 0 {
		return &siteNameList{}
	}
	k := namesKey{&names[0], len(names)}
	if e := c.valid[k]; e != nil {
		return e
	}
	e := &siteNameList{}
	for _, n := range names {
		n = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
		if !validFileHost(n) {
			continue
		}
		if _, err := netip.ParseAddr(n); err == nil {
			continue // an address is not a name
		}
		e.names = append(e.names, n)
	}
	if c.valid == nil {
		c.valid = map[namesKey]*siteNameList{}
	}
	c.valid[k] = e
	return e
}

// add pairs each site name with each forwarded-to address: at most
// maxProxyPerBlock of each in one call, within maxProxyPairs and
// maxProxyWork in all. What is left unpaired is counted (notPaired).
func (c *pairCollector) add(names []string, ups []FileAddress) {
	// An address on 127.x.x.x or ::1 is the proxy's own machine: counted and
	// said like localhost, never paired (Task 164).
	usable := ups[:0:0]
	for _, u := range ups {
		if proxyOwnMachine(u.Host) {
			c.countLocal(FileAddressText(u))
			if c.loopback == nil {
				c.loopback = map[hostPort]bool{}
			}
			if len(c.loopback) < maxFileOverflowTracked {
				c.loopback[hostPortOf(u)] = true
			}
			continue
		}
		usable = append(usable, u)
	}
	ups = usable
	e := c.siteNamesOf(names)
	if len(e.names) == 0 {
		return
	}
	if c.forwarding == nil {
		c.forwarding = map[string]bool{}
	}
	for _, n := range e.forwardNames() {
		if !c.forwarding[n] {
			if len(c.forwarding) < maxFileOverflowTracked {
				c.forwarding[n] = true
			} else {
				c.forwardingOver++
			}
		}
	}
	if len(ups) == 0 {
		return
	}
	if c.seen == nil {
		c.seen = map[ProxyPair]bool{}
		c.offeredNames = map[string]bool{}
		c.offeredUps = map[FileAddress]bool{}
	}
	if !e.offered {
		e.offered = true
		for _, n := range e.names {
			if !c.offeredNames[n] {
				if len(c.offeredNames) < maxFileOverflowTracked {
					c.offeredNames[n] = true
				} else {
					c.offeredOver++
				}
			}
		}
	}
	for _, u := range ups {
		if !c.offeredUps[u] {
			if len(c.offeredUps) < maxFileOverflowTracked {
				c.offeredUps[u] = true
			} else {
				c.offeredOver++
			}
		}
	}
	valid := e.names
	if len(valid) > maxProxyPerBlock {
		valid = valid[:maxProxyPerBlock]
	}
	if len(ups) > maxProxyPerBlock {
		ups = ups[:maxProxyPerBlock]
	}
	for _, n := range valid {
		c.work++ // each name looked at counts too
		if len(c.out) >= maxProxyPairs || c.work >= maxProxyWork {
			return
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

// notPaired: the site names and forwarded-to addresses given to add that
// are in no pair (past maxProxyPerBlock in one site, or past maxProxyPairs
// / maxProxyWork), each counted once.
func (c *pairCollector) notPaired() int {
	pairedN := map[string]bool{}
	pairedU := map[FileAddress]bool{}
	for _, p := range c.out {
		pairedN[p.Name] = true
		pairedU[p.Upstream] = true
	}
	n := c.offeredOver
	for k := range c.offeredNames {
		if !pairedN[k] {
			n++
		}
	}
	for k := range c.offeredUps {
		if !pairedU[k] {
			n++
		}
	}
	return n
}

// noAddress: the site names a proxy setting forwards somewhere that were
// never offered with an address HOPS can use (only container names, the
// proxy's own machine, or something it can't read), each counted once. Names
// offered and then left unpaired by the limits are in notPaired instead.
func (c *pairCollector) noAddress() int {
	n := c.forwardingOver
	for k := range c.forwarding {
		if !c.offeredNames[k] {
			n++
		}
	}
	return n
}

// dropLoopbackUps takes out of addrs every address the proxy forwards to on
// its own machine (127.x.x.x or ::1): HOPS never checks those from here.
func (c *pairCollector) dropLoopbackUps(addrs []FileAddress) []FileAddress {
	if len(c.loopback) == 0 {
		return addrs
	}
	out := addrs[:0:0]
	for _, a := range addrs {
		if c.loopback[hostPortOf(a)] {
			continue
		}
		out = append(out, a)
	}
	return out
}

// unreadable looks at a forwarded-to address that parseUpstream didn't
// take, and counts it when it is a container name or this machine.
func (c *pairCollector) unreadable(tok string) {
	if !localUpstream(tok) {
		return
	}
	c.countLocal(tok)
}

// countLocal counts one forwarded-to address on the proxy's own machine or a
// container name, each distinct one once.
func (c *pairCollector) countLocal(tok string) {
	key := strings.ToLower(strings.Trim(strings.TrimSpace(tok), `"';,`))
	if c.localSeen == nil {
		c.localSeen = map[string]bool{}
	}
	if c.localSeen[key] {
		return
	}
	if len(c.localSeen) < maxFileOverflowTracked {
		c.localSeen[key] = true
	}
	c.local++
}

var localNameRe = regexp.MustCompile(`^[a-z0-9_-]*[a-z_-][a-z0-9_-]*$`)

// localUpstream: a forwarded-to address that is a container or service name
// with no dot ("sonarr:8989", "http://jellyfin:8096") or this machine
// ("localhost:8080"). HOPS can't check those from here: they mean something
// only to the proxy. A placeholder, a unix socket or a path is not one.
func localUpstream(tok string) bool {
	tok = strings.ToLower(strings.Trim(strings.TrimSpace(tok), `"';,`))
	if tok == "" || strings.ContainsAny(tok, "{}$@*") {
		return false
	}
	if k := strings.Index(tok, "://"); k >= 0 {
		if sch := tok[:k]; sch != "http" && sch != "https" && sch != "h2c" {
			return false
		}
		tok = tok[k+3:]
		if j := strings.IndexByte(tok, '/'); j >= 0 {
			tok = tok[:j]
		}
	}
	if k := strings.LastIndexByte(tok, ':'); k >= 0 {
		if parsePort(tok[k+1:]) == 0 {
			return false
		}
		tok = tok[:k]
	}
	if tok == "localhost" || strings.HasSuffix(tok, ".localhost") {
		return true
	}
	return localNameRe.MatchString(tok)
}

// proxyRead is what the proxy readers found in a file: the pairs, and the
// counts the check must say.
type proxyRead struct {
	pairs     []ProxyPair
	notPaired int // names and forwarded-to addresses past the limits, not matched
	noAddress int // names forwarded only to addresses HOPS can't use, not matched
	local     int // forwarded-to container names, localhost, 127.x.x.x or ::1: not checkable from here
	tooDeep   int // Caddy JSON routes nested deeper than maxCaddyJSONDepth, not read
	// drop: takes the forwarded-to addresses on the proxy's own machine out of a list.
	drop func([]FileAddress) []FileAddress
}

// proxyPairs finds the name → forwarded-to address pairs in text.
func proxyPairs(text string) []ProxyPair {
	return readProxies(text, readJSONDoc(text).v).pairs
}

// readProxies runs every proxy reader on text. doc: the text decoded as
// JSON (readJSONDoc), shared so a JSON file is decoded once; nil otherwise.
func readProxies(text string, doc any) proxyRead {
	var c pairCollector
	deep := 0
	caddyPairs(text, &c)
	if servers := caddyServers(doc); servers != nil {
		walkCaddyJSON(servers, caddyVisitor{proxy: c.add, local: c.unreadable, deep: func(n int) { deep += n }})
	}
	nginxPairs(text, c.add)
	traefikPairs(text, c.add)
	npmPairs(doc, c.add)
	return proxyRead{pairs: c.out, notPaired: c.notPaired(), noAddress: c.noAddress(), local: c.local, tooDeep: deep, drop: c.dropLoopbackUps}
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
	if strings.HasPrefix(tok, "[") {
		// An IPv6 address with its port: "[::1]:9000" (Task 164: ::1 is the proxy's own machine).
		ap, err := netip.ParseAddrPort(tok)
		if err != nil || ap.Port() == 0 {
			return FileAddress{}, false
		}
		return FileAddress{Host: ap.Addr().WithZone("").Unmap().String(), Port: int(ap.Port())}, true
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
func caddyPairs(text string, c *pairCollector) {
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
					} else {
						c.unreadable(f)
					}
				}
				c.add(names, ups)
			case fields[0] == "to" && inProxy == depth:
				var ups []FileAddress
				for _, f := range fields[1:] {
					if u, ok := parseUpstream(f); ok {
						ups = append(ups, u)
					} else {
						c.unreadable(f)
					}
				}
				c.add(names, ups)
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
	passes := nginxProxyPassRe.FindAllStringSubmatch(block, -1)
	if len(passes) == 0 {
		return // a block that forwards nowhere has nothing to pair
	}
	var names []string
	for _, m := range nginxServerNameRe.FindAllStringSubmatch(block, -1) {
		names = append(names, strings.Fields(m[1])...)
	}
	var ups []FileAddress
	for _, m := range passes {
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

// npmPairs reads an Nginx Proxy Manager export (doc: the file decoded as
// JSON, nil when it isn't JSON): every object with domain_names,
// forward_host and forward_port.
func npmPairs(doc any, add func([]string, []FileAddress)) {
	if doc == nil {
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
				var names []string
				for _, n := range dn {
					if s, ok := n.(string); ok {
						names = append(names, s)
					}
				}
				var ups []FileAddress
				if u, ok := parseUpstream(tok); ok {
					ups = []FileAddress{u}
				}
				// With no address HOPS can use, its names are still counted (noAddress).
				add(names, ups)
			}
			for _, e := range t {
				walk(e, depth+1)
			}
		}
	}
	walk(doc, 0)
}

// maxCaddyJSONDepth: the deepest Caddy JSON routes are followed (a route's
// subroute's routes, and so on). Real ones nest two or three deep.
const maxCaddyJSONDepth = 32

// Fixed limits on decoding a JSON file (not settings). Decoding builds a
// value for every piece of the file, so a file built to use up memory is
// refused before it is decoded: more than maxJSONPieces pieces (values,
// objects and lists), or parts nested more than maxJSONDepth deep. A real
// Caddy config or Nginx Proxy Manager export uses a small part of each.
const (
	maxJSONPieces = 250_000
	maxJSONDepth  = 256
)

var (
	jsonTooManyText = "HOPS didn't read this file: it holds far more pieces than a real Caddy or Nginx Proxy Manager file. Save it from your proxy again, or paste only the addresses."
	jsonTooDeepText = fmt.Sprintf("HOPS didn't read this file: its parts are nested more than %d deep, which a real Caddy or Nginx Proxy Manager file never is. Save it from your proxy again, or paste only the addresses.", maxJSONDepth)
)

// Caddy's JSON config's markers in their places: "apps": {, "http": { and
// "servers": {. Said of a broken file only when all three are there.
var caddyJSONMarkerRes = []*regexp.Regexp{
	regexp.MustCompile(`"apps"\s*:\s*\{`),
	regexp.MustCompile(`"http"\s*:\s*\{`),
	regexp.MustCompile(`"servers"\s*:\s*\{`),
}

// jsonDoc is a file read as JSON, once, for every reader that needs it.
type jsonDoc struct {
	v any // the decoded value; nil when not decoded
	// unreadable: the text is shaped like JSON but isn't valid JSON; caddy:
	// and it has Caddy's JSON config's markers in their places.
	unreadable, caddy bool
	// refused: valid JSON built to use up memory, in plain words; nothing of
	// the file is read then.
	refused string
}

// readJSONDoc reads text as JSON when it is shaped like it (an object
// starting with a "key", or a list of objects). Only a file a JSON reader
// needs (Caddy's JSON config, an Nginx Proxy Manager export) is decoded;
// other valid JSON gets the generic text scan, like any text.
func readJSONDoc(text string) jsonDoc {
	t := strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if !looksJSON(t) {
		return jsonDoc{}
	}
	caddy := true
	for _, re := range caddyJSONMarkerRes {
		if !re.MatchString(t) {
			caddy = false
			break
		}
	}
	b := []byte(t)
	if !json.Valid(b) {
		return jsonDoc{unreadable: true, caddy: caddy}
	}
	npm := strings.Contains(t, `"forward_host"`) && strings.Contains(t, `"domain_names"`)
	if !caddy && !npm {
		return jsonDoc{}
	}
	if why := jsonTooBig(b); why != "" {
		return jsonDoc{refused: why}
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return jsonDoc{unreadable: true, caddy: caddy}
	}
	return jsonDoc{v: v}
}

// looksJSON: t (trimmed) starts like a JSON object with a key ({"…) or a
// list of objects ([{…). A Caddyfile's global block ({ then a word) and a
// TOML table ([[…) don't.
func looksJSON(t string) bool {
	if len(t) < 2 || (t[0] != '{' && t[0] != '[') {
		return false
	}
	rest := strings.TrimLeft(t[1:], " \t\r\n")
	if rest == "" {
		return false
	}
	if t[0] == '{' {
		return rest[0] == '"'
	}
	return rest[0] == '{'
}

// jsonTooBig says why valid JSON b is refused ("" when it isn't): one pass,
// counting pieces and depth outside strings, building nothing.
func jsonTooBig(b []byte) string {
	depth, pieces := 0, 0
	inStr, esc := false, false
	for _, c := range b {
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			pieces++
			if depth++; depth > maxJSONDepth {
				return jsonTooDeepText
			}
		case '}', ']':
			depth--
		case ',':
			pieces++
		}
		if pieces > maxJSONPieces {
			return jsonTooManyText
		}
	}
	return ""
}

// caddyServers is doc's apps.http.servers: Caddy's JSON config's servers
// (nil when doc isn't Caddy's JSON config).
func caddyServers(doc any) map[string]any {
	root, _ := doc.(map[string]any)
	apps, _ := root["apps"].(map[string]any)
	httpApp, _ := apps["http"].(map[string]any)
	servers, _ := httpApp["servers"].(map[string]any)
	return servers
}

// caddyVisitor is told what a Caddy JSON config holds, route by route: each
// route's own host names, each reverse_proxy (the names it answers for and
// the addresses it forwards to), and each path a route matches.
type caddyVisitor struct {
	host  func(name string)
	proxy func(names []string, ups []FileAddress)
	path  func(p string)
	local func(dial string) // a dial parseUpstream didn't take (counted when it is a container name or localhost)
	deep  func(n int)       // n routes nested past maxCaddyJSONDepth, not read
}

// walkCaddyJSON goes through every server's routes (and its error routes),
// in server-name order. A nested route with no host of its own uses its
// enclosing route's. Bounded: routes nested deeper than maxCaddyJSONDepth are
// not followed (counted, through v.deep), pairCollector caps the pairing
// work (and counts what it leaves), and every other step is one step per
// part of the decoded file (at most maxJSONPieces).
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
		if v.deep != nil && len(list) > 0 {
			v.deep(len(list))
		}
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
				// limit); pairCollector drops the ones that aren't names and
				// counts any past what it pairs.
				if v.host != nil {
					v.host(s)
				}
				own = append(own, s)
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
			// Called with no address HOPS can use too, so its names are counted (noAddress).
			v.proxy(hosts, caddyUpstreams(hm, v.local))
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
func caddyUpstreams(h map[string]any, local func(string)) []FileAddress {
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
		} else if local != nil {
			local(dial)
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
