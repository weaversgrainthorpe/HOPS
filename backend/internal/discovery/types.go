// Package discovery implements LAN network discovery for HOPS — an
// admin-initiated scan over a user-supplied CIDR that runs detectors
// against responding hosts and writes what it finds into the latest-scan
// tables (scanfacts.Sink), where the admin ticks results and adds them as
// tiles.
//
// Phase 1 ships the end-to-end loop with two hardcoded detectors
// (HTTP-200-on-80 and HTTP-200-on-443). Detectors are stateless and
// orthogonal to the scan engine; later phases add a registry, mDNS,
// YAML-defined detectors, and credentials. The Detector interface is
// designed to outlast Phase 1 unchanged.
package discovery

import (
	"context"
	"sync"
)

// Scan states, as the latest-scan tables hold them (scanfacts.ScanEnd.State) and the API sends them.
const (
	StatePending   = "pending"
	StateRunning   = "running"
	StateComplete  = "complete"
	StateCancelled = "cancelled"
	StateFailed    = "failed"
)

// Scan intensity, as typed on the New scan page (ScanParams.Intensity).
const (
	IntensityPassive = "passive"
	IntensityLight   = "light"
	IntensityFull    = "full"
	// IntensityFile is a "From your file" check: the addresses of one
	// uploaded file, checked as a scan of their own (filecheck.go).
	IntensityFile = "file"
)

// FileSiteDetectorID is a file check's row when no detector recognised the page.
const FileSiteDetectorID = "file/site"

// The rows of devices no port check found (emitPassiveResults): what each answered, in place of a detector's key.
const (
	MDNSDetectorID = "passive/mdns" // it announced itself on the network
	SSDPDetectorID = "passive/ssdp" // it answered a question to the whole network
	SNMPDetectorID = "passive/snmp" // it answered a question to its own address
)

// Confidence levels for a detector match. Drives default tick state in
// the curate UI (high = ticked by default, low = unticked).
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
)

// Probe is everything we already know about a host by the time detectors
// run. Phase 1 only fills in Host and the OpenPorts/HTTPResponses for the
// hardcoded TCP scan; later phases extend this with mDNS records etc.
//
// Detectors call HTTP() for any HTTP requests they need beyond the
// pre-fetched HEAD/GETs — it routes through the same SSRF-safe dialer
// and per-host timeout so detectors don't have to know about either.
type Probe struct {
	Host          string
	Hostname      string
	OpenPorts     []int
	HTTPResponses map[int]*HTTPSnapshot
	HTTP          func(ctx context.Context, port int, path string) (*HTTPSnapshot, error)
	// plainHTTP marks TLS-expected ports whose root fetch only answered
	// over plain HTTP (see tlsFor).
	plainHTTP map[int]bool
	// rootErr is why an open port's root fetch failed (no entry in
	// HTTPResponses), so a port left out says why (rootFailReason).
	rootErr map[int]error
	// byName: ports of the gateway that answered only when asked for by
	// name over https (Task 116): the name, which every later request on
	// the port asks for, and which the row's address uses.
	byName map[int]string

	// extraHTTP is HTTP for a detector's extra paths and a page's icons: on
	// a port that stopped answering (stopAskingAfter) it gives only what was
	// already asked for, and makes no new request. nil: HTTP (probes built
	// by tests).
	extraHTTP func(ctx context.Context, port int, path string) (*HTTPSnapshot, error)
	// mu guards timeouts and stopped: detectors run side by side.
	mu sync.Mutex
	// timeouts counts, per port, the requests that got no answer in time.
	timeouts map[int]int
	// stopped: ports that stopped answering (Task 119), so they get no more
	// extra-path requests in this probe.
	stopped map[int]bool
}

// HTTPSnapshot is a frozen view of an HTTP response — status code, headers
// (lowercased keys, first value only), and a length-capped body copy.
// Detectors get this instead of a live *http.Response so the body can be
// inspected multiple times and the connection is already closed.
//
// For HTTPS probes, the leaf certificate's Subject CN and SAN DNS names
// are also captured — they're often the only identifying signal when an
// app serves a generic JS shell or sits behind a reverse proxy. Empty
// strings/slices for plain HTTP or when the cert had no usable subject.
type HTTPSnapshot struct {
	Status      int
	Headers     map[string]string
	Body        []byte // truncated at httpBodyReadCap
	TLSCertCN   string
	TLSCertSANs []string
	// BodyErr: the body stopped partway (a timeout, a reset); Body holds
	// what arrived. A failure to read, never an empty answer.
	BodyErr error
	// BodyNotRead: the body was never read, because the status is one the
	// caller rejects without looking at it (rejectedPathStatus, Task 122).
	// Body is empty for that reason, never because the page was empty.
	BodyNotRead bool
}
