package discovery

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 116: a Light or Thorough scan also checks this computer's default
// gateway (usually the home router) for its web page, on the ports routers
// use, even when the gateway is outside the scanned range. A Listen only scan
// (which sends nothing) and a scan of this computer only (loopback) don't. Finding it never fails a scan: what
// happened is recorded per scan (scan_gateway) and Settings › Discovery ›
// Diagnostics says it, with the ports that answered or why none did.

// gatewayPorts are the ports a router's own web page usually uses, in the
// order they are tried: 80 and 443 first.
var gatewayPorts = []int{80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000, 8888}

// What the gateway is, which sets the note on its rows.
const (
	GatewayRouter     = "router"      // this computer's gateway: the home router
	GatewayDockerHost = "docker-host" // HOPS runs in Docker: the gateway is the computer Docker runs on
)

// The notes on a gateway's rows, in the results and in Not listed.
const (
	gatewayNoteRouter     = "Your router (this computer's gateway)"
	gatewayNoteDockerHost = "This computer (Docker host)"
)

// What happened to the gateway in a scan.
const (
	GatewayChecked    = "checked"     // its ports were tried
	GatewayNotFound   = "not-found"   // HOPS couldn't find it (Problem says why)
	GatewayExcluded   = "excluded"    // the scan range leaves it out with "!"
	GatewayNotChecked = "not-checked" // the scan stopped before it was reached
	GatewaySkipped    = "skipped"     // the scan doesn't check it (Problem says why)
	GatewayStopped    = "stopped"     // the scan stopped while its ports were being tried
	GatewayOutOfTime  = "out-of-time" // HOPS ran out of time while checking it (Task 118)
)

// The lines Diagnostics shows.
const (
	gatewayLineNotFound     = "HOPS couldn't find this computer's gateway."
	gatewayLineAddRouter    = "To include your router, add its address (for example 192.168.1.1) to the scan range."
	gatewayLineDocker       = "HOPS runs in Docker, so it can't see your router as its gateway. Add your router's address to the scan range to include it."
	gatewayLineExcluded     = "The scan range leaves it out (with !), so HOPS didn't check it."
	gatewayLineNotChecked   = "The scan stopped before HOPS checked it."
	gatewayLineStopped      = "The scan stopped while HOPS was checking it, so not every port was tried."
	gatewayLineOutOfTime    = "HOPS ran out of time checking it, so some ports may not have been tried. What it couldn't finish is under Not listed, with why."
	gatewayLineLoopback     = "This scan only covers this computer, so the router wasn't checked."
	gatewayLineListenOnly   = "A Listen only scan sends nothing to any address, so the router wasn't checked."
	gatewayLineNoneAnswered = "None of these ports answered, so HOPS found no web page on it. Its page may be on another port, or it may not accept connections from this computer."
)

// Why the gateway wasn't found, in plain words (Problem).
const (
	gatewayNoRoute     = "This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway)."
	gatewayUnreadable  = "HOPS couldn't read this computer's network routes. " + plainerr.LogsHaveReason + "."
	gatewayUnsupported = "HOPS can't look up the gateway on this kind of computer."
	gatewayNeverScans  = "Its address, %s, is one HOPS never scans (link-local, multicast, reserved or unspecified)."
	// gatewayNotHome: the gateway is a public address (a hosted server, a
	// modem in bridge mode): Discovery never contacts a public address it
	// found by itself (the file check's homeAddrIP rule).
	gatewayNotHome = "This computer's gateway (%s) isn't on your home network, so HOPS didn't check it."
)

var (
	errNoDefaultRoute     = errors.New("discovery: this computer has no default route")
	errGatewayUnsupported = errors.New("discovery: no gateway lookup on this platform")
)

// findGateway is this computer's default IPv4 gateway (gateway_<os>.go). A
// variable so tests (and a dev build's --no-lan-multicast) never reach the
// real network's router.
var findGateway = systemGateway

// LookUpGatewayWith makes this orchestrator's scans find the gateway with
// lookup instead of this computer's routes: another package's tests use it so
// a scan never contacts the real router.
func (o *Orchestrator) LookUpGatewayWith(lookup func() (string, error)) { o.gatewayLookup = lookup }

// GatewayToCheck is the gateway a scan adds to its addresses (for the New
// scan page's count), or "" when none is found or it is one HOPS never scans.
//
// kind is GatewayRouter or GatewayDockerHost; unknown is true when this
// computer's routes couldn't be read (the page then says its count may be one
// short, never quietly).
func (o *Orchestrator) GatewayToCheck() (ip, kind string, unknown bool) {
	ip, problem, err := o.resolveGateway()
	if err != nil {
		logGatewayError("", err)
		return "", "", gatewayProblem(err) == gatewayUnreadable
	}
	if problem != "" {
		return "", "", false
	}
	kind = GatewayRouter
	if dockerBridged() {
		kind = GatewayDockerHost
	}
	return ip, kind, false
}

// resolveGateway is this computer's gateway when HOPS may check it. problem
// is why it may not (an address HOPS never scans, or one that isn't on the
// home network); err is why it couldn't be found.
func (o *Orchestrator) resolveGateway() (ip, problem string, err error) {
	lookup := findGateway
	if o.gatewayLookup != nil {
		lookup = o.gatewayLookup
	}
	ip, err = lookup()
	if err != nil {
		return "", "", err
	}
	a, ok := netguard.ParseIP(ip)
	switch {
	case !ok || netguard.Blocked(a):
		return ip, fmt.Sprintf(gatewayNeverScans, ip), nil
	case !homeAddrIP(a):
		return ip, fmt.Sprintf(gatewayNotHome, ip), nil
	}
	return ip, "", nil
}

// logGatewayError logs a lookup failure that isn't a plain "none here".
func logGatewayError(scanID string, err error) {
	if errors.Is(err, errNoDefaultRoute) || errors.Is(err, errGatewayUnsupported) || errors.Is(err, errGatewayOff) {
		return
	}
	slog.Error("discovery: couldn't read this computer's gateway", "component", "discovery", "scan_id", scanID, "error", err)
}

// NoGateway is a gateway lookup that finds none (LookUpGatewayWith).
func NoGateway() (string, error) { return "", errNoDefaultRoute }

// dockerBridged reports whether HOPS runs in a Docker or Podman container on
// the container's own network, where the default gateway is the Docker host,
// not the router.
//
// It is a heuristic in two steps:
//  1. a container at all: Docker's /.dockerenv or Podman's /run/.containerenv
//     exists (DetectContainerIn);
//  2. on its own network: none of the Docker host's own interfaces can be
//     seen. A container on the host's network (network_mode: host, which the
//     guide suggests for Discovery) sees them all, docker0 among them, and its
//     gateway is the real router, so it is labelled the router as on any
//     computer. On a bridge network a container sees only lo and its eth0.
//
// It can be wrong in one case: a host-network container on a machine that
// has none of docker0, br-… or veth… is taken for a bridged one, so its
// router is labelled "This computer (Docker host)". Diagnostics still names
// the address, so the label can be checked.
var dockerBridged = func() bool { return DetectContainerIn("/") && !hostNetworkSeen() }

// hostNetworkSeen: this computer's interfaces include the Docker host's own
// (docker0, a compose network's br-…, or a container's veth…), so a
// container shares the host's network.
func hostNetworkSeen() bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return false
	}
	names := make([]string, len(ifs))
	for i, f := range ifs {
		names[i] = f.Name
	}
	return hostNetworkIn(names)
}

func hostNetworkIn(names []string) bool {
	for _, n := range names {
		if n == "docker0" || strings.HasPrefix(n, "br-") || strings.HasPrefix(n, "veth") {
			return true
		}
	}
	return false
}

// DetectContainerIn looks for the marker file Docker (/.dockerenv) or Podman
// (/run/.containerenv) puts in a container's root. A Proxmox LXC container
// has neither, and there the gateway is the router as on any host.
func DetectContainerIn(root string) bool {
	for _, marker := range []string{".dockerenv", "run/.containerenv"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			return true
		}
	}
	return false
}

// parseProcNetRoute finds the default IPv4 gateway in Linux's
// /proc/net/route: a route that is up, goes through a gateway, and has
// destination and mask 0.0.0.0. With several, the lowest metric wins (the
// one the kernel uses). Addresses are little-endian hex.
//
// IPv6 (/proc/net/ipv6_route) isn't read: its default route's next hop is
// almost always a link-local fe80:: address, which a scan never contacts.
func parseProcNetRoute(r io.Reader) (string, error) {
	const (
		rtfUp      = 0x1
		rtfGateway = 0x2
	)
	sc := bufio.NewScanner(r)
	best, bestMetric := "", int64(-1)
	header, bad := true, 0
	for sc.Scan() {
		line := sc.Text()
		if header {
			header = false
			if !strings.HasPrefix(strings.TrimSpace(line), "Iface") {
				return "", fmt.Errorf("discovery: /proc/net/route has no header line: %q", capText(line, 80))
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		// A line that can't be read is counted: if none gives a gateway, the
		// table is said as unreadable, never as "no default route".
		f := strings.Fields(line)
		if len(f) < 8 {
			bad++
			continue
		}
		dest, gw, flags, metric, mask := f[1], f[2], f[3], f[6], f[7]
		fl, err := strconv.ParseUint(flags, 16, 32)
		if err != nil {
			bad++
			continue
		}
		if fl&rtfUp == 0 || fl&rtfGateway == 0 || dest != "00000000" || mask != "00000000" {
			continue
		}
		ip, ok := hexLEIPv4(gw)
		m, merr := strconv.ParseInt(metric, 10, 64)
		if !ok || merr != nil {
			bad++
			continue
		}
		if ip == "0.0.0.0" {
			continue
		}
		if bestMetric < 0 || m < bestMetric {
			best, bestMetric = ip, m
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if best == "" {
		if bad > 0 {
			return "", fmt.Errorf("discovery: %s of /proc/net/route couldn't be read and none gave a default route", counted.Words(bad, "line", "lines"))
		}
		if header {
			return "", errors.New("discovery: /proc/net/route is empty")
		}
		return "", errNoDefaultRoute
	}
	return best, nil
}

// hexLEIPv4 reads an IPv4 address written as 8 little-endian hex digits
// ("0100000A" is 10.0.0.1).
func hexLEIPv4(s string) (string, bool) {
	if len(s) != 8 {
		return "", false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return "", false
	}
	return net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24)).String(), true
}

// ScanGateway is what a scan did with this computer's gateway, kept per scan
// for Diagnostics.
type ScanGateway struct {
	ScanID   string `json:"-"`
	Address  string `json:"address,omitempty"`
	Name     string `json:"name,omitempty"` // its reverse-DNS name, asked for first over https
	Kind     string `json:"kind,omitempty"` // GatewayRouter or GatewayDockerHost
	State    string `json:"state"`
	Problem  string `json:"problem,omitempty"` // GatewayNotFound: why, in plain words
	InRange  bool   `json:"inRange"`
	Answered []int  `json:"answered"` // ports that answered (open), in the order tried
	// Lines and Note are filled in when read (GatewayLines, Note); never stored.
	Lines []string `json:"lines"`
	Note  string   `json:"note,omitempty"`
}

// RowNote is the note on this gateway's rows in the results and in Not
// listed, or "".
func (g *ScanGateway) RowNote() string {
	if g == nil || g.Address == "" {
		return ""
	}
	switch g.Kind {
	case GatewayDockerHost:
		return gatewayNoteDockerHost
	case GatewayRouter:
		return gatewayNoteRouter
	}
	return ""
}

// GatewayLines is what Diagnostics says about a scan's gateway, in plain
// words: the gateway found and which ports answered, or why none did, or
// why it wasn't found.
func GatewayLines(g *ScanGateway) []string {
	if g == nil {
		return nil
	}
	if g.State == GatewaySkipped {
		return []string{g.Problem}
	}
	if g.State == GatewayNotFound {
		lines := []string{gatewayLineNotFound}
		if g.Problem != "" {
			lines = append(lines, g.Problem)
		}
		if g.Kind == GatewayDockerHost {
			return append(lines, gatewayLineDocker)
		}
		return append(lines, gatewayLineAddRouter)
	}
	var lines []string
	who := g.Address
	if g.Name != "" {
		who += " (" + g.Name + ")"
	}
	if g.Kind == GatewayDockerHost {
		lines = append(lines, gatewayLineDocker,
			fmt.Sprintf("This computer's gateway is %s: the computer Docker runs on, not your router.", who))
	} else {
		lines = append(lines, fmt.Sprintf("This computer's gateway is %s, which is usually your router.", who))
	}
	switch g.State {
	case GatewayExcluded:
		return append(lines, gatewayLineExcluded)
	case GatewayNotChecked:
		return append(lines, gatewayLineNotChecked)
	}
	tried := "HOPS tried the ports routers use for their pages: " + portList(gatewayPorts) + "."
	if g.InRange {
		// Inside the range: the router ports and the scan's own (gatewayPortsFor).
		tried = "It is in the scan range. HOPS tried the ports routers use for their pages (" + portList(gatewayPorts) + ") as well as the scan's own."
	} else {
		tried = "It isn't in the scan range, but HOPS checked it anyway. " + tried
	}
	lines = append(lines, tried)
	if g.Name != "" {
		lines = append(lines, fmt.Sprintf("For https, HOPS asked for %s by name first, then by its address.", g.Name))
	}
	switch g.State {
	case GatewayStopped:
		lines = append(lines, gatewayLineStopped)
	case GatewayOutOfTime:
		lines = append(lines, gatewayLineOutOfTime)
	}
	if len(g.Answered) == 0 {
		if g.State == GatewayStopped || g.State == GatewayOutOfTime {
			return lines
		}
		return append(lines, gatewayLineNoneAnswered)
	}
	word := "Ports that answered: "
	if len(g.Answered) == 1 {
		word = "The port that answered: "
	}
	return append(lines, word+portList(g.Answered)+". Each web page is in the results; anything else is under Not listed, with why.")
}

// portList is "80, 443 and 8080".
func portList(ports []int) string {
	s := make([]string, len(ports))
	for i, p := range ports {
		s[i] = strconv.Itoa(p)
	}
	if len(s) <= 1 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// gatewayProblem is why the gateway couldn't be found, in plain words.
func gatewayProblem(err error) string {
	switch {
	case errors.Is(err, errNoDefaultRoute):
		return gatewayNoRoute
	case errors.Is(err, errGatewayUnsupported):
		return gatewayUnsupported
	case errors.Is(err, errGatewayOff):
		return gatewayOffWords
	}
	return gatewayUnreadable
}

// errGatewayOff: a dev test build (--no-lan-multicast) never contacts the
// real network's router.
var errGatewayOff = errors.New("discovery: the gateway check is off in this dev test build")

const gatewayOffWords = "The gateway check is switched off in this test build of HOPS."

// targetsExclude reports whether the scan's targets leave ip out with "!" or
// "NOT " (expandTargets' exclusions).
func targetsExclude(input, ip string) bool {
	for _, raw := range strings.Split(input, ",") {
		exclude, rest := stripExcludePrefix(strings.TrimSpace(raw))
		if !exclude || rest == "" {
			continue
		}
		hosts, err := expandOneTarget(rest)
		if err != nil {
			continue // nsf: allow expandTargets has already refused this input, with a message, if an exclusion is malformed.
		}
		for _, h := range hosts {
			if h == ip {
				return true
			}
		}
	}
	return false
}

// planGateway finds this computer's gateway for a scan of targets (hosts,
// already expanded) and records it. It returns the record, and hosts with the
// gateway first when it is to be checked: added when outside the range, moved
// to the front (never twice) when inside, so it is checked early.
func (o *Orchestrator) planGateway(scanID, targets, intensity string, hosts []string) (*ScanGateway, []string) {
	g := &ScanGateway{ScanID: scanID, State: GatewayNotChecked, Kind: GatewayRouter}
	// Not checked at all (no lookup, no connection) when the scan covers
	// only this computer, or is Listen only, which sends nothing. A test
	// suite scanning loopback therefore never contacts the real router.
	switch {
	case coversOnlyThisComputer(hosts):
		g.State, g.Problem = GatewaySkipped, gatewayLineLoopback
		o.saveGateway(g)
		return g, hosts
	case intensity == IntensityPassive:
		g.State, g.Problem = GatewaySkipped, gatewayLineListenOnly
		o.saveGateway(g)
		return g, hosts
	}
	if dockerBridged() {
		g.Kind = GatewayDockerHost
	}
	ip, problem, err := o.resolveGateway()
	switch {
	case err != nil:
		logGatewayError(scanID, err)
		g.State, g.Problem = GatewayNotFound, gatewayProblem(err)
		o.saveGateway(g)
		return g, hosts
	case problem == fmt.Sprintf(gatewayNotHome, ip):
		// Not checked, not labelled: its address is only named in the line.
		g.State, g.Problem = GatewaySkipped, problem
		o.saveGateway(g)
		return g, hosts
	case problem != "":
		g.State, g.Problem = GatewayNotFound, problem
		o.saveGateway(g)
		return g, hosts
	}
	g.Address = ip
	if targetsExclude(targets, ip) {
		g.State = GatewayExcluded
		o.saveGateway(g)
		return g, hosts
	}
	out := make([]string, 0, len(hosts)+1)
	out = append(out, ip)
	for _, h := range hosts {
		if h == ip {
			g.InRange = true
			continue
		}
		out = append(out, h)
	}
	o.saveGateway(g)
	return g, out
}

// passiveHosts is the scan's addresses for the passive prelude: hosts
// without the gateway when planGateway added it from outside the range.
func passiveHosts(g *ScanGateway, hosts []string) []string {
	if g == nil || g.InRange || g.State != GatewayNotChecked || g.Address == "" || len(hosts) == 0 || hosts[0] != g.Address {
		return hosts
	}
	return hosts[1:]
}

// coversOnlyThisComputer is onlyLoopback; a variable so a test can run a
// whole scan over loopback addresses with a stand-in gateway.
var coversOnlyThisComputer = onlyLoopback

// onlyLoopback: every address is this computer's own (127.0.0.0/8 or ::1).
func onlyLoopback(hosts []string) bool {
	if len(hosts) == 0 {
		return false
	}
	for _, h := range hosts {
		ip := net.ParseIP(h)
		if ip == nil || !ip.IsLoopback() {
			return false
		}
	}
	return true
}

// gatewayPortsFor is the ports the gateway is tried on inside the scan range:
// the router ports first, then the scan's own, each once. Outside the range
// it is tried on the router ports only.
func gatewayPortsFor(inRange bool, scanPorts []int) []int {
	if !inRange {
		return append([]int(nil), gatewayPorts...)
	}
	seen := make(map[int]bool, len(gatewayPorts)+len(scanPorts))
	out := make([]int, 0, len(gatewayPorts)+len(scanPorts))
	for _, list := range [][]int{gatewayPorts, scanPorts} {
		for _, p := range list {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// saveGateway stores the scan's gateway record. If it can't, the scan says so.
func (o *Orchestrator) saveGateway(g *ScanGateway) {
	if err := o.store.SetScanGateway(g); err != nil {
		slog.Error("discovery: failed to save the gateway check", "component", "discovery", "scan_id", g.ScanID, "error", err)
		o.addWarning(g.ScanID, "HOPS couldn't save what it found on this computer's gateway, so Settings › Discovery › Diagnostics may not say it. "+plainerr.LogsHaveReason+".")
	}
}

// reverseLookup is the address's reverse-DNS names; a variable for tests.
var reverseLookup = func(ctx context.Context, host string) ([]string, error) {
	return (&net.Resolver{}).LookupAddr(ctx, host)
}

// gatewayName is the gateway's reverse-DNS (PTR) name, used as the name asked
// for over https (a reverse proxy on the router may answer only by name) and
// shown with its address, or "". Only a real name made of hostname labels is
// used (gatewayNameUsable); with none, HOPS asks by address only.
func gatewayName(ctx context.Context, host string) string {
	rctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	names, err := reverseLookup(rctx, host)
	if err != nil {
		return ""
	}
	for _, n := range names {
		if name := strings.TrimRight(strings.TrimSpace(n), "."); gatewayNameUsable(name) {
			return name
		}
	}
	return ""
}

// madeUpNames are names systemd-resolved answers for itself, not the
// router's: "_gateway" is what it calls the default gateway.
var madeUpNames = map[string]bool{"_gateway": true, "_outbound": true, "_localdnsstub": true, "_localdnsproxy": true}

// gatewayNameUsable: a real host name to send over https (SNI) and to show:
// not an address, not one of systemd-resolved's made-up names, and only
// hostname labels (letters, digits and "-", not starting or ending with "-",
// 1–63 characters each, 253 in all). A label with "_" (such as "_gateway")
// is never one.
func gatewayNameUsable(name string) bool {
	if name == "" || len(name) > 253 || net.ParseIP(name) != nil || madeUpNames[strings.ToLower(name)] {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// SetScanGateway stores (or replaces) a scan's gateway record.
func (s *Store) SetScanGateway(g *ScanGateway) error {
	answered, err := json.Marshal(nonNilInts(g.Answered))
	if err != nil {
		return err
	}
	inRange := 0
	if g.InRange {
		inRange = 1
	}
	_, err = s.db.Exec(`INSERT INTO scan_gateway (scan_id, address, name, kind, state, problem, in_range, answered)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scan_id) DO UPDATE SET address = excluded.address, name = excluded.name, kind = excluded.kind,
			state = excluded.state, problem = excluded.problem, in_range = excluded.in_range, answered = excluded.answered`,
		g.ScanID, g.Address, g.Name, g.Kind, g.State, g.Problem, inRange, string(answered))
	return err
}

// GetScanGateway is a scan's gateway record, with its Diagnostics lines and
// row note; sql.ErrNoRows when the scan has none (a file check, or a scan
// from before 3.2).
func (s *Store) GetScanGateway(scanID string) (*ScanGateway, error) {
	g := &ScanGateway{ScanID: scanID}
	var inRange int
	var answered string
	err := s.db.QueryRow(`SELECT address, name, kind, state, problem, in_range, answered FROM scan_gateway WHERE scan_id = ?`, scanID).
		Scan(&g.Address, &g.Name, &g.Kind, &g.State, &g.Problem, &inRange, &answered)
	if err != nil {
		return nil, err
	}
	g.InRange = inRange != 0
	if err := json.Unmarshal([]byte(answered), &g.Answered); err != nil {
		return nil, fmt.Errorf("discovery: gateway ports of scan %s: %w", scanID, err)
	}
	g.Answered = nonNilInts(g.Answered)
	g.Lines = GatewayLines(g)
	g.Note = g.RowNote()
	return g, nil
}

// ScanGatewayNote is the note for a scan's gateway rows and the gateway's
// address; "" for both when the scan has no gateway record.
func (s *Store) ScanGatewayNote(scanID string) (host, note string, err error) {
	g, err := s.GetScanGateway(scanID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return g.Address, g.RowNote(), nil
}
