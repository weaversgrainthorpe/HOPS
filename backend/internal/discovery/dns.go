package discovery

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DNS-based discovery. Two sub-sources slot into the passive prelude, both
// enrichment only (they feed PassiveHints via putHostname):
//
//   (a) bulk PTR sweep     — hostnames for in-scope IPs
//   (b) AXFR opportunistic — zone-wide hostname dump
//
// Scans no longer guess app names under a home domain (Task 110): it made
// scans much slower and found almost nothing an address scan doesn't. Sites
// from a file (fileaddrs.go) covers names behind a reverse proxy.

const (
	ptrPerHostTimeout = 500 * time.Millisecond
	ptrConcurrency    = 32
	// ptrUnpaced: this many addresses' names are asked for at once; those of
	// a scan of more, at the shared pace (HomeDNSPacer), as Pi-hole refuses a
	// computer that asks over 1,000 questions a minute.
	ptrUnpaced     = 512
	ptrSweepMax    = 2 * time.Minute // the most the names of the largest ranges may take
	axfrTimeout    = 2 * time.Second
	axfrMaxBytes   = 4 * 1024 * 1024
	axfrMaxRecords = 10_000
)

// axfrPort is the resolver's zone-transfer port (a var so tests can point it
// at a local listener).
var axfrPort = "53"

// resolvConfPath is where the resolver and search domain are read from.
var resolvConfPath = "/etc/resolv.conf"

// lookupAddr is the reverse lookup used by the PTR sweep (a var for tests).
var lookupAddr = func(ctx context.Context, host string) ([]string, error) {
	return (&net.Resolver{}).LookupAddr(ctx, host)
}

// axfrDialError marks an AXFR attempt that never connected to the resolver.
type axfrDialError struct{ err error }

func (e *axfrDialError) Error() string { return "dial: " + e.err.Error() }
func (e *axfrDialError) Unwrap() error { return e.err }

// axfrPartialError: the transfer began, then an answer couldn't be read, so what arrived is only part
// of the zone ("failed partway", R2). The parser's own words go to the log, never the screen.
type axfrPartialError struct{ err error }

func (e *axfrPartialError) Error() string { return "the transfer stopped partway: " + e.err.Error() }
func (e *axfrPartialError) Unwrap() error { return e.err }

// axfrWarning is the scan warning for a failed zone transfer, or nil when
// there is nothing to report. A refusal by policy is already nil (a real
// answer). A resolver that won't even take a TCP connection is just "no AXFR
// here" for the zone HOPS guessed from resolv.conf. A transfer that started
// and then failed is always reported: names it would have given are missing.
func axfrWarning(zone string, err error) *scanfacts.Warning {
	if err == nil {
		return nil
	}
	var dialErr *axfrDialError
	if errors.As(err, &dialErr) {
		return nil
	}
	slog.Warn("discovery: DNS zone transfer failed", "component", "discovery", "zone", zone, "error", err)
	var partial *axfrPartialError
	if errors.As(err, &partial) {
		return &scanfacts.Warning{Kind: scanfacts.WarnZonePartial, Subject: zone}
	}
	return &scanfacts.Warning{Kind: scanfacts.WarnZoneRefused, Subject: zone, Detail: plainerr.Reason(err)}
}

// enrichDNSForHosts runs the two enrichment sources and returns the scan
// warnings for anything that failed: a passive source never fails a scan.
//
// The AXFR zone is the first `search` directive in /etc/resolv.conf; with
// none, AXFR skips.
//
// namesWarning: said when some addresses' names couldn't be looked up, apart
// from the others (nil when none).
func enrichDNSForHosts(ctx context.Context, allow hostAllowlist, hints *PassiveHints) (namesWarning *scanfacts.Warning, warnings []scanfacts.Warning) {
	if hints == nil || len(allow) == 0 {
		return nil, nil
	}

	// PTR sweep first — fast and reliable for any host with a reverse
	// DNS record. Runs concurrently across the host list.
	if failed, total, firstErr := bulkReverseDNS(ctx, allowHostList(allow), hints); failed > 0 {
		slog.Warn("discovery: reverse DNS failed for some addresses", "component", "discovery", "failed", failed, "total", total, "error", firstErr)
		namesWarning = &scanfacts.Warning{Kind: scanfacts.WarnNamesMissing, Count: failed, Total: total}
	}

	// AXFR is opportunistic. Pick a resolver IP + a candidate zone; if
	// either is unavailable, skip.
	resolverIP, err := resolverFromResolvConf()
	if err != nil {
		slog.Warn("discovery: couldn't read the name server settings", "component", "discovery", "file", resolvConfPath, "error", err)
		return namesWarning, append(warnings, scanfacts.Warning{Kind: scanfacts.WarnDNSSettingsUnreadable, Detail: plainerr.Reason(err)})
	}
	if resolverIP == "" {
		return namesWarning, warnings
	}
	zone := axfrCandidateZone()
	if zone == "" {
		return namesWarning, warnings
	}
	actx, acancel := context.WithTimeout(ctx, axfrTimeout)
	defer acancel()
	if err := attemptAXFR(actx, resolverIP, zone, allow, hints); err != nil {
		slog.Debug("discovery: AXFR attempt failed",
			"component", "discovery", "resolver", resolverIP, "zone", zone,
			"error", err)
		if w := axfrWarning(zone, err); w != nil {
			warnings = append(warnings, *w)
		}
	}
	return namesWarning, warnings
}

// ptrSweepTime is how long the names of n addresses may take: time to ask for
// every one of them at the pace used, and a little over, at most ptrSweepMax.
// What wasn't asked then is said (WarnNamesMissing).
func ptrSweepTime(n int) time.Duration {
	if n <= ptrUnpaced {
		return 4 * time.Second
	}
	return min(time.Duration(n)*time.Second/DNSQueriesPerSecond+4*time.Second, ptrSweepMax)
}

// bulkReverseDNS resolves every IP in hosts to a hostname via the
// system resolver, capped at ptrConcurrency in-flight queries. Cheap;
// runs through the OS so /etc/resolv.conf + systemd-resolved routing
// domains "just work". Results land in hints via putHostname (which
// sanitises annotation noise like "name [mac]").
func bulkReverseDNS(ctx context.Context, hosts []string, hints *PassiveHints) (failed, total int, firstErr error) {
	if len(hosts) == 0 {
		return 0, 0, nil
	}
	var mu sync.Mutex
	fail := func(err error) {
		mu.Lock()
		failed++
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}
	sem := make(chan struct{}, ptrConcurrency)
	var wg sync.WaitGroup
	for i, h := range hosts {
		if len(hosts) > ptrUnpaced {
			_ = HomeDNSPacer.Wait(ctx) // its only error is ctx's, seen next
		}
		if ctx.Err() != nil {
			// Out of time: the rest were never looked up.
			for range hosts[i:] {
				fail(fmt.Errorf("ran out of time: %w", ctx.Err()))
			}
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(host string) {
			defer wg.Done()
			defer func() { <-sem }()
			rctx, rcancel := context.WithTimeout(ctx, ptrPerHostTimeout)
			defer rcancel()
			names, err := lookupAddr(rctx, host)
			if err != nil {
				// "No such name" is a real answer: the host has no PTR.
				var dnsErr *net.DNSError
				if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
					return
				}
				fail(err)
				return
			}
			if len(names) == 0 {
				return
			}
			hints.putHostname(host, names[0])
		}(h)
	}
	wg.Wait()
	return failed, len(hosts), firstErr
}

// attemptAXFR opens a TCP connection to resolverIP:53 (via the SSRF-
// safe dialer), sends an AXFR query for `zone`, and parses the streamed
// answer records. Hostnames for A records whose IP is in the scan's
// allowlist get stashed in hints. Out-of-allowlist records are silently
// dropped; we never expose hostnames for IPs the scan didn't ask about.
//
// Returns nil when the resolver refuses (closes the connection, or answers
// REFUSED with no records — most resolvers refuse by policy). Returns an
// *axfrDialError when it can't connect, and an error when a transfer started
// and then failed (cut off, malformed, out of range).
func attemptAXFR(ctx context.Context, resolverIP, zone string, allow hostAllowlist, hints *PassiveHints) error {
	d := dialer(axfrTimeout)
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(resolverIP, axfrPort))
	if err != nil {
		return &axfrDialError{err: err}
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(axfrTimeout))

	// Build the AXFR query: a single QUESTION with type=AXFR (252) for
	// the zone, in a standard DNS message. TCP framing prepends a
	// 2-byte length.
	zoneName, err := dnsmessage.NewName(strings.TrimSuffix(zone, ".") + ".")
	if err != nil {
		return fmt.Errorf("zone: %w", err)
	}
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{RecursionDesired: false, ID: 0},
		Questions: []dnsmessage.Question{{
			Name:  zoneName,
			Type:  dnsmessage.TypeAXFR,
			Class: dnsmessage.ClassINET,
		}},
	}
	pkt, err := msg.Pack()
	if err != nil {
		return fmt.Errorf("pack: %w", err)
	}
	frame := make([]byte, 2+len(pkt))
	frame[0] = byte(len(pkt) >> 8) // #nosec G115 -- value bounded by construction or masked/shifted to one byte (parsing/encoding), no overflow possible
	frame[1] = byte(len(pkt))      // #nosec G115 -- value bounded by construction or masked/shifted to one byte (parsing/encoding), no overflow possible
	copy(frame[2:], pkt)
	if _, err := conn.Write(frame); err != nil {
		return fmt.Errorf("write: %w", err)
	}

	reader := io.LimitReader(conn, axfrMaxBytes)
	records, soas, msgs := 0, 0, 0
	for records < axfrMaxRecords {
		// Read the 2-byte length prefix for each TCP DNS message.
		var lenBuf [2]byte
		if _, err := io.ReadFull(reader, lenBuf[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil // clean end of stream (or a refusal by closing)
			}
			if msgs == 0 && plainerr.ConnReset(err) {
				return nil // dropped the connection before answering: a refusal
			}
			return fmt.Errorf("reading the transfer: %w", err)
		}
		msgLen := int(lenBuf[0])<<8 | int(lenBuf[1])
		if msgLen == 0 || msgLen > axfrMaxBytes {
			return fmt.Errorf("transfer message of %d bytes is out of range", msgLen)
		}
		buf := make([]byte, msgLen)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return fmt.Errorf("transfer cut off mid-message: %w", err)
		}
		msgs++
		var p dnsmessage.Parser
		hdr, err := p.Start(buf)
		if err != nil {
			return fmt.Errorf("malformed transfer message: %w", err)
		}
		if hdr.RCode != dnsmessage.RCodeSuccess {
			return nil // REFUSED / NOTAUTH / …: the resolver said no
		}
		_ = p.SkipAllQuestions()

		// AXFR responses stream answers. The first record is a SOA, the
		// last is another SOA — but we don't care about that structure;
		// we just consume A records.
		for records < axfrMaxRecords {
			hdr, err := p.AnswerHeader()
			if errors.Is(err, dnsmessage.ErrSectionDone) {
				break // the end of this message's answers: the transfer goes on in the next one
			}
			if err != nil {
				// A malformed or cut-off answer: what was read is only part of the zone.
				return &axfrPartialError{err: err}
			}
			records++
			switch hdr.Type {
			case dnsmessage.TypeSOA:
				// The transfer opens and closes with the zone's SOA.
				soas++
				if soas == 2 {
					return nil
				}
				_ = p.SkipAnswer()
			case dnsmessage.TypeA:
				r, err := p.AResource()
				if err != nil {
					_ = p.SkipAnswer()
					continue
				}
				ip := net.IP(r.A[:]).String()
				if !allow.contains(ip) {
					continue
				}
				name := strings.TrimSuffix(hdr.Name.String(), ".")
				if name == "" {
					continue
				}
				hints.putHostname(ip, name)
			default:
				_ = p.SkipAnswer()
			}
		}
	}
	return nil
}

// resolverFromResolvConf returns the first nameserver line of
// /etc/resolv.conf with a home address (homeAddrIP): a public name server
// is never sent the home's domain, and one HOPS never connects to is never
// asked. Returns "" with a nil error if none is found, so the AXFR
// sub-source isn't tried: nothing went wrong. systemd-resolved's
// 127.0.0.53 is skipped because that stub doesn't forward AXFR
// upstream; the operator would have to configure HOPS with a direct
// resolver IP to make AXFR work in that environment.
func resolverFromResolvConf() (string, error) {
	f, err := os.Open(resolvConfPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil // non-Unix or container with no resolv.conf: no resolver to ask
		}
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 16*1024))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if !strings.HasPrefix(line, "nameserver ") && !strings.HasPrefix(line, "nameserver\t") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "nameserver "), "\t"))
		// Strip trailing comment if any.
		if i := strings.IndexAny(val, "#;"); i >= 0 {
			val = strings.TrimSpace(val[:i])
		}
		ip := net.ParseIP(val)
		if ip == nil {
			continue
		}
		if ip.IsLoopback() {
			continue
		}
		v4 := ip.To4()
		if v4 == nil {
			continue // IPv6 resolvers not supported by the AXFR path yet
		}
		if a, ok := netip.AddrFromSlice(v4); !ok || !homeAddrIP(a) {
			continue
		}
		return v4.String(), nil
	}
	return "", sc.Err()
}

// axfrCandidateZone picks the zone to attempt AXFR against: the first
// `search` directive in /etc/resolv.conf. Returns "" when there is none.
func axfrCandidateZone() string {
	f, err := os.Open(resolvConfPath)
	if err != nil {
		return "" // resolverFromResolvConf already read (or reported) this file
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 16*1024))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "search ") || strings.HasPrefix(line, "search\t") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				z := strings.TrimSuffix(fields[1], ".")
				if z != "" && z != "." {
					return z
				}
			}
		}
	}
	return ""
}

// allowHostList is the scan's addresses in order, so a sweep cut short leaves
// out the same ones every time.
func allowHostList(allow hostAllowlist) []string {
	out := make([]string, 0, len(allow))
	for h := range allow {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _ := netip.ParseAddr(a)
		y, _ := netip.ParseAddr(b)
		return x.Compare(y)
	})
	return out
}
