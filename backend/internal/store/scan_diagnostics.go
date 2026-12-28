package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// DiagnosticsAnswer is GET /api/discovery/scan/diagnostics' answer (phase 3.7b step b10, the wire): Settings ›
// Discovery › Diagnostics reads the latest scan, because no other is kept (owner, 2026-12-11), and everything else
// it shows is worked out from that one read, so a read that fails is one can't-load answer. Lists are [] never null.
type DiagnosticsAnswer struct {
	// Scan: null when no scan has been run (never, or it was cleared); its leftOut, gateway and slowHosts are the
	// page's Not listed, gateway and slow-machine sections.
	Scan *LatestScan `json:"scan"`
	// Unidentified: the web pages no app's detector recognised (the fallback detector's, and a file check's
	// unrecognised sites), by address.
	Unidentified []ShownResult `json:"unidentified"`
	// Summary: how many results each detector found in the scan, and each kind of result no detector made, most first.
	Summary []DetectorCount `json:"summary"`
	// GatewayLines: what the scan did with this computer's gateway, in words; [] when it has no gateway record.
	GatewayLines []string `json:"gatewayLines"`
	// GatewayMissing: why a network scan has no gateway record (GatewayMissingWords); "" when it has one, or for a
	// file check, which never checks it.
	GatewayMissing string `json:"gatewayMissing,omitempty"`
	// SlowHostLines: each machine the scan ran out of time on, or whose ports stopped answering, in its order.
	SlowHostLines []SlowHostLines `json:"slowHostLines"`
	// Problems: HOPS couldn't check or mark whether the scan has stopped (the route's settle), in words.
	Problems []string `json:"problems,omitempty"`
}

// DetectorCount is one detector's line in Diagnostics' detection summary.
type DetectorCount struct {
	Detector   string `json:"detector"`             // a built-in key, "yours:<id>", or a noDetectorNames key
	Name       string `json:"name"`                 // in words, never the key
	Count      int    `json:"count"`                // the scan's results it found
	Hosts      int    `json:"hosts"`                // on how many machines
	NoDetector bool   `json:"noDetector,omitempty"` // no detector made these results; Name says what they are
}

// SlowHostLines is what Diagnostics says about one slow machine.
type SlowHostLines struct {
	Host  string   `json:"host"`
	Lines []string `json:"lines"`
}

var (
	builtInNamesOnce sync.Once
	builtInNames     map[string]string // every built-in key, the fallback's included → its name
	fallbackKeys     map[string]bool   // the fallback detectors' keys and a file's unrecognised site's: the unrecognised services
)

// noDetectorNames: the results no detector makes, by the key each is saved with → what they are, as the detection
// summary says it (Task 7.26). Never named as a built-in detector.
var noDetectorNames = map[string]string{
	discovery.MDNSDetectorID:     "No detector: devices that announced themselves",
	discovery.SSDPDetectorID:     "No detector: smart TVs, media players and other devices that answered when HOPS asked the whole network",
	discovery.SNMPDetectorID:     "No detector: devices that said what they are when HOPS asked them",
	discovery.FileSiteDetectorID: "No detector: sites from your file that HOPS didn't recognise",
}

func loadBuiltInNames() {
	builtInNamesOnce.Do(func() {
		builtInNames, fallbackKeys = map[string]string{}, map[string]bool{discovery.FileSiteDetectorID: true}
		reg := discovery.NewRegistry(nil)
		for _, d := range reg.BundledSpecific() {
			builtInNames[d.ID()] = d.Name()
		}
		for _, d := range reg.Fallback() {
			builtInNames[d.ID()] = d.Name()
			fallbackKeys[d.ID()] = true
		}
	})
}

// ReadDiagnostics reads the latest scan once (ReadScan, in one read transaction with the detectors' names) and
// works out Diagnostics from it. A part that can't be read fails the whole answer, never an empty list in its place.
func ReadDiagnostics(ctx context.Context, db *sql.DB) (*DiagnosticsAnswer, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, readScanFailed("starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	d := &DiagnosticsAnswer{Unidentified: []ShownResult{}, Summary: []DetectorCount{}, GatewayLines: []string{},
		SlowHostLines: []SlowHostLines{}}
	scan, err := ReadScan(ctx, tx)
	if err != nil {
		return nil, err
	}
	if scan == nil {
		return d, nil // no scan has been run
	}
	d.Scan = scan
	names, err := detectorNamesOf(ctx, tx)
	if err != nil {
		return nil, readScanFailed("reading the detectors' names", err)
	}
	loadBuiltInNames()
	counts := map[string]*DetectorCount{}
	hosts := map[string]map[string]bool{}
	for _, r := range scan.Results {
		c := counts[r.Detector]
		if c == nil {
			c = &DetectorCount{Detector: r.Detector, Name: detectorName(r.Detector, names),
				NoDetector: noDetectorNames[r.Detector] != ""}
			counts[r.Detector], hosts[r.Detector] = c, map[string]bool{}
		}
		c.Count++
		hosts[r.Detector][r.Host] = true
		if fallbackKeys[r.Detector] {
			d.Unidentified = append(d.Unidentified, r)
		}
	}
	for key, c := range counts {
		c.Hosts = len(hosts[key])
		d.Summary = append(d.Summary, *c)
	}
	sort.Slice(d.Summary, func(i, j int) bool {
		a, b := d.Summary[i], d.Summary[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		return a.Detector < b.Detector
	})
	sort.SliceStable(d.Unidentified, func(i, j int) bool {
		a, b := d.Unidentified[i], d.Unidentified[j]
		if less, same := beforeByAddress(a.Host, b.Host); !same {
			return less
		}
		return a.Port < b.Port
	})
	switch {
	case scan.Gateway != nil:
		d.GatewayLines = discovery.GatewayFactLines(scan.Gateway, scan.Gateway.ProblemWords)
	case scan.Source == "network":
		d.GatewayMissing = GatewayMissingWords(scan.State)
	}
	for _, h := range scan.SlowHosts {
		d.SlowHostLines = append(d.SlowHostLines, SlowHostLines{Host: h.Host, Lines: orEmpty(discovery.SlowHostFactLines(h))})
	}
	return d, nil
}

// detectorNamesOf is the name of each detector of yours and each changed built-in, by the ref results name it by.
func detectorNamesOf(ctx context.Context, q querier) (map[string]string, error) {
	names := map[string]string{}
	err := eachRow(ctx, q, `SELECT id, coalesce(builtin_key, ''), name FROM detectors WHERE changed = 1`, func(s scanner) error {
		var d Detector
		if err := s.Scan(&d.ID, &d.BuiltinKey, &d.Name); err != nil {
			return err
		}
		names[d.Ref()] = d.Name
		return nil
	})
	return names, err
}

// detectorName is a detector's name in words: yours or a changed built-in's own, else the built-in's; for a result no
// detector made, what it is. A built-in
// this HOPS doesn't have (from a newer release) is still named, saying so, never by its key alone.
func detectorName(ref string, names map[string]string) string {
	if n := names[ref]; n != "" {
		return n
	}
	if n := builtInNames[ref]; n != "" {
		return n
	}
	if n := noDetectorNames[ref]; n != "" {
		return n
	}
	return "A built-in detector this HOPS doesn't have (" + quoted(ref) + ")"
}
