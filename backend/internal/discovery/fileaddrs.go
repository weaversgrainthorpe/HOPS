package discovery

// Sites from a file (Part 3): pull web addresses out of any text the admin
// uploads or pastes (a bookmarks export, a Caddyfile, an Unbound config, nmap
// results, …) and keep only the ones on the home network.
//
// The text is read in memory only. Nothing here writes it anywhere: the
// caller stores only the kept addresses, which carry scheme, host, port and
// path and never a user:password@ part, a query or a fragment.

import (
	"context"
	"encoding/xml"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// FileAddress is one address found in a file. Scheme "" means none was
// written (a bare name or IP); Port 0 means none was written.
type FileAddress struct {
	Scheme, Host string
	Port         int
	Path         string
}

// Extracted is what ExtractAddresses found in a text.
type Extracted struct {
	Addresses []FileAddress // unique, in first-seen order, credentials/query/fragment already dropped
	Paths     []string      // unique path-like words ("/pgadmin4"), at most 50
	NmapOther int           // nmap open ports that are not web services
}

// KeepResult splits addresses into the home ones (Kept) and the rest.
// LookupFailed and NotLookedUp say how many of the Ignored ones were not
// judged on their answer: the name lookup failed or timed out, or it never
// ran (past the name cap, or ctx ended). The caller must say so; they are
// not "not on your home network".
type KeepResult struct {
	Kept, Ignored []FileAddress
	LookupFailed  int // Ignored because the name lookup failed or timed out
	NotLookedUp   int // Ignored because the lookup never ran (name cap, or ctx ended)
}

// Fixed internal limits (not settings).
const (
	maxFilePathWords   = 50
	fileLookupWorkers  = 16
	fileLookupTimeout  = 500 * time.Millisecond
	maxFileLookupNames = 10000
)

// fileDNSPacer is the pacer KeepHome waits on before every name lookup: the
// shared HomeDNSPacer, so file lookups and the home-domain step together stay
// under the home DNS server's rate limit. A var so tests can swap in a fast
// one (the same pattern as forwardDNSPacer).
var fileDNSPacer interface {
	Wait(context.Context) error
} = HomeDNSPacer

var (
	// A web address. The authority may hold user:password@ and [IPv6];
	// url.Parse sorts the parts out and the secrets are dropped.
	fileURLRe = regexp.MustCompile(`(?i)\bhttps?://[^\s"'<>(){}\\^` + "`" + `|]+`)
	// A bracketed IPv6 literal with an optional port, outside a URL.
	fileV6Re = regexp.MustCompile(`\[([0-9A-Fa-f:.]+)\](?::(\d{1,5}))?`)
	// A name or IPv4 with an optional port. Its neighbours are checked in
	// code (RE2 has no look-around).
	fileHostRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.-]*(?::\d{1,5})?`)
	// A path-like word: starts a line or follows a space, quote or bracket.
	filePathRe = regexp.MustCompile(`(?m)(?:^|[\s"'(])(/[A-Za-z0-9._~-]+(?:/[A-Za-z0-9._~-]+)*/?)\*?`)
)

// fileWordEndings are last labels that mark a file name, not a host
// ("x.conf", "README.md"). A few are real top-level domains (.md, .sh, .zip);
// a home site under one of those is rare, and a file name is common.
var fileWordEndings = map[string]bool{
	"conf": true, "cfg": true, "ini": true, "toml": true, "yml": true, "yaml": true, "json": true,
	"xml": true, "txt": true, "log": true, "md": true, "rst": true, "csv": true, "env": true,
	"html": true, "htm": true, "css": true, "js": true, "mjs": true, "ts": true, "php": true,
	"png": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "ico": true, "webp": true,
	"sh": true, "py": true, "go": true, "rb": true, "pl": true, "lua": true, "exe": true, "dll": true,
	"so": true, "gz": true, "tgz": true, "tar": true, "zip": true, "bz2": true, "xz": true, "7z": true,
	"iso": true, "img": true, "qcow2": true, "pem": true, "crt": true, "key": true, "cert": true,
	"db": true, "sqlite": true, "sql": true, "bak": true, "tmp": true, "lock": true, "pid": true,
	"service": true, "socket": true, "timer": true, "mount": true, "pdf": true, "doc": true,
	"docx": true, "mp3": true, "mp4": true, "mkv": true, "avi": true, "mov": true, "deb": true, "rpm": true,
}

// fileSystemDirs are top folders of file paths ("/etc/caddy"), not site paths.
var fileSystemDirs = map[string]bool{
	"etc": true, "var": true, "usr": true, "srv": true, "opt": true, "home": true, "tmp": true,
	"run": true, "bin": true, "sbin": true, "lib": true, "lib64": true, "dev": true, "proc": true,
	"sys": true, "mnt": true, "media": true, "root": true, "boot": true,
}

// ExtractAddresses finds the web addresses in text. nmap results (-oX or
// -oG) are read as host and open-port pairs; anything else, including nmap
// XML that does not parse strictly, gets the generic text scan.
func ExtractAddresses(text string) Extracted {
	if strings.Contains(text, "<nmaprun") {
		if addrs, other, err := parseNmapXML(text); err == nil {
			return Extracted{Addresses: addrs, NmapOther: other}
		}
	}
	if isNmapGrepable(text) {
		addrs, other := parseNmapGrepable(text)
		return Extracted{Addresses: addrs, NmapOther: other}
	}
	return scanText(text)
}

// addrSet collects unique addresses in first-seen order.
type addrSet struct {
	seen map[FileAddress]bool
	list []FileAddress
}

func (s *addrSet) add(a FileAddress) {
	if s.seen == nil {
		s.seen = map[FileAddress]bool{}
	}
	if !s.seen[a] {
		s.seen[a] = true
		s.list = append(s.list, a)
	}
}

func scanText(text string) Extracted {
	var set addrSet
	// URLs first; their spans are blanked so their host is not found again
	// as a bare word.
	rest := []byte(text)
	for _, loc := range fileURLRe.FindAllStringIndex(text, -1) {
		if a, ok := parseFileURL(text[loc[0]:loc[1]]); ok {
			set.add(a)
		}
		for i := loc[0]; i < loc[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, m := range fileV6Re.FindAllSubmatchIndex(rest, -1) {
		ip, err := netip.ParseAddr(string(rest[m[2]:m[3]]))
		if err == nil && ip.Is6() && !ip.Is4In6() {
			port := 0
			if m[4] >= 0 {
				if port = parsePort(string(rest[m[4]:m[5]])); port == 0 {
					continue
				}
			}
			set.add(FileAddress{Host: ip.String(), Port: port})
		}
		for i := m[0]; i < m[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, loc := range fileHostRe.FindAllIndex(rest, -1) {
		if a, ok := hostToken(rest, loc[0], loc[1]); ok {
			set.add(a)
		}
	}
	return Extracted{Addresses: set.list, Paths: pathWords(text)}
}

// parseFileURL turns one matched URL into an address, dropping the
// user:password@ part, the query and the fragment.
func parseFileURL(raw string) (FileAddress, bool) {
	raw = strings.TrimRight(raw, ".,;:!?*")
	raw = strings.ReplaceAll(raw, "&amp;", "&") // HTML-escaped query separators
	u, err := url.Parse(raw)
	if err != nil {
		return FileAddress{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !validFileHost(host) {
		return FileAddress{}, false
	}
	port := 0
	if p := u.Port(); p != "" {
		if port = parsePort(p); port == 0 {
			return FileAddress{}, false
		}
	}
	path := u.Path
	if path == "/" {
		path = ""
	}
	if a, err := netip.ParseAddr(host); err == nil {
		host = a.Unmap().String()
	}
	return FileAddress{Scheme: strings.ToLower(u.Scheme), Host: host, Port: port, Path: path}, true
}

// hostToken judges one name[:port] word found at b[i:j].
func hostToken(b []byte, i, j int) (FileAddress, bool) {
	if i > 0 {
		switch b[i-1] {
		case '@', '.', '*', '/', '\\', '_', '{', '$', '%', '&', '#':
			// email domain, wildcard, path or file name, identifier, placeholder
			return FileAddress{}, false
		}
	}
	if j < len(b) {
		switch c := b[j]; {
		case c == '@', c == '_', c >= 0x80:
			// email local part, identifier, non-ASCII word
			return FileAddress{}, false
		case c == ':' && j+1 < len(b) && b[j+1] >= '0' && b[j+1] <= '9':
			// a longer colon run (10.0.0.1:80:90, a bad port)
			return FileAddress{}, false
		case c == '/' && j+1 < len(b) && b[j+1] >= '0' && b[j+1] <= '9':
			// CIDR range (10.0.0.0/8)
			return FileAddress{}, false
		}
	}
	tok := string(b[i:j])
	port := 0
	if k := strings.LastIndexByte(tok, ':'); k >= 0 {
		if port = parsePort(tok[k+1:]); port == 0 {
			return FileAddress{}, false
		}
		tok = tok[:k]
	}
	host := strings.ToLower(strings.TrimRight(tok, ".-"))
	if !validFileHost(host) {
		return FileAddress{}, false
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if !a.Is4() {
			return FileAddress{}, false
		}
		if v := a.As4(); v[0] == 0 || v[0] >= 224 {
			return FileAddress{}, false // "this network", multicast, reserved, netmasks
		}
	} else if fileWordEndings[host[strings.LastIndexByte(host, '.')+1:]] {
		return FileAddress{}, false
	}
	return FileAddress{Host: host, Port: port}, true
}

// validFileHost: an IP, or a name with at least two labels whose last label
// is letters only.
func validFileHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for k := 0; k < len(l); k++ {
			c := l[k]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	if len(last) < 2 {
		return false
	}
	for k := 0; k < len(last); k++ {
		if last[k] < 'a' || last[k] > 'z' {
			return false
		}
	}
	return true
}

func parsePort(s string) int {
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

// pathWords gathers the unique path-like words ("/pgadmin4"), at most
// maxFilePathWords. A trailing "*" or "/" is dropped. File paths (deeper than
// two segments, or under a system folder like /etc) are skipped.
func pathWords(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range filePathRe.FindAllStringSubmatch(text, -1) {
		p := strings.TrimSuffix(m[1], "/")
		segs := strings.Split(p[1:], "/")
		if len(segs) > 2 || (len(segs) == 2 && fileSystemDirs[segs[0]]) || p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) == maxFilePathWords {
			break
		}
	}
	return out
}

// webServiceNames are nmap service names for web pages.
var webServiceNames = map[string]bool{
	"http": true, "https": true, "http-alt": true, "http-proxy": true, "ssl/http": true,
	"https-alt": true, "ssl|http": true, "ssl/https": true, "ssl|https": true, "ssl/http-alt": true,
	"ssl|http-alt": true, "https-proxy": true,
}

// nmapWebAddress pairs host and an open TCP port when nmap names a web
// service there, or the port is one HOPS's own scan treats as web.
func nmapWebAddress(host string, port int, service string) (FileAddress, bool) {
	service = strings.ToLower(service)
	if !webServiceNames[service] && !isFileWebPort(port) {
		return FileAddress{}, false
	}
	scheme := ""
	switch {
	case strings.Contains(service, "ssl") || strings.HasPrefix(service, "https"):
		scheme = "https"
	case strings.HasPrefix(service, "http"):
		scheme = "http"
	}
	return FileAddress{Scheme: scheme, Host: host, Port: port}, true
}

func isFileWebPort(port int) bool {
	if tlsExpectedPorts[port] {
		return true
	}
	for _, p := range lightActivePorts {
		if p == port {
			return true
		}
	}
	return false
}

func nmapHost(addr string) (string, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return "", false
	}
	return a.Unmap().String(), true
}

type nmapXMLRun struct {
	Hosts []struct {
		Addresses []struct {
			Addr string `xml:"addr,attr"`
			Type string `xml:"addrtype,attr"`
		} `xml:"address"`
		Ports []struct {
			Protocol string `xml:"protocol,attr"`
			PortID   int    `xml:"portid,attr"`
			State    struct {
				State string `xml:"state,attr"`
			} `xml:"state"`
			Service struct {
				Name   string `xml:"name,attr"`
				Tunnel string `xml:"tunnel,attr"`
			} `xml:"service"`
		} `xml:"ports>port"`
	} `xml:"host"`
}

// parseNmapXML reads nmap -oX. The decoder is strict with no entity table:
// a DOCTYPE is skipped as a directive, and any entity it declares is an
// error (never expanded), so the caller falls back to the text scan.
func parseNmapXML(text string) ([]FileAddress, int, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = true
	d.Entity = nil
	var run nmapXMLRun
	if err := d.Decode(&run); err != nil {
		return nil, 0, err
	}
	var set addrSet
	other := 0
	for _, h := range run.Hosts {
		var hosts []string
		for _, a := range h.Addresses {
			if a.Type == "ipv4" || a.Type == "ipv6" {
				if host, ok := nmapHost(a.Addr); ok {
					hosts = append(hosts, host)
				}
			}
		}
		for _, p := range h.Ports {
			if p.Protocol != "tcp" || p.State.State != "open" || parsePort(strconv.Itoa(p.PortID)) == 0 {
				continue
			}
			service := p.Service.Name
			if p.Service.Tunnel == "ssl" && service != "" {
				service = "ssl/" + service
			}
			web := false
			for _, host := range hosts {
				if a, ok := nmapWebAddress(host, p.PortID, service); ok {
					set.add(a)
					web = true
				}
			}
			if !web && len(hosts) > 0 {
				other++
			}
		}
	}
	return set.list, other, nil
}

var nmapGrepHostRe = regexp.MustCompile(`(?m)^Host:\s`)

func isNmapGrepable(text string) bool {
	return strings.Contains(text, "# Nmap") && nmapGrepHostRe.MatchString(text)
}

// parseNmapGrepable reads nmap -oG: "Host: <ip> (<name>)\tPorts: 80/open/tcp//http///, …".
func parseNmapGrepable(text string) ([]FileAddress, int) {
	var set addrSet
	other := 0
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(line, "Host:") {
			continue
		}
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		hf := strings.Fields(strings.TrimPrefix(fields[0], "Host:"))
		if len(hf) == 0 {
			continue
		}
		host, ok := nmapHost(hf[0])
		if !ok {
			continue
		}
		for _, f := range fields[1:] {
			ports, ok := strings.CutPrefix(strings.TrimSpace(f), "Ports:")
			if !ok {
				continue
			}
			for _, entry := range strings.Split(ports, ",") {
				parts := strings.Split(strings.TrimSpace(entry), "/")
				if len(parts) < 5 || parts[1] != "open" || parts[2] != "tcp" {
					continue
				}
				port := parsePort(parts[0])
				if port == 0 {
					continue
				}
				if a, ok := nmapWebAddress(host, port, parts[4]); ok {
					set.add(a)
				} else {
					other++
				}
			}
		}
	}
	return set.list, other
}

var homeIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT / Tailscale
	netip.MustParsePrefix("fc00::/7"),      // IPv6 ULA
	netip.MustParsePrefix("127.0.0.0/8"),   // the HOPS machine itself
	netip.MustParsePrefix("::1/128"),
}

// IsHomeIP reports whether ip is on a home network: RFC 1918, CGNAT /
// Tailscale (100.64/10), IPv6 ULA, or loopback (the HOPS machine itself).
func IsHomeIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	for _, p := range homeIPPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// homeNameSuffixes are names that are home ones without a lookup.
var homeNameSuffixes = []string{".lan", ".local", ".home.arpa", ".internal", ".home", ".localdomain"}

func hasHomeSuffix(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	for _, s := range homeNameSuffixes {
		if strings.HasSuffix(h, s) && len(h) > len(s) {
			return true
		}
	}
	return false
}

// homeAddrIP reports whether a is a home address HOPS may connect to.
func homeAddrIP(a netip.Addr) bool {
	return IsHomeIP(net.IP(a.Unmap().AsSlice())) && !netguard.Blocked(a)
}

type nameVerdict int

const (
	verdictNotLookedUp nameVerdict = iota
	verdictHome
	verdictNotHome
	verdictFailed
)

// KeepHome keeps the addresses on the home network: home IPs, names with a
// home suffix (no lookup), and any other name whose lookup gives at least one
// home IP. Everything else is Ignored, in input order.
//
// Lookups run 16 at a time, 500 ms each, for at most 10,000 distinct names,
// and every lookup first waits on the shared home-DNS pacer (15 a second), so
// 10,000 names can take about 11 minutes. Run it in a background scan, never
// inside a request.
//
// Two counters say which Ignored addresses were never judged on a lookup
// answer; the caller must show them, as they are NOT "not on your home
// network":
//   - LookupFailed: the name's lookup failed or timed out ("couldn't look it up");
//   - NotLookedUp: the lookup never ran: the name was past the 10,000-name cap,
//     or ctx ended (scan stopped or out of time) before its turn.
func KeepHome(ctx context.Context, in []FileAddress, lookup func(context.Context, string) ([]net.IP, error)) KeepResult {
	// The names that need a lookup, unique, in first-seen order.
	verdict := map[string]nameVerdict{}
	var names []string
	for _, a := range in {
		if _, err := netip.ParseAddr(a.Host); err == nil || hasHomeSuffix(a.Host) {
			continue
		}
		if _, ok := verdict[a.Host]; !ok {
			verdict[a.Host] = verdictNotLookedUp
			if len(names) < maxFileLookupNames {
				names = append(names, a.Host)
			}
		}
	}

	results := make([]nameVerdict, len(names))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(fileLookupWorkers, len(names)) {
		wg.Go(func() {
			for i := range jobs {
				results[i] = lookupVerdict(ctx, names[i], lookup)
			}
		})
	}
feed:
	for i := range names {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	for i, n := range names {
		verdict[n] = results[i]
	}

	var res KeepResult
	for _, a := range in {
		if keepFileAddress(a, verdict) {
			res.Kept = append(res.Kept, a)
			continue
		}
		res.Ignored = append(res.Ignored, a)
		switch verdict[a.Host] {
		case verdictFailed:
			res.LookupFailed++
		case verdictNotLookedUp:
			if _, isName := verdict[a.Host]; isName {
				res.NotLookedUp++
			}
		}
	}
	return res
}

func keepFileAddress(a FileAddress, verdict map[string]nameVerdict) bool {
	if ip, err := netip.ParseAddr(a.Host); err == nil {
		return homeAddrIP(ip)
	}
	if netguard.CheckHost(a.Host) != nil {
		return false
	}
	if hasHomeSuffix(a.Host) {
		return true
	}
	return verdict[a.Host] == verdictHome
}

func lookupVerdict(ctx context.Context, name string, lookup func(context.Context, string) ([]net.IP, error)) nameVerdict {
	if fileDNSPacer.Wait(ctx) != nil {
		return verdictNotLookedUp // ctx ended while waiting for a turn
	}
	lctx, cancel := context.WithTimeout(ctx, fileLookupTimeout)
	defer cancel()
	ips, err := lookup(lctx, name)
	if err != nil {
		if ctx.Err() != nil {
			return verdictNotLookedUp // the whole check ended, not this name
		}
		return verdictFailed
	}
	for _, ip := range ips {
		if a, ok := netip.AddrFromSlice(ip); ok && homeAddrIP(a) {
			return verdictHome
		}
	}
	return verdictNotHome
}
