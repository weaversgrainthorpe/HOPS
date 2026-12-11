package discovery

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
	"strings"
)

// A machine a scan ran out of time on, or whose ports stopped answering
// (Tasks 118, 119), is saved per scan (scan_slow_hosts): the scan's warning
// names the addresses, and Settings › Discovery › Diagnostics says, for each
// one, what was checked. The warning's words and Diagnostics' lines come from
// the same rows, so they always agree.

// What Diagnostics says about a slow machine.
const (
	slowHostOutOfTime   = "HOPS ran out of time before every app check had run, so an app here may be listed under a general name."
	slowHostBeforePorts = "HOPS ran out of time before it had tried every port, so a page here may be missing, and an app here may be listed under a general name."
	slowHostPortStopped = "Port %d stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name."
)

// maxNamedAddresses: the warning names this many addresses, then "and N more".
const maxNamedAddresses = 5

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
