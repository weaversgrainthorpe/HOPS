package syslogsend

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// ---- helpers ----

// record logs one line through a real logbuf handler and returns the
// buffered record (with its level), as the sink would get it.
func record(t *testing.T, level slog.Level, msg string, args ...any) logbuf.Record {
	t.Helper()
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	buf := logbuf.New(10, time.Now())
	l := slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), buf, lv))
	l.Log(context.Background(), level, msg, args...)
	recs := buf.Snapshot().Records
	if len(recs) != 1 {
		t.Fatalf("got %d records", len(recs))
	}
	return recs[0]
}

func fastSender(host string) *Sender {
	s := New(host)
	s.backoffMin = 10 * time.Millisecond
	s.backoffMax = 40 * time.Millisecond
	return s
}

// readFrame reads one RFC 6587 octet-counted frame.
func readFrame(r *bufio.Reader) (string, error) {
	n, err := r.ReadString(' ')
	if err != nil {
		return "", err
	}
	size, err := strconv.Atoi(strings.TrimSuffix(n, " "))
	if err != nil {
		return "", fmt.Errorf("bad length %q", n)
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return string(b), nil
}

// tcpCollector accepts connections on l and sends each frame to lines.
func tcpCollector(t *testing.T, l net.Listener) chan string {
	t.Helper()
	lines := make(chan string, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					f, err := readFrame(r)
					if err != nil {
						return
					}
					lines <- f
				}
			}(c)
		}
	}()
	return lines
}

func expectLine(t *testing.T, lines chan string, contains string) string {
	t.Helper()
	select {
	case l := <-lines:
		if !strings.Contains(l, contains) {
			t.Fatalf("line %q lacks %q", l, contains)
		}
		return l
	case <-time.After(5 * time.Second):
		t.Fatalf("no line with %q arrived", contains)
	}
	return ""
}

func portOf(addr net.Addr) int {
	_, p, _ := net.SplitHostPort(addr.String())
	n, _ := strconv.Atoi(p)
	return n
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// selfSigned makes a self-signed certificate for 127.0.0.1 (and the names given).
func selfSigned(t *testing.T, names ...string) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "syslog test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              names,
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	if len(names) == 0 {
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pemText
}

// ---- format ----

func TestSeverityMapping(t *testing.T) {
	cases := map[slog.Level]int{
		slog.LevelDebug: 7, slog.LevelDebug - 4: 7, slog.LevelInfo: 6, slog.LevelInfo + 2: 6,
		slog.LevelWarn: 4, slog.LevelError: 3, slog.LevelError + 4: 3,
	}
	for l, want := range cases {
		if got := Severity(l); got != want {
			t.Errorf("Severity(%v) = %d, want %d", l, got, want)
		}
	}
}

var rfc5424 = regexp.MustCompile(`^<(\d{1,3})>1 (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z) (\S+) hops (\d+) - - (.*)$`)

func TestRFC5424Line(t *testing.T) {
	at := time.Date(2026, 11, 22, 5, 52, 24, 123456789, time.FixedZone("x", 3600))
	r := record(t, slog.LevelWarn, "status check failed", "tile", "nas", "error", "dial tcp: refused", "empty", "")
	line := string(Line(at, Severity(r.SlogLevel()), "my host\n", 4242, Message(r), MaxLineBytes))
	m := rfc5424.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("not RFC 5424: %q", line)
	}
	if m[1] != strconv.Itoa(Facility*8+SevWarning) || m[1] != "28" {
		t.Errorf("PRI = %s, want 28 (daemon.warning)", m[1])
	}
	if m[2] != "2026-11-22T04:52:24.123Z" {
		t.Errorf("timestamp = %s", m[2])
	}
	if m[3] != "myhost" {
		t.Errorf("hostname = %q (spaces and control characters removed)", m[3])
	}
	if m[4] != "4242" {
		t.Errorf("procid = %s", m[4])
	}
	if want := `status check failed tile=nas error="dial tcp: refused" empty=""`; m[5] != want {
		t.Errorf("msg = %q, want %q", m[5], want)
	}
	if got := Hostname(""); got != "-" {
		t.Errorf("empty hostname = %q, want -", got)
	}
}

func TestMessageStaysOnOneLine(t *testing.T) {
	r := record(t, slog.LevelError, "panic:\nstack", "trace", "a\nb")
	msg := Message(r)
	if strings.ContainsAny(msg, "\r\n") {
		t.Fatalf("message has a line break: %q", msg)
	}
	if msg != `panic:\nstack trace="a\nb"` {
		t.Fatalf("msg = %q", msg)
	}
}

func TestLongLinesAreCutVisibly(t *testing.T) {
	long := strings.Repeat("é", 5000) // 10000 bytes
	line := Line(time.Now(), SevInfo, "h", 1, long, MaxLineBytes)
	if len(line) > MaxLineBytes {
		t.Fatalf("line is %d bytes", len(line))
	}
	if !bytes.HasSuffix(line, []byte("… [cut]")) || !strings.HasPrefix(string(line), "<30>1 ") {
		t.Fatalf("cut line: %q…", line[:40])
	}
	if u := recut(line, MaxUDPBytes); len(u) > MaxUDPBytes || !bytes.HasSuffix(u, []byte("… [cut]")) {
		t.Fatalf("UDP recut is %d bytes", len(u))
	}
	for _, b := range [][]byte{line, recut(line, MaxUDPBytes)} {
		if !strings.Contains(string(b), "é… [cut]") {
			t.Fatal("cut in the middle of a character")
		}
	}
}

func TestOctetCountingFrame(t *testing.T) {
	line := []byte("<30>1 - - hops 1 - - héllo")
	f := Frame(line)
	want := strconv.Itoa(len(line)) + " " + string(line)
	if string(f) != want {
		t.Fatalf("frame = %q, want %q", f, want)
	}
	got, err := readFrame(bufio.NewReader(bytes.NewReader(append(f, Frame([]byte("x"))...))))
	if err != nil || got != string(line) {
		t.Fatalf("read back %q, %v", got, err)
	}
}

// ---- settings checks ----

func TestCheckHost(t *testing.T) {
	ok := []string{"", "192.168.1.5", "syslog.example.lan", "fd00::5", "log_host", "a-b.c"}
	for _, h := range ok {
		if err := CheckHost(h); err != nil {
			t.Errorf("CheckHost(%q) = %v", h, err)
		}
	}
	bad := map[string]string{
		" 192.168.1.5":           "spaces",
		"udp://192.168.1.5":      "no http://",
		"192.168.1.5:514":        "Port",
		"192.168.1.5/24":         "no http://",
		"two words":              "isn't a server name",
		"[fd00::5]":              "brackets",
		strings.Repeat("a", 254): "too long",
		"a..b":                   "isn't a server name",
	}
	for h, want := range bad {
		err := CheckHost(h)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("CheckHost(%q) = %v, want it to say %q", h, err, want)
		}
	}
}

func TestParseCerts(t *testing.T) {
	_, pemText := selfSigned(t)
	if cs, err := ParseCerts(pemText); err != nil || len(cs) != 1 {
		t.Fatalf("one cert: %v %d", err, len(cs))
	}
	if cs, err := ParseCerts(pemText + pemText); err != nil || len(cs) != 2 {
		t.Fatalf("two certs: %v %d", err, len(cs))
	}
	if cs, err := ParseCerts("  \n"); err != nil || cs != nil {
		t.Fatalf("empty: %v", err)
	}
	refused := map[string]string{
		"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n":       "private key",
		"-----BEGIN EC PRIVATE KEY-----\nAAAA\n-----END EC PRIVATE KEY-----\n": "private key",
		"hello":                         "isn't a certificate",
		pemText + "trailing":            "other text after or between",
		pemText + "between\n" + pemText: "other text after or between",
		"hello\n" + pemText:             "isn't a certificate",
		"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n": "couldn't read",
		strings.Repeat("x", MaxPEMBytes+1):                               "too long",
	}
	for in, want := range refused {
		if _, err := ParseCerts(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseCerts(%.30q) = %v, want %q", in, err, want)
		}
	}
}

func TestConfigCheck(t *testing.T) {
	base := Config{Enabled: true, Host: "192.168.1.5", Port: 514, Protocol: ProtoUDP}
	if why := base.Check(); why != "" {
		t.Fatalf("valid config refused: %s", why)
	}
	cases := []struct {
		mod  func(*Config)
		want string
	}{
		{func(c *Config) { c.Host = "" }, "Type the server's name"},
		{func(c *Config) { c.Port = 0 }, "1 to 65535"},
		{func(c *Config) { c.Port = 65536 }, "1 to 65535"},
		{func(c *Config) { c.Protocol = "smtp" }, "UDP, TCP or TLS"},
		{func(c *Config) { c.Protocol = ProtoTLS; c.CAPEM = "junk" }, "isn't a certificate"},
	}
	for _, tc := range cases {
		c := base
		tc.mod(&c)
		if why := c.Check(); !strings.Contains(why, tc.want) {
			t.Errorf("Check = %q, want %q", why, tc.want)
		}
	}
}

// ---- sending ----

func TestNothingIsSentWhenOff(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lines := tcpCollector(t, l)
	s := fastSender("h")
	s.Start()
	defer s.Stop()
	// Never turned on: nothing is queued.
	s.Enqueue(record(t, slog.LevelError, "never sent"))
	// Settings saved but Off: still nothing.
	s.Apply(Config{Enabled: false, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelError, "never sent"))
	if st := s.Status(); st.Waiting != 0 || st.Enabled || st.Target != "" {
		t.Fatalf("off sender queued or reports a target: %+v", st)
	}
	select {
	case l := <-lines:
		t.Fatalf("a line was sent while Off: %q", l)
	case <-time.After(200 * time.Millisecond):
	}
	// Turned on, then Off again: the queue is emptied.
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 1, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelError, "queued"))
	s.Apply(Config{Enabled: false, Host: "127.0.0.1", Port: 1, Protocol: ProtoTCP})
	if st := s.Status(); st.Waiting != 0 {
		t.Fatalf("turning off kept %d lines", st.Waiting)
	}
}

func TestSendsOverUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(pc.LocalAddr()), Protocol: ProtoUDP, MinLevel: slog.LevelInfo})
	s.Enqueue(record(t, slog.LevelDebug, "below the lowest level")) // not sent
	s.Enqueue(record(t, slog.LevelInfo, "hello udp", "k", "v"))
	_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := make([]byte, 4096)
	n, _, err := pc.ReadFrom(b)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b[:n])
	if m := rfc5424.FindStringSubmatch(got); m == nil || m[5] != "hello udp k=v" || m[1] != "30" || m[3] != "box" {
		t.Fatalf("datagram %q (one line, no framing)", got)
	}
	eventually(t, "last sent recorded", func() bool { return !s.Status().LastSent.IsZero() })
}

func TestSendsOverTCPWithOctetCounting(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lines := tcpCollector(t, l)
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	for i := 0; i < 3; i++ {
		s.Enqueue(record(t, slog.LevelWarn, fmt.Sprintf("line %d", i), "multi", "a\nb"))
	}
	for i := 0; i < 3; i++ {
		l := expectLine(t, lines, fmt.Sprintf("line %d", i))
		if !strings.HasPrefix(l, "<28>1 ") {
			t.Fatalf("line %q", l)
		}
	}
	st := s.Status()
	if st.Failing() || st.Target != net.JoinHostPort("127.0.0.1", strconv.Itoa(portOf(l.Addr()))) || st.Protocol != "tcp" {
		t.Fatalf("status %+v", st)
	}
}

// tlsListener serves TLS with cert on 127.0.0.1 and collects frames.
func tlsListener(t *testing.T, cert tls.Certificate) (net.Listener, chan string) {
	t.Helper()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					f, err := readFrame(r)
					if err != nil {
						return
					}
					lines <- f
				}
			}(c)
		}
	}()
	return l, lines
}

func TestTLSSelfSignedRefusedWithoutThePastedCertificateAcceptedWithIt(t *testing.T) {
	cert, pemText := selfSigned(t)
	l, lines := tlsListener(t, cert)
	defer l.Close()
	cfg := Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTLS, MinLevel: slog.LevelDebug}

	res := SendTest(context.Background(), cfg, "box")
	if res.OK || !strings.Contains(res.Text, "doesn't trust its certificate") || !strings.Contains(res.Text, "Server certificate") {
		t.Fatalf("untrusted: %+v", res)
	}
	// Another certificate pasted: still refused.
	_, otherPEM := selfSigned(t)
	cfg.CAPEM = otherPEM
	if res := SendTest(context.Background(), cfg, "box"); res.OK {
		t.Fatalf("a different pasted certificate was accepted: %+v", res)
	}
	// The server's own certificate pasted: accepted, and the line arrives.
	cfg.CAPEM = pemText
	if res := SendTest(context.Background(), cfg, "box"); !res.OK || !strings.Contains(res.Text, "(TLS)") {
		t.Fatalf("trusted: %+v", res)
	}
	expectLine(t, lines, TestMessage)

	// And the running sender uses it too.
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(cfg)
	s.Enqueue(record(t, slog.LevelError, "over tls"))
	if got := expectLine(t, lines, "over tls"); !strings.HasPrefix(got, "<27>1 ") {
		t.Fatalf("line %q", got)
	}
}

func TestTLSNameMismatchSaysSoUnlessPinned(t *testing.T) {
	// A server certificate for syslog.example.lan, signed by a CA the admin
	// pastes: reached as 127.0.0.1, the name doesn't match and it is refused
	// in words. Pasting the server's own certificate instead trusts exactly it.
	caCert, caPEM := selfSigned(t, "Homelab CA")
	ca, _ := x509.ParseCertificate(caCert.Certificate[0])
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano() + 1),
		Subject:      pkix.Name{CommonName: "syslog"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"syslog.example.lan"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caCert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	l, _ := tlsListener(t, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})
	defer l.Close()
	cfg := Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTLS, CAPEM: caPEM}
	res := SendTest(context.Background(), cfg, "box")
	if res.OK || !strings.Contains(res.Text, "its certificate is for syslog.example.lan, not 127.0.0.1") {
		t.Fatalf("name mismatch: %+v", res)
	}
	cfg.CAPEM = leafPEM
	if res := SendTest(context.Background(), cfg, "box"); !res.OK {
		t.Fatalf("pinned certificate refused: %+v", res)
	}
}

func TestHostnameErrorWords(t *testing.T) {
	cert, _ := selfSigned(t, "syslog.example.lan")
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	cfg := Config{Host: "192.168.1.5", Port: 6514, Protocol: ProtoTLS}
	got := Describe(cfg, &handshakeError{err: x509.HostnameError{Certificate: leaf, Host: "192.168.1.5"}})
	if !strings.Contains(got, "certificate is for syslog.example.lan, not 192.168.1.5") {
		t.Fatalf("%q", got)
	}
}

func TestReconnectsAfterTheServerComesBack(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(l.Addr())
	l.Close() // the server is down

	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: port, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "while down 1"))
	s.Enqueue(record(t, slog.LevelInfo, "while down 2"))
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	st := s.Status()
	if st.Reason != "nothing is listening at that address" || st.Waiting != 2 ||
		st.Detail != fmt.Sprintf("Couldn't connect to 127.0.0.1:%d: nothing is listening at that address. Check that your "+
			"syslog server is running and takes TCP on port %d, then click Send a test line on Settings › Global settings.", port, port) {
		t.Fatalf("failing status %+v", st)
	}

	// The server comes back on the same port.
	l2, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Skipf("port %d was taken meanwhile: %v", port, err)
	}
	defer l2.Close()
	lines := tcpCollector(t, l2)
	expectLine(t, lines, "while down 1")
	expectLine(t, lines, "while down 2")
	eventually(t, "recovered", func() bool { st := s.Status(); return !st.Failing() && !st.LastSent.IsZero() && st.Waiting == 0 })
}

func TestQueueIsBoundedAndCountsDropped(t *testing.T) {
	s := New("box") // not started: nothing drains the queue
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 1, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	r := record(t, slog.LevelInfo, "x")
	for i := 0; i < QueueSize+35; i++ {
		r.Message = fmt.Sprintf("line %d", i)
		s.Enqueue(r)
	}
	st := s.Status()
	if st.Waiting != QueueSize || st.Dropped != 35 {
		t.Fatalf("waiting %d dropped %d, want %d and 35", st.Waiting, st.Dropped, QueueSize)
	}
	// The oldest were dropped: the first waiting line is line 35.
	it, _, _, _ := s.peek()
	if !strings.Contains(string(it.line), "line 35") {
		t.Fatalf("oldest waiting = %q", it.line)
	}
	// A new destination starts afresh: nothing is said about the old one.
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 2, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	if st := s.Status(); st.Dropped != 0 {
		t.Fatalf("dropped kept across a change of server: %+v", st)
	}
}

func TestEnqueueNeverBlocksWhileTheServerHangs(t *testing.T) {
	// A server that accepts and never reads: writes eventually stall; the
	// logging side must not.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	r := record(t, slog.LevelInfo, strings.Repeat("x", 4000))
	start := time.Now()
	for i := 0; i < 20000; i++ {
		s.Enqueue(r)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("20000 enqueues took %s", d)
	}
	if st := s.Status(); st.Waiting > QueueSize {
		t.Fatalf("queue grew to %d", st.Waiting)
	}
}

func TestNoSelfLoop(t *testing.T) {
	// The process logger tees into a buffer whose sink is the sender, as in
	// HOPS. The sender's own failure is logged locally but never queued.
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	buf := logbuf.New(100, time.Now())
	old := slog.Default()
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), buf, lv)))
	defer slog.SetDefault(old)

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := portOf(l.Addr())
	l.Close()
	s := fastSender("box")
	buf.SetSink(s.Enqueue)
	defer buf.SetSink(nil)
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: port, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	slog.Info("an ordinary line")
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	eventually(t, "the failure logged locally", func() bool {
		for _, r := range buf.Snapshot().Records {
			if strings.HasPrefix(r.Message, "syslog: can't send") {
				return true
			}
		}
		return false
	})
	time.Sleep(100 * time.Millisecond) // several retries
	if st := s.Status(); st.Waiting != 1 {
		t.Fatalf("waiting = %d: the sender queued its own lines", st.Waiting)
	}
	it, _, _, _ := s.peek()
	if !strings.Contains(string(it.line), "an ordinary line") {
		t.Fatalf("queued %q", it.line)
	}
	// Logged once per failure, not once per retry.
	n := 0
	for _, r := range buf.Snapshot().Records {
		if strings.HasPrefix(r.Message, "syslog: can't send") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the failure was logged %d times", n)
	}
}

func TestTestLineResultMessages(t *testing.T) {
	ctx := context.Background()
	// TCP: nothing listening.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := portOf(l.Addr())
	l.Close()
	res := SendTest(ctx, Config{Host: "127.0.0.1", Port: port, Protocol: ProtoTCP}, "box")
	if want := fmt.Sprintf("Couldn't connect to 127.0.0.1:%d: nothing is listening at that address. Check that your "+
		"syslog server is running and takes TCP on port %d, then click Send a test line on Settings › Global settings.", port, port); res.OK || res.Text != want {
		t.Fatalf("refused: %+v, want %q", res, want)
	}
	// TCP: listening.
	l2, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l2.Close()
	lines := tcpCollector(t, l2)
	res = SendTest(ctx, Config{Host: "127.0.0.1", Port: portOf(l2.Addr()), Protocol: ProtoTCP}, "box")
	if !res.OK || !strings.HasPrefix(res.Text, "Sent a test line to 127.0.0.1:") || !strings.Contains(res.Text, "(TCP)") {
		t.Fatalf("sent: %+v", res)
	}
	expectLine(t, lines, TestMessage)
	// UDP: listening: sent, but can't be confirmed.
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	defer pc.Close()
	res = SendTest(ctx, Config{Host: "127.0.0.1", Port: portOf(pc.LocalAddr()), Protocol: ProtoUDP}, "box")
	if !res.OK || !strings.Contains(res.Text, "UDP can't tell whether it arrived") {
		t.Fatalf("udp: %+v", res)
	}
	// UDP: nothing listening: this computer says refused.
	pc2, _ := net.ListenPacket("udp", "127.0.0.1:0")
	uport := portOf(pc2.LocalAddr())
	pc2.Close()
	res = SendTest(ctx, Config{Host: "127.0.0.1", Port: uport, Protocol: ProtoUDP}, "box")
	if res.OK || !strings.Contains(res.Text, "nothing is listening at that address") {
		t.Fatalf("udp refused: %+v", res)
	}
	// TLS port that speaks plain TCP.
	res = SendTest(ctx, Config{Host: "127.0.0.1", Port: portOf(l2.Addr()), Protocol: ProtoTLS}, "box")
	if res.OK {
		t.Fatalf("plain TCP accepted as TLS: %+v", res)
	}
	// An address HOPS never sends to (refused before any packet).
	res = SendTest(ctx, Config{Host: "169.254.169.254", Port: 514, Protocol: ProtoUDP}, "box")
	if want := "HOPS won't send to 169.254.169.254: it never contacts this kind of address, for safety. Type your syslog server's own address in Server."; res.OK || res.Text != want {
		t.Fatalf("blocked: %+v", res)
	}
	// A name that doesn't exist (no real DNS asked).
	testLookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	defer func() { testLookup = nil }()
	res = SendTest(ctx, Config{Host: "nothere.example.lan", Port: 514, Protocol: ProtoTCP}, "box")
	if res.OK || res.Text != `Couldn't find the server "nothere.example.lan": the name couldn't be found. Check the spelling in Server, or type its address (like 192.168.1.5).` {
		t.Fatalf("dns: %+v", res)
	}
	// Not set up.
	res = SendTest(ctx, Config{Port: 514, Protocol: ProtoTCP}, "box")
	if res.OK || !strings.Contains(res.Text, "Type the server's name or address in Server") {
		t.Fatalf("empty: %+v", res)
	}
}

func TestConcurrentEnqueueAndApply(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		b := make([]byte, 4096)
		for {
			if _, _, err := pc.ReadFrom(b); err != nil {
				return
			}
		}
	}()
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	r := record(t, slog.LevelInfo, "x")
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				s.Enqueue(r)
				_ = s.Status()
			}
		}()
	}
	for i := 0; i < 50; i++ {
		s.Apply(Config{Enabled: i%2 == 0, Host: "127.0.0.1", Port: portOf(pc.LocalAddr()), Protocol: ProtoUDP})
	}
	wg.Wait()
}
