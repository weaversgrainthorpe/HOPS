package discovery

import (
	"encoding/json"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// A machine a scan ran out of time on, or whose ports stopped answering
// (Tasks 118, 119), is saved per scan (scan_slow_hosts): the scan's warning
// names the addresses, and Settings › Discovery › Diagnostics says, for each
// one, what was checked. The warning's words and Diagnostics' lines come from
// the same rows, so they always agree.

// SlowHost is one machine a scan ran out of time on, or whose ports stopped
// answering.
type SlowHost struct {
	ScanID   string `json:"scanId"`
	Host     string `json:"host"`
	Hostname string `json:"hostname,omitempty"`
	// OutOfTime: the machine's own time ran out (not a whole-scan stop).
	OutOfTime bool `json:"outOfTime"`
	// BeforePorts: it ran out before every port had been tried.
	BeforePorts bool `json:"beforePorts"`
	// StoppedPorts: ports that stopped answering, so HOPS stopped asking
	// them for more pages.
	StoppedPorts []int `json:"stoppedPorts"`
	// Lines is what Diagnostics says, in plain words; never stored.
	Lines []string `json:"lines"`
}

// What Diagnostics says about a slow machine.
const (
	slowHostOutOfTime   = "HOPS ran out of time before every app check had run, so an app here may be listed under a general name."
	slowHostBeforePorts = "HOPS ran out of time before it had tried every port, so a page here may be missing, and an app here may be listed under a general name."
	slowHostPortStopped = "Port %d stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name."
)

// WarnSlowHostsUnread: the scan's slow machines couldn't be read.
const WarnSlowHostsUnread = "HOPS couldn't read which addresses it ran out of time on. Reload the page; " + plainerr.IfItKeepsHappening + "."

// maxNamedAddresses: the warning names this many addresses, then "and N more".
const maxNamedAddresses = 5

// SlowHostLines is what Diagnostics says about an old scan's slow machine (the old store's read side, until it goes
// in phase 3.7b b20): SlowHostFactLines over its record.
func SlowHostLines(h *SlowHost) []string {
	f := scanfacts.SlowHost{Host: h.Host, HostName: h.Hostname, Ports: h.StoppedPorts}
	switch {
	case h.OutOfTime && h.BeforePorts:
		f.Stopped = scanfacts.SlowStoppedPorts
	case h.OutOfTime:
		f.Stopped = scanfacts.SlowStoppedChecks
	}
	return SlowHostFactLines(f)
}

// SlowHostFactLines is what Diagnostics says about a slow machine: one line for running out of time, one per port
// that stopped answering. The first names the machine (its address, and its name in brackets when it has one).
// The one place these lines are written.
func SlowHostFactLines(h scanfacts.SlowHost) []string {
	var lines []string
	switch h.Stopped {
	case scanfacts.SlowStoppedPorts:
		lines = append(lines, slowHostBeforePorts)
	case scanfacts.SlowStoppedChecks:
		lines = append(lines, slowHostOutOfTime)
	}
	for _, p := range h.Ports {
		lines = append(lines, fmt.Sprintf(slowHostPortStopped, p))
	}
	if len(lines) > 0 {
		label := h.Host
		if h.HostName != "" && h.HostName != h.Host {
			label = fmt.Sprintf("%s (%s)", h.Host, h.HostName)
		}
		lines[0] = label + ": " + lines[0]
	}
	return lines
}

// OutOfTimeWarning is the scan's warning naming the addresses it ran out of
// time on (at most maxNamedAddresses, then "and N more"); "" for none. The
// results page follows it with a link to this scan's Diagnostics.
func OutOfTimeWarning(hosts []string) string {
	if len(hosts) == 0 {
		return ""
	}
	named := hosts
	more := 0
	if len(hosts) > maxNamedAddresses {
		named, more = hosts[:maxNamedAddresses], len(hosts)-maxNamedAddresses
	}
	var list string
	switch {
	case more > 0:
		list = strings.Join(named, ", ") + " and " + counted.Text(more) + " more"
	case len(named) == 1:
		list = named[0]
	default:
		list = strings.Join(named[:len(named)-1], ", ") + " and " + named[len(named)-1]
	}
	them := "them"
	if len(hosts) == 1 {
		them = "it"
	}
	return fmt.Sprintf("HOPS ran out of time checking %s, so it may not have recognised every app on %s.", list, them)
}

// ScanOutOfTimeWarning is the warning for a scan's slow machines (those that
// ran out of time; a port that stopped answering alone is said only in
// Diagnostics); "" for none.
func ScanOutOfTimeWarning(hosts []*SlowHost) string {
	var addrs []string
	for _, h := range hosts {
		if h.OutOfTime {
			addrs = append(addrs, h.Host)
		}
	}
	return OutOfTimeWarning(addrs)
}

// noteSlowHost writes host into the tables when it ran out of time (before
// its app checks, or before every port was tried) or a port stopped
// answering. If it can't be saved, the scan says so (never only in the log);
// a scan replaced by a newer one just stops.
func (o *Orchestrator) noteSlowHost(scanID, host, hostname string, outOfTime, beforePorts bool, stopped []int) {
	if !outOfTime && len(stopped) == 0 {
		return
	}
	h := scanfacts.SlowHost{Host: host, HostName: hostname, Ports: stopped}
	switch {
	case outOfTime && beforePorts:
		h.Stopped = scanfacts.SlowStoppedPorts
	case outOfTime:
		h.Stopped = scanfacts.SlowStoppedChecks
	}
	run, ok := o.runOf(scanID)
	err := errNoRun
	if ok {
		err = o.sink.SetSlowHost(sinkCtx(), run, h)
	}
	if err != nil && !o.replaced(scanID, err) {
		slog.Error("discovery: failed to save a slow machine", "component", "discovery",
			"scan_id", scanID, "host", host, "error", err)
		o.addWarning(scanID, scanfacts.Warning{Kind: scanfacts.WarnSlowHostNotSaved})
	}
}

// ListSlowHosts is a scan's slow machines by address, each with its
// Diagnostics lines.
func (s *Store) ListSlowHosts(scanID string) ([]*SlowHost, error) {
	rows, err := s.db.Query(`SELECT host, hostname, out_of_time, before_ports, stopped_ports
		FROM scan_slow_hosts WHERE scan_id = ?`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SlowHost{}
	for rows.Next() {
		h := &SlowHost{ScanID: scanID}
		var oot, before int
		var stopped string
		if err := rows.Scan(&h.Host, &h.Hostname, &oot, &before, &stopped); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(stopped), &h.StoppedPorts); err != nil {
			return nil, fmt.Errorf("discovery: stopped ports of %s in scan %s: %w", h.Host, scanID, err)
		}
		h.OutOfTime, h.BeforePorts = oot != 0, before != 0
		h.StoppedPorts = nonNilInts(h.StoppedPorts)
		h.Lines = SlowHostLines(h)
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ki, kj := sortKeyForIP(out[i].Host), sortKeyForIP(out[j].Host); ki != kj {
			return ki < kj
		}
		return out[i].Host < out[j].Host
	})
	return out, nil
}
