package api

import (
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// HOPS answers only to names it knows (Task 5.A5c; owner, 2026-12-20: "yes - add the known names list"). A web
// page on the internet, opened by anyone on the LAN, can point its own name at HOPS's LAN address (DNS rebinding)
// and then read and do what a signed-out viewer can. The browser sends that page's name as the request's Host,
// so HOPS turns away every request whose Host isn't a name it knows, before anything else runs: no sign-in is
// tried, no remote script tile is run, no page or setting is read. The check itself reads only memory, stores nothing and
// changes nothing but its own count of the names it turned away; only the page that turns a visit away reads the
// database (whether HOPS has a password yet, for its sign-in form: host_add_name.go).
//
// Behind a reverse proxy the name checked is still the request's own Host: Caddy, Nginx Proxy Manager and
// Traefik pass the visitor's Host on unchanged by default, and plain Nginx and Apache send the address they
// forward to (HOPS's own address, always known). X-Forwarded-Host is never read.

// The names HOPS turned away, as shown on Settings › Global settings (newest kept, at most this many), and how
// often each one is written to HOPS's log.
const (
	turnedAwayKept     = 20
	turnedAwayLogEvery = time.Hour
	// turnedAwayLogNames bounds the names remembered for the hourly log line; past it HOPS logs one line an hour
	// saying many names were turned away (someone may be trying many names), not one per name.
	turnedAwayLogNames = 256
	// turnedAwayNameMax is the longest name kept or shown (a Host can be long; a name has at most 253).
	turnedAwayNameMax = 255
)

// otherNamesPlace is where the list is set, as the Settings page names it (globalGroups.ts: the Sign-in &
// security group; the row's label is the settings' own).
var otherNamesPlace = "Settings › Global settings › Sign-in & security › " + store.SettingLabel(settings.KeyServerOtherNames)

// hostNameOS is this computer's own name; a variable for tests.
var hostNameOS = os.Hostname

// HostCheck is the one check of a request's name, for HOPS and for the page it serves when it can't start
// (main.go, safe mode).
type HostCheck struct {
	// names is Other names for HOPS, from memory (store.LiveSettings.HostNames); nil: no list could be read,
	// so the check lets every name through (safe mode only, said in its log).
	names func() []string
	// computer is this computer's own names, read once (empty: couldn't be read, computerUnread).
	computer       []string
	computerUnread bool
	// links says how the refusal page offers HOPS by its address.
	links func(*http.Request) pageLinks
	now   func() time.Time
	// adder signs the admin in on the refusal page to add its name (host_add_name.go): HOPS's own server only.
	// nil: this server can't add a name (safe mode, which never changes HOPS's data), and the page says so.
	adder nameAdder

	mu      sync.Mutex
	helpers string // the host of the HOPS address for helpers ("" none)
	away    []store.TurnedAwayName
	logged  map[string]time.Time // the last time each name was written to the log
	flooded time.Time            // the last time "many names" was written to the log
}

// NewHostCheck makes the check. names is the list in memory (nil: none could be read, so every name is let
// through); helpersAddress is the HOPS address for helpers ("" none).
func NewHostCheck(names func() []string, helpersAddress string) *HostCheck {
	h := &HostCheck{names: names, now: time.Now, logged: map[string]time.Time{}}
	h.computer, h.computerUnread = computerNames()
	h.links = func(r *http.Request) pageLinks { return linksFor(r, "", false) }
	h.SetHelpersAddress(helpersAddress)
	return h
}

// computerNames is this computer's own names: its host name as the system has it, its first part and that
// part with .local (mDNS); false when the system can't say.
func computerNames() ([]string, bool) {
	n, err := hostNameOS()
	n = settings.NormaliseHostName(n)
	if err != nil || n == "" {
		slog.Warn("HOPS couldn't read this computer's name, so only its addresses, localhost and Other names for HOPS open it",
			"component", "api", "error", err)
		return nil, true
	}
	out := []string{n}
	short, _, _ := strings.Cut(n, ".")
	for _, v := range []string{short, short + ".local"} {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, false
}

// SetListening says how HOPS listens, for the refusal page's links: on, the one address it listens on ("": every
// address of this computer); container on its own network, in Docker or Podman (the computer's own address is the way
// in; nil: no).
func (h *HostCheck) SetListening(on func() string, container func() bool) {
	h.links = func(r *http.Request) pageLinks { return linksFor(r, on(), container != nil && container()) }
}

// SetHelpersAddress makes the host of the HOPS address for helpers known (Settings › HOPS helpers saves it).
func (h *HostCheck) SetHelpersAddress(addr string) {
	host := ""
	if u, err := url.Parse(addr); err == nil {
		host = settings.NormaliseHostName(u.Hostname())
	}
	h.mu.Lock()
	h.helpers = host
	h.mu.Unlock()
}

// ComputerNames is this computer's own names HOPS always answers to, and the host of the address for helpers;
// unread: the computer's name couldn't be read.
func (h *HostCheck) ComputerNames() (names []string, unread bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	names = slices.Clone(h.computer)
	if h.helpers != "" && !slices.Contains(names, h.helpers) {
		if _, err := netip.ParseAddr(h.helpers); err != nil {
			names = append(names, h.helpers)
		}
	}
	return names, h.computerUnread
}

// requestName is a request's Host as HOPS checks it: without the port, lower-cased, without a final dot; ip is
// true for an address (IPv4, or IPv6 with or without brackets). ok is false for a Host that isn't a name and
// port at all.
func requestName(host string) (name string, ip bool, ok bool) {
	h := strings.ToLower(strings.TrimSpace(host))
	if strings.HasPrefix(h, "[") {
		inside, rest, closed := strings.Cut(h[1:], "]")
		if !closed {
			return "", false, false
		}
		if rest != "" && (!strings.HasPrefix(rest, ":") || !validPort(rest[1:])) {
			return "", false, false
		}
		if _, err := netip.ParseAddr(inside); err != nil {
			return "", false, false
		}
		return inside, true, true
	}
	if strings.Count(h, ":") > 1 { // an IPv6 address without brackets (HTTP/1.0 tools)
		_, err := netip.ParseAddr(h)
		return h, err == nil, err == nil
	}
	if name, port, found := strings.Cut(h, ":"); found {
		if !validPort(port) {
			return "", false, false
		}
		h = name
	}
	h = strings.TrimSuffix(h, ".")
	if _, err := netip.ParseAddr(h); err == nil {
		return h, true, true
	}
	return h, false, true
}

func validPort(p string) bool {
	if p == "" {
		return true // "name:" is a name with an empty port, which a URL allows
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 0 && n <= 65535 && !strings.HasPrefix(p, "+")
}

// Known is whether HOPS answers a request with this Host from remoteAddr. Always known: any address, localhost
// and names ending in .localhost, this computer's own names, the host of the HOPS address for helpers; then the
// names in Other names for HOPS (a *. entry: every name ending in that domain). An empty Host (HTTP/1.0) is known
// only from this computer: every browser sends one.
func (h *HostCheck) Known(host, remoteAddr string) bool {
	if h.names == nil {
		return true
	}
	name, ip, ok := requestName(host)
	switch {
	case !ok:
		return false
	case ip:
		return true
	case name == "":
		a, err := netip.ParseAddr(remoteAddrIP(remoteAddr))
		return err == nil && a.Unmap().IsLoopback()
	case name == "localhost" || strings.HasSuffix(name, ".localhost"):
		return true
	}
	h.mu.Lock()
	own := slices.Contains(h.computer, name) || name == h.helpers
	h.mu.Unlock()
	return own || nameInList(name, h.names())
}

// nameInList: name is one of the names, or ends in the domain of a *. entry (not the domain itself).
func nameInList(name string, names []string) bool {
	for _, n := range names {
		if n == name || strings.HasPrefix(n, "*.") && strings.HasSuffix(name, n[1:]) {
			return true
		}
	}
	return false
}

// Front is the check in front of next: a request by a name HOPS doesn't know gets the refusal page (or, for
// /api/, its words as JSON), 421, and nothing else runs.
func (h *HostCheck) Front(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.Known(r.Host, r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		name, _, _ := requestName(r.Host)
		if r.URL.Path == addNamePath && r.Method == http.MethodPost && h.adder != nil {
			h.adder.add(w, r, name) // the page's form: sign in, and add this request's own name
			return
		}
		h.turnedAway(name)
		writeUnknownName(w, r, name, h.links(r), func() addOffer { return withProblem(w, r, h.offer(r, name)) })
	})
}

// offer is what the refusal page offers for adding name there: the form, when this server can add it.
func (h *HostCheck) offer(r *http.Request, name string) addOffer {
	if h.adder == nil {
		return addOffer{Note: addNameSafeModeNote}
	}
	return h.adder.offer(r, name)
}

// forget takes name off the names HOPS turned away (it was just added).
func (h *HostCheck) forget(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.away = slices.DeleteFunc(h.away, func(t store.TurnedAwayName) bool { return t.Name == name })
}

// turnedAway counts a name turned away: the newest turnedAwayKept names are kept, each with its last time, and
// each is written to HOPS's log once an hour at most.
func (h *HostCheck) turnedAway(name string) {
	if len(name) > turnedAwayNameMax {
		name = name[:turnedAwayNameMax]
	}
	now := h.now()
	_, notAName := settings.HostNameEntry(name)
	h.mu.Lock()
	defer h.mu.Unlock()
	if notAName == nil {
		// Only a name the list can take is offered with Add; the others are only logged.
		h.away = slices.DeleteFunc(h.away, func(t store.TurnedAwayName) bool { return t.Name == name })
		h.away = append([]store.TurnedAwayName{{Name: name, LastAt: hopstime.Stamp(now)}}, h.away...)
		if len(h.away) > turnedAwayKept {
			h.away = h.away[:turnedAwayKept]
		}
	}
	if last, ok := h.logged[name]; ok && now.Sub(last) < turnedAwayLogEvery {
		return
	}
	if len(h.logged) >= turnedAwayLogNames {
		for n, at := range h.logged {
			if now.Sub(at) >= turnedAwayLogEvery {
				delete(h.logged, n)
			}
		}
	}
	if len(h.logged) >= turnedAwayLogNames {
		if now.Sub(h.flooded) >= turnedAwayLogEvery {
			h.flooded = now
			slog.Warn("HOPS is turning away visits by many names it doesn't know; it logs no more of them this hour",
				"component", "api", "where", otherNamesPlace)
		}
		return
	}
	h.logged[name] = now
	slog.Info("HOPS turned away a visit by a name it doesn't know (logged once an hour for each name)",
		"component", "api", "name", name, "to_open_hops_by_it", "add it in "+otherNamesPlace)
}

// TurnedAway is the names HOPS turned away lately and doesn't know yet, newest first.
func (h *HostCheck) TurnedAway() []store.TurnedAwayName {
	h.mu.Lock()
	list := slices.Clone(h.away)
	h.mu.Unlock()
	return slices.DeleteFunc(list, func(t store.TurnedAwayName) bool { return h.Known(t.Name, "") })
}

// --- the refusal page ---

// pageLinks is how the refusal page offers HOPS by its address.
type pageLinks struct {
	Addresses []string // http://192.168.1.10:8080/, the same tab
	LocalOnly string   // HOPS listens only on this computer: its address there
	Container bool     // HOPS runs in a container on its own network: the computer's own address is the way in
}

// linksFor offers HOPS's own addresses for this request: the address it came in on (unless that is this
// computer's own loopback), then this computer's other home-network IPv4 addresses, at most 4, with the port
// HOPS answers on; never an address on Docker's own networks, which only this computer reaches. on: the one address
// HOPS listens on, then the only one offered ("" or 0.0.0.0: every address). container: HOPS runs in Docker or
// Podman, on the container's own network.
func linksFor(r *http.Request, on string, container bool) pageLinks {
	if container {
		return pageLinks{Container: true}
	}
	port := ""
	var ips []netip.Addr
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if ap, err := netip.ParseAddrPort(a.String()); err == nil {
			port = strconv.Itoa(int(ap.Port()))
			if ip := ap.Addr().Unmap(); !ip.IsLoopback() && !ip.IsUnspecified() {
				ips = append(ips, ip)
			}
		}
	}
	if port == "" {
		return pageLinks{}
	}
	addr, err := netip.ParseAddr(on)
	if on == "localhost" || err == nil && addr.IsLoopback() {
		return pageLinks{LocalOnly: "http://127.0.0.1:" + port + "/"}
	}
	if everyAddress := on == "" || err == nil && addr.IsUnspecified(); everyAddress {
		docker := dockerAddrs()
		ips = slices.DeleteFunc(ips, func(ip netip.Addr) bool { return slices.Contains(docker, ip) })
		addrs, _ := interfaceAddrs() // none read: the page says how to find the address
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := n.IP.To4()
			if ip4 == nil || !isPrivateIPv4(ip4) {
				continue
			}
			if ip, ok := netip.AddrFromSlice(ip4); ok && !slices.Contains(ips, ip) && !slices.Contains(docker, ip) {
				ips = append(ips, ip)
			}
		}
	}
	var out pageLinks
	for _, ip := range ips {
		if len(out.Addresses) == 4 {
			break
		}
		host := ip.String()
		if ip.Is6() {
			host = "[" + host + "]"
		}
		out.Addresses = append(out.Addresses, "http://"+host+":"+port+"/")
	}
	return out
}

// dockerNetworkRe: the names Docker and Podman give their own networks on the computer they run on (docker0, a compose
// file's br-1a2b3c4d5e6f). Never a bridge you named yourself (br-lan), which may hold the home address.
var dockerNetworkRe = regexp.MustCompile(`^(?:docker0|docker_gwbridge|br-[0-9a-f]{12}|podman\d+)$`)

// dockerAddrs is this computer's addresses on those networks; a variable for tests.
var dockerAddrs = func() []netip.Addr {
	ifs, err := net.Interfaces()
	if err != nil {
		slog.Warn("couldn't tell which of this computer's addresses are Docker's", "component", "api", "error", err)
		return nil
	}
	var out []netip.Addr
	for _, i := range ifs {
		if !dockerNetworkRe.MatchString(i.Name) {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			slog.Warn("couldn't read the addresses of a Docker network", "component", "api", "network", i.Name, "error", err)
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok {
					out = append(out, ip.Unmap())
				}
			}
		}
	}
	return out
}

// The refusal page's words (plain words, R4; R29: what happened, that nothing changed, what to do and where).
const (
	unknownNameTitle = "HOPS didn't open"
	// unknownNameJSON: the same, for a page or tool asking HOPS's /api/.
	unknownNameJSON = "HOPS didn't answer, because it doesn't know the name %s. It opens only by names it knows, so " +
		"other websites can't reach it through your browser. To use this name, open HOPS by its address, sign in, " +
		"and add the name in %s."
)

// pageStyleForNames is the look of the refusal page and the page after its name was added: the safe-mode page's
// own, with its links and the name shown large.
const pageStyleForNames = safemode.PageStyle + `
a{color:#93c5fd}
.name{font-size:1.75rem;font-weight:600;word-break:break-all;margin:.5rem 0}`

var unknownNamePage = template.Must(template.New("unknown-name").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + unknownNameTitle + `</title>
<style>
` + pageStyleForNames + `
</style></head>
<body><main>
<h1>` + unknownNameTitle + `</h1>
{{if .Name}}<p>HOPS doesn't know the name <code>{{.Name}}</code>, so it didn't open. HOPS opens only by names it knows, so that other websites can't reach it through your browser. Nothing has changed.</p>
{{else}}<p>The request didn't say which name it was for, so HOPS didn't open. HOPS opens only by names it knows, so that other websites can't reach it through your browser. Nothing has changed.</p>
{{end}}<h2>{{if .Name}}To open HOPS by this name{{else}}To open HOPS{{end}}</h2>
<ol>
<li>{{if .Links.Container}}Open HOPS by the address of the computer Docker runs on, with the port you gave HOPS there, for example http://192.168.1.10:8080.
{{else if .Links.LocalOnly}}HOPS listens only on the computer it runs on. On that computer, open <a href="{{.Links.LocalOnly}}">{{.Links.LocalOnly}}</a>.
{{else if .Links.Addresses}}Open HOPS by its address: {{range $i, $a := .Links.Addresses}}{{if $i}} or {{end}}<a href="{{$a}}">{{$a}}</a>{{end}}.
{{else}}Open HOPS by the address of the computer it runs on, with its port, for example http://192.168.1.10:8080.
{{end}}</li>
{{if .Name}}<li>Sign in.</li>
<li>Go to {{.Place}}.</li>
<li>Under "Names HOPS turned away", click Add beside <code>{{.Name}}</code> (or type <code>{{.Name}}</code> yourself and click Add), then click Save.</li>
<li>Open <code>{{.Name}}</code> again.</li>
{{end}}</ol>
{{with .Add}}{{if .Form}}<h2>Or sign in here to add it</h2>
<p class="name">{{.Name}}</p>
<p>Only add this if it's your own name for HOPS, for example your reverse proxy's. If you didn't type this name, or don't know it, close this page.</p>
{{if .Problem}}<p class="bad" role="alert">{{.Problem}}</p>{{end}}
<form method="post" action="{{$.Action}}">
<input type="text" name="username" value="` + auth.FreshAdminName + `" autocomplete="username" hidden>
<label for="p">Password</label><input id="p" name="password" type="password" autocomplete="current-password" required>
<div><button type="submit">Add {{.Name}} and open HOPS</button></div>
</form>
{{else if .Problem}}<p class="bad" role="alert">{{.Problem}}</p>
{{else if .Note}}<p>{{.Note}}</p>
{{end}}{{end}}<p>If you don't run this HOPS, tell whoever does. If you didn't mean to open HOPS, close this page.</p>
<details><summary>Details</summary><p>{{if .Name}}The browser asked for the name {{.Name}} (its Host header), which isn't one of the names HOPS answers to{{else}}The request had no Host header, which HOPS takes only from the computer it runs on{{end}}, so HOPS answered 421 Misdirected Request.</p></details>
</main></body></html>
`))

// unknownNameCSP is the refusal page's own policy: its inline style, nothing else at all.
// Its one form (signing in to add the name, host_add_name.go) posts to the page's own name: form-action 'self'.
// No page may frame it, not even its own name's (frame-ancestors 'none', with X-Frame-Options DENY): on a name a
// website points at HOPS, 'self' is that website, which could frame the page and overlay its sign-in.
const unknownNameCSP = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// writeUnknownName answers a request by a name HOPS doesn't know: 421 with the refusal page, or its words as
// JSON for /api/. The name is escaped by the page's template (and by JSON). offer is what the page offers for
// adding the name, asked only when the page itself is written.
func writeUnknownName(w http.ResponseWriter, r *http.Request, name string, links pageLinks, offer func() addOffer) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		unknownNameHeaders(w)
		shown := name
		if shown == "" {
			shown = "(none)"
		}
		writeJSONError(w, fmt.Sprintf(unknownNameJSON, shown, otherNamesPlace), http.StatusMisdirectedRequest)
		return
	}
	if r.Method == http.MethodHead {
		writeUnknownNamePage(w, r, http.StatusMisdirectedRequest, name, links, addOffer{})
		return
	}
	writeUnknownNamePage(w, r, http.StatusMisdirectedRequest, name, links, offer())
}

// unknownNameHeaders are the headers of every answer to a name HOPS doesn't know.
func unknownNameHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	safemode.SetSharedHeaders(w.Header())
	w.Header().Set("X-Frame-Options", "DENY") // framed by no one (unknownNameCSP)
	w.Header().Set(safemode.AnswerHeader, "1")
	w.Header().Set("Content-Security-Policy", unknownNameCSP)
}

// writeUnknownNamePage writes the refusal page with status, offering add.
func writeUnknownNamePage(w http.ResponseWriter, r *http.Request, status int, name string, links pageLinks, add addOffer) {
	unknownNameHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	if err := unknownNamePage.Execute(w, map[string]any{"Name": name, "Links": links, "Place": otherNamesPlace, "Add": add, "Action": addNameAction(r)}); err != nil {
		slog.Warn("couldn't write the page for a name HOPS doesn't know", "component", "api", "error", err)
	}
}

// newRouterHostCheck is the check of HOPS's own server: Other names for HOPS from the settings in memory, the
// address for helpers as saved (read once here; Settings › HOPS helpers keeps it up to date), and the address
// links of how HOPS listens now.
func newRouterHostCheck(r *Router, db *sql.DB) *HostCheck {
	helpers, err := store.HelpersAddress(context.Background(), db)
	if err != nil {
		// Settings › HOPS helpers says it can't read the address too; until then its name isn't known.
		slog.Error("HOPS couldn't read the HOPS address for helpers, so it doesn't answer to that name until it is saved again",
			"component", "api", "error", err)
	}
	h := NewHostCheck(r.settings.HostNames, helpers)
	h.adder = routerNameAdder{r}
	h.SetListening(func() string {
		s := r.servingNow()
		if s.HostOverride == "" && s.Listen == settings.ListenLocal {
			return "127.0.0.1"
		}
		return s.HostOverride
	}, portMapped)
	return h
}

// namesLeaveThisPageWords: the name the admin opened HOPS by, which the save would take away.
const namesLeaveThisPageWords = "You opened HOPS by the name %s, so HOPS would turn this page away as soon as it was " +
	"saved without it. Nothing was saved. To remove it, first open HOPS by its address or by another name it knows, " +
	"then remove it there."

// namesLeaveThisPage says why saving names (nil: none, the Reset) would turn away the very page saving it, or
// "" when it wouldn't: the page's own name is known without the list, or is still in it.
func (r *Router) namesLeaveThisPage(req *http.Request, names []string) string {
	kept := make([]string, 0, len(names))
	for _, n := range names {
		k, err := settings.HostNameEntry(n)
		if err != nil {
			return "" // refused by the save itself, in its own words
		}
		kept = append(kept, k)
	}
	after := &HostCheck{names: func() []string { return kept }}
	r.hosts.mu.Lock()
	after.computer, after.helpers = r.hosts.computer, r.hosts.helpers
	r.hosts.mu.Unlock()
	if after.Known(req.Host, req.RemoteAddr) {
		return ""
	}
	name, _, _ := requestName(req.Host)
	return fmt.Sprintf(namesLeaveThisPageWords, name)
}
