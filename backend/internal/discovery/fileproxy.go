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
	"iter"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

// ProxyPair is one name a proxy answers for, and one address it forwards to.
type ProxyPair struct {
	Name     string      // the site's name, lower case
	Upstream FileAddress // the address it forwards to (Scheme may be "", Port 0 when none was written)
	PathOnly bool        // it is forwarded there only from a path of its own (/sonarr), never for its main page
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
	// maxSnippetLines: the most Caddyfile snippet lines read for all its imports together.
	maxSnippetLines = 200_000
	// maxSnippetLineBytes: the most one snippet line may grow to with an
	// import's arguments put in; maxSnippetBytes: the most all imports
	// together may grow to (Task 161 fix round, I1). A real one is a few
	// dozen bytes; past either, the rest is counted, never read.
	maxSnippetLineBytes = 64 << 10
	maxSnippetBytes     = 2 << 20
	// maxSnippetPlaceholders: the most {args…} in one snippet line (a real
	// one has one or two); a line with more is counted, never read (R1).
	maxSnippetPlaceholders = 64
	// maxNginxTargetBytes, maxNginxSetBytes, maxNginxTargetVars: the longest
	// proxy_pass target and "set" value HOPS puts together, and the most
	// "$" values in one target (I2). A real host:port is short; past these,
	// the target is a value HOPS can't read (its names are counted).
	maxNginxTargetBytes = 512
	maxNginxSetBytes    = 255
	maxNginxTargetVars  = 8
	// maxNginxBuiltBytes: the most all put-together targets of one file may
	// come to; past it, the rest are counted, never built.
	maxNginxBuiltBytes = 4 << 20
)

// pairCollector gathers unique pairs under the fixed limits above, and
// counts what it couldn't use, so the check can say so.
type pairCollector struct {
	out  []ProxyPair
	seen map[ProxyPair]int // each pair's place in out (its PathOnly left out)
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
	// loopback: forwarded-to addresses on 127.x.x.x or ::1 (Task 164): the
	// proxy's own machine, exactly like localhost. Never paired, and taken
	// out of the addresses HOPS checks (dropLoopbackUps).
	loopback map[hostPort]bool
	// forwarding: every site name a proxy setting forwards somewhere (with
	// or without an address HOPS can use; at most maxFileOverflowTracked,
	// forwardingOver counts the rest). The ones never offered with a usable
	// address are noAddress (Task 164: a recognised proxy file that paired
	// fewer names than it has always says so).
	forwarding     map[string]bool
	forwardingOver int
	// assembled (Task 161): forwarded-to addresses put together from a
	// proxy's own settings (nginx "set $upstream_app 192.0.2.5; set
	// $upstream_port 8080;"), by host. The file holds only their bare host
	// ("192.0.2.5"), so the address HOPS checks is the assembled one
	// (useAssembled), and the pair matches it.
	assembled  map[string][]FileAddress
	assembledN int
	// tooDeep: Traefik settings nested deeper than maxTraefikDepth, not read.
	tooDeep int
	// nginxBuilt: the bytes of nginx targets put together so far (maxNginxBuiltBytes).
	nginxBuilt int
	// patterns: site names that are patterns, not one site's name (fix round, M-b).
	patterns    int
	patternSeen map[string]bool
	// notSites: names the proxy's settings say aren't a site (an Nginx Proxy Manager certificate's names; at most
	// maxFileOverflowTracked), taken out of the addresses unless the proxy forwards them somewhere too.
	notSites map[string]bool
	// turnedOff: the sites the proxy's settings turn off (an Nginx Proxy Manager proxy host with "enabled":
	// false), each by its names; their names are notSites, and the addresses they forward to
	// offUps (at most maxFileOverflowTracked), so none of them is read, unless a site that is on uses them too.
	turnedOff []string
	offUps    map[string]bool
	// notHosts: the one-word names (and ports) the settings forward to with http:// that are no site of their own, taken out of
	// the addresses (dropNotHosts): true for a block of the same file ("http://grafana_up"), false for a container
	// ("http://sonarr:8989"), which only the count of its names says (noAddress), so only when there are any.
	notHosts map[FileAddress]bool // by Host and Port
}

// notHost records tok, a forwarded-to address HOPS can't use, when it is a one-word name with http:// (notHosts).
func (c *pairCollector) notHost(tok string, block bool) {
	a, ok := parseFileURL(strings.Trim(strings.TrimSpace(tok), `"';,`))
	if !ok || strings.ContainsAny(a.Host, ".:") || len(c.notHosts) >= maxFileOverflowTracked {
		return
	}
	if c.notHosts == nil {
		c.notHosts = map[FileAddress]bool{}
	}
	at := FileAddress{Host: a.Host, Port: a.Port}
	c.notHosts[at] = c.notHosts[at] || block
}

// dropNotHosts takes the names in notHosts out of addrs, in place: the list can be as big as the file.
func (c *pairCollector) dropNotHosts(addrs []FileAddress) []FileAddress {
	if len(c.notHosts) == 0 {
		return addrs
	}
	return slices.DeleteFunc(addrs, func(a FileAddress) bool {
		block, ok := c.notHosts[FileAddress{Host: a.Host, Port: a.Port}]
		return ok && a.Scheme != "" && (block || c.sites() > 0)
	})
}

// turnOff records a site the proxy's settings turn off: its names, and the host it forwards to ("" for none).
func (c *pairCollector) turnOff(names []string, up string) {
	for _, n := range names {
		c.notSite(n)
	}
	if up = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(up)), "."); up != "" {
		if c.offUps == nil {
			c.offUps = map[string]bool{}
		}
		if len(c.offUps) < maxFileOverflowTracked {
			c.offUps[up] = true
		}
	}
	if len(names) > 0 && len(c.turnedOff) < maxFileOverflowTracked {
		c.turnedOff = append(c.turnedOff, strings.Join(names, ", "))
	}
}

// notSite records n, a name the proxy's settings say isn't a site.
func (c *pairCollector) notSite(n string) {
	n = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
	if c.notSites == nil {
		c.notSites = map[string]bool{}
	}
	if len(c.notSites) < maxFileOverflowTracked {
		c.notSites[n] = true
	}
}

// dropNotSites takes out of addrs every bare name (no scheme, port or path) that isn't a site (notSites) and that
// no proxy setting forwards somewhere, and every bare address only a site that is turned off forwards to (offUps:
// one a site that is on forwards to too is put together, so kept).
func (c *pairCollector) dropNotSites(addrs []FileAddress) []FileAddress {
	if len(c.notSites) == 0 && len(c.offUps) == 0 {
		return addrs
	}
	out := addrs[:0:0]
	for _, a := range addrs {
		bare := a.Scheme == "" && a.Port == 0 && a.Path == ""
		if bare && (c.notSites[a.Host] && !c.forwarding[a.Host] || c.offUps[a.Host] && len(c.assembled[a.Host]) == 0) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// assemble records u, put together from settings, as the address its bare host stands for.
func (c *pairCollector) assemble(u FileAddress) {
	if c.assembledN >= maxProxyPairs || slices.Contains(c.assembled[u.Host], u) {
		return
	}
	if c.assembled == nil {
		c.assembled = map[string][]FileAddress{}
	}
	c.assembled[u.Host] = append(c.assembled[u.Host], u)
	c.assembledN++
}

// useAssembled swaps each bare host in addrs (no scheme, port or path) that
// stands for an assembled forwarded-to address for that address (Task 161),
// so the name's row is paired with it and, when the name gives no row, the
// address checked is the one the proxy uses. At most maxFileAddresses.
func (c *pairCollector) useAssembled(addrs []FileAddress) []FileAddress {
	if len(c.assembled) == 0 {
		return addrs
	}
	seen := map[FileAddress]bool{}
	for _, a := range addrs {
		seen[a] = true
	}
	out := make([]FileAddress, 0, len(addrs))
	for _, a := range addrs {
		ups, ok := c.assembled[a.Host]
		if !ok || a.Scheme != "" || a.Port != 0 || a.Path != "" {
			out = append(out, a)
			continue
		}
		swapped := false
		for _, u := range ups {
			if seen[u] || (swapped && len(out) >= maxFileAddresses) {
				continue
			}
			seen[u] = true
			out = append(out, u)
			swapped = true
		}
		// With none added, its assembled addresses are already in the list.
	}
	return out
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

// loopbackHost: a host on 127.x.x.x or ::1, the machine it is written on.
func loopbackHost(h string) bool {
	ip, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil && ip.WithZone("").Unmap().IsLoopback()
}

// maxNamesListsKept: the most names lists siteNamesOf keeps worked out (a fixed limit).
const maxNamesListsKept = 1024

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
		if strings.Contains(n, "*") || strings.HasPrefix(n, "~") {
			c.countPattern(n) // "sonarr.*", "*.example.com", "~^nas": said, never dropped quietly
			continue
		}
		if !validFileHost(n) {
			continue
		}
		if _, err := netip.ParseAddr(n); err == nil {
			continue // an address is not a name
		}
		e.names = append(e.names, n)
	}
	if c.valid == nil || len(c.valid) >= maxNamesListsKept {
		// Only the latest lists are kept (c2b): a list is used again only by the site it belongs to, while that
		// site is read, so the file's thousands of sites never stay in memory. The flags dropped with the old
		// ones only save work: offeredNames and forwarding count each name once on their own.
		c.valid = map[namesKey]*siteNameList{}
	}
	c.valid[k] = e
	return e
}

// add pairs each site name with each forwarded-to address: at most
// maxProxyPerBlock of each in one call, within maxProxyPairs and
// maxProxyWork in all. What is left unpaired is counted (notPaired).
func (c *pairCollector) add(names []string, ups []FileAddress) { c.addFrom(names, ups, false) }

// addFrom is add; fromPath: the names forward there only from a path of their own (ProxyPair.PathOnly, unless the same
// pair is added for the main page too).
func (c *pairCollector) addFrom(names []string, ups []FileAddress, fromPath bool) {
	// An address on 127.x.x.x or ::1 is the proxy's own machine: like
	// localhost, never paired (Task 164), so a name with no other address
	// is counted in noAddress.
	usable := ups[:0:0]
	for _, u := range ups {
		if loopbackHost(u.Host) {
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
		c.seen = map[ProxyPair]int{}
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
			if i, ok := c.seen[p]; ok {
				c.out[i].PathOnly = c.out[i].PathOnly && fromPath
				continue
			}
			c.seen[p] = len(c.out)
			p.PathOnly = fromPath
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

// sites: the site names a proxy setting forwards somewhere, paired or not,
// patterns among them (above 0, the file holds a reverse proxy's settings).
func (c *pairCollector) sites() int {
	return len(c.forwarding) + c.forwardingOver + c.patterns
}

// countPattern counts a site name that is a pattern (a wildcard like
// sonarr.* or *.example.com, or nginx's ~regex), each distinct one once:
// not one site's name, so HOPS lists that site by its address instead.
func (c *pairCollector) countPattern(n string) {
	if c.patternSeen == nil {
		c.patternSeen = map[string]bool{}
	}
	if c.patternSeen[n] {
		return
	}
	if len(c.patternSeen) < maxFileOverflowTracked {
		c.patternSeen[n] = true
	}
	c.patterns++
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

// proxyRead is what the proxy readers found in a file: the pairs, and the
// counts the check must say.
type proxyRead struct {
	pairs     []ProxyPair
	notPaired int      // names and forwarded-to addresses past the limits, not matched
	noAddress int      // names forwarded only to addresses HOPS can't use, not matched
	tooDeep   int      // Caddy JSON routes and Traefik settings nested deeper than HOPS reads, not read
	turnedOff []string // the sites the proxy's settings turn off, each by its names (Extracted.TurnedOff)
	sites     int      // site names the proxy settings forward somewhere, paired or not
	patterns  int      // site names that are patterns (sonarr.*, *.example.com), not one site's name
	// fix: takes the forwarded-to addresses on the proxy's own machine out of
	// a list, and puts each assembled address in place of its bare host.
	fix func([]FileAddress) []FileAddress
}

// readProxies runs every proxy reader on text. doc: the text decoded as
// JSON (readJSONDoc), shared so a JSON file is decoded once; nil otherwise.
func readProxies(text string, doc any) proxyRead {
	var c pairCollector
	deep := 0
	caddyPairs(text, &c)
	if servers := caddyServers(doc); servers != nil {
		walkCaddyJSON(servers, caddyVisitor{proxy: c.add, deep: func(n int) { deep += n }})
	}
	nginxPairs(text, &c)
	traefikPairs(text, &c)
	npmPairs(doc, &c)
	haproxyPairs(text, &c)
	apachePairs(text, &c)
	fix := func(addrs []FileAddress) []FileAddress {
		return c.useAssembled(c.dropNotSites(c.dropNotHosts(c.dropLoopbackUps(addrs))))
	}
	return proxyRead{pairs: c.out, notPaired: c.notPaired(), noAddress: c.noAddress(), tooDeep: deep + c.tooDeep,
		turnedOff: c.turnedOff, sites: c.sites(), patterns: c.patterns, fix: fix}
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
		if !ok || a.Scheme != "http" && a.Scheme != "https" || !strings.ContainsAny(a.Host, ".:") {
			return FileAddress{}, false
		}
		a.Path = ""
		return a, true
	}
	if strings.HasPrefix(tok, "[") {
		// An IPv6 address with its port: "[::1]:9000" (Task 164: ::1 is the proxy's own machine).
		if ip, err := netip.ParseAddr(strings.Trim(tok, "[]")); err == nil && strings.HasSuffix(tok, "]") {
			return FileAddress{Host: ip.WithZone("").Unmap().String()}, true // "[fd00::5]", no port
		}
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

// siteNames reads the names of a site address list ("a.example.com, http://b.example.com:443"): at most
// maxProxyPerBlock, the rest counted in c (c2c: a list built to be big never grows with the file).
func siteNames(s string, c *pairCollector) []string {
	var out []string
	for f := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if len(out) >= maxProxyPerBlock {
			c.offeredOver++ // past the most HOPS reads for one site: counted, said with the other limits
			continue
		}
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

// maxLineFields: the most words of one line a proxy reader keeps (a site's names or addresses, at most
// maxProxyPerBlock, and the words before them); fieldsUpTo counts the rest.
const maxLineFields = maxProxyPerBlock + 4

// fieldsUpTo is strings.Fields(s), but at most n words are kept; more is how many there were past them (c2c: one
// line built to be big never makes a list as big as itself).
func fieldsUpTo(s string, n int) (fields []string, more int) {
	for f := range strings.FieldsSeq(s) {
		if len(fields) < n {
			fields = append(fields, f)
		} else {
			more++
		}
	}
	return fields, more
}

// eachMatch calls f with each match of re in s (its submatch indexes in s), in order, as
// FindAllStringSubmatchIndex lists them, but one at a time: a file built to hold millions of matches never holds a
// list of them (c2c). at says whether a match may start at i where the search resumed; it is for a pattern that
// starts with ^ (the start of s, or with (?m) of a line), which the resumed search would otherwise take as the start
// of s. nil: any match. f returns false to stop; it may move m[1], where the search goes on.
func eachMatch(re *regexp.Regexp, s string, at func(s string, i int) bool, f func(m []int) bool) {
	for pos := 0; pos <= len(s); {
		m := re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			return
		}
		if m[0] == 0 && pos > 0 && at != nil && !at(s, pos) {
			pos++ // its ^ matched only because the search resumed here
			continue
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		if !f(m) {
			return
		}
		pos = max(m[1], m[0]+1)
	}
}

// atLineStart: a (?m)^ pattern may match at i only at a line's start.
func atLineStart(s string, i int) bool { return i == 0 || s[i-1] == '\n' }

// nginxSetting is a setting of an nginx block: its word, and the pattern of its value, which starts right after the word.
type nginxSetting struct {
	word  string
	value *regexp.Regexp
}

// eachNginxSetting calls f with each place set stands in block with a value (the value pattern's submatch indexes in
// block), in order, one at a time (eachMatch's way), without those in a comment. The block is read where it is: a copy
// without its comments could be as big as the file (c2c). The word is found first and its value read only when it isn't
// in a comment, so a file of comments that name a setting is read in step with its size.
func eachNginxSetting(set nginxSetting, block string, f func(m []int) bool) {
	last := strings.LastIndexByte(block, ';') // every setting ends in one: none starts past it
	from, to := 0, 0                          // the comment last found, up to its line's end
	for pos := 0; pos <= last; {
		k := strings.Index(block[pos:], set.word)
		if k < 0 || pos+k > last {
			return
		}
		word := pos + k
		pos = word + len(set.word)
		if word > 0 && strings.IndexByte(" \t\n\r\f{;", block[word-1]) < 0 {
			continue // the end of another word
		}
		for to <= word {
			k := strings.IndexByte(block[to:], '#')
			if k < 0 {
				from, to = len(block)+1, len(block)+1 // no more comments
				break
			}
			from = to + k
			if to = len(block); strings.IndexByte(block[from:], '\n') >= 0 {
				to = from + strings.IndexByte(block[from:], '\n')
			}
		}
		if word >= from {
			pos = to
			continue
		}
		m := set.value.FindStringSubmatchIndex(block[pos:])
		if m == nil {
			continue
		}
		for i := range m {
			m[i] += pos
		}
		if !f(m) {
			return
		}
		pos = m[1]
	}
}

// nginxWords are the words of a setting's value, which may go on over several lines, without their comments.
func nginxWords(value string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for line := range strings.Lines(value) {
			for w := range strings.FieldsSeq(stripComment(line)) {
				if !yield(w) {
					return
				}
			}
		}
	}
}

// stripComment cuts a "#" comment off a line.
func stripComment(line string) string {
	if k := strings.IndexByte(line, '#'); k >= 0 {
		return line[:k]
	}
	return line
}

// caddyLine is one Caddyfile line, comment cut, trimmed, with the brace
// depth before it and the top-level block it is in.
type caddyLine struct {
	text  string
	depth int
	block int
}

// caddyLines cuts a Caddyfile into lines with their depth and block, one at a
// time: nothing is held for the whole file (a file of millions of short lines
// would otherwise hold a list as big as several copies of itself; c2b).
func caddyLines(text string) iter.Seq[caddyLine] {
	return func(yield func(caddyLine) bool) {
		depth, block := 0, -1
		for line := range strings.Lines(text) {
			l := strings.TrimSpace(stripComment(line))
			if l == "" {
				continue
			}
			if depth == 0 && strings.HasSuffix(l, "{") {
				block++
			}
			if !yield(caddyLine{l, depth, block}) {
				return
			}
			depth += strings.Count(l, "{") - strings.Count(l, "}")
			if depth < 0 {
				depth = 0
			}
		}
	}
}

// caddyArgsRe: a snippet's argument placeholder, {args[0]} / {args.0} (one)
// or {args[:]} / {args[1:]} (several).
var caddyArgsRe = regexp.MustCompile(`\{args(?:\[(\d+)\]|\.(\d+)|\[(\d*):(\d*)\])\}`)

// caddyArgs puts an import's arguments in a snippet line's placeholders.
// ok is false when the line would grow past maxSnippetLineBytes (nothing
// past that is built).
func caddyArgs(l string, args []string) (string, bool) {
	size, over := len(l), false
	out := caddyArgsRe.ReplaceAllStringFunc(l, func(m string) string {
		if over {
			return ""
		}
		s := caddyArgsRe.FindStringSubmatch(m)
		pick := []string(nil)
		if idx := s[1] + s[2]; idx != "" {
			i, err := strconv.Atoi(idx)
			if err != nil || i >= len(args) {
				return m
			}
			pick = args[i : i+1]
		} else {
			from, to := 0, len(args)
			if s[3] != "" {
				from, _ = strconv.Atoi(s[3])
			}
			if s[4] != "" {
				to, _ = strconv.Atoi(s[4])
			}
			if from > to || to > len(args) {
				return m
			}
			pick = args[from:to]
		}
		n := len(pick)
		for _, a := range pick {
			n += len(a)
		}
		if size += n - len(m); size > maxSnippetLineBytes {
			over = true
			return ""
		}
		return strings.Join(pick, " ")
	})
	if over {
		return "", false
	}
	return out, true
}

// caddyPairs reads Caddyfile site blocks: "names {" at the top, and every
// reverse_proxy (and its "to" lines) inside. Task 161 adds the two common
// layouts that hold a site's name or its address elsewhere:
//   - named host matchers (a wildcard site, as Caddy's docs advise for one
//     certificate: "*.example.com { @nas host nas.example.com; handle @nas
//     { reverse_proxy … } }"): the reverse_proxy inside "handle @nas", or
//     "reverse_proxy @nas …", answers for the matcher's names;
//   - snippets with arguments ("(proxy) { reverse_proxy {args[0]} }" and
//     "import proxy 192.0.2.5:5000"): the import's arguments go in.
//
// An import of a snippet that isn't in the file, given arguments, is a
// site whose address HOPS can't read: its names are counted (noAddress).
func caddyPairs(text string, c *pairCollector) {
	snippets := map[string][]caddyLine{}
	matchers := map[int]map[string][]string{}
	// What the first pass keeps for the second is bounded (c2c): at most maxProxyPerBlock snippet lines, and
	// maxProxyPairs matcher names in all (maxProxyPerBlock for one matcher); the rest is counted.
	snippetLines, matcherNamesN := 0, 0
	addMatcherNames := func(m map[string][]string, name string, hs []string) {
		room := min(maxProxyPerBlock-len(m[name]), maxProxyPairs-matcherNamesN)
		if _, ok := m[name]; !ok && len(m) >= maxProxyPerBlock {
			room = 0 // a block of more matchers than one site may have names
		}
		room = max(room, 0)
		if len(hs) > room {
			c.offeredOver += len(hs) - room // past the most HOPS reads: counted, said with the other limits
			hs = hs[:room]
		}
		if len(hs) > 0 {
			m[name] = append(m[name], hs...)
			matcherNamesN += len(hs)
		}
	}
	// First pass: the snippets, and each site block's host matchers.
	snippet := ""
	inMatcher := ""
	for ln := range caddyLines(text) {
		if ln.depth == 0 {
			snippet, inMatcher = "", ""
			if head := strings.TrimSpace(strings.TrimSuffix(ln.text, "{")); strings.HasPrefix(head, "(") && strings.HasSuffix(head, ")") {
				snippet = strings.TrimSpace(head[1 : len(head)-1])
			}
			continue
		}
		if snippet != "" {
			// Only what an import uses: its reverse_proxy and "to" lines (and the braces around them).
			if f := firstWord(ln.text); f == "reverse_proxy" || f == "to" {
				if strings.Count(ln.text, "{args") > maxSnippetPlaceholders {
					c.offeredOver++ // built to be slow: counted, said with the other limits
					continue
				}
				if snippetLines >= maxProxyPerBlock {
					c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
					continue
				}
				snippetLines++
				snippets[snippet] = append(snippets[snippet], ln)
			}
			continue
		}
		if inMatcher != "" {
			if ln.depth == 1 {
				inMatcher = ""
			} else {
				if firstWord(ln.text) == "host" {
					fields, more := fieldsUpTo(ln.text, maxLineFields)
					c.offeredOver += more
					addMatcherNames(matchers[ln.block], inMatcher, fields[1:])
				}
				continue
			}
		}
		if ln.depth == 1 && strings.HasPrefix(ln.text, "@") {
			fields, more := fieldsUpTo(ln.text, maxLineFields)
			if len(fields) < 2 {
				continue
			}
			if matchers[ln.block] == nil {
				if len(matchers) >= maxProxyPairs {
					c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
					continue
				}
				matchers[ln.block] = map[string][]string{}
			}
			switch {
			case fields[1] == "{":
				inMatcher = fields[0]
			case fields[1] == "host":
				c.offeredOver += more
				addMatcherNames(matchers[ln.block], fields[0], fields[2:])
			}
		}
	}
	// Second pass: the site blocks.
	type scope struct {
		depth    int
		names    []string
		fromPath bool // inside a block for one path of the site (handle_path /sonarr/* {)
	}
	var scopes []scope
	inProxy := -1  // depth of an open reverse_proxy { block
	snipWork := 0  // snippet lines read for imports, at most maxSnippetLines
	snipBytes := 0 // what those lines grew to, at most maxSnippetBytes
	matcherNames := func(block int, tok string) ([]string, bool) {
		hs, ok := matchers[block][tok]
		return hs, ok && len(hs) > 0
	}
	proxyFromPath := false // the open reverse_proxy block is for one path
	proxyLine := func(fields []string, names []string, depth, block int, fromPath bool) {
		args := fields[1:]
		if len(args) > 0 && strings.HasPrefix(args[0], "@") {
			if hs, ok := matcherNames(block, args[0]); ok {
				names = hs
			}
			args = args[1:]
		} else if len(args) > 0 && ownPath(args[0]) {
			fromPath, args = true, args[1:] // reverse_proxy /sonarr/* 192.0.2.5:8989
		}
		proxyFromPath = fromPath
		var ups []FileAddress
		for _, f := range args {
			if f == "{" {
				inProxy = depth + 1
				continue
			}
			ups = upstreamInto(c, ups, f)
		}
		c.addFrom(names, ups, fromPath)
	}
	toLine := func(fields []string, names []string) {
		var ups []FileAddress
		for _, f := range fields[1:] {
			ups = upstreamInto(c, ups, f)
		}
		c.addFrom(names, ups, proxyFromPath)
	}
	for ln := range caddyLines(text) {
		if ln.depth == 0 {
			scopes, inProxy = nil, -1
			head := strings.TrimSpace(strings.TrimSuffix(ln.text, "{"))
			if strings.HasSuffix(ln.text, "{") && strings.Count(ln.text, "{") == 1 && head != "" && !strings.HasPrefix(head, "(") {
				scopes = []scope{{1, siteNames(head, c), false}}
			}
			continue
		}
		if len(scopes) == 0 {
			continue
		}
		for len(scopes) > 1 && scopes[len(scopes)-1].depth > ln.depth {
			scopes = scopes[:len(scopes)-1]
		}
		if inProxy > ln.depth {
			inProxy = -1
		}
		names, fromPath := scopes[len(scopes)-1].names, scopes[len(scopes)-1].fromPath
		fields, more := fieldsUpTo(ln.text, maxLineFields)
		if w := fields[0]; w == "reverse_proxy" || w == "to" && inProxy == ln.depth || w == "import" {
			c.offeredOver += more // addresses past the most HOPS reads for one site: counted
		}
		switch {
		case fields[0] == "reverse_proxy":
			proxyLine(fields, names, ln.depth, ln.block, fromPath)
		case fields[0] == "to" && inProxy == ln.depth:
			toLine(fields, names)
		case fields[0] == "import" && len(fields) >= 2:
			body, ok := snippets[fields[1]]
			args := fields[2:]
			if !ok {
				if len(args) > 0 {
					c.add(names, nil) // a snippet that isn't in the file: its address can't be read
				}
				continue
			}
			// Once the file's budget is spent, each further import is counted
			// before anything is built (R1): many small imports can't add up.
			if snipWork += len(body); snipWork > maxSnippetLines || snipBytes >= maxSnippetBytes {
				c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
				continue
			}
			snipProxy := -1
			for _, sl := range body {
				if snipProxy > sl.depth {
					snipProxy = -1
				}
				line, ok := caddyArgs(sl.text, args)
				// Charged for the work (the line read and what it grew to), not only
				// the result; a line cut at its limit cost up to that limit (N12).
				grew := len(line)
				if !ok {
					grew = maxSnippetLineBytes
				}
				if snipBytes += len(sl.text) + grew; !ok || snipBytes > maxSnippetBytes {
					c.offeredOver++ // grew past the most HOPS reads: counted, said with the other limits
					break
				}
				f, more := fieldsUpTo(line, maxLineFields)
				c.offeredOver += more
				switch {
				case f[0] == "reverse_proxy":
					inProxy = -1
					proxyLine(f, names, sl.depth, ln.block, fromPath)
					if inProxy >= 0 {
						snipProxy, inProxy = sl.depth+1, -1
					}
				case f[0] == "to" && snipProxy == sl.depth:
					toLine(f, names)
				}
			}
		case strings.HasSuffix(ln.text, "{") && len(fields) >= 3 && strings.HasPrefix(fields[1], "@"):
			// handle @nas {, handle_path @nas {, route @nas {: inside, the matcher's names.
			if hs, ok := matcherNames(ln.block, fields[1]); ok {
				scopes = append(scopes, scope{ln.depth + 1, hs, fromPath})
			}
		case strings.HasSuffix(ln.text, "{") && len(fields) >= 3 && ownPath(fields[1]):
			// handle_path /sonarr/* {, handle /sonarr* {, route /sonarr/* {: inside, one path of the site.
			scopes = append(scopes, scope{ln.depth + 1, names, true})
		}
	}
}

// ownPathRe: a path that is one part of a site ("/sonarr", "/sonarr/*", nginx's "^/sonarr"), not all of it ("/", "/*").
var ownPathRe = regexp.MustCompile(`^\^?/[A-Za-z0-9_.-]`)

func ownPath(p string) bool { return ownPathRe.MatchString(p) }

// firstWord is the first word of a trimmed line.
func firstWord(l string) string {
	if k := strings.IndexAny(l, " \t"); k >= 0 {
		return l[:k]
	}
	return l
}

// upstreamInto adds the forwarded-to address f to ups, at most
// maxProxyPerBlock (one past that is counted, never kept); one HOPS can't
// read is left out, so a name with no other address is counted (noAddress).
func upstreamInto(c *pairCollector, ups []FileAddress, f string) []FileAddress {
	u, ok := parseUpstream(f)
	switch {
	case !ok:
		c.notHost(f, false) // left out
	case len(ups) >= maxProxyPerBlock:
		c.offeredOver++
	default:
		ups = append(ups, u)
	}
	return ups
}

var (
	nginxServerName = nginxSetting{"server_name", regexp.MustCompile(`^\s+([^;]+);`)}
	nginxListen     = nginxSetting{"listen", regexp.MustCompile(`^\s+([^;]+);`)}
	nginxProxyPass  = nginxSetting{"proxy_pass", regexp.MustCompile(`^\s+([^;\s]+)\s*;`)}
	nginxUpstreamRe = regexp.MustCompile(`(?m)^\s*upstream\s+([A-Za-z0-9_.-]+)\s*\{`)
	nginxUpServerRe = regexp.MustCompile(`^\s*server\s+([^;\s]+)`)
	// nginxSet: "set $upstream_app 192.0.2.5;" (SWAG) or "set $server "192.0.2.5";" (Nginx Proxy Manager).
	nginxSet   = nginxSetting{"set", regexp.MustCompile(`^\s+\$([A-Za-z0-9_]+)\s+("[^"]*"|'[^']*'|[^;\s]+)\s*;`)}
	nginxVarRe = regexp.MustCompile(`\$\{?([A-Za-z0-9_]+)\}?`)
)

// nginxNPMPass is the proxy_pass every Nginx Proxy Manager site uses, from an
// included file (conf.d/include/proxy.conf) that isn't in the site's own
// .conf: a server block with these three "set"s and no proxy_pass of its own
// forwards there.
const nginxNPMPass = "$forward_scheme://$server:$port"

// nginxPairs reads nginx server blocks: their server_name and every
// proxy_pass in them (an upstream block's servers when it names one). Task
// 161: a proxy_pass written with the block's own "set" values (SWAG's
// $upstream_proto://$upstream_app:$upstream_port, Nginx Proxy Manager's
// $forward_scheme://$server:$port) is put together from them.
func nginxPairs(text string, c *pairCollector) {
	if !strings.Contains(text, "proxy_pass") && !strings.Contains(text, "$forward_scheme") &&
		!(strings.Contains(text, "server_name") && strings.Contains(text, "listen")) {
		return
	}
	// upstream name { server a; server b; }
	// At most maxProxyPairs upstream blocks are kept, each with at most maxProxyPerBlock servers (c2c); the rest
	// are counted.
	upstreams := map[string][]FileAddress{}
	nextClose := -1 // where the next "}" is, so many open blocks don't each look 64 KB ahead
	eachMatch(nginxUpstreamRe, text, atLineStart, func(m []int) bool {
		name := text[m[2]:m[3]]
		if nextClose < m[1] {
			if k := strings.IndexByte(text[m[1]:], '}'); k >= 0 {
				nextClose = m[1] + k
			} else {
				nextClose = len(text)
			}
		}
		if nextClose-m[1] >= maxNginxUpstreamBytes || nextClose == len(text) {
			c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
			return true
		}
		if _, ok := upstreams[name]; !ok && len(upstreams) >= maxProxyPairs {
			c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
			return true
		}
		for line := range strings.Lines(text[m[1]:nextClose]) {
			if s := nginxUpServerRe.FindStringSubmatch(stripComment(line)); s != nil {
				if u, ok := parseUpstream(s[1]); ok {
					if len(upstreams[name]) >= maxProxyPerBlock {
						c.offeredOver++ // past the most HOPS reads for one site: counted
						continue
					}
					upstreams[name] = append(upstreams[name], u)
				}
			}
		}
		return true
	})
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
			switch {
			case serverAt < 0 && isServerOpen(text, i):
				serverAt, start = depth, i+1
			case serverAt < 0 && isLocationOpen(text, i):
				// A location block on its own (SWAG's subfolder confs,
				// fix round M-b): no name to pair, but the address it
				// forwards to is put together, so it is checked at the
				// right port.
				serverAt, start = depth, i+1
			}
			depth++
		case '}':
			depth--
			if depth == serverAt && serverAt >= 0 {
				nginxServerBlock(text[start:i], upstreams, c)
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

// isLocationOpen: the "{" at i ends a line that starts with "location"
// (looked for at most 256 bytes back).
func isLocationOpen(text string, i int) bool {
	head := text[max(0, i-256):i]
	if k := strings.LastIndexByte(head, '\n'); k >= 0 {
		head = head[k+1:]
	} else if i > 256 {
		return false
	}
	f := strings.Fields(head)
	return len(f) > 0 && f[0] == "location"
}

func isWordByte(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// nginxOwnPath tells, for places in a server block given in order, whether each is inside a location block for one path of
// the site ("location /sonarr {").
func nginxOwnPath(block string) func(at int) bool {
	i, depth, open := 0, 0, -1 // open: the depth of the path's block being read, -1 outside one
	return func(at int) bool {
		for ; i < at; i++ {
			switch block[i] {
			case '#':
				if nl := strings.IndexByte(block[i:], '\n'); nl >= 0 {
					i += nl
				}
			case '{':
				if open < 0 && isLocationOpen(block, i) {
					f := strings.Fields(block[strings.LastIndexByte(block[:i], '\n')+1 : i])
					if ownPath(f[len(f)-1]) {
						open = depth
					}
				}
				depth++
			case '}':
				if depth--; depth == open {
					open = -1
				}
			}
		}
		return open >= 0
	}
}

// nginxOwnSites: the names of a server block that serves its site itself (no proxy_pass), each put together with
// every port it listens on that isn't the usual one (80, or 443 with ssl), with https when that port has ssl.
func nginxOwnSites(block string, c *pairCollector) {
	var ports []FileAddress
	eachNginxSetting(nginxListen, block, func(m []int) bool {
		f := slices.Collect(nginxWords(block[m[2]:m[3]]))
		if len(f) == 0 || len(ports) >= maxProxyPerBlock {
			return true
		}
		where := f[0]
		if strings.HasPrefix(where, "unix:") {
			return true
		}
		if k := strings.LastIndexByte(where, ':'); k >= 0 {
			where = where[k+1:] // "192.168.50.5:81", "[::]:8443": the port
		}
		port := parsePort(where)
		ssl := slices.Contains(f[1:], "ssl")
		if port == 0 || port == 80 || port == 443 && ssl {
			return true
		}
		scheme := ""
		if ssl {
			scheme = "https"
		}
		if a := (FileAddress{Scheme: scheme, Port: port}); !slices.Contains(ports, a) {
			ports = append(ports, a)
		}
		return true
	})
	if len(ports) == 0 {
		return
	}
	n := 0
	eachNginxSetting(nginxServerName, block, func(m []int) bool {
		for name := range nginxWords(block[m[2]:m[3]]) {
			name = strings.TrimSuffix(strings.ToLower(name), ".")
			if n >= maxProxyPerBlock || !validFileHost(name) {
				continue // a pattern (*.example.com, ~regex), "_", or past the most HOPS reads for one site
			}
			n++
			for _, p := range ports {
				p.Host = name
				c.assemble(p)
			}
		}
		return true
	})
}

// nginxTarget puts a block's "set" values in a proxy_pass target, and cuts
// what follows the address (a path, or nginx's own $request_uri). ok is
// false when a "$" is left in the address itself (a value HOPS can't read).
func nginxTarget(target string, vars map[string]string) (string, bool) {
	if !strings.Contains(target, "$") {
		return target, true
	}
	// Bounded (I2): a long target, or one with many values, is one HOPS
	// can't read, so a crafted file can't make it grow.
	if len(target) > maxNginxTargetBytes || strings.Count(target, "$") > maxNginxTargetVars {
		return target, false
	}
	t := nginxVarRe.ReplaceAllStringFunc(target, func(m string) string {
		name := nginxVarRe.FindStringSubmatch(m)[1]
		if v, ok := vars[name]; ok && !strings.Contains(v, "$") {
			return v
		}
		return m
	})
	if k := strings.Index(t, "://"); k >= 0 {
		rest := t[k+3:]
		if j := strings.IndexAny(rest, "/$"); j > 0 {
			t = t[:k+3+j]
		}
	}
	return t, !strings.Contains(t, "$")
}

func nginxServerBlock(block string, upstreams map[string][]FileAddress, c *pairCollector) {
	// At most maxProxyPerBlock targets, "set" values and names in one block (c2c): more targets and names are
	// counted; a "set" past them stays unread, as a long one does (a target using it can't be read).
	type target struct {
		to       string
		fromPath bool // from one path of the site only (nginxOwnPath)
	}
	var targets []target
	inOwnPath := nginxOwnPath(block)
	eachNginxSetting(nginxProxyPass, block, func(m []int) bool {
		if len(targets) >= maxProxyPerBlock {
			c.offeredOver++ // past the most HOPS reads for one site: counted, said with the other limits
		} else {
			targets = append(targets, target{block[m[2]:m[3]], inOwnPath(m[2])})
		}
		return true
	})
	vars := map[string]string{}
	eachNginxSetting(nginxSet, block, func(m []int) bool {
		if v := strings.Trim(block[m[4]:m[5]], `"'`); len(v) <= maxNginxSetBytes {
			name := block[m[2]:m[3]]
			if _, ok := vars[name]; ok || len(vars) < maxProxyPerBlock {
				vars[name] = v // a longer one stays unread: a target using it can't be read (I2)
			}
		}
		return true
	})
	// Nginx Proxy Manager: its "location /" always forwards to the three
	// "set"s (from an included file), also when the host has custom
	// locations of its own (fix round, M-c).
	_, s := vars["server"]
	_, p := vars["port"]
	_, f := vars["forward_scheme"]
	if s && p && f && !slices.Contains(targets, target{to: nginxNPMPass}) {
		targets = append(targets, target{to: nginxNPMPass})
	}
	if len(targets) == 0 {
		// A block that forwards nowhere has nothing to pair. When it serves its site itself on a port of its own
		// (listen 8080), its names are checked at that port.
		nginxOwnSites(block, c)
		return
	}
	var names []string
	eachNginxSetting(nginxServerName, block, func(m []int) bool {
		for n := range nginxWords(block[m[2]:m[3]]) {
			if len(names) >= maxProxyPerBlock {
				c.offeredOver++ // past the most HOPS reads for one site: counted, said with the other limits
			} else {
				names = append(names, n)
			}
		}
		return true
	})
	var mainUps, pathUps []FileAddress
	for _, t := range targets {
		raw, ups := t.to, &mainUps
		if t.fromPath {
			ups = &pathUps
		}
		if strings.Contains(raw, "$") {
			// Each "$" value can add up to maxNginxSetBytes: past the file's
			// budget, the target is counted and not built (I2).
			if c.nginxBuilt += len(raw) + strings.Count(raw, "$")*maxNginxSetBytes; c.nginxBuilt > maxNginxBuiltBytes {
				c.offeredOver++
				continue
			}
		}
		target, ok := nginxTarget(raw, vars)
		if !ok {
			continue // its address is a value HOPS can't read: the names are counted (noAddress)
		}
		if scheme, name, ok := strings.Cut(target, "://"); ok && (scheme == "http" || scheme == "https") {
			if k := strings.IndexAny(name, "/:"); k >= 0 {
				name = name[:k]
			}
			if us, ok := upstreams[name]; ok {
				c.notHost(target, true)
				k := min(len(us), max(0, maxProxyPerBlock-len(*ups)))
				c.offeredOver += len(us) - k // past the most HOPS reads for one site: counted
				for _, u := range us[:k] {
					if scheme == "https" {
						u.Scheme = scheme // the block's servers are written without one
					}
					*ups = append(*ups, u)
				}
				continue
			}
		}
		u, ok := parseUpstream(target)
		if !ok {
			// A container name ("http://sonarr:8989"): the names are counted (noAddress). A block with no name
			// has none to count: its address stays and is checked.
			if slices.ContainsFunc(names, func(n string) bool { return n != "_" }) {
				c.notHost(target, false)
			}
			continue
		}
		if target != raw && !loopbackHost(u.Host) {
			c.assemble(u)
		}
		if len(*ups) < maxProxyPerBlock {
			*ups = append(*ups, u)
		} else {
			c.offeredOver++ // past the most HOPS reads for one site: counted, said with the other limits
		}
	}
	c.addFrom(names, pathUps, true)
	c.add(names, mainUps)
}

var (
	traefikHostRe  = regexp.MustCompile("Host(?:SNI)?\\(([^)]*)\\)")
	traefikQuoteRe = regexp.MustCompile("[`\"']([^`\"']+)[`\"']")
	tomlTableRe    = regexp.MustCompile(`^\s*\[\[?\s*([^\]]+?)\s*\]\]?\s*$`)
)

// traefikPairs reads Traefik routers (a Host rule and a service) and services
// (a server url), in YAML, TOML or as labels ("traefik.http.routers.x.rule=…").
func traefikPairs(text string, c *pairCollector) {
	if !strings.Contains(text, "Host(") && !strings.Contains(text, "HostSNI(") {
		return
	}
	routerHosts := map[string][]string{}
	routerService := map[string]string{}
	serviceURLs := map[string][]FileAddress{}
	var order []string
	handle := func(path []string, key, value string) {
		if strings.Count(key, ".") >= maxTraefikDepth {
			c.tooDeep++ // a label nested past the most HOPS follows: not read, counted and said (c2c: never split)
			return
		}
		if len(key) > len("traefik.") && strings.EqualFold(key[:len("traefik.")], "traefik.") {
			// A label ("traefik.http.routers.x.rule") carries its whole path: the keys it sits under in a
			// Docker Compose file (services › sonarr › labels) aren't Traefik's (phase 3.7c d5).
			path = nil
		}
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
						if len(order) >= maxProxyPairs {
							c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
							return
						}
						order = append(order, name)
						routerHosts[name] = nil
					}
					// One match at a time (c2c): a rule built to be big never makes a list as big as itself.
					eachMatch(traefikHostRe, value, nil, func(m []int) bool {
						hosts := value[m[2]:m[3]]
						eachMatch(traefikQuoteRe, hosts, nil, func(q []int) bool {
							if len(routerHosts[name]) < maxProxyPerBlock {
								routerHosts[name] = append(routerHosts[name], hosts[q[2]:q[3]])
							} else {
								c.offeredOver++ // past the most HOPS reads for one site: counted
							}
							return true
						})
						return true
					})
				case "service":
					if _, ok := routerService[name]; ok || len(routerService) < maxProxyPairs {
						routerService[name] = value
					} else {
						c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
					}
				}
				return
			case "services":
				name := full[i+1]
				if strings.EqualFold(key, "url") {
					// One HOPS can't read (a container name or localhost) is left out: the router's names are
					// counted (noAddress).
					if u, ok := parseUpstream(value); ok {
						if _, ok := serviceURLs[name]; !ok && len(serviceURLs) >= maxProxyPairs {
							c.offeredOver++ // past the most HOPS reads: counted, said with the other limits
						} else if len(serviceURLs[name]) < maxProxyPerBlock {
							serviceURLs[name] = append(serviceURLs[name], u)
						}
					} else {
						c.notHost(value, false)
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
	tooDeepTable := false
	for line := range strings.Lines(text) {
		raw := strings.TrimRight(stripComment(line), " \t\r\n")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if m := tomlTableRe.FindStringSubmatch(raw); m != nil {
			stack = nil
			// A table nested past the most HOPS follows: it and its keys are not read, counted and said (c2c).
			if tooDeepTable = strings.Count(m[1], ".") >= maxTraefikDepth; tooDeepTable {
				c.tooDeep++
				continue
			}
			tomlPath = strings.Split(strings.ReplaceAll(m[1], `"`, ""), ".")
			continue
		}
		if tooDeepTable {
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
			} else {
				c.tooDeep++ // not followed: counted and said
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
		// "wiki@file", "wiki@docker": the service's name without its provider.
		if k := strings.LastIndexByte(svc, '@'); k > 0 {
			svc = svc[:k]
		}
		c.add(routerHosts[r], serviceURLs[svc])
	}
}

// npmPairs reads an Nginx Proxy Manager export (doc: the file decoded as
// JSON, nil when it isn't JSON): every object with domain_names,
// forward_host and forward_port.
func npmPairs(doc any, c *pairCollector) {
	if doc == nil {
		return
	}
	var walk func(any, int, bool)
	walk = func(x any, depth int, off bool) {
		if depth > 32 {
			return
		}
		switch t := x.(type) {
		case []any:
			for _, e := range t {
				walk(e, depth+1, off)
			}
		case map[string]any:
			dn, named := t["domain_names"].([]any)
			host, forwards := t["forward_host"].(string)
			if named && forwards && npmTurnedOff(t) {
				// Turned off in the proxy's settings: listed once by its names; nothing of it
				// (its names, the address it forwards to, its locations') is read. Its certificate is still read
				// below, so the certificate's names aren't taken for sites either.
				var names []string
				for _, n := range dn {
					if s, ok := n.(string); ok {
						names = append(names, s)
					}
				}
				c.turnOff(names, host)
				for _, e := range t {
					walk(e, depth+1, true)
				}
				return
			}
			switch {
			case named && !forwards:
				// Not a proxy host: a certificate's names (or a redirection host's) are no names the proxy
				// forwards; a certificate's aren't a site either (phase 3.7c d5).
				if _, cert := t["provider"]; cert {
					for _, n := range dn {
						if s, ok := n.(string); ok {
							c.notSite(s)
						}
					}
					if s, ok := t["nice_name"].(string); ok {
						c.notSite(s)
					}
				}
			case forwards && !named && off:
				c.turnOff(nil, host) // a location of a proxy host that is turned off
			case forwards && !named:
				// A location of a proxy host: the address it forwards to is checked on its port.
				if u, ok := npmUpstream(t, host); ok && !loopbackHost(u.Host) {
					c.assemble(u)
				}
			}
			if named && forwards {
				var names []string
				for _, n := range dn {
					if s, ok := n.(string); ok {
						names = append(names, s)
					}
				}
				var ups []FileAddress
				if u, ok := npmUpstream(t, host); ok {
					ups = []FileAddress{u}
					// forward_host and forward_port are written apart: the address checked is the one put
					// together (phase 3.7c d5), as for nginx's set $upstream_….
					if !loopbackHost(u.Host) {
						c.assemble(u)
					}
				}
				// With no address HOPS can use, its names are still counted (noAddress).
				c.add(names, ups)
			}
			for _, e := range t {
				walk(e, depth+1, off)
			}
		}
	}
	walk(doc, 0, false)
}

// npmTurnedOff: an Nginx Proxy Manager proxy host t is turned off ("enabled": false, or 0 as its database keeps it).
func npmTurnedOff(t map[string]any) bool {
	switch v := t["enabled"].(type) {
	case bool:
		return !v
	case float64:
		return v == 0
	}
	return false
}

// npmUpstreamText is the address an Nginx Proxy Manager proxy host (or location) t forwards to, as written:
// forward_scheme://forward_host:forward_port, each part when it is there.
func npmUpstreamText(t map[string]any, host string) string {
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
	return tok
}

// npmUpstream is the address t forwards to, when HOPS can read it.
func npmUpstream(t map[string]any, host string) (FileAddress, bool) {
	return parseUpstream(npmUpstreamText(t, host))
}

// maxCaddyJSONDepth: the deepest Caddy JSON routes are followed (a route's
// subroute's routes, and so on). Real ones nest two or three deep.
const maxCaddyJSONDepth = 32

// Fixed limits on decoding a JSON file (not settings). Decoding builds a
// value for every piece of the file, so a file built to use up memory is
// refused before it is decoded: more than maxJSONPieces pieces (values,
// objects and lists), parts nested more than maxJSONDepth deep, or one value
// longer than maxJSONValueBytes (c2c: decoding copies it, so one value as big
// as the file would hold the file twice). A real Caddy config or Nginx Proxy
// Manager export uses a small part of each.
const (
	maxJSONPieces     = 250_000
	maxJSONDepth      = 256
	maxJSONValueBytes = 1 << 20
)

var (
	jsonTooManyText = "HOPS didn't read this file: it holds far more pieces than a real Caddy or Nginx Proxy Manager file. Save it from your proxy again, or paste only the addresses."
	jsonTooDeepText = fmt.Sprintf("HOPS didn't read this file: its parts are nested more than %d deep, which a real Caddy or Nginx Proxy Manager file never is. Save it from your proxy again, or paste only the addresses.", maxJSONDepth)
	jsonTooLongText = fmt.Sprintf("HOPS didn't read this file: one of its values is longer than %d MB, which a real Caddy or Nginx Proxy Manager file never holds. Save it from your proxy again, or paste only the addresses.", maxJSONValueBytes>>20)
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
	// npm: it has an Nginx Proxy Manager export's keys (forward_host, domain_names).
	npm bool
	// refused: valid JSON built to use up memory, in plain words; nothing of
	// the file is read then.
	refused string
	// valid: the text is valid JSON, whether or not a reader needs it decoded.
	valid bool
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
	b := readOnlyBytes(t) // never copied (a file may be up to 200 MB) and never written
	npm := strings.Contains(t, `"forward_host"`) && strings.Contains(t, `"domain_names"`)
	if !json.Valid(b) {
		return jsonDoc{unreadable: true, caddy: caddy, npm: npm}
	}
	if !caddy && !npm {
		return jsonDoc{valid: true}
	}
	if why := jsonTooBig(b); why != "" {
		return jsonDoc{refused: why}
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return jsonDoc{unreadable: true, caddy: caddy, npm: npm}
	}
	return jsonDoc{v: v, caddy: caddy}
}

// readOnlyBytes is t's own bytes, not a copy, for the JSON reader: a copy of a
// 200 MB file would hold it twice. Safe because (checked for c2c):
//   - the text outlives the view: the view points into the text's own memory,
//     so the collector keeps the text while the view is in use, and the view
//     never leaves readJSONDoc;
//   - nothing writes to it: readJSONDoc gives it only to jsonTooBig (reads),
//     json.Valid and json.Unmarshal. encoding/json only reads its input
//     (Unmarshal unquotes a string into a new buffer and copies what it
//     keeps); its v2 form, in Go behind GOEXPERIMENT=jsonv2, never writes a
//     buffer the caller gave it (jsontext's decodeBuffer, d.rd == nil).
//
// TestReadJSONDocNeverWritesTheText reads a constant, held where the process
// may not write: a write would stop the test binary, so a Go update that wrote
// to its input would be caught there.
func readOnlyBytes(t string) []byte {
	if t == "" {
		return nil
	}
	return unsafe.Slice(unsafe.StringData(t), len(t)) // #nosec G103 -- a read-only view of a string, never written (see above)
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
	strAt := 0 // where the string being read started
	for i, c := range b {
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			if i-strAt > maxJSONValueBytes {
				return jsonTooLongText
			}
			continue
		}
		switch c {
		case '"':
			inStr, strAt = true, i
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
	deep  func(n int) // n routes nested past maxCaddyJSONDepth, not read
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
			v.proxy(hosts, caddyUpstreams(hm))
		}
		// A subroute (and any other handler with routes of its own).
		if rs, ok := hm["routes"]; ok {
			walkCaddyRoutes(rs, hosts, depth, v)
		}
	}
}

// caddyUpstreams reads a reverse_proxy handler's upstreams[].dial: https when
// its transport speaks TLS ({"protocol":"http","tls":{…}}), else http. A dial
// holding a placeholder ({http.request.host}), a unix socket, a container name
// or localhost is skipped.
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
