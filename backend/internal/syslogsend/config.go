package syslogsend

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The protocols the admin can choose.
const (
	ProtoUDP = "udp"
	ProtoTCP = "tcp"
	ProtoTLS = "tls"
)

// DefaultPort is the usual syslog port (UDP and TCP); DefaultTLSPort the
// usual one for syslog over TLS (RFC 5425).
const (
	DefaultPort    = 514
	DefaultTLSPort = 6514
)

// MaxPEMBytes caps the pasted certificate(s).
const MaxPEMBytes = 64 * 1024

// DialTimeout bounds one connection attempt (name lookup, connect and the
// TLS handshake); WriteTimeout one line's write.
const (
	DialTimeout  = 5 * time.Second
	WriteTimeout = 5 * time.Second
)

// Config is what the admin set in Settings › Global settings › Send logs to
// a syslog server.
type Config struct {
	Enabled  bool
	Host     string // a name or address, exactly as typed (trimmed)
	Port     int
	Protocol string // ProtoUDP, ProtoTCP or ProtoTLS
	MinLevel slog.Level
	CAPEM    string // certificate(s) to trust for TLS, pasted by the admin
}

// Target is host:port as HOPS connects to it ("192.168.1.5:514").
func (c Config) Target() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

// ProtocolName is how the protocol is written for people: UDP, TCP, TLS.
func ProtocolName(p string) string { return strings.ToUpper(p) }

// CheckHost checks a typed server name or address: a host name or an IP
// address only (no scheme, no port, no path, no spaces). Empty is allowed
// here (sending is off until one is typed: see CheckEnable).
func CheckHost(s string) error {
	if s != strings.TrimSpace(s) {
		return errors.New("Remove the spaces before or after the name.")
	}
	if s == "" {
		return nil
	}
	if strings.Contains(s, "://") || strings.Contains(s, "/") {
		return errors.New("Type only the server's name or address, like 192.168.1.5 (no http:// and no /).")
	}
	if len(s) > 253 {
		return errors.New("That name is too long: a server name has at most 253 characters.")
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	if strings.ContainsAny(s, "[]") {
		return errors.New("Type the address without brackets, like fd00::5.")
	}
	if strings.Contains(s, ":") {
		return errors.New("Type the port in Port, not after the name.")
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 {
			return errors.New("That isn't a server name or address. Type it like 192.168.1.5, or the server's name.")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return errors.New("That isn't a server name or address. Type it like 192.168.1.5, or the server's name.")
			}
		}
	}
	return nil
}

// ParseCerts reads the pasted certificate(s): empty is none; otherwise one or
// more PEM "CERTIFICATE" blocks and nothing else. A private key is refused
// (HOPS never needs, and must never store, the server's key).
func ParseCerts(s string) ([]*x509.Certificate, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	if len(s) > MaxPEMBytes {
		return nil, fmt.Errorf("That is too long for a certificate (at most %d KB).", MaxPEMBytes/1024)
	}
	rest := []byte(s)
	var out []*x509.Certificate
	for {
		// Only blank space may come before a block: pem.Decode would skip
		// text before or between blocks without a word.
		trimmed := strings.TrimSpace(string(rest))
		if trimmed == "" {
			break
		}
		if !strings.HasPrefix(trimmed, "-----BEGIN") {
			if len(out) == 0 {
				return nil, errors.New("That isn't a certificate. Paste the part from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.")
			}
			return nil, errors.New("There is other text after or between the certificates. Paste only certificates, each from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.")
		}
		var b *pem.Block
		b, rest = pem.Decode([]byte(trimmed))
		if b == nil {
			return nil, errors.New("HOPS couldn't read that certificate. Paste it again, from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.")
		}
		if strings.Contains(b.Type, "PRIVATE KEY") {
			return nil, errors.New("That is a private key. Never paste a private key here: paste the server's certificate, the part between -----BEGIN CERTIFICATE----- and -----END CERTIFICATE-----.")
		}
		if b.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("That holds a %q block, not a certificate. Paste only the part from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.", strings.ToLower(b.Type))
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, errors.New("HOPS couldn't read that certificate. Paste it again, from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.")
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("That isn't a certificate. Paste the part from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----.")
	}
	return out, nil
}

// CheckEnable is why sending can't be turned on with this server name ("" when
// it can).
func CheckEnable(host string) string {
	if strings.TrimSpace(host) == "" {
		return "Type the server's name or address in Server and save it first."
	}
	return ""
}

// Check is why this configuration can't send (for a test line), "" when it can.
func (c Config) Check() string {
	if why := CheckEnable(c.Host); why != "" {
		return why
	}
	if err := CheckHost(c.Host); err != nil {
		return err.Error()
	}
	if c.Port < 1 || c.Port > 65535 {
		return "Use a port from 1 to 65535."
	}
	switch c.Protocol {
	case ProtoUDP, ProtoTCP, ProtoTLS:
	default:
		return "Choose UDP, TCP or TLS."
	}
	if c.Protocol == ProtoTLS {
		if _, err := ParseCerts(c.CAPEM); err != nil {
			return err.Error()
		}
	}
	return ""
}

// host is the name or address as typed.
func (c Config) host() string { return c.Host }

// tlsConfig checks the server's certificate against this computer's trusted
// certificates plus the pasted ones, for the name typed in Server. A server
// that presents exactly a pasted certificate is trusted whatever name it is
// for (the admin trusted that very certificate). There is no way to switch
// checking off.
func (c Config) tlsConfig() (*tls.Config, error) {
	pinned, err := ParseCerts(c.CAPEM)
	if err != nil {
		return nil, err
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	for _, p := range pinned {
		roots.AddCert(p)
	}
	host := c.host()
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: host,
		// The standard check can't trust an exact pasted certificate issued for
		// another name, so the full check runs in VerifyConnection instead: the
		// chain to a trusted root and the name, or an exact pasted certificate.
		// Nothing is ever accepted unchecked.
		InsecureSkipVerify: true, // #nosec G402 -- verification is done in VerifyConnection (always)
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the server sent no certificate")
			}
			leaf := cs.PeerCertificates[0]
			for _, p := range pinned {
				if bytes.Equal(p.Raw, leaf.Raw) {
					return nil
				}
			}
			inter := x509.NewCertPool()
			for _, ic := range cs.PeerCertificates[1:] {
				inter.AddCert(ic)
			}
			_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: inter})
			return err
		},
	}, nil
}

// dial connects as the configuration says: a connected UDP socket, a TCP
// connection, or TCP with the TLS handshake done. Addresses go through the
// shared netguard policy (link-local, cloud metadata, multicast and reserved
// addresses are refused; this network and this computer are allowed).
func (c Config) dial(ctx context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()
	d := &netguard.Dialer{Timeout: DialTimeout, Lookup: testLookup}
	network := "tcp"
	if c.Protocol == ProtoUDP {
		network = "udp"
	}
	conn, err := d.DialContext(ctx, network, c.Target())
	if err != nil {
		return nil, err
	}
	if c.Protocol != ProtoTLS {
		return conn, nil
	}
	tc, err := c.tlsConfig()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	t := tls.Client(conn, tc)
	if err := t.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, &handshakeError{err: err}
	}
	return t, nil
}

// testLookup replaces name lookups in tests (nil: the system's resolver), so
// no test asks a real DNS server.
var testLookup netguard.LookupFunc

// handshakeError marks a failure after the connection was made, in TLS.
type handshakeError struct{ err error }

func (e *handshakeError) Error() string { return e.err.Error() }
func (e *handshakeError) Unwrap() error { return e.err }

// writeError marks a failure to send after connecting.
type writeError struct{ err error }

func (e *writeError) Error() string { return e.err.Error() }
func (e *writeError) Unwrap() error { return e.err }

// Reason is a failure in a few plain words, for "(nothing is listening at that address)": a failed connection in the
// shared phrase for its cause (plainerr's Net… words; review R27-2).
func Reason(err error) string {
	var dnsErr *net.DNSError
	var unknown x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var invalid x509.CertificateInvalidError
	var recErr tls.RecordHeaderError
	var ne net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, netguard.ErrBlocked):
		return "an address HOPS never sends to"
	case errors.As(err, &dnsErr):
		if dnsErr.IsNotFound {
			return plainerr.NetNameNotFound
		}
		return plainerr.NetNameNotLookedUp
	case errors.As(err, &unknown):
		return "its certificate isn't trusted"
	case errors.As(err, &hostErr):
		return "its certificate is for another name"
	case errors.As(err, &invalid):
		if invalid.Reason == x509.Expired {
			return "its certificate has expired or isn't valid yet"
		}
		return "its certificate isn't valid"
	case errors.As(err, &recErr):
		return "it didn't answer in TLS"
	case errors.Is(err, syscall.ECONNREFUSED):
		return plainerr.NetNothingListening
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return plainerr.NetCantReach
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "the server " + plainerr.NetCutOff
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "no answer within 5 seconds"
	}
	var he *handshakeError
	if errors.As(err, &he) {
		return "the TLS handshake failed"
	}
	// A cause HOPS has no phrase for: plain words, never the network library's (round 29); the sender's failure line
	// in HOPS's log carries them.
	return reasonUnknown
}

// reasonUnknown is Reason for a cause HOPS has no plain phrase for: the reader's side (review r28-29, R29-9); the
// technical words are in HOPS's log, which every sentence that says it points at.
const reasonUnknown = "an unexpected network fault"

// Describe is a failure in a sentence, with what to do where that helps:
// "Couldn't connect to 192.168.1.5:514: nothing is listening at that address."
func Describe(c Config, err error) string {
	target := c.Target()
	reason := Reason(err)
	var hostErr x509.HostnameError
	var dnsErr *net.DNSError
	var we *writeError
	var he *handshakeError
	switch {
	case errors.Is(err, netguard.ErrBlocked):
		return fmt.Sprintf("HOPS won't send to %s: it is (or its name points to) a link-local, cloud-metadata, multicast or reserved address. Use your syslog server's own address.", c.Host)
	case errors.As(err, &dnsErr):
		return fmt.Sprintf("Couldn't find the server %q: %s. Check the spelling in Server, or type its address (like 192.168.1.5).", c.Host, reason)
	case errors.As(err, &hostErr):
		return fmt.Sprintf("Connected to %s, but its certificate is for %s, not %s. Type the name the certificate is for in Server, or paste this server's certificate in Server certificate to trust it.",
			target, certNames(hostErr.Certificate), c.host())
	case reason == "its certificate isn't trusted":
		return fmt.Sprintf("Connected to %s, but HOPS doesn't trust its certificate: it isn't signed by anyone this computer trusts. Paste the server's certificate in Server certificate to trust it.", target)
	case reason == "its certificate has expired or isn't valid yet":
		return fmt.Sprintf("Connected to %s, but %s. Renew your syslog server's certificate (or check the clock of the "+
			"computer HOPS runs on), %s", target, reason, testAgain)
	case strings.HasPrefix(reason, "its certificate"):
		return fmt.Sprintf("Connected to %s, but %s. Paste the server's certificate in Server certificate to trust it, %s",
			target, reason, testAgain)
	case reason == "it didn't answer in TLS":
		return fmt.Sprintf("Connected to %s, but it didn't answer in TLS. Is that port plain TCP? Choose TCP, or the server's TLS port (usually 6514).", target)
	case errors.As(err, &he):
		return fmt.Sprintf("Connected to %s, but the TLS handshake failed. Check that the port is the server's TLS port (usually 6514). %s.", target, plainerr.LogsHaveReason)
	case errors.As(err, &we) && reason == reasonUnknown:
		// Review r30, R30-4: a cause HOPS has no phrase for gets a step and the pointer, as the couldn't-connect one does.
		return fmt.Sprintf("Connected to %s, but sending failed: %s. Check that the server is running, then click Send a "+
			"test line on Settings › Global settings. %s.", target, reason, plainerr.LogsHaveReason)
	case errors.As(err, &we):
		return fmt.Sprintf("Connected to %s, but sending failed: %s. Check that your syslog server is running and takes %s "+
			"on port %d, %s", target, reason, protoName(c), c.Port, testAgain)
	case reason == reasonUnknown:
		return fmt.Sprintf("Couldn't connect to %s. Check that Server and Port are your syslog server's, then click Send a test "+
			"line on Settings › Global settings. %s.", target, plainerr.LogsHaveReason)
	}
	// A cause with a plain phrase: what to check for it, then the test line (Task 4.3, R29: the cause alone said nothing
	// about what to do).
	next := ""
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		next = fmt.Sprintf("Check that your syslog server is running and takes %s on port %d, %s", protoName(c), c.Port, testAgain)
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		next = "Check that the computer at that address is switched on and connected, " + testAgain
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		next = fmt.Sprintf("Check that your syslog server takes %s on port %d, %s", protoName(c), c.Port, testAgain)
	case reason == "no answer within 5 seconds":
		next = fmt.Sprintf("Check that your syslog server is running and that nothing, such as a firewall, blocks port %d, %s",
			c.Port, testAgain)
	}
	if next == "" {
		return fmt.Sprintf("Couldn't connect to %s: %s.", target, reason)
	}
	return fmt.Sprintf("Couldn't connect to %s: %s. %s", target, reason, next)
}

// testAgain ends what to do about a failed connection: try again with the test line, where it is.
const testAgain = "then click Send a test line on Settings › Global settings."

// protoName is the protocol as Settings › Global settings names it (UDP, TCP, TLS).
func protoName(c Config) string { return strings.ToUpper(c.Protocol) }

func certNames(c *x509.Certificate) string {
	if c == nil {
		return "another name"
	}
	names := append([]string(nil), c.DNSNames...)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) == 0 && c.Subject.CommonName != "" {
		names = append(names, c.Subject.CommonName)
	}
	if len(names) == 0 {
		return "no name"
	}
	if len(names) > 3 {
		names = append(names[:3], "…")
	}
	return strings.Join(names, ", ")
}
