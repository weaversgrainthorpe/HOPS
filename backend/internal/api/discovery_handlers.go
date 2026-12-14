package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Discovery's shared pieces: a form field's refusal, the latest scan's settle, Add's target and its checks, the
// suggested range (GET /api/discovery/suggest-cidr) and the check of the ranges to scan. The latest scan's routes
// are discovery_scan*.go; the detectors' and categories' are discovery_detectors.go and discovery_categories.go.

// writeFieldError is a 400 refusal of one field of a form: the page shows
// the words under that field (field names the box, e.g. "domain").
func writeFieldError(w http.ResponseWriter, field, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	if err := json.NewEncoder(w).Encode(map[string]any{"error": message, "status": http.StatusBadRequest, "field": field}); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// The words when the latest scan in the tables couldn't be settled (Orchestrator.SettleTables): its own, never a
// listed scan's stuck words (review 3.7a R1).
const (
	// tablesUncheckedWords: HOPS couldn't read whether the latest scan still runs.
	tablesUncheckedWords = "HOPS couldn't check whether the latest scan has stopped. Reload the page; " + plainerr.IfItKeepsHappening + "."
	// tablesNotStoppedWords: it was left running with nothing working on it, and couldn't be marked as stopped.
	tablesNotStoppedWords = "HOPS stopped working on the latest scan before it finished, but couldn't mark it as stopped. Reload the page; " + plainerr.IfItKeepsHappening + "."
)

// settleTables settles the latest scan in the tables, once per read of the scans; the words for a failure, or "".
func (r *Router) settleTables() string {
	if r.discoveryOrch == nil {
		return ""
	}
	stuck, err := r.discoveryOrch.SettleTables()
	switch {
	case err == nil:
		return ""
	case stuck:
		slog.Error("discovery: failed to mark the latest scan, left running, as stopped", "component", "discovery", "error", err)
		return tablesNotStoppedWords
	default:
		slog.Error("discovery: failed to read whether the latest scan still runs", "component", "discovery", "error", err)
		return tablesUncheckedWords
	}
}

// promoteTarget is the destination spec for a promote operation. The
// dashboard and tab are admin-picked (either the id of an existing one or a
// "new" block with a name; a new dashboard implies a new tab). FolderID
// optionally picks an existing folder (any depth) of an existing tab: every
// promoted tile goes there. Without it, the tiles are distributed by their
// `category`: one folder per category at the tab's root, reusing a root
// folder with that category's name or creating it.
type promoteTarget struct {
	DashboardID  string             `json:"dashboardId"`
	NewDashboard *newDashboardInput `json:"newDashboard"`
	TabID        string             `json:"tabId"`
	NewTab       *newNamedInput     `json:"newTab"`
	FolderID     string             `json:"folderId"`
}

type newDashboardInput struct {
	Name string `json:"name"`
	Path string `json:"path"` // optional; auto-slugified from Name when blank
}

type newNamedInput struct {
	Name string `json:"name"`
}

// addTilesNoTablesText: Add on a router without its tables, which no running HOPS is (a fault in HOPS).
const addTilesNoTablesText = "Couldn't add the tiles, nothing was added: " + plainerr.FaultInHOPS + ": please report it in " +
	plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."

// promoteTilesPerRow is how many Medium tiles wide the box of a folder that
// promote creates is.
const promoteTilesPerRow = 4

// validatePromoteTarget enforces the "exactly one of ID-or-new" rule for
// dashboard and tab, plus the cascading rule (new dashboard ⇒ new tab), and
// bounds new names like POST /api/dashboards. Folders come from result
// categories (or the picked folder) at promote time.
func validatePromoteTarget(t *promoteTarget) error {
	dashNew := t.NewDashboard != nil
	tabNew := t.NewTab != nil

	if dashNew && strings.TrimSpace(t.NewDashboard.Name) == "" {
		return errors.New("newDashboard.name is required")
	}
	if dashNew && t.NewDashboard.Path != "" {
		if why := dashboardPathProblem(t.NewDashboard.Path); why != "" {
			return fmt.Errorf("the address for the new dashboard %q can't be used. %s", strings.TrimSpace(t.NewDashboard.Name), why)
		}
	}
	if tabNew && strings.TrimSpace(t.NewTab.Name) == "" {
		return errors.New("newTab.name is required")
	}
	if dashNew && utf8.RuneCountInString(strings.TrimSpace(t.NewDashboard.Name)) > MaxDashboardNameRunes {
		return errors.New(store.DashboardNameTooLong(strings.TrimSpace(t.NewDashboard.Name), store.NameInFront))
	}
	if tabNew && utf8.RuneCountInString(strings.TrimSpace(t.NewTab.Name)) > MaxDashboardNameRunes {
		dash := "" // a dashboard HOPS has is named by its id here
		if dashNew {
			dash = strings.TrimSpace(t.NewDashboard.Name)
		}
		return errors.New(store.TabNameTooLong(dash, strings.TrimSpace(t.NewTab.Name), store.NameInFront))
	}

	if !dashNew && t.DashboardID == "" {
		return errors.New("either target.dashboardId or target.newDashboard is required")
	}
	if dashNew && !tabNew {
		return errors.New("creating a new dashboard requires creating a new tab inside it")
	}
	if !tabNew && t.TabID == "" {
		return errors.New("either target.tabId or target.newTab is required")
	}
	if tabNew && t.FolderID != "" {
		return errors.New("a folder can only be picked in an existing tab")
	}
	return nil
}

// slugifyDashboardPath converts a free-text dashboard name into a clean
// URL path. Examples:
//
//	"Home"          → "/home"
//	"Network Tools" → "/network-tools"
//	"Pi-hole + DNS" → "/pi-hole-dns"
func slugifyDashboardPath(name string) string {
	var b strings.Builder
	prevDash := true // suppress leading '-'
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "dashboard"
	}
	return "/" + s
}

// ensureUniqueDashboardPath appends -2, -3, … if the candidate clashes
// with an existing dashboard.
func ensureUniqueDashboardPath(dashboards []interface{}, candidate string) string {
	taken := make(map[string]bool)
	for _, d := range dashboards {
		if dm, ok := d.(map[string]interface{}); ok {
			if p, ok := dm["path"].(string); ok {
				taken[normPath(p)] = true
			}
		}
	}
	// A reserved first segment (HOPS's own pages and routes) counts as taken, so "Settings" → "/settings-2".
	free := func(c string) bool { return !taken[normPath(c)] && dashboardPathProblem(c) == "" }
	if free(candidate) {
		return candidate
	}
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s-%d", candidate, i)
		if reservedPath(candidate) {
			// The suffix goes on the first segment ("/admin/x" → "/admin-2/x"); on the end it would stay reserved.
			lead := len(candidate) - len(strings.TrimLeft(candidate, "/"))
			seg, rest, more := strings.Cut(candidate[lead:], "/")
			c = candidate[:lead] + fmt.Sprintf("%s-%d", seg, i)
			if more {
				c += "/" + rest
			}
		}
		if free(c) {
			return c
		}
	}
}

// handleSuggestCIDR: GET /api/discovery/suggest-cidr — also gives the
// gateway a scan adds (gateway), when there is one. It picks a sensible
// default for the scan form by walking the host's interfaces and
// returning the first RFC1918 IPv4 network that's bigger than /32.
// Never auto-submits; just a helpful default.
func (r *Router) handleSuggestCIDR(w http.ResponseWriter, _ *http.Request) {
	// Task 161 (H4): no guess is "" with why, never a made-up range.
	cidr, problem := suggestLocalCIDR()
	out := map[string]interface{}{"cidr": cidr}
	if problem != "" {
		out["cidrProblem"] = problem
	}
	// Task 116: the gateway every scan also checks (unless it covers only
	// this computer or is Listen only), so the page's count can include it.
	if r.discoveryOrch != nil {
		gw, kind, unknown := r.discoveryOrch.GatewayToCheck()
		if gw != "" {
			out["gateway"], out["gatewayKind"] = gw, kind
		}
		if unknown {
			// The routes couldn't be read: the page says its count may be
			// one short, never quietly.
			out["gatewayUnknown"] = true
		}
	}
	writeJSON(w, out)
}

// interfaceAddrs is this computer's addresses; a variable for tests.
var interfaceAddrs = net.InterfaceAddrs

// Why New scan's Addresses box starts empty (Task 161): the interfaces
// couldn't be read, or none has a home-network address.
const (
	cidrProblemUnreadable = "HOPS couldn't read this computer's network addresses. Type yours in, e.g. 192.168.1.0/24. " + plainerr.LogsHaveReason + "."
	cidrProblemNone       = "This computer has no address on a home network (like 192.168.x.x or 10.x.x.x), so HOPS can't suggest one. Type the addresses to scan, e.g. 192.168.1.0/24."
)

// suggestLocalCIDR returns the first RFC1918 IPv4 network found on a
// non-loopback interface, sized to /24 if the interface advertises a
// larger network (a /16 default would surprise people). With none, it
// returns "" and why (never a made-up range, Task 161).
func suggestLocalCIDR() (string, string) {
	addrs, err := interfaceAddrs()
	if err != nil {
		slog.Error("discovery: couldn't read this computer's network addresses", "component", "discovery", "error", err)
		return "", cidrProblemUnreadable
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() {
			continue
		}
		ip4 := ipnet.IP.To4()
		if ip4 == nil {
			continue
		}
		if !isPrivateIPv4(ip4) {
			continue
		}
		// Clamp to /24 minimum prefix length so we don't suggest a /16
		// or /8 by accident.
		ones, _ := ipnet.Mask.Size()
		if ones < 24 {
			ones = 24
		}
		mask := net.CIDRMask(ones, 32)
		network := ip4.Mask(mask)
		return fmt.Sprintf("%s/%d", network.String(), ones), ""
	}
	return "", cidrProblemNone
}

func isPrivateIPv4(ip net.IP) bool {
	switch {
	case ip[0] == 10:
		return true
	case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
		return true
	case ip[0] == 192 && ip[1] == 168:
		return true
	}
	return false
}

// validateTargets accepts the scan-targets input — a comma-separated
// list of CIDRs, ranges ("10.0.0.1-50" or "10.0.0.1-10.0.1.50"), and
// single IPs — and rejects malformed or forbidden entries before the
// orchestrator picks the scan up. Link-local / multicast / unspecified
// addresses are blocked at the API edge so the orchestrator never has
// to wonder why the SSRF dial guard refused one of its own hosts.
func validateTargets(input string) error {
	input = strings.TrimSpace(input)
	if input == "" {
		return errors.New("Add at least one address to scan.")
	}
	pieces := strings.Split(input, ",")
	sawInclude := false
	sawAny := false
	for _, raw := range pieces {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		sawAny = true
		// Strip a leading `!` or `NOT ` exclusion marker before validating
		// the underlying CIDR / range / single-IP form. The orchestrator
		// re-parses the prefix when expanding; we just need to validate
		// the address part here.
		isExclude := false
		body := p
		if strings.HasPrefix(body, "!") {
			isExclude = true
			body = strings.TrimSpace(strings.TrimPrefix(body, "!"))
		} else if low := strings.ToLower(body); strings.HasPrefix(low, "not ") {
			isExclude = true
			body = strings.TrimSpace(body[len("not "):])
		}
		if body == "" {
			return fmt.Errorf("%q: \"!\" needs an address after it", p)
		}
		if err := validateOneTarget(body); err != nil {
			return fmt.Errorf("%q: %v", p, err)
		}
		if !isExclude {
			sawInclude = true
		}
	}
	if !sawAny {
		return errors.New("Add at least one address to scan.")
	}
	if !sawInclude {
		return errors.New("Everything listed is set to skip. Add at least one address to scan (without !).")
	}
	// The authoritative check: the exact expansion the scan worker runs
	// (size cap, blocked addresses after exclusions).
	return discovery.ValidateTargets(input)
}

func validateOneTarget(t string) error {
	switch {
	case strings.Contains(t, "/"):
		_, ipnet, err := net.ParseCIDR(t)
		if err != nil {
			return errors.New("write a network like 192.168.1.0/24")
		}
		if ipnet.IP.To4() == nil {
			return errors.New("only IPv4 networks like 192.168.1.0/24 can be scanned")
		}
		ones, _ := ipnet.Mask.Size()
		if ones < 16 {
			return fmt.Errorf("that network is too big: the number after / must be 16 to 32 (it is %d)", ones)
		}
		if ipnet.IP.IsLinkLocalUnicast() || ipnet.IP.IsMulticast() || ipnet.IP.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		return nil
	case strings.Contains(t, "-"):
		// Range form. The orchestrator's expandRange does the real
		// parsing; we sanity-check the format AND that end ≥ start
		// here so the API can reject obvious mistakes before scan
		// creation. Both forms ("A.B.C.D-X" octet shorthand and
		// "A.B.C.D-W.X.Y.Z" full IP) are validated.
		parts := strings.SplitN(t, "-", 2)
		if len(parts) != 2 {
			return errors.New("write a range like 192.168.1.10-50")
		}
		start := net.ParseIP(strings.TrimSpace(parts[0]))
		if start == nil || start.To4() == nil {
			return errors.New("the start of the range isn't an address HOPS can scan (e.g. 192.168.1.10)")
		}
		if start.IsLinkLocalUnicast() || start.IsMulticast() || start.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		endStr := strings.TrimSpace(parts[1])
		startV4 := start.To4()
		var endV4 net.IP
		if strings.Contains(endStr, ".") {
			endIP := net.ParseIP(endStr)
			if endIP == nil || endIP.To4() == nil {
				return errors.New("the end of the range isn't an address HOPS can scan (e.g. 192.168.1.50)")
			}
			endV4 = endIP.To4()
		} else {
			// Octet shorthand: "10.0.0.1-50" → end = 10.0.0.50
			n, err := strconv.Atoi(endStr)
			if err != nil || n < 0 || n > 255 {
				return fmt.Errorf("the last number of a range must be 0 to 255 (it is %q)", endStr)
			}
			endV4 = net.IPv4(startV4[0], startV4[1], startV4[2], byte(n)).To4()
		}
		// Compare as uint32 so ordering is unambiguous across octet
		// boundaries.
		startNum := uint32(startV4[0])<<24 | uint32(startV4[1])<<16 | uint32(startV4[2])<<8 | uint32(startV4[3])
		endNum := uint32(endV4[0])<<24 | uint32(endV4[1])<<16 | uint32(endV4[2])<<8 | uint32(endV4[3])
		if endNum < startNum {
			return fmt.Errorf("the range ends (%s) before it starts (%s)", endV4, startV4)
		}
		return nil
	default:
		ip := net.ParseIP(t)
		if ip == nil || ip.To4() == nil {
			return errors.New("that isn't an address HOPS can scan (e.g. 192.168.1.5)")
		}
		if ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return errors.New("HOPS doesn't scan that kind of address (it's not a normal device address)")
		}
		return nil
	}
}
