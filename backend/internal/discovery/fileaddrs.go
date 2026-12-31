package discovery

// Sites from a file (Part 3): pull web addresses out of any text the admin
// uploads or pastes (a bookmarks export, a Caddyfile, an Unbound config, nmap
// results, …) and keep only the ones on the home network.
//
// The text is read in memory only. Nothing here writes it anywhere: the
// caller stores only the kept addresses, which carry scheme, host, port and
// path and never a user:password@ part, a query or a fragment.

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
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
	Addresses []FileAddress // unique, in first-seen order, credentials/query/fragment already dropped; at most maxFileAddresses
	// Copies: how many further times the file has each address of Addresses (Copies[i] for Addresses[i]; nil when
	// none): checked once, each copy listed as opening the same page. Addresses and their copies together are at
	// most maxFileAddresses. A count, not a list, so memory doesn't grow with how often a file repeats itself.
	Copies []int
	Paths  []string // unique path-like words ("/pgadmin4"), at most 50
	// NmapOther: nmap open ports that are not web services (TCP and UDP), and addresses written without http:// on
	// a port that is never a web page (nonWebPorts; each once): counted, never checked.
	NmapOther int
	// NotRead counts the addresses past the caps that were not read: past
	// maxFileAddresses in all, or past maxNmapWebPortsPerHost on one nmap
	// host. The caller must say so ("n more addresses in the file weren't
	// read"). Repeats of one cut address are counted once (as far as
	// maxFileOverflowTracked distinct ones; beyond that each is counted).
	NotRead int
	// NmapSkipped counts nmap hosts with open ports but no usable IP address.
	NmapSkipped int
	// NmapUnreadable: the text looked like nmap XML (-oX) but could not be
	// read as nmap results, so only the addresses in its text were used.
	NmapUnreadable bool
	// CaddyUnreadable: the text is shaped like Caddy's JSON config (its
	// "apps", "http" and "servers" objects in place) but is not valid JSON,
	// so only the addresses in its text were used (and no name was paired
	// with the address it forwards to). JSONUnreadable: shaped like JSON,
	// not Caddy's, and not valid JSON.
	CaddyUnreadable, JSONUnreadable bool
	// NPMUnreadable (Task 161): shaped like an Nginx Proxy Manager export
	// (JSON with forward_host and domain_names) but not valid JSON, so only
	// the addresses in its text were used and no name was paired. Set with
	// JSONUnreadable, and said instead of it.
	NPMUnreadable bool
	// CaddyNoSites (Task 161): read as Caddy's JSON config, but none of its
	// routes names a site by host name or forwards to an address HOPS can
	// read (or it has no web servers at all, apps › http › servers).
	CaddyNoSites bool
	// ProxySites (Task 161): the site names the file's proxy settings forward
	// somewhere (paired or not): above 0, the file was read as a reverse
	// proxy's settings, so "Behind your proxy" is said even when it is 0.
	ProxySites int
	// ProxyPatterns (fix round, M-b): site names that are patterns (sonarr.*,
	// *.example.com, ~regex), not one site's name: HOPS lists those sites by
	// the address they forward to instead.
	ProxyPatterns int
	// ProxyNotPaired: names and forwarded-to addresses in proxy settings past
	// the most HOPS matches (pairCollector), so not matched.
	ProxyNotPaired int
	// ProxyNoAddress (Task 164): site names a recognised proxy file forwards
	// somewhere, never matched to an address because every address they
	// forward to is one HOPS can't use (a container name, the proxy's own
	// machine such as localhost, 127.x.x.x or ::1, or something it can't
	// read), so they are checked by their names only.
	ProxyNoAddress int
	// ProxyTooDeep: Caddy JSON routes nested more than maxCaddyJSONDepth deep, and
	// Traefik settings nested more than maxTraefikDepth deep, not read.
	ProxyTooDeep int
	// Refused: plain words saying why HOPS won't read this file at all (an
	// nmap XML file built to use up memory). Nothing else is set then: the
	// caller shows these words and stores nothing.
	Refused string
	// Proxies: the names a reverse proxy's settings forward to an address
	// (fileproxy.go). The name wins: the address becomes a note on its row.
	Proxies []ProxyPair
	// NotReadHosts: the host names of the addresses not read, by why (a kind:
	// scanfacts.FileNotReadTooMany or FileNotReadNmapCap; at most
	// maxNotReadHosts in all), so they are listed, not only counted.
	NotReadHosts map[string][]string
	// Favourites: the favourites of a favourites file (a browser's bookmarks export, a .url) that aren't a
	// website, each once, in the file's order (bookmarkAddresses; phase 3.7c d2). They share maxFileAddresses
	// with Addresses and their copies; past it each is cut (NotRead). The check lists each under Not checked.
	// In any other text, each address written in full that HOPS can't read (unreadAddress) and each range of
	// addresses (rangeEnding, "10.0.0.0/8"), once: Name is its host and port, or the range, Why
	// FileFavouriteUnreadable. The addresses left out for a possible user
	// name or password are one line, with their number (Favourite.More).
	Favourites []Favourite
	// TurnedOff: a proxy's sites that its settings turn off (an Nginx Proxy Manager proxy host with "enabled":
	// false), each once by its names (", " between them), in the file's order. Nothing of theirs
	// is read; they share maxFileAddresses with Addresses (past it each is cut, NotRead). The check lists each
	// under Not checked.
	TurnedOff []string
}

// Why an address in a file wasn't read, in words (store's fileEntryWords says
// scanfacts.FileNotReadTooMany and FileNotReadNmapCap with them).
const (
	NotReadTooMany = "HOPS reads at most 10,000 addresses from one file"
	NotReadNmapCap = "HOPS reads at most 16 web ports for one machine in an nmap file"
)

// maxNotReadHosts: the most not-read host names kept to list (a fixed limit).
const maxNotReadHosts = 1000

// Fixed internal limits (not settings).
const (
	maxFilePathWords  = 50
	fileLookupWorkers = 16
	fileLookupTimeout = 500 * time.Millisecond
	// maxFileAddresses: the most distinct addresses read from one file. The
	// rest are counted (Extracted.NotRead), never collected.
	maxFileAddresses = 10000
	// maxNmapWebPortsPerHost: the most web ports read for one nmap host.
	maxNmapWebPortsPerHost = 16
	// maxNmapAddrsPerHost: nmap writes one ipv4 and one ipv6 per host; more
	// are not read.
	maxNmapAddrsPerHost = 4
	// fileScanChunk: the text is scanned in pieces of about this size, cut
	// at white space, so no match list ever grows with the file.
	fileScanChunk = 64 << 10
)

// maxFileOverflowTracked: how many distinct cut addresses (and offered names, forwarded-to addresses, …) are
// remembered so a repeat is not counted twice (bounded memory). A var only so the memory test can fill it with a
// small file; HOPS never changes it.
var maxFileOverflowTracked = 100000

// fileDNSPacer is the pacer every DNS question of the file check waits on
// (fileQuery, one per address family): the shared HomeDNSPacer, so every file
// lookup together stays under the home DNS server's rate limit. A var so
// tests can swap in a fast one.
var fileDNSPacer interface {
	Wait(context.Context) error
} = HomeDNSPacer

var (
	// A web address. The authority may hold user:password@ and [IPv6];
	// url.Parse sorts the parts out and the secrets are dropped. It ends at a
	// "," or ";": in a password list saved as CSV the user name and the
	// password stand right after it. And at any space, those \s doesn't know
	// too: text copied from a web page can have one before the password.
	fileURLRe = regexp.MustCompile(`(?i)\bhttps?://[^\s\p{Z}\x{0B}\x{85}"'<>(){},;\\^` + "`" + `|]*`)
	// The heading of a password list saved as CSV, as browsers and password
	// managers write it ("name,url,username,password,note"): the file's first
	// line, with a column whose name ends in "password", and not only an
	// empty one after it (nginx's "auth_basic "Password";").
	passwordListRe = regexp.MustCompile(`(?i)^\x{FEFF}?(?:[^\r\n]*[,;\t])?[^\r\n,;\t]*password["']?[ \t]*(?:[,;][^\r\n]*[^\r\n\t ,;][^\r\n]*)?(?:[\r\n]|$)`)
	// A bracketed IPv6 literal with an optional port, outside a URL.
	fileV6Re = regexp.MustCompile(`\[([0-9A-Fa-f:.]+)\](?::(\d{1,5}))?`)
	// A name or IPv4 with an optional port. Its neighbours are checked in
	// code (RE2 has no look-around).
	fileHostRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]*(?::\d{1,5})?`)
	// A dnsmasq local record, address=/nas.lan/192.168.1.20: read only when it
	// answers with a home address (dnsmasqLocalRecord), its slashes as spaces.
	// A blocklist line (answering 0.0.0.0, :: or 127.x, or nothing) is skipped.
	fileDnsmasqAddressRe = regexp.MustCompile(`(?m)^[ \t]*address=/[^\n]*`)
	// dnsmasq lines that never name a site: upstream servers, local domains,
	// firewall sets and the DHCP pool's bounds. Skipped whole.
	fileDnsmasqSkipRe = regexp.MustCompile(`(?m)^[ \t]*(?:server|rev-server|local|ipset|nftset|dhcp-range)=[^\n]*`)
	// The same kinds of setting in other DNS servers' files: the DNS servers AdGuard
	// Home asks (upstream_dns, bootstrap_dns, fallback_dns, local_ptr_upstreams) and its DHCP pool's bounds
	// (range_start, range_end), each skipped with its list (skipSettingLists); Pi-hole's older setupVars.conf
	// lines for the same (PIHOLE_DNS_1=, DHCP_START=, DHCP_END=), skipped whole.
	fileSkipListKeyRe   = regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]+)?(upstream_dns|bootstrap_dns|fallback_dns|local_ptr_upstreams|range_start|range_end)[ \t]*:`)
	fileSetupVarsSkipRe = regexp.MustCompile(`(?m)^[ \t]*(?:PIHOLE_DNS_\d+|DHCP_START|DHCP_END)=[^\n]*`)
	// A hosts-file line: an address, then names. One that answers with no
	// address (0.0.0.0, ::) or with the machine the file is on (127.x, ::1) is a
	// blocked name or that machine's own, never a site (hostsBlockLine), as for
	// dnsmasq's blocklist lines; it is skipped whole.
	fileHostsLineRe = regexp.MustCompile(`(?m)^[ \t]*([0-9A-Fa-f:.]+)[ \t][^\n]*`)
	// A name and an address joined by ":" (Docker's extra_hosts,
	// "printer.lan:192.168.50.50"): the ":" is read as a space, so the name
	// isn't taken to be on a port.
	fileNameAddrRe = regexp.MustCompile(`(?m)[A-Za-z][A-Za-z0-9-]*(?:\.[A-Za-z0-9-]+)+(:)\d{1,3}(?:\.\d{1,3}){3}(?:[^0-9.]|$)`)
	// A container image (Docker Compose, Kubernetes: "image: lscr.io/linuxserver/sonarr:4.0.11"): its registry
	// is where the image comes from, never a site; the line is skipped whole.
	fileImageLineRe = regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]*)?image:[^\n]*`)
	// A bookmark's icon address (Firefox's ICON_URI): the site's own favicon,
	// never a site of its own, so it is not read.
	fileIconURIRe = regexp.MustCompile(`(?i)\bICON_URI="[^"]*"`)
	// The paths a setting names, after its word and a space, ":" or "=": nginx's
	// location, Caddy's handle and the like, HAProxy's path_beg, Apache's
	// ProxyPass and <Location>, and any setting whose name ends in path, uri or
	// url, but for a name that is part of an address ("a.lan/x&url=/KEY"). No
	// other word that starts with "/" is one: it may be a password, and each
	// path is tried on every site of the file.
	fileNamedPathsRe = regexp.MustCompile(`(?im)(?:^|[^a-z0-9_/&?%-])(?:location(?:[ \t]+(?:=|~\*?|\^~))?|handle|handle_path|route|redir|rewrite|` +
		`reverse_proxy|proxypass|path_beg|path_dir|[a-z_-]*(?:path|uri|url))(?:["']?[ \t]*[:=][ \t]*|["']?[ \t]+)["'\[]*` +
		`((?:/[a-z0-9._~*/-]+["', \t]*)+)`)
	// An address with "://" or a "?" in it, to the next space or quote: nothing
	// in it is a setting's path ("…/login?redirect_uri=/reset/KEY"), or part of
	// one site's address would be opened on the others. An "x" is read in its
	// place, so what follows it isn't its setting's path either.
	fileWholeAddressRe = regexp.MustCompile(`[^\s"'<>]*(?:://|\?)[^\s"'<>]*`)
	// A query's part in a path, "&name=" (parseFileURL).
	queryInPathRe = regexp.MustCompile(`&[^/&=]+=`)
	// One path of those.
	filePathRe = regexp.MustCompile(`(?:^|[\s"'(])(/[A-Za-z0-9._~-]+(?:/[A-Za-z0-9._~-]+)*/?)\*?`)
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

// nonWebPorts are ports that are never a web page (phase 3.7c d5): an address written without http:// on one of
// them ("nas.lan:22", "1.1.1.1:53") is a service of another kind, counted with nmap's (NmapOther), never checked.
var nonWebPorts = map[int]bool{
	21: true, 22: true, 23: true, 25: true, 53: true, 110: true, 123: true, 139: true, 143: true, 161: true,
	389: true, 445: true, 465: true, 587: true, 636: true, 853: true, 993: true, 995: true, 1883: true,
	3306: true, 3389: true, 5432: true, 5900: true, 6379: true, 8883: true, 27017: true,
}

// pageEndings are file endings of a path that is a page, so a path word with one is tried ("/admin/index.php").
var pageEndings = map[string]bool{"html": true, "htm": true, "php": true}

// fileSystemDirs are top folders of file paths ("/etc/caddy"), not site paths.
var fileSystemDirs = map[string]bool{
	"etc": true, "var": true, "usr": true, "srv": true, "opt": true, "home": true, "tmp": true,
	"run": true, "bin": true, "sbin": true, "lib": true, "lib64": true, "dev": true, "proc": true,
	"sys": true, "mnt": true, "media": true, "root": true, "boot": true,
}

// ExtractAddresses finds the web addresses in text. A favourites file (a
// browser's bookmarks export, a .url) is read for its favourites' addresses
// only (fileaddrs_favourites.go); nmap results (-oX or
// -oG) are read as host and open-port pairs; Caddy's JSON config as its
// routes' names and the addresses they forward to (Task 159); anything else,
// including nmap XML or Caddy JSON that does not parse, gets the generic
// text scan.
//
// Bounded: at most maxFileAddresses distinct addresses are read (the rest
// are counted in NotRead), and the text is scanned in pieces, so memory does
// not grow with the number of addresses in the file.
func ExtractAddresses(text string) Extracted {
	// A favourites file (phase 3.7c d2): only its favourites' addresses, never its titles, notes or code. First,
	// as a .url may start with a "[…]" line, which looks like JSON.
	if isBookmarksExport(text) {
		return bookmarkAddresses(text)
	}
	if isInternetShortcut(text) {
		return shortcutAddresses(text)
	}
	doc := readJSONDoc(text)
	if doc.refused != "" {
		return Extracted{Refused: doc.refused}
	}
	if servers := caddyServers(doc.v); servers != nil {
		ex := caddyJSONAddresses(servers)
		// Nothing read and nothing else to explain it (routes nested too deep
		// are said on their own).
		ex.CaddyNoSites = len(ex.Addresses) == 0 && ex.NotRead == 0 && ex.ProxyTooDeep == 0
		return ex
	}
	if doc.unreadable {
		ex := scanText(text, nil, false)
		ex.CaddyUnreadable = doc.caddy
		ex.JSONUnreadable = !doc.caddy
		ex.NPMUnreadable = !doc.caddy && doc.npm
		return ex
	}
	if doc.v != nil {
		ex := scanText(text, doc.v, true)
		// Caddy's markers, but no apps › http › servers: no web site in it
		// (a layer4-only config). Its text is still scanned, and that is said.
		ex.CaddyNoSites = doc.caddy
		return ex
	}
	if strings.Contains(text, "<nmaprun") {
		ex, err := parseNmapXML(text)
		if err == nil {
			return ex
		}
		var lim *xmlLimitError
		if errors.As(err, &lim) {
			return Extracted{Refused: lim.text}
		}
		ex = scanText(text, nil, false)
		ex.NmapUnreadable = true
		return ex
	}
	if isNmapGrepable(text) {
		return parseNmapGrepable(text)
	}
	if isPiholeTOML(text) {
		return piholeAddresses(text)
	}
	return scanText(text, nil, doc.valid)
}

var (
	// piholeDNSSectionRe: Pi-hole's settings file (pihole.toml, Pi-hole 6) has a [dns] section of its own.
	piholeDNSSectionRe = regexp.MustCompile(`(?m)^[ \t]*\[dns\][ \t]*(?:#[^\n]*)?\r?$`)
	// piholeMarkRe: and says it is Pi-hole's, or has a setting only Pi-hole's [dns] has.
	piholeMarkRe = regexp.MustCompile(`Pi-hole|pihole-FTL|(?m)^[ \t]*(?:cnameRecords|upstreams)[ \t]*=`)
	// tomlSectionRe: a TOML section's own line ([dns], [dhcp], [webserver.api]).
	tomlSectionRe = regexp.MustCompile(`^[ \t]*\[([A-Za-z0-9_.-]+)\][ \t]*(?:#.*)?$`)
	// tomlArrayKeyRe: a setting that is an array, "hosts = [".
	tomlArrayKeyRe = regexp.MustCompile(`^[ \t]*([A-Za-z0-9_]+)[ \t]*=[ \t]*\[`)
)

// isPiholeTOML: text is Pi-hole's settings file (pihole.toml).
func isPiholeTOML(text string) bool {
	return piholeDNSSectionRe.MatchString(text) && piholeMarkRe.MatchString(text)
}

// piholeLists are the settings of Pi-hole's file that name your sites: its local DNS records
// ("address name") and CNAME records ("name,target"), and its DHCP hosts ("MAC,address,name").
var piholeLists = map[string]bool{"dns.hosts": true, "dns.cnameRecords": true, "dhcp.hosts": true}

// piholeAddresses reads Pi-hole's settings file only for its local DNS records and DHCP hosts (piholeLists): never
// its comments (an example's addresses, the docs' address), its upstream DNS servers, its DHCP pool's bounds, its
// router or its own name. Each of their values is read like any other text, one after another, so nothing is
// copied but the value itself.
func piholeAddresses(text string) Extracted {
	var set addrSet
	var skip listSkip
	section, key := "", ""
	for line := range strings.Lines(text) {
		if key == "" {
			if m := tomlSectionRe.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
				section = m[1]
				continue
			}
			m := tomlArrayKeyRe.FindStringSubmatchIndex(line)
			if m == nil {
				continue
			}
			key = section + "." + line[m[2]:m[3]]
			line = line[m[1]:]
		}
		// Inside an array: its quoted values, up to its closing "]" (a "#" outside quotes starts a comment).
		for len(line) > 0 {
			c := line[0]
			switch {
			case c == '"' || c == '\'':
				end := strings.IndexByte(line[1:], c)
				if end < 0 {
					end = len(line) - 1
				}
				if piholeLists[key] {
					scanChunk(hideSignIns(line[1:1+end]+"\n", false, false, &set), &set, &skip)
				}
				line = line[min(len(line), end+2):]
				continue
			case c == '#':
				line = ""
				continue
			case c == ']':
				key = ""
				line = ""
				continue
			}
			line = line[1:]
		}
	}
	return Extracted{Addresses: set.list, Copies: set.copiesIn(set.list), NotRead: set.notRead, NotReadHosts: set.cutHosts,
		NmapOther: set.nonWebN, Favourites: set.unread}
}

// addrSet collects unique addresses in first-seen order, and each further time
// one comes again (repeats), at most maxFileAddresses in all; an address past
// that is counted in notRead.
type addrSet struct {
	seen   map[FileAddress]bool
	list   []FileAddress
	copies map[FileAddress]int // how many further times an address of list came
	copyN  int                 // all of them
	// others: what else of the file shares the limit (a favourites file's favourites that aren't a website, and unread).
	others int
	// unread: the addresses HOPS can't read (couldntRead), and the line of those left out (leftOut; unnamed is its
	// place, counted from 1).
	unread   []Favourite
	unnamed  int
	overflow map[FileAddress]bool
	notRead  int
	// nonWeb: the addresses on a port that is never a web page, each once (at most maxFileOverflowTracked
	// remembered; past that each is counted); nonWebN counts them.
	nonWeb  map[FileAddress]bool
	nonWebN int
	// cutHosts: the host names not read, by why (at most maxNotReadHosts).
	cutHosts map[string][]string
	cutSeen  map[string]bool
	cutN     int
	// passwords: the file is a password list (passwordListRe, passwordHeading): a name or address written with no
	// http:// may be a user name or a password, so it is listed as "an address", never read.
	passwords bool
	// after: where in the piece being read a name stands after an address on its line (afterAddresses).
	after [][2]int
}

func (s *addrSet) add(a FileAddress) {
	if s.seen == nil {
		s.seen = map[FileAddress]bool{}
	}
	if s.full() {
		s.cut(a, scanfacts.FileNotReadTooMany)
		return
	}
	if s.seen[a] {
		if s.copies == nil {
			s.copies = map[FileAddress]int{}
		}
		s.copies[a]++
		s.copyN++
		return
	}
	s.seen[a] = true
	s.list = append(s.list, a)
}

// couldntRead lists an address HOPS can't read, or a range (as, its host and port, or the range, as written), once, within the file's limit.
func (s *addrSet) couldntRead(as string) {
	a := FileAddress{Scheme: "unread", Host: as}
	switch {
	case s.full():
		s.cut(a, scanfacts.FileNotReadTooMany)
	case !s.seen[a]:
		if s.seen == nil {
			s.seen = map[FileAddress]bool{}
		}
		s.seen[a] = true
		s.others++
		s.unread = append(s.unread, Favourite{Name: as, Why: scanfacts.FileFavouriteUnreadable})
	}
}

// leftOut lists n more addresses left out because a user name or password may stand beside them: one line for all of the
// file's, with their number, within the file's limit.
func (s *addrSet) leftOut(n int) {
	fits := min(n, max(0, maxFileAddresses-len(s.list)-s.copyN-s.others))
	if fits > 0 && s.unnamed == 0 {
		s.unread = append(s.unread, Favourite{Name: UnnamedAddress, Why: scanfacts.FileFavouriteUnreadable, More: -1})
		s.unnamed = len(s.unread)
	}
	if fits > 0 {
		s.others += fits
		s.unread[s.unnamed-1].More += fits
	}
	if fits < n {
		all := s.notRead + n - fits
		s.cut(FileAddress{Scheme: "unread", Host: UnnamedAddress}, scanfacts.FileNotReadTooMany) // listed once, each counted
		s.notRead = all
	}
}

// addressesIn is how many addresses written without http:// start in b[from:to], but for those in an address with it
// (inURL).
func addressesIn(b []byte, from, to int, inURL []bool) int {
	n := 0
	for _, m := range fileV6Re.FindAllSubmatchIndex(b[from:to], -1) {
		if ip, err := netip.ParseAddr(string(b[from+m[2] : from+m[3]])); err == nil && ip.Is6() && !ip.IsUnspecified() && !inURL[from+m[0]] {
			n++
		}
	}
	for _, loc := range fileHostRe.FindAllIndex(b[from:to], -1) {
		if _, ok := hostToken(b, from+loc[0], from+loc[1]); ok && !inURL[from+loc[0]] {
			n++
		}
	}
	return n
}

// other counts an address on a port that is never a web page (nonWebPorts), once.
func (s *addrSet) other(a FileAddress) {
	if s.nonWeb[a] {
		return
	}
	if s.nonWeb == nil {
		s.nonWeb = map[FileAddress]bool{}
	}
	if len(s.nonWeb) < maxFileOverflowTracked {
		s.nonWeb[a] = true
	}
	s.nonWebN++
}

// addText adds an address read from the text (no http:// written), or counts it when its port is never a web
// page.
func (s *addrSet) addText(a FileAddress) {
	if s.passwords {
		s.leftOut(1)
		return
	}
	if nonWebPorts[a.Port] {
		s.other(a)
		return
	}
	s.add(a)
}

// full: the file has given as much as HOPS reads from one file (maxFileAddresses: addresses, their copies and
// others).
func (s *addrSet) full() bool { return len(s.list)+s.copyN+s.others >= maxFileAddresses }

// copiesIn is how many further times the file had each address of list (Extracted.Copies; list is the set's own
// list, or what a proxy reader made of it: the copies of an address it took out go with it). nil when none.
func (s *addrSet) copiesIn(list []FileAddress) []int {
	if s.copyN == 0 {
		return nil
	}
	out := make([]int, len(list))
	for i, a := range list {
		out[i] = s.copies[a]
	}
	return out
}

// cut counts an address that was not read (once, while the overflow memory
// lasts), and keeps its host name, with why, to list.
func (s *addrSet) cut(a FileAddress, why string) {
	if s.overflow == nil {
		s.overflow = map[FileAddress]bool{}
	}
	if s.overflow[a] {
		return
	}
	if len(s.overflow) < maxFileOverflowTracked {
		s.overflow[a] = true
	}
	s.notRead++
	key := why + "\x00" + a.Host
	if s.cutSeen == nil {
		s.cutSeen, s.cutHosts = map[string]bool{}, map[string][]string{}
	}
	if !s.cutSeen[key] && s.cutN < maxNotReadHosts {
		s.cutSeen[key] = true
		s.cutN++
		s.cutHosts[why] = append(s.cutHosts[why], a.Host)
	}
}

// fileChunks cuts text into pieces of about fileScanChunk bytes, each ending
// just after a line end when the piece has one (so a piece starts a line, and
// a setting's name is told the same way wherever the cut falls), else after a
// white-space byte (no address, URL or path word holds white space, so none is
// split; a piece with no white space at all is cut hard). later: the piece ends inside a line (in valid JSON, inside a
// quoted text) that has an "@" further on (hideSignIns).
func fileChunks(text string, validJSON bool, yield func(chunk string, later bool)) {
	end, at := 0, -1 // where the line that was last cut ends, and its last "@"
	for from := 0; from < len(text); {
		to := len(text)
		if to-from > fileScanChunk {
			to = from + fileScanChunk
			if k := strings.LastIndexByte(text[from:to], '\n'); k > 0 {
				to = from + k + 1
			} else if k := strings.LastIndexAny(text[from:to], " \t\r\n\f\v"); k > 0 {
				to = from + k + 1
			}
			if to >= end && text[to-1] != '\n' { // each long line is looked through once
				end = lineEnd(text, to, validJSON)
				at = to + strings.LastIndexByte(text[to:end], '@')
			}
		}
		yield(text[from:to], at >= to)
		from = to
	}
}

// lineEnd is where the line of text that text[i] is in ends; in valid JSON the quoted text (or what stands between two), so
// at a quote with no "\" before it too.
func lineEnd(text string, i int, validJSON bool) int {
	for i < len(text) && text[i] != '\n' && text[i] != '\r' && !(validJSON && text[i] == '"' && (i == 0 || text[i-1] != '\\')) {
		i++
	}
	return i
}

// hideSignIns blanks in chunk every part of a user name and password. A password may hold any sign, one that ends an
// address too ("http://admin:12 34@nas.lan/" starts like the address http://admin:12), so nothing before the last "@" of
// a line is read (in valid JSON: of a quoted text): not checked, listed, tried or kept. Only an address written properly
// up to that "@" ("http://name:password@nas.lan") is left, and parseFileURL reads what follows its "@". The addresses that
// stood before the "@" are counted as left out (leftOut). later: chunk's last line has an "@" further on (fileChunks).
func hideSignIns(chunk string, validJSON, later bool, set *addrSet) string {
	if !later && !strings.Contains(chunk, "@") {
		return chunk
	}
	b, inURL := []byte(chunk), make([]bool, len(chunk))
	for i := 0; i < len(b); i++ {
		from := i
		i = lineEnd(chunk, from, validJSON)
		all := b[from:i]
		whole := later && i == len(b)
		if !whole {
			all = all[:bytes.LastIndexByte(all, '@')+1]
		}
		hide, urls := all, fileURLRe.FindAllIndex(all, -1)
		if n := len(urls); !whole && n > 0 && urls[n-1][1] == len(all) && signInEnds(string(all[urls[n-1][0]:])) {
			hide, urls = all[:urls[n-1][0]], urls[:n-1]
		} else if !whole && len(all) > 0 {
			hide = all[:len(all)-1] // the "@" stays: a name right after one isn't read (hostToken)
		}
		for _, u := range urls {
			for k := from + u[0]; k < from+u[1]; k++ {
				inURL[k] = true
			}
		}
		set.leftOut(len(urls) + addressesIn(b, from, from+len(hide), inURL))
		for k := range hide {
			hide[k] = ' '
		}
	}
	return string(b)
}

// scanText is the generic text scan; doc is the text decoded as JSON when
// it is a JSON file a proxy reader needs (readJSONDoc), else nil; validJSON: it
// is valid JSON of any kind. Nothing that may be part of a user name or
// password reaches a reader of addresses or paths (hideSignIns, and
// fileaddrs_passwords.go).
func scanText(text string, doc any, validJSON bool) Extracted {
	set := addrSet{passwords: passwordListRe.MatchString(text) || !validJSON && passwordHeading(text)}
	var carry lineCarry
	var skip listSkip
	paths := pathCollector{seen: map[string]bool{}}
	fileChunks(text, validJSON, func(chunk string, later bool) {
		chunk = strings.ReplaceAll(chunk, `\/`, "/") // some programs (PHP) write JSON's "/" so
		set.after = afterAddresses(chunk, validJSON, &carry)
		chunk = hideSecretValues(chunk, hideSignIns(chunk, validJSON, later, &set), validJSON, &carry, &set)
		scanChunk(chunk, &set, &skip)
		for _, m := range fileNamedPathsRe.FindAllStringSubmatch(fileWholeAddressRe.ReplaceAllString(chunk, "x"), -1) {
			paths.collect(m[1])
		}
	})
	pr := readProxies(text, doc)
	list := pr.fix(set.list)
	// The sites the proxy turns off share what HOPS reads from one file with the addresses; past it each is cut.
	room := maxFileAddresses - len(list) - set.copyN - set.others
	off := pr.turnedOff
	if len(off) > max(room, 0) {
		for _, n := range off[max(room, 0):] {
			set.cut(FileAddress{Host: n}, scanfacts.FileNotReadTooMany)
		}
		off = off[:max(room, 0)]
	}
	return Extracted{Addresses: list, Copies: set.copiesIn(list), Paths: paths.out, NotRead: set.notRead, NotReadHosts: set.cutHosts,
		NmapOther: set.nonWebN, Proxies: pr.pairs, ProxyNotPaired: pr.notPaired, ProxyNoAddress: pr.noAddress, ProxyTooDeep: pr.tooDeep,
		ProxySites: pr.sites, ProxyPatterns: pr.patterns, TurnedOff: off, Favourites: set.unread}
}

// caddyJSONAddresses reads Caddy's JSON config (Task 159): the addresses are
// its routes' host names and its reverse_proxy upstreams, nothing else. Every
// other string in it (logger names like http.log.access, log writer
// addresses, the ACME issuer and its e-mail, TLS subjects, certificate file
// paths, admin.listen) is a setting, not a site, so it is not read.
// Wildcard names (*.example.com) and placeholders are not sites either.
func caddyJSONAddresses(servers map[string]any) Extracted {
	var set addrSet
	paths := pathCollector{seen: map[string]bool{}}
	var pairs pairCollector
	deep := 0
	walkCaddyJSON(servers, caddyVisitor{
		host: func(h string) {
			h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
			if !validFileHost(h) {
				return
			}
			if a, err := netip.ParseAddr(h); err == nil {
				h = a.WithZone("").Unmap().String()
			}
			set.add(FileAddress{Host: h})
		},
		proxy: func(names []string, ups []FileAddress) {
			for _, u := range ups {
				if !loopbackHost(u.Host) { // the proxy's own machine: never checked (Task 164)
					set.add(u)
				}
			}
			pairs.add(names, ups)
		},
		path: paths.collect,
		deep: func(n int) { deep += n },
	})
	return Extracted{Addresses: set.list, Copies: set.copiesIn(set.list), Paths: paths.out, NotRead: set.notRead, NotReadHosts: set.cutHosts,
		Proxies: pairs.out, ProxyNotPaired: pairs.notPaired(), ProxyNoAddress: pairs.noAddress(), ProxyTooDeep: deep,
		ProxySites: pairs.sites(), ProxyPatterns: pairs.patterns}
}

// listSkip is a setting list skipSettingLists is skipping, carried from one piece of the text to the next.
type listSkip struct {
	open bool
	col  int // the column its setting's name starts at
}

// skipSettingLists blanks in b each setting that never names a site and its list (fileSkipListKeyRe): its own
// line, then every line under it that is further in, or as far in and starts with "-" (YAML's list items), and the
// blank or comment lines among them. A list that runs on past b is carried in st to the next piece.
func skipSettingLists(b []byte, st *listSkip) {
	blankUntilListEnds := func(i int) int {
		for i < len(b) {
			end := i
			for end < len(b) && b[end] != '\n' {
				end++
			}
			ind := i
			for ind < end && (b[ind] == ' ' || b[ind] == '\t') {
				ind++
			}
			empty := ind == end || b[ind] == '#' || b[ind] == '\r'
			if !empty && ind-i < st.col || !empty && ind-i == st.col && b[ind] != '-' {
				st.open = false
				return i
			}
			for k := i; k < end; k++ {
				b[k] = ' '
			}
			i = end + 1
		}
		return len(b) // the list may go on in the next piece
	}
	from := 0
	if st.open {
		from = blankUntilListEnds(0)
	}
	for _, m := range fileSkipListKeyRe.FindAllSubmatchIndex(b[from:], -1) {
		start, key := from+m[0], from+m[2]
		lineEnd := start
		for lineEnd < len(b) && b[lineEnd] != '\n' {
			lineEnd++
		}
		if b[key] == ' ' {
			continue // blanked already, inside a list skipped above
		}
		st.open, st.col = true, key-start
		for k := start; k < lineEnd; k++ {
			b[k] = ' '
		}
		if lineEnd < len(b) {
			blankUntilListEnds(lineEnd + 1)
		}
	}
}

func scanChunk(text string, set *addrSet, skip *listSkip) {
	// URLs first; their spans are blanked so their host is not found again
	// as a bare word. A setting that never names a site (a DNS server's
	// upstream servers, a DHCP pool's bounds) is blanked before them.
	text = fileIconURIRe.ReplaceAllStringFunc(text, func(m string) string { return strings.Repeat(" ", len(m)) })
	rest := []byte(text)
	skipSettingLists(rest, skip)
	for _, loc := range fileSetupVarsSkipRe.FindAllIndex(rest, -1) {
		for i := loc[0]; i < loc[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, loc := range fileURLRe.FindAllIndex(rest, -1) {
		raw := string(rest[loc[0]:loc[1]])
		if a, ok := parseFileURL(raw); ok {
			set.add(a)
		} else if as := unreadAddress(raw); as == UnnamedAddress {
			set.leftOut(1)
		} else if as != "" {
			set.couldntRead(as)
		}
		for i := loc[0]; i < loc[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, loc := range fileDnsmasqAddressRe.FindAllIndex(rest, -1) {
		keep := dnsmasqLocalRecord(string(rest[loc[0]:loc[1]]))
		for i := loc[0]; i < loc[1]; i++ {
			if !keep || rest[i] == '/' {
				rest[i] = ' '
			}
		}
	}
	for _, m := range fileHostsLineRe.FindAllSubmatchIndex(rest, -1) {
		if hostsBlockLine(string(rest[m[2]:m[3]])) {
			for i := m[0]; i < m[1]; i++ {
				rest[i] = ' '
			}
		}
	}
	for _, loc := range fileImageLineRe.FindAllIndex(rest, -1) {
		for i := loc[0]; i < loc[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, m := range fileNameAddrRe.FindAllSubmatchIndex(rest, -1) {
		rest[m[2]] = ' '
	}
	for _, loc := range fileDnsmasqSkipRe.FindAllIndex(rest, -1) {
		for i := loc[0]; i < loc[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, m := range fileV6Re.FindAllSubmatchIndex(rest, -1) {
		ip, err := netip.ParseAddr(string(rest[m[2]:m[3]]))
		// "::" (nginx's "listen [::]:80") means any address, never a site.
		if err == nil && ip.Is6() && !ip.Is4In6() && !ip.IsUnspecified() {
			port := 0
			if m[4] >= 0 {
				if port = parsePort(string(rest[m[4]:m[5]])); port == 0 {
					continue
				}
			}
			set.addText(FileAddress{Host: ip.String(), Port: port})
		}
		for i := m[0]; i < m[1]; i++ {
			rest[i] = ' '
		}
	}
	for _, loc := range fileHostRe.FindAllIndex(rest, -1) {
		a, ok := hostToken(rest, loc[0], loc[1])
		if r := rangeEnding(rest, loc[1], a); ok && r != "" && !set.passwords {
			set.couldntRead(a.Host + r)
		} else if ok && set.maybeSecret(loc[0], a.Host) {
			set.leftOut(1)
		} else if ok {
			set.addText(a)
		}
	}
}

// dnsmasqLocalRecord: an address=/name/.../answer line whose answer is an
// address on the home network (not this computer, not 0.0.0.0 or ::), so a
// local record, not a blocklist entry.
func dnsmasqLocalRecord(line string) bool {
	if k := strings.IndexByte(line, '#'); k >= 0 {
		line = line[:k]
	}
	line = strings.TrimSpace(line)
	answer := line[strings.LastIndexByte(line, '/')+1:]
	ip, err := netip.ParseAddr(answer)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return !ip.IsLoopback() && !ip.IsUnspecified() && homeAddrIP(ip)
}

// hostsBlockLine: a hosts-file line's address is no address (0.0.0.0, ::) or
// the machine the file is on (127.x, ::1), so its names are blocked or that
// machine's own.
func hostsBlockLine(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsUnspecified() || ip.IsLoopback()
}

// parseFileURL turns one matched URL into an address, dropping the
// user:password@ part, the query and the fragment. Its scheme says it is a
// site, so its name may be any a home network uses (validURLHost).
// Its host and path are strings of their own, so an address kept for the
// check never holds on to the whole file's text.
func parseFileURL(raw string) (FileAddress, bool) {
	raw = strings.TrimRight(raw, ".,;:!?*")
	raw = strings.ReplaceAll(raw, "&amp;", "&") // HTML-escaped query separators
	u, err := url.Parse(raw)
	if err != nil || !signInEnds(raw) {
		return FileAddress{}, false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !validURLHost(host) {
		return FileAddress{}, false
	}
	port := 0
	if p := u.Port(); p != "" {
		if port = parsePort(p); port == 0 {
			return FileAddress{}, false
		}
	}
	// The path is kept escaped, cut at the first ";" (path parameters such
	// as ;jsessionid= carry secrets) and at the first "&name=" (a query with
	// no "?": "/login&password=…"). A decoded control character refuses
	// the address, so a stored path never holds CR/LF, "?" or "#" and can
	// never turn back into a query when it is put after a host.
	path := u.EscapedPath()
	if k := strings.IndexByte(path, ';'); k >= 0 {
		path = path[:k]
	}
	if m := queryInPathRe.FindStringIndex(path); m != nil {
		path = path[:m[0]]
	}
	if !safeFilePath(path) {
		return FileAddress{}, false
	}
	if path == "/" {
		path = ""
	}
	if a, err := netip.ParseAddr(host); err == nil {
		host = a.WithZone("").Unmap().String()
	}
	return FileAddress{Scheme: strings.ToLower(u.Scheme), Host: strings.Clone(host), Port: port, Path: strings.Clone(path)}, true
}

// validURLHost: a host written after http:// or https://: an IP, or a name of
// one part or more ("nas", "home_assistant.lan"), each of letters, digits, "-"
// and "_" and not starting or ending with "-", the last one not all digits.
func validURLHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	labels := strings.Split(h, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' ||
			strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return false
		}
	}
	return strings.Trim(labels[len(labels)-1], "0123456789") != ""
}

// UnnamedAddress is how the addresses are listed that were left out because a user name or password may stand beside
// them, or in what HOPS would name (addrSet.leftOut; LeftOutWords).
const UnnamedAddress = "an address"

// unreadAddress is how a matched URL HOPS can't read (parseFileURL) is
// listed: its host and port as written, never a user:password@ part, a path or
// a query. "" when it is no address: a setting or a wildcard stands in its
// place ("https://$host", "http://*:80"), or nothing does.
func unreadAddress(raw string) string {
	as, rest := authorityOf(raw)
	if strings.Contains(rest, "@") {
		return UnnamedAddress // a password with one of those signs in it may come first: nothing of it is shown
	}
	as = strings.TrimRight(as[strings.LastIndexByte(as, '@')+1:], ".,;:!?*")
	if strings.Trim(as, ".:-_") == "" || strings.ContainsAny(as, "$*=") {
		return ""
	}
	if strings.Contains(as, "%") {
		if _, err := url.PathUnescape(as); err != nil {
			return "" // a setting's own sign ("https://%{HTTP_HOST}", "http://%s")
		}
		return UnnamedAddress // a sign written as its code: the "@" after a user name and password, maybe ("%40")
	}
	if k := strings.LastIndexByte(as, ':'); k > strings.LastIndexByte(as, ']') && strings.Trim(as[k+1:], "0123456789") != "" {
		return UnnamedAddress // what stands where the port goes is no number: the start of a password, maybe
	}
	return capText(as, maxTargetLen)
}

// authorityOf splits a URL's text after its "://" at the first "/", "?" or "#".
func authorityOf(raw string) (as, rest string) {
	_, as, _ = strings.Cut(raw, "://")
	if k := strings.IndexAny(as, "/?#"); k >= 0 {
		return as[:k], as[k:]
	}
	return as, ""
}

// signInEnds: raw, a whole address, has no "@" past its user name and password: its last one stands before its first
// "/", "?" or "#", or starts a page's name with no ":" before it ("https://www.example.com/@me"). With an "@" anywhere
// else, what looks like its site may be the start of a user name and password ("http://admin:12/34@nas.lan").
func signInEnds(raw string) bool {
	as, rest := authorityOf(raw)
	k := strings.LastIndexByte(rest, '@')
	return k < 0 || rest[k-1] == '/' && !strings.Contains(as+rest[:k], ":")
}

// safeFilePath: an escaped path with no raw "?", "#" or ";" and no control
// character, raw or once decoded.
func safeFilePath(p string) bool {
	if strings.ContainsAny(p, "?#;") {
		return false
	}
	dec, err := url.PathUnescape(p)
	if err != nil {
		return false
	}
	for _, s := range []string{p, dec} {
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				return false
			}
		}
	}
	return true
}

// hostToken judges one name[:port] word found at b[i:j].
func hostToken(b []byte, i, j int) (FileAddress, bool) {
	if i > 0 {
		switch b[i-1] {
		case '@', '.', '*', '/', '\\', '_', '{', '$', '%', '&', '#':
			// email domain, wildcard, path or file name, identifier, placeholder
			return FileAddress{}, false
		}
		if i > 1 && b[i-1] == '|' && b[i-2] == '|' {
			return FileAddress{}, false // an ad-block filter rule's name (||ads.example.net^)
		}
	}
	if j < len(b) {
		switch c := b[j]; {
		case c == '@', c == '_', c == '(', c == '^', c >= 0x80:
			// email local part, identifier, a function's name ("req.hdr(host)"), an ad-block filter rule's
			// name (ads.example.net^), non-ASCII word
			return FileAddress{}, false
		case c == ':' && j+1 < len(b) && b[j+1] >= '0' && b[j+1] <= '9':
			// a longer colon run (10.0.0.1:80:90, a bad port)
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
	} else if port == 0 && !hasHomeSuffix(host) && settingNameAt(b, i, j) {
		return FileAddress{}, false
	} else if dnsOwnName(host) || spareFileCopy(host) {
		return FileAddress{}, false
	}
	return FileAddress{Host: host, Port: port}, true
}

// rangeEnding is what stands at b[j:], just after a's own text, when it makes a a range of addresses: "/" and a whole
// number 0 to 31, or a netmask, after an IP address with no port ("/8" in "10.0.0.0/8"). "" for any other: a page of
// the site ("192.168.1.20/3dprint"), the whole of the one address ("/32", as WireGuard writes it), or nothing.
func rangeEnding(b []byte, j int, a FileAddress) string {
	if _, err := netip.ParseAddr(a.Host); err != nil || a.Port != 0 || j >= len(b) || b[j] != '/' {
		return ""
	}
	end := bytes.IndexAny(b[j:], " \t\r\n\"'`<>(){}[],;|#")
	if end < 0 {
		end = len(b) - j
	}
	s := strings.TrimRight(string(b[j+1:j+min(end, 20)]), ".:!?")
	if n, err := strconv.ParseUint(s, 10, 8); err == nil && n < 32 {
		return "/" + s
	}
	if m, err := netip.ParseAddr(s); err == nil && m.Is4() {
		if ones, bits := net.IPMask(m.AsSlice()).Size(); bits != 0 && ones < bits {
			return "/" + s
		}
	}
	return ""
}

// dnsOwnName: a name only a DNS server uses, never a site's (phase 3.7c d5): a reverse-lookup name
// (10.50.168.192.in-addr.arpa, ….ip6.arpa) or the home zone itself (home.arpa).
func dnsOwnName(host string) bool {
	return host == "home.arpa" || host == "in-addr.arpa" || host == "ip6.arpa" ||
		strings.HasSuffix(host, ".in-addr.arpa") || strings.HasSuffix(host, ".ip6.arpa")
}

// spareCopyEndings are last labels that mark a spare copy of a file (dnsmasq.conf.example, nginx.conf.orig).
var spareCopyEndings = map[string]bool{
	"example": true, "sample": true, "orig": true, "old": true, "dist": true, "template": true, "disabled": true,
	"new": true, "save": true, "backup": true,
}

// spareFileCopy: a file's name with a spare copy's ending (dnsmasq.conf.example): a file ending before it.
func spareFileCopy(host string) bool {
	labels := strings.Split(host, ".")
	n := len(labels)
	return n >= 3 && spareCopyEndings[labels[n-1]] && fileWordEndings[labels[n-2]]
}

// settingNameAt: the word at b[i:j] is where a setting's name goes, so it is one (server.port, light.kitchen,
// traefik.enable, log.ftl), never a site (phase 3.7c d5): first on its line (after spaces, "- " and quotes) and
// then ":" with a space or the line's end after it, or "=" (YAML, TOML, .properties, labels); or a section of its
// own, alone on its line in brackets ([webserver.api], [[http.services.x]]).
func settingNameAt(b []byte, i, j int) bool {
	k := i - 1
	brackets := 0
	for ; k >= 0; k-- {
		c := b[k]
		if c == '[' {
			brackets++
		} else if c != ' ' && c != '\t' && c != '"' && c != '\'' && c != '-' {
			break
		}
	}
	if k >= 0 && b[k] != '\n' && b[k] != '\r' {
		return false
	}
	m := j
	for m < len(b) && (b[m] == '"' || b[m] == '\'') {
		m++
	}
	if brackets > 0 {
		for ; m < len(b) && b[m] == ']' && brackets > 0; m++ {
			brackets--
		}
		for m < len(b) && (b[m] == ' ' || b[m] == '\t') {
			m++
		}
		return brackets == 0 && (m == len(b) || b[m] == '\n' || b[m] == '\r')
	}
	for m < len(b) && (b[m] == ' ' || b[m] == '\t') {
		m++
	}
	if m == len(b) {
		return false
	}
	switch b[m] {
	case '=':
		return true
	case ':':
		return m+1 == len(b) || b[m+1] == ' ' || b[m+1] == '\t' || b[m+1] == '\n' || b[m+1] == '\r'
	}
	return false
}

// validFileHost: an IP, or a name with at least two labels whose last label
// is letters only. A home name may have a "_" inside a label ("home_assistant.lan"); any other word with one is
// a file or a setting.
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
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' && k > 0 && hasHomeSuffix(h)) {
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

// pathCollector gathers the unique paths a file's settings name (fileNamedPathsRe: "/pgadmin4"), at most
// maxFilePathWords, piece by piece. A trailing "*" or "/" is dropped. File
// paths (deeper than two segments, or under a system folder like /etc) are
// skipped.
type pathCollector struct {
	out  []string
	seen map[string]bool
}

func (c *pathCollector) collect(text string) {
	if len(c.out) >= maxFilePathWords {
		return
	}
	for _, m := range filePathRe.FindAllStringSubmatch(text, -1) {
		p := strings.TrimSuffix(m[1], "/")
		segs := strings.Split(p[1:], "/")
		if len(segs) > 2 || (len(segs) == 2 && fileSystemDirs[segs[0]]) || p == "" || c.seen[p] {
			continue
		}
		if last := segs[len(segs)-1]; strings.Contains(last, ".") {
			if end := last[strings.LastIndexByte(last, '.')+1:]; fileWordEndings[end] && !pageEndings[end] {
				continue // a file of settings or data (/letsencrypt/acme.json), not a page
			}
		}
		c.seen[p] = true
		c.out = append(c.out, p)
		if len(c.out) == maxFilePathWords {
			return
		}
	}
}

// webServiceNames are nmap service names for web pages.
var webServiceNames = map[string]bool{
	"http": true, "https": true, "http-alt": true, "http-proxy": true, "ssl/http": true,
	"https-alt": true, "ssl|http": true, "ssl/https": true, "ssl|https": true, "ssl/http-alt": true,
	"ssl|http-alt": true, "https-proxy": true,
	// CUPS's own page (a printer server's ipp port, 631).
	"ipp": true,
}

// nonWebServiceNames are nmap's names for a service that is never a web page, though HOPS's own scan treats its
// port as a web one (a printer's raw printing port, jetdirect, on 9100): counted, never checked.
var nonWebServiceNames = map[string]bool{"jetdirect": true}

// nmapWebAddress pairs host and an open TCP port when nmap names a web
// service there, or the port is one HOPS's own scan treats as web.
func nmapWebAddress(host string, port int, service string) (FileAddress, bool) {
	service = strings.ToLower(service)
	if nonWebServiceNames[service] || !webServiceNames[service] && !isFileWebPort(port) {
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
	return tlsExpectedPorts[port] || slices.Contains(lightActivePorts, port) || builtInPorts()[port]
}

// builtInPorts are the ports HOPS's built-in detectors look for their apps on: every scan tries them too
// (effectivePortsForScan).
var builtInPorts = sync.OnceValue(func() map[int]bool {
	ports := map[int]bool{}
	for _, d := range BuiltInDefinitions() {
		for _, p := range d.Ports {
			ports[p] = true
		}
	}
	return ports
})

func nmapHost(addr string) (string, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return "", false
	}
	return a.WithZone("").Unmap().String(), true
}

type nmapXMLHost struct {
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
}

// nmapHostPorts adds one nmap host's open ports: web ones as addresses (at
// most maxNmapWebPortsPerHost per host, the rest counted as not read),
// other open ones (TCP or UDP) to NmapOther.
type nmapHostPorts struct {
	hosts    []string
	webPorts int
}

func (h *nmapHostPorts) port(ex *Extracted, set *addrSet, proto string, port int, service string) {
	if proto == "udp" {
		ex.NmapOther++
		return
	}
	if proto != "tcp" {
		return
	}
	if len(h.hosts) == 0 {
		return
	}
	if _, ok := nmapWebAddress(h.hosts[0], port, service); !ok {
		ex.NmapOther++
		return
	}
	for _, host := range h.hosts {
		a, _ := nmapWebAddress(host, port, service)
		if h.webPorts >= maxNmapWebPortsPerHost {
			set.cut(a, scanfacts.FileNotReadNmapCap)
			continue
		}
		set.add(a)
	}
	h.webPorts++
}

// parseNmapXML reads nmap -oX one <host> at a time (bounded memory). The
// decoder is strict with no entity table: a DOCTYPE is skipped as a
// directive, and any entity it declares is an error (never expanded), so the
// caller falls back to the text scan.
func parseNmapXML(text string) (Extracted, error) {
	if longestTag(text) > maxXMLTagBytes {
		return Extracted{}, &xmlLimitError{xmlTagTooLongText}
	}
	raw := xml.NewDecoder(strings.NewReader(text))
	raw.Strict = true
	raw.Entity = nil
	// Every token, DecodeElement's included, passes the limits first.
	d := xml.NewTokenDecoder(&xmlLimiter{d: raw, max: xmlTokenLimit(len(text))})
	var ex Extracted
	var set addrSet
	sawRun := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Extracted{}, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "nmaprun":
			sawRun = true
			continue
		case "host":
		default:
			continue
		}
		var h nmapXMLHost
		if err := d.DecodeElement(&h, &se); err != nil {
			return Extracted{}, err
		}
		var hp nmapHostPorts
		for _, a := range h.Addresses {
			if (a.Type == "ipv4" || a.Type == "ipv6") && len(hp.hosts) < maxNmapAddrsPerHost {
				if host, ok := nmapHost(a.Addr); ok {
					hp.hosts = append(hp.hosts, host)
				}
			}
		}
		open := 0
		for _, p := range h.Ports {
			if p.State.State != "open" || parsePort(strconv.Itoa(p.PortID)) == 0 {
				continue
			}
			open++
			service := p.Service.Name
			if p.Service.Tunnel == "ssl" && service != "" {
				service = "ssl/" + service
			}
			hp.port(&ex, &set, p.Protocol, p.PortID, service)
		}
		if len(hp.hosts) == 0 && open > 0 {
			ex.NmapSkipped++
		}
	}
	if !sawRun {
		return Extracted{}, errors.New("no <nmaprun> element")
	}
	ex.Addresses, ex.Copies, ex.NotRead, ex.NotReadHosts = set.list, set.copiesIn(set.list), set.notRead, set.cutHosts
	return ex, nil
}

// Fixed limits on an nmap XML file (not settings). Real nmap output nests
// about 6 deep and holds a few hundred thousand tokens at 5 MB; a file built
// to nest millions deep would otherwise hold every open element in memory
// (hundreds of MB on a Pi Zero) before the parse fails.
const (
	maxXMLDepth  = 64
	maxXMLTokens = 2_000_000
	// xmlBytesPerToken: a bigger file may hold 1 token for every 8 bytes
	// (xmlTokenLimit). Real nmap output holds about 1 for every 12 or more.
	xmlBytesPerToken = 8
	maxXMLAttributes = 64 // on one element
	// maxXMLTagBytes: the longest one tag (from < to >) may be, checked with a
	// byte scan before parsing, because the decoder reads a whole start tag,
	// with all its attributes, before maxXMLAttributes can count them. Long
	// enough for nmap's longest script output held in one attribute.
	maxXMLTagBytes = 256 << 10
)

// Plain words for a refused nmap XML file.
const (
	xmlTooDeepText      = "HOPS didn't read this file: its parts are nested more than 64 deep, which a real nmap file never is. Export it again with nmap -oX, or paste only the addresses."
	xmlTooLongText      = "HOPS didn't read this file: it holds more pieces than a real nmap file of this size. Export it again with nmap -oX, or paste only the addresses."
	xmlTagTooLongText   = "HOPS didn't read this file: one of its parts is far longer than in a real nmap file. Export it again with nmap -oX, or paste only the addresses."
	xmlTooManyAttrsText = "HOPS didn't read this file: one of its parts has more than 64 settings, which a real nmap file never has. Export it again with nmap -oX, or paste only the addresses."
)

// longestTag is the most bytes between a '<' and the next '>' in text. A '>'
// inside an attribute value only ends the count early, so it never counts
// more than the tag really holds.
func longestTag(text string) int {
	longest, start := 0, -1
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '<':
			if start < 0 {
				start = i
			}
		case '>':
			if start >= 0 {
				longest = max(longest, i-start)
				start = -1
			}
		}
	}
	if start >= 0 {
		longest = max(longest, len(text)-start)
	}
	return longest
}

// xmlTokenLimit is the most tokens a file of size bytes may hold: maxXMLTokens,
// or more in step with a bigger file (Sites from a file reads up to the
// Largest import file setting, 200 MB at most; c2b), so a real nmap file of
// any size HOPS takes is read and the work stays in step with the size.
func xmlTokenLimit(size int) int { return max(maxXMLTokens, size/xmlBytesPerToken) }

// xmlLimitError: the file went over a limit; text says so in plain words.
type xmlLimitError struct{ text string }

func (e *xmlLimitError) Error() string { return e.text }

// xmlLimiter passes an XML decoder's tokens on, refusing the file at the
// first one past maxXMLDepth, its token limit or maxXMLAttributes, so memory
// never grows with a hostile file's nesting.
type xmlLimiter struct {
	d             *xml.Decoder
	depth, tokens int
	max           int // xmlTokenLimit of the file
}

func (l *xmlLimiter) Token() (xml.Token, error) {
	tok, err := l.d.RawToken()
	if err != nil {
		return tok, err
	}
	l.tokens++
	if l.tokens > l.max {
		return nil, &xmlLimitError{xmlTooLongText}
	}
	switch t := tok.(type) {
	case xml.StartElement:
		l.depth++
		if l.depth > maxXMLDepth {
			return nil, &xmlLimitError{xmlTooDeepText}
		}
		if len(t.Attr) > maxXMLAttributes {
			return nil, &xmlLimitError{xmlTooManyAttrsText}
		}
	case xml.EndElement:
		l.depth--
	}
	return tok, nil
}

var (
	// nmap's own -oG header and a host line with its ports.
	nmapGrepHeaderRe = regexp.MustCompile(`(?m)^# Nmap \S+ scan initiated `)
	nmapGrepPortsRe  = regexp.MustCompile(`(?m)^Host: \S+.*\tPorts: `)
)

// isNmapGrepable: nmap's real -oG markers, its header and a "Host: … Ports:"
// line. A notes file that merely mentions "# Nmap" or "Host:" gets the
// generic text scan.
func isNmapGrepable(text string) bool {
	return nmapGrepHeaderRe.MatchString(text) && nmapGrepPortsRe.MatchString(text)
}

// parseNmapGrepable reads nmap -oG: "Host: <ip> (<name>)\tPorts: 80/open/tcp//http///, …".
func parseNmapGrepable(text string) Extracted {
	var ex Extracted
	var set addrSet
	webPorts := map[string]int{}
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(line, "Host:") {
			continue
		}
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		hf := strings.Fields(strings.TrimPrefix(fields[0], "Host:"))
		hp := nmapHostPorts{}
		if len(hf) > 0 {
			if host, ok := nmapHost(hf[0]); ok {
				hp.hosts = []string{host}
				hp.webPorts = webPorts[host]
			}
		}
		open := 0
		for _, f := range fields[1:] {
			ports, ok := strings.CutPrefix(strings.TrimSpace(f), "Ports:")
			if !ok {
				continue
			}
			for _, entry := range strings.Split(ports, ",") {
				parts := strings.Split(strings.TrimSpace(entry), "/")
				if len(parts) < 5 || parts[1] != "open" {
					continue
				}
				port := parsePort(parts[0])
				if port == 0 {
					continue
				}
				open++
				hp.port(&ex, &set, parts[2], port, parts[4])
			}
		}
		if len(hp.hosts) == 0 {
			if open > 0 {
				ex.NmapSkipped++
			}
			continue
		}
		webPorts[hp.hosts[0]] = hp.webPorts
	}
	ex.Addresses, ex.Copies, ex.NotRead, ex.NotReadHosts = set.list, set.copiesIn(set.list), set.notRead, set.cutHosts
	return ex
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

// lookUpNames runs lookup for each name, 16 at a time, and returns when all are done. When ctx ends, the names whose
// turn hasn't come are never passed to lookup: the caller says of those that they weren't looked up. The pacing and
// the time limit per DNS question live in the lookup itself (pacedLookup), so a wait for a turn never eats into a
// question's time.
func lookUpNames(ctx context.Context, names []string, lookup func(context.Context, string)) {
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range min(fileLookupWorkers, len(names)) {
		wg.Go(func() {
			for name := range jobs {
				if ctx.Err() == nil {
					lookup(ctx, name)
				}
			}
		})
	}
feed:
	for _, name := range names {
		select {
		case jobs <- name:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
}

// FileAddressCount is how many addresses ex read from its file (a favourite that isn't a website is one, and so is
// a site the proxy turns off), and how many it didn't (NotRead): what the upload's answer and the check's counts
// call the file's addresses.
func FileAddressCount(ex Extracted) int {
	return len(ex.Addresses) + copiesOf(ex.Copies) + notWebsites(ex.Favourites) + len(ex.TurnedOff) + ex.NotRead
}

// notWebsites is how many addresses the lines of favourites stand for.
func notWebsites(favourites []Favourite) int {
	n := len(favourites)
	for _, f := range favourites {
		n += f.More
	}
	return n
}

// copiesOf is how many copies counts holds in all.
func copiesOf(counts []int) int {
	n := 0
	for _, c := range counts {
		n += c
	}
	return n
}
