package syslogsend

import (
	"bufio"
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
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// Fix round 1: the ways a line could go missing without a word.

// localLog makes the default logger tee into a fresh buffer (as in HOPS) and
// returns it; the sender's own lines land there.
func localLog(t *testing.T) *logbuf.Buffer {
	t.Helper()
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	buf := logbuf.New(500, time.Now())
	old := slog.Default()
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), buf, lv)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func countMessages(buf *logbuf.Buffer, prefix string) int {
	n := 0
	for _, r := range buf.Snapshot().Records {
		if strings.HasPrefix(r.Message, prefix) {
			n++
		}
	}
	return n
}

func closedUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portOf(pc.LocalAddr())
	pc.Close()
	return port
}

func TestUDPToADownServerStaysFailingAndSaysSoOnce(t *testing.T) {
	buf := localLog(t)
	s := fastSender("box")
	s.Start()
	defer s.StopWithin(50 * time.Millisecond)
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: closedUDPPort(t), Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	for i := 0; i < 20; i++ {
		s.Enqueue(record(t, slog.LevelInfo, fmt.Sprintf("into the void %d", i)))
	}
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	// For a while: never "sending fine" while the server refuses, whatever
	// the writes in between seem to do.
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if st := s.Status(); !st.Failing() {
			t.Fatalf("a down UDP server shown as working: %+v", st)
		}
		time.Sleep(5 * time.Millisecond)
	}
	st := s.Status()
	if st.Reason != "nothing is listening at that address" || st.MaybeLost == 0 {
		t.Fatalf("status %+v: the lines that seemed to go must be counted as maybe lost", st)
	}
	if n := countMessages(buf, "syslog: can't send"); n != 1 {
		t.Fatalf("the failure was logged %d times, want once", n)
	}
	if n := countMessages(buf, "syslog: sending log lines again"); n != 0 {
		t.Fatalf("said 'again' %d times while the server was down", n)
	}
}

// deadSocket is a UDP socket whose own address has gone: every write fails with err.
type deadSocket struct {
	net.Conn
	err error
}

func (d deadSocket) Write([]byte) (int, error) {
	return 0, &net.OpError{Op: "write", Net: "udp", Err: d.err}
}

// udpWithFirstSocketFailing sends 1 line over UDP to a server that listens, through a first socket whose every write
// fails with err (each later one works), and is how many sockets were made after wait, and the lines that arrived.
func udpWithFirstSocketFailing(t *testing.T, err error, wait func(lines chan string, dials *atomic.Int32)) {
	t.Helper()
	localLog(t)
	pc, lerr := net.ListenPacket("udp", "127.0.0.1:0")
	if lerr != nil {
		t.Fatal(lerr)
	}
	defer pc.Close()
	lines := make(chan string, 10)
	go func() {
		b := make([]byte, 4096)
		for {
			n, _, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			lines <- string(b[:n])
		}
	}()
	s := fastSender("box")
	var dials atomic.Int32
	s.dial = func(c Config, ctx context.Context) (net.Conn, error) {
		conn, derr := c.dial(ctx)
		if derr == nil && dials.Add(1) == 1 {
			return deadSocket{conn, err}, nil
		}
		return conn, derr
	}
	s.Start()
	defer s.StopWithin(50 * time.Millisecond)
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(pc.LocalAddr()), Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "after the network change"))
	wait(lines, &dials)
}

// HOPS's own computer got another address, so its UDP socket, tied to the old one, can never send again: HOPS makes a
// new one, and the waiting line goes (A19-3).
func TestUDPSendsAgainAfterItsSocketStopsWorking(t *testing.T) {
	udpWithFirstSocketFailing(t, syscall.EINVAL, func(lines chan string, _ *atomic.Int32) {
		expectLine(t, lines, "after the network change")
	})
}

// A refusal is about an earlier line, not the socket: the same one is kept.
func TestUDPKeepsItsSocketAfterARefusal(t *testing.T) {
	udpWithFirstSocketFailing(t, syscall.ECONNREFUSED, func(lines chan string, dials *atomic.Int32) {
		select {
		case l := <-lines:
			t.Errorf("a line went through a new socket: %q", l)
		case <-time.After(300 * time.Millisecond):
		}
		if n := dials.Load(); n != 1 {
			t.Errorf("%d sockets, want the first one kept", n)
		}
	})
}

// udpLines is a UDP server at addr, and the lines that reach it.
func udpLines(t *testing.T, addr string) (port int, lines chan string) {
	t.Helper()
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	lines = make(chan string, 10)
	go func() {
		b := make([]byte, 4096)
		for {
			n, _, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			lines <- string(b[:n])
		}
	}()
	return portOf(pc.LocalAddr()), lines
}

// The syslog server's name gets another address (its router gave it one): UDP says nothing, so HOPS looks the name up again
// once its socket is 10 minutes old, and its lines go to the new one (R19-4).
func TestUDPFollowsTheServersNameToItsNewAddress(t *testing.T) {
	localLog(t)
	port, before := udpLines(t, "127.0.0.1:0")
	_, after := udpLines(t, net.JoinHostPort("127.0.0.2", strconv.Itoa(port)))
	var addr, now atomic.Value
	addr.Store("127.0.0.1")
	now.Store(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	testLookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(addr.Load().(string))}, nil
	}
	defer func() { testLookup = nil }()
	s := fastSender("box")
	s.now = func() time.Time { return now.Load().(time.Time) }
	s.Start()
	defer s.StopWithin(50 * time.Millisecond)
	s.Apply(Config{Enabled: true, Host: "syslog.example.lan", Port: port, Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "at its first address"))
	expectLine(t, before, "at its first address")
	addr.Store("127.0.0.2")
	now.Store(now.Load().(time.Time).Add(UDPRenew - time.Second))
	s.Enqueue(record(t, slog.LevelInfo, "socket not old yet"))
	expectLine(t, before, "socket not old yet")
	now.Store(now.Load().(time.Time).Add(time.Second))
	s.Enqueue(record(t, slog.LevelInfo, "at its new address"))
	expectLine(t, after, "at its new address")
	if st := s.Status(); st.Failing() {
		t.Errorf("status %+v", st)
	}
}

// refusedSocket is a UDP socket in which the refusal of the last line waits to be read.
type refusedSocket struct {
	net.Conn
	err error
}

func (c refusedSocket) Read([]byte) (int, error) {
	return 0, &net.OpError{Op: "read", Net: "udp", Err: c.err}
}

// A line logged less often than every 10 minutes: the refusal of the last one waits in the old socket, and is still said when
// that socket is replaced. Windows says it as "connection reset" (R21-6).
func TestUDPRefusalIsSaidBeforeTheSocketIsReplaced(t *testing.T) {
	for _, refused := range []error{syscall.ECONNREFUSED, syscall.ECONNRESET} {
		t.Run(refused.Error(), func(t *testing.T) { refusalSaidBeforeReplacing(t, refused) })
	}
}

func refusalSaidBeforeReplacing(t *testing.T, refused error) {
	localLog(t)
	var now atomic.Value
	now.Store(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	s := fastSender("box")
	s.now = func() time.Time { return now.Load().(time.Time) }
	s.dial = func(c Config, ctx context.Context) (net.Conn, error) {
		conn, err := c.dial(ctx)
		return refusedSocket{conn, refused}, err
	}
	s.Start()
	defer s.StopWithin(50 * time.Millisecond)
	port, _ := udpLines(t, "127.0.0.1:0")
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: port, Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "refused"))
	eventually(t, "sent", func() bool { return !s.Status().LastSent.IsZero() })
	now.Store(now.Load().(time.Time).Add(UDPRenew))
	s.Enqueue(record(t, slog.LevelInfo, "10 minutes later"))
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	if st := s.Status(); st.Reason != "nothing is listening at that address" {
		t.Errorf("status %+v", st)
	}
}

// downSocket is a UDP socket whose server can be down. That nothing listens where a line went is said once: by the next read, as
// "connection reset" (Windows, where every write works), or by the next write, as "connection refused" (a refusal that came too
// late for the read).
type downSocket struct {
	net.Conn // for the deadlines; nothing is written to it
	byWrite  bool
	mu       sync.Mutex
	down     bool // nothing listens there
	refused  bool // of the last line, not said yet
	written  []string
}

func (c *downSocket) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byWrite && c.refused {
		c.refused = false
		return 0, &net.OpError{Op: "write", Net: "udp", Err: syscall.ECONNREFUSED}
	}
	c.written = append(c.written, string(b))
	c.refused = c.refused || c.down
	return len(b), nil
}

func (c *downSocket) Read([]byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byWrite || !c.refused {
		return 0, os.ErrDeadlineExceeded
	}
	c.refused = false
	return 0, &net.OpError{Op: "read", Net: "udp", Err: syscall.ECONNRESET}
}

func (c *downSocket) Close() error { return nil } // HOPS makes a new socket every 10 minutes: it is this one again

func (c *downSocket) setDown(down bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down = down
}

// A UDP log server that is down, with HOPS's own waits (synctest's clock moves while HOPS waits): it is shown as failing from the
// second line on, all the time, and never said to work again before it is back. Each line goes out once (R22-1, R40-1).
func TestUDPDownServerStaysFailing(t *testing.T) {
	for _, byWrite := range []bool{false, true} {
		for _, every := range []time.Duration{10 * time.Second, 30 * time.Second, time.Minute} {
			said := "read"
			if byWrite {
				said = "write"
			}
			t.Run(fmt.Sprintf("said by the next %s, a line every %s", said, every), func(t *testing.T) {
				buf := localLog(t)
				synctest.Test(t, func(t *testing.T) { downServerStaysFailing(t, buf, byWrite, every) })
			})
		}
	}
}

func downServerStaysFailing(t *testing.T, buf *logbuf.Buffer, byWrite bool, every time.Duration) {
	pipe, other := net.Pipe()
	defer pipe.Close()
	defer other.Close()
	socket := &downSocket{Conn: pipe, byWrite: byWrite, down: true}
	s := New("box")
	s.dial = func(Config, context.Context) (net.Conn, error) { return socket, nil }
	s.Start()
	defer s.StopWithin(time.Second)
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 514, Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	second := time.NewTicker(time.Second) // of synctest's clock: no real time passes
	defer second.Stop()
	n, checks, working := 0, 0, 0
	send := func() {
		t.Helper()
		s.Enqueue(record(t, slog.LevelInfo, fmt.Sprintf("line %d.", n)))
		n++
		for range every / time.Second {
			synctest.Wait()
			checks++
			if st := s.Status(); !st.Failing() || st.Reason != "nothing is listening at that address" {
				working++
			}
			<-second.C
		}
	}
	send() // nothing can say yet that nobody got it
	checks, working = 0, 0
	for n < 60 {
		send()
	}
	if working != 0 {
		t.Errorf("a down server is shown as working %d of %d times", working, checks)
	}
	if warned, again := countMessages(buf, "syslog: can't send"), countMessages(buf, "syslog: sending log lines again"); warned != 1 || again != 0 {
		t.Errorf("said %d times that it can't send and %d times that it sends again, want 1 and 0", warned, again)
	}
	socket.setDown(false)
	send() // the refusal of the line before it is still said
	send()
	if st := s.Status(); st.Failing() || st.Waiting != 0 {
		t.Errorf("a server that is back is still shown as failing: %+v", st)
	}
	if again := countMessages(buf, "syslog: sending log lines again"); again != 1 {
		t.Errorf("said %d times that it sends again, want 1", again)
	}
	socket.mu.Lock()
	defer socket.mu.Unlock()
	if len(socket.written) != n {
		t.Errorf("%d lines went out, want each of the %d once", len(socket.written), n)
	}
	for i, line := range socket.written {
		if !strings.Contains(line, fmt.Sprintf("line %d.", i)) {
			t.Errorf("line %d went out as %q", i, line)
		}
	}
}

func TestUDPRecoversOnlyAfterAQuietTime(t *testing.T) {
	buf := localLog(t)
	port := closedUDPPort(t)
	s := fastSender("box")
	s.udpQuiet = 150 * time.Millisecond
	s.Start()
	defer s.StopWithin(50 * time.Millisecond)
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: port, Protocol: ProtoUDP, MinLevel: slog.LevelDebug})
	for i := 0; i < 5; i++ {
		s.Enqueue(record(t, slog.LevelInfo, "while down"))
	}
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	pc, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Skipf("port taken meanwhile: %v", err)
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
	// Lines keep coming (as HOPS logs); once none is refused for the quiet time, it is working again.
	stopFeed := make(chan struct{})
	defer close(stopFeed)
	go func() {
		for {
			select {
			case <-stopFeed:
				return
			case <-time.After(20 * time.Millisecond):
				s.Enqueue(record(t, slog.LevelInfo, "after"))
			}
		}
	}()
	eventually(t, "recovered", func() bool { return !s.Status().Failing() })
	eventually(t, "said once", func() bool { return countMessages(buf, "syslog: sending log lines again") == 1 })
}

func TestTCPLineAfterTheServerClosedIsSentAgainNotLost(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lines := make(chan string, 10)
	conns := 0
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns++
			first := conns == 1
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					f, err := readFrame(r)
					if err != nil {
						return
					}
					lines <- f
					if first {
						return // the server restarts: closes this connection after one line
					}
				}
			}(c)
		}
	}()
	s := fastSender("box")
	s.Start()
	defer s.Stop()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "before the restart"))
	expectLine(t, lines, "before the restart")
	time.Sleep(50 * time.Millisecond) // HOPS idle; the server's close arrives
	s.Enqueue(record(t, slog.LevelInfo, "after the restart"))
	expectLine(t, lines, "after the restart")
}

func TestBackfillQueuesStartUpLinesOnlyWhenOn(t *testing.T) {
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	buf := logbuf.New(3, time.Now())
	l := slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), buf, lv))
	for i := 0; i < 5; i++ { // 5 lines into 3 places: 2 no longer kept
		l.Info(fmt.Sprintf("start-up %d", i))
	}
	l.InfoContext(logbuf.LocalOnly(context.Background()), "local only")

	off := New("box")
	buf.SetSinkWithBacklog(off.Enqueue, off.Backfill)
	if st := off.Status(); st.Waiting != 0 || st.NotBackfilled != 0 {
		t.Fatalf("off: %+v", st)
	}

	on := New("box") // not started: the queue shows what was backfilled
	on.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: 1, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	buf.SetSinkWithBacklog(on.Enqueue, on.Backfill)
	l.Info("after the sink")
	st := on.Status()
	// The buffer kept start-up 3, start-up 4 and the local-only line (3 older ones dropped):
	// 3 and 4 are backfilled, then the new line comes through the sink.
	if st.Waiting != 3 || st.NotBackfilled != 3 {
		t.Fatalf("status %+v", st)
	}
	var got []string
	for on.n > 0 {
		it, _, gen, _ := on.peek()
		got = append(got, string(it.line))
		on.sent(gen, it.seq)
	}
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "local only") || strings.Contains(joined, "start-up 0") || !strings.Contains(joined, "after the sink") {
		t.Fatalf("queued:\n%s", joined)
	}
	if strings.Count(joined, "after the sink") != 1 {
		t.Fatalf("a line queued twice:\n%s", joined)
	}
	if st.NotBackfilled == 0 {
		t.Fatalf("lines the buffer no longer held must be counted: %+v", st)
	}
}

func TestStopSendsWhatIsQueued(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lines := tcpCollector(t, l)
	s := fastSender("box")
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	for i := 0; i < 50; i++ {
		s.Enqueue(record(t, slog.LevelInfo, fmt.Sprintf("shutdown %d", i)))
	}
	s.Start()
	s.Stop()
	for i := 0; i < 50; i++ {
		expectLine(t, lines, fmt.Sprintf("shutdown %d", i))
	}
}

func TestStopIsBoundedAndSaysWhatWasNotSent(t *testing.T) {
	buf := localLog(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := portOf(l.Addr())
	l.Close()
	s := fastSender("box")
	s.Start()
	s.Apply(Config{Enabled: true, Host: "127.0.0.1", Port: port, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "never sent"))
	eventually(t, "failing", func() bool { return s.Status().Failing() })
	start := time.Now()
	s.StopWithin(200 * time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Stop took %s", d)
	}
	eventually(t, "said locally", func() bool {
		for _, r := range buf.Snapshot().Records {
			if strings.HasPrefix(r.Message, "syslog: HOPS stopped before these log lines could be sent") {
				for _, a := range r.Attrs {
					if a.Key == "lines" && a.Value == "1" {
						return true
					}
				}
			}
		}
		return false
	})
}

func TestStopDoesNotWaitOutAHangingDial(t *testing.T) {
	// A name lookup that never answers: Stop's drain time ends it.
	testLookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer func() { testLookup = nil }()
	s := fastSender("box")
	s.Start()
	s.Apply(Config{Enabled: true, Host: "hangs.example.lan", Port: 514, Protocol: ProtoTCP, MinLevel: slog.LevelDebug})
	s.Enqueue(record(t, slog.LevelInfo, "x"))
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	s.StopWithin(100 * time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Stop waited %s for a hanging dial", d)
	}
}

func TestExpiredPinnedCertificateIsTrustedExactly(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "old syslog"},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		NotAfter:     time.Now().Add(-24 * time.Hour), // expired yesterday
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"elsewhere.example.lan"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, lines := tlsListener(t, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})
	defer l.Close()
	cfg := Config{Host: "127.0.0.1", Port: portOf(l.Addr()), Protocol: ProtoTLS}
	if res := SendTest(context.Background(), cfg, "box"); res.OK {
		t.Fatalf("unpasted expired certificate accepted: %+v", res)
	}
	// The admin pasted exactly this certificate: trusted, though expired and for another name (on purpose).
	cfg.CAPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	if res := SendTest(context.Background(), cfg, "box"); !res.OK {
		t.Fatalf("pinned certificate refused: %+v", res)
	}
	expectLine(t, lines, TestMessage)
}
