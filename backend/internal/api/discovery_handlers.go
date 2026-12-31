package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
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

// promoteTilesPerRow is how many Medium tiles wide the box of a folder that
// promote creates is.
const promoteTilesPerRow = 4

// validatePromoteTarget enforces the "exactly one of ID-or-new" rule for
// dashboard and tab, plus the cascading rule (new dashboard ⇒ new tab), and
// bounds new names like POST /api/dashboards. Folders come from result
// categories (or the picked folder) at promote time. Only the address and the
// too-long names are the person's to put right; the rest only a fault in
// HOPS's own page can send, so they are developer refusals.
func validatePromoteTarget(t *promoteTarget) *apiError {
	dashNew := t.NewDashboard != nil
	tabNew := t.NewTab != nil

	if dashNew && strings.TrimSpace(t.NewDashboard.Name) == "" {
		return devRefusal("newDashboard.name is required", http.StatusBadRequest)
	}
	if dashNew && t.NewDashboard.Path != "" {
		if why := store.DashboardAddressProblem(t.NewDashboard.Path); why != "" {
			return newAPIError(http.StatusBadRequest, fmt.Sprintf("the address for the new dashboard %s can't be used. %s", plainerr.Quoted(strings.TrimSpace(t.NewDashboard.Name)), why))
		}
	}
	if tabNew && strings.TrimSpace(t.NewTab.Name) == "" {
		return devRefusal("newTab.name is required", http.StatusBadRequest)
	}
	if dashNew && utf8.RuneCountInString(strings.TrimSpace(t.NewDashboard.Name)) > MaxDashboardNameRunes {
		return newAPIError(http.StatusBadRequest, store.DashboardNameTooLong(strings.TrimSpace(t.NewDashboard.Name), store.NameInFront))
	}
	if tabNew && utf8.RuneCountInString(strings.TrimSpace(t.NewTab.Name)) > MaxDashboardNameRunes {
		dash := "" // a dashboard HOPS has is named by its id here
		if dashNew {
			dash = strings.TrimSpace(t.NewDashboard.Name)
		}
		return newAPIError(http.StatusBadRequest, store.TabNameTooLong(dash, strings.TrimSpace(t.NewTab.Name), store.NameInFront))
	}

	if !dashNew && t.DashboardID == "" {
		return devRefusal("either target.dashboardId or target.newDashboard is required", http.StatusBadRequest)
	}
	if dashNew && !tabNew {
		return devRefusal("creating a new dashboard requires creating a new tab inside it", http.StatusBadRequest)
	}
	if !tabNew && t.TabID == "" {
		return devRefusal("either target.tabId or target.newTab is required", http.StatusBadRequest)
	}
	if tabNew && t.FolderID != "" {
		return devRefusal("a folder can only be picked in an existing tab", http.StatusBadRequest)
	}
	return nil
}

// handleSuggestCIDR: GET /api/discovery/suggest-cidr — also gives the
// gateway a scan adds (gateway), when there is one. It picks a sensible
// default for the scan form by walking the host's interfaces and
// returning the first RFC1918 IPv4 network that's bigger than /32.
// Never auto-submits; just a helpful default.
func (r *Router) handleSuggestCIDR(w http.ResponseWriter, _ *http.Request) {
	// Task 161 (H4): no guess is "" with why, never a made-up range. In a container on Docker's own network the
	// only private network here is Docker's, which holds none of the home's computers (Task 8.38).
	inDocker := inDockerNetwork()
	cidr, problem := "", cidrProblemDocker
	if !inDocker {
		cidr, problem = suggestLocalCIDR()
	}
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
	// Task 5.A8e: the page's "Before you scan" names the address to allow in
	// a firewall. With none here it says HOPS couldn't work it out.
	if inDocker {
		out["inDocker"] = true
	} else if own := ownAddresses(); len(own) > 0 {
		out["ownAddresses"] = own
	}
	// The networks this computer is on (in Docker, the container's), so the page can say a typed address is on the
	// internet at once. Not sent when unreadable: Start scan then refuses it, saying so.
	if own, err := ownIPv4Networks(); err != nil {
		slog.Error("discovery: couldn't read this computer's networks for New scan", "component", "discovery", "error", err)
	} else {
		out["ownNetworks"] = own
	}
	writeJSON(w, out)
}

// inDockerNetwork is discovery.InDockerNetwork; a variable for tests.
var inDockerNetwork = discovery.InDockerNetwork

// ownIPv4Networks is discovery.OwnIPv4Networks; a variable for tests.
var ownIPv4Networks = discovery.OwnIPv4Networks

// ownAddress is one of this computer's IPv4 addresses and the network it is on.
type ownAddress struct {
	Address string `json:"address"`
	Network string `json:"network"`
}

// ownAddresses is this computer's IPv4 addresses that another computer can see
// a scan come from: never loopback or link-local. Interfaces that can't be
// read give none.
func ownAddresses() []ownAddress {
	addrs, err := interfaceAddrs()
	if err != nil {
		slog.Error("discovery: couldn't read this computer's own addresses", "component", "discovery", "error", err)
		return nil
	}
	var out []ownAddress
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipnet.IP.To4()
		if ip4 == nil || !ip4.IsGlobalUnicast() {
			continue
		}
		ones, _ := ipnet.Mask.Size()
		out = append(out, ownAddress{Address: ip4.String(), Network: fmt.Sprintf("%s/%d", ip4.Mask(ipnet.Mask), ones)})
	}
	return out
}

// interfaceAddrs is this computer's addresses; a variable for tests.
var interfaceAddrs = net.InterfaceAddrs

// Why New scan's Addresses box starts empty (Task 161): the interfaces
// couldn't be read, none has a home-network address, or HOPS runs on Docker's
// own network (Task 8.38).
const (
	cidrProblemUnreadable = "HOPS couldn't read this computer's network addresses. Type yours in, e.g. 192.168.1.0/24. " + plainerr.LogsHaveReason + "."
	cidrProblemNone       = "This computer has no address on a home network (like 192.168.x.x or 10.x.x.x), so HOPS can't suggest one. Type the addresses to scan, e.g. 192.168.1.0/24."
	cidrProblemDocker     = "HOPS runs in Docker, so it can't see your home network. Type the addresses to scan, e.g. 192.168.1.0/24."
)

// suggestLocalCIDR returns the first RFC1918 IPv4 network found on a
// non-loopback interface that isn't a /32 (this computer alone), sized to /24
// if the interface advertises a larger network (a /16 default would surprise people). With none, it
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
		if ones == 32 {
			continue // this computer alone (some VPNs and rented servers)
		}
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
