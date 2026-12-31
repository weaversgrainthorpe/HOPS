package syslogsend

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// QueueSize is how many lines wait at most. When it is full the oldest line
// is dropped and counted (Status.Dropped).
const QueueSize = 1000

// Backoff between connection attempts after a failure (TCP and TLS; UDP
// too, when its name can't be looked up or a send fails).
const (
	BackoffMin = 1 * time.Second
	BackoffMax = 60 * time.Second
)

// UDPQuiet is how long a UDP server must go without refusing before sending
// counts as working again. A connected UDP socket reports a refusal (the
// server's computer answered "nothing on that port") only after the datagram
// it refused, so to a down server every other line seems to go;
// one success alone proves nothing.
const UDPQuiet = 10 * time.Second

// UDPRenew is how old a UDP socket gets before HOPS makes a new one, and so looks the server's name up again. A server that got
// another address leaves no trace in UDP: every line to the old one would seem to go.
const UDPRenew = 10 * time.Minute

// DrainTimeout is how long Stop keeps sending what is queued before HOPS
// stops; what is still queued then is logged on this computer as not sent.
const DrainTimeout = 2 * time.Second

// probeWait is how long the liveness check before a TCP/TLS write waits for
// the server to have closed the connection.
const probeWait = time.Millisecond

// Status is the sender's state, for Settings › Logs and the warning notice.
type Status struct {
	Enabled  bool
	Target   string // host:port
	Protocol string // udp, tcp, tls
	// LastSent is when a line last went out (zero: none yet since it was
	// turned on or its settings changed).
	LastSent time.Time
	// FailingSince is when sending started failing (zero: it isn't);
	// Reason is the failure in a few words, Detail in a sentence.
	FailingSince time.Time
	Reason       string
	Detail       string
	Waiting      int    // lines in the queue
	Dropped      uint64 // lines dropped because the queue was full
	// MaybeLost counts UDP lines written while the server was refusing: the
	// socket took them, but they most likely went nowhere.
	MaybeLost uint64
	// NotBackfilled counts start-up lines the log buffer no longer held when
	// sending started, so they could not be sent.
	NotBackfilled uint64
}

// Failing reports whether sending is on and failing.
func (s Status) Failing() bool { return s.Enabled && !s.FailingSince.IsZero() }

type item struct {
	seq  uint64
	line []byte
}

// Sender queues log lines and sends them from one goroutine.
type Sender struct {
	hostname string
	pid      int

	mu      sync.Mutex
	cfg     Config
	gen     uint64 // bumped by every Apply that changes the destination
	ring    []item // QueueSize slots
	head, n int
	seq     uint64
	dropped uint64
	// state for Status, for the current gen
	lastSent      time.Time
	failingSince  time.Time
	lastRefusal   time.Time // the latest failure (UDP recovery waits UDPQuiet after it)
	reason        string
	detail        string
	maybeLost     uint64
	notBackfilled uint64
	stopBy        time.Time // set by Stop: the drain's deadline

	wake    chan struct{} // a line was queued
	changed chan struct{} // the settings changed
	stop    chan struct{} // closed by Stop: drain, then end
	done    chan struct{}
	stopped sync.Once
	ctx     context.Context // cancelled when the drain's time is up
	cancel  context.CancelFunc

	backoffMin, backoffMax time.Duration
	udpQuiet               time.Duration
	now                    func() time.Time
	dial                   func(Config, context.Context) (net.Conn, error) // Config.dial; tests stand in for a socket that stops working
}

// New returns a sender that is off until Apply turns it on. hostname is this
// computer's name (RFC 5424 HOSTNAME).
func New(hostname string) *Sender {
	ctx, cancel := context.WithCancel(context.Background())
	return &Sender{
		hostname:   hostname,
		pid:        os.Getpid(),
		ring:       make([]item, QueueSize),
		wake:       make(chan struct{}, 1),
		changed:    make(chan struct{}, 1),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		ctx:        ctx,
		cancel:     cancel,
		backoffMin: BackoffMin,
		backoffMax: BackoffMax,
		udpQuiet:   UDPQuiet,
		now:        time.Now,
		dial:       Config.dial,
	}
}

// Hostname is this computer's name as the lines carry it.
func (s *Sender) Hostname() string { return s.hostname }

// Start runs the sending goroutine until Stop.
func (s *Sender) Start() { go s.run() }

// Stop sends what is queued for up to DrainTimeout, then ends the goroutine
// and waits for it. Lines still queued are logged on this computer as not sent.
func (s *Sender) Stop() { s.StopWithin(DrainTimeout) }

// StopWithin is Stop with its own drain time.
func (s *Sender) StopWithin(drain time.Duration) {
	first := false
	s.stopped.Do(func() {
		first = true
		s.mu.Lock()
		s.stopBy = time.Now().Add(drain)
		s.mu.Unlock()
		close(s.stop)
	})
	if !first {
		<-s.done
		return
	}
	t := time.AfterFunc(drain, s.cancel) // ends a dial or handshake in progress
	<-s.done
	t.Stop()
	s.cancel()
	s.mu.Lock()
	left, enabled, target := s.n, s.cfg.Enabled, s.cfg.Target()
	s.mu.Unlock()
	if enabled && left > 0 {
		slog.WarnContext(logbuf.LocalOnly(context.Background()), "syslog: HOPS stopped before these log lines could be sent to the syslog server",
			"component", "syslog", "server", target, "lines", left)
	}
}

func (s *Sender) stopping() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Apply uses cfg from now on, without a restart. Turning sending off empties
// the queue; a changed server, port or protocol starts a new connection, and
// what is said about the old one (failures, last sent, dropped) is cleared.
func (s *Sender) Apply(cfg Config) {
	s.mu.Lock()
	if cfg == s.cfg {
		s.mu.Unlock()
		return
	}
	dest := cfg.Enabled != s.cfg.Enabled || cfg.Target() != s.cfg.Target() || cfg.Protocol != s.cfg.Protocol || cfg.CAPEM != s.cfg.CAPEM
	s.cfg = cfg
	if dest {
		s.gen++
		s.lastSent, s.failingSince, s.lastRefusal, s.reason, s.detail = time.Time{}, time.Time{}, time.Time{}, "", ""
		s.dropped, s.maybeLost, s.notBackfilled = 0, 0, 0
	}
	if !cfg.Enabled {
		s.clearLocked()
	}
	s.mu.Unlock()
	signal(s.changed)
}

func (s *Sender) clearLocked() {
	for i := range s.ring {
		s.ring[i] = item{}
	}
	s.head, s.n = 0, 0
}

// Enqueue queues a log record when sending is on and it is at or above the
// lowest level to send. It never blocks and never does I/O: when the queue is
// full the oldest line is dropped and counted.
func (s *Sender) Enqueue(r logbuf.Record) {
	s.mu.Lock()
	queued := s.enqueueLocked(r)
	s.mu.Unlock()
	if queued {
		signal(s.wake)
	}
}

func (s *Sender) enqueueLocked(r logbuf.Record) bool {
	if !s.cfg.Enabled || r.SlogLevel() < s.cfg.MinLevel {
		return false
	}
	line := Line(r.Time, Severity(r.SlogLevel()), s.hostname, s.pid, Message(r), MaxLineBytes)
	if s.n == len(s.ring) {
		s.ring[s.head] = item{}
		s.head = (s.head + 1) % len(s.ring)
		s.n--
		s.dropped++
	}
	s.seq++
	s.ring[(s.head+s.n)%len(s.ring)] = item{seq: s.seq, line: line}
	s.n++
	return true
}

// Backfill queues the lines HOPS logged before sending started (the log
// buffer's records from this start), when sending is on. HOPS calls it once,
// at start-up, as it connects the sender to the log (logbuf's
// SetSinkWithBacklog, so no line is missed or queued twice). notKept is how
// many lines the buffer had already let go of: said in Status, never silent.
// It is never called when the admin turns sending on later: that would send
// old lines nobody asked for.
func (s *Sender) Backfill(recs []logbuf.Record, notKept uint64) {
	s.mu.Lock()
	queued := false
	if s.cfg.Enabled {
		for _, r := range recs {
			if s.enqueueLocked(r) {
				queued = true
			}
		}
		s.notBackfilled = notKept
	}
	s.mu.Unlock()
	if queued {
		signal(s.wake)
	}
}

// Status is the sender's state now.
func (s *Sender) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Enabled: s.cfg.Enabled, Protocol: s.cfg.Protocol, Waiting: s.n, Dropped: s.dropped,
		LastSent: s.lastSent, FailingSince: s.failingSince, Reason: s.reason, Detail: s.detail,
		MaybeLost: s.maybeLost, NotBackfilled: s.notBackfilled}
	if s.cfg.Enabled {
		st.Target = s.cfg.Target()
	}
	return st
}

// peek is the oldest queued line, for the current gen.
func (s *Sender) peek() (item, Config, uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.Enabled || s.n == 0 {
		return item{}, s.cfg, s.gen, false
	}
	return s.ring[s.head], s.cfg, s.gen, true
}

// sent removes the line with seq if it is still the oldest (it may have been
// dropped meanwhile) and records the moment. The line is removed even when
// the settings changed during the write: it went to the server that was
// set when it was sent, and is not sent again to the new one. Only the
// current gen's state (last sent, failing) is updated.
func (s *Sender) sent(gen, seq uint64) {
	s.mu.Lock()
	if s.n > 0 && s.ring[s.head].seq == seq {
		s.ring[s.head] = item{}
		s.head = (s.head + 1) % len(s.ring)
		s.n--
	}
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	now := s.now()
	s.lastSent = now
	recovered := false
	if !s.failingSince.IsZero() {
		if s.cfg.Protocol == ProtoUDP && now.Sub(s.lastRefusal) < s.udpQuiet {
			// Not proof the server is back: a down UDP server's refusals
			// arrive on every other write. Still failing; the line most
			// likely went nowhere.
			s.maybeLost++
		} else {
			recovered = true
			s.failingSince, s.lastRefusal, s.reason, s.detail = time.Time{}, time.Time{}, "", ""
		}
	}
	target := s.cfg.Target()
	s.mu.Unlock()
	if recovered {
		// Said on this computer only: the sender never sends its own lines.
		slog.InfoContext(logbuf.LocalOnly(context.Background()), "syslog: sending log lines again", "component", "syslog", "server", target)
	}
}

// stillFailing reports whether the current gen is failing (the run loop keeps
// UDP's backoff until the quiet time has passed).
func (s *Sender) stillFailing(gen uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return gen == s.gen && !s.failingSince.IsZero()
}

// fail records a failure for gen (ignored when the settings changed since).
func (s *Sender) fail(gen uint64, cfg Config, err error) {
	reason, detail := Reason(err), Describe(cfg, err)
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	now := s.now()
	first := s.failingSince.IsZero()
	if first {
		s.failingSince = now
	}
	s.lastRefusal = now
	changed := s.detail != detail
	s.reason, s.detail = reason, detail
	s.mu.Unlock()
	if first || changed {
		// Logged on this computer only (never sent through itself), once per
		// failure, not once per attempt.
		slog.WarnContext(logbuf.LocalOnly(context.Background()), "syslog: can't send log lines; they wait (up to 1,000) and HOPS keeps trying",
			"component", "syslog", "server", cfg.Target(), "protocol", cfg.Protocol, "error", detail, "cause", err.Error())
	}
}

// alive checks, just before a TCP/TLS write, that the server hasn't closed
// the connection. A write into a connection the server has closed still
// "succeeds" once (into this computer's buffer) and the line is lost, which
// is what happens after a syslog server restarts while HOPS is idle. A read
// that waits 1 ms tells: a timeout means open, end of stream or a reset
// means closed. Anything the server sent is ignored.
func alive(conn net.Conn) bool {
	_ = conn.SetReadDeadline(time.Now().Add(probeWait))
	defer conn.SetReadDeadline(time.Time{}) // #nosec G104 -- clearing a deadline
	var b [64]byte
	_, err := conn.Read(b[:])
	if err == nil {
		return true
	}
	var ne net.Error
	// A timeout: nothing to read, still open. End of stream, a reset or any
	// other error: closed.
	return errors.As(err, &ne) && ne.Timeout()
}

// refusal is the server's refusal of an earlier line that waits in a UDP socket, or comes within wait; else nil.
func refusal(conn net.Conn, wait time.Duration) error {
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	var b [1]byte
	_, err := conn.Read(b[:])
	return plainerr.UDPRefused(err)
}

func (s *Sender) run() {
	defer close(s.done)
	var conn net.Conn
	var connGen uint64
	var connMade time.Time
	closeConn := func() {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
	}
	defer closeConn()
	backoff := s.backoffMin
	// refusedMax is the longest wait after a UDP refusal. The line that goes out after it proves nothing yet, so it must go well
	// within the quiet time: after a longer wait it would itself count as "none refused for that long".
	refusedMax := s.udpQuiet / 2
	// wait sleeps for the backoff; a settings change ends it early, Stop
	// ends the loop (there is no time to retry while stopping).
	wait := func() bool {
		if s.stopping() {
			return false
		}
		t := time.NewTimer(backoff)
		defer t.Stop()
		select {
		case <-t.C:
			backoff *= 2
			if backoff > s.backoffMax {
				backoff = s.backoffMax
			}
			return true
		case <-s.changed:
			backoff = s.backoffMin
			return true
		case <-s.stop:
			return false
		}
	}
	for {
		it, cfg, gen, ok := s.peek()
		if conn != nil && (connGen != gen || !cfg.Enabled) {
			closeConn()
		}
		if !ok {
			if s.stopping() {
				return // everything queued was sent
			}
			select {
			case <-s.wake:
			case <-s.changed:
				backoff = s.backoffMin
			case <-s.stop:
			}
			continue
		}
		if s.ctx.Err() != nil {
			return // the drain's time is up
		}
		if conn != nil && cfg.Protocol != ProtoUDP && !alive(conn) {
			// The server closed the connection: connect again, keep the line.
			closeConn()
		}
		if conn != nil && cfg.Protocol == ProtoUDP {
			// The refusal of the last line may wait in the socket. Windows says it to a read only: every write there works.
			err := refusal(conn, probeWait)
			if s.now().Sub(connMade) >= UDPRenew {
				closeConn()
			}
			if err != nil {
				s.fail(gen, cfg, &writeError{err: err})
				backoff = min(backoff, refusedMax)
				if !wait() {
					return
				}
				continue
			}
		}
		if conn == nil {
			c, err := s.dial(cfg, s.ctx)
			if err != nil {
				s.fail(gen, cfg, err)
				if !wait() {
					return
				}
				continue
			}
			conn, connGen, connMade = c, gen, s.now()
		}
		payload := it.line
		if cfg.Protocol == ProtoUDP {
			if len(payload) > MaxUDPBytes {
				payload = recut(payload, MaxUDPBytes)
			}
		} else {
			payload = Frame(payload)
		}
		deadline := time.Now().Add(WriteTimeout)
		s.mu.Lock()
		if !s.stopBy.IsZero() && s.stopBy.Before(deadline) {
			deadline = s.stopBy
		}
		s.mu.Unlock()
		_ = conn.SetWriteDeadline(deadline)
		if _, err := conn.Write(payload); err != nil {
			if refused := plainerr.UDPRefused(err); cfg.Protocol == ProtoUDP && refused != nil {
				err = refused
				backoff = min(backoff, refusedMax)
			} else {
				// UDP too: a socket whose own address has gone (this computer
				// got another one) never sends again.
				closeConn()
			}
			// UDP keeps its socket after a refusal: that is about an earlier
			// datagram, and redialling would make the next write look like success.
			// The line stays queued and is tried again after the backoff.
			s.fail(gen, cfg, &writeError{err: err})
			if !wait() {
				return
			}
			continue
		}
		s.sent(gen, it.seq)
		if !(cfg.Protocol == ProtoUDP && s.stillFailing(gen)) {
			backoff = s.backoffMin
		}
	}
}

// recut shortens an already formatted line to max bytes, marked as cut.
func recut(line []byte, max int) []byte {
	const mark = "… [cut]"
	cut := max - len(mark)
	for cut > 0 && line[cut]&0xC0 == 0x80 {
		cut--
	}
	out := make([]byte, 0, max)
	out = append(out, line[:cut]...)
	return append(out, mark...)
}

// TestResult is the answer to "Send a test line".
type TestResult struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// TestMessage is the test line's text.
const TestMessage = "HOPS test line: if you can read this, sending logs to this server works."

// SendTest sends one test line with cfg on its own connection (whether or
// not sending is on) and says what happened.
func SendTest(ctx context.Context, cfg Config, hostname string) TestResult {
	if why := cfg.Check(); why != "" {
		return TestResult{Text: why}
	}
	conn, err := cfg.dial(ctx)
	if err != nil {
		return TestResult{Text: Describe(cfg, err)}
	}
	defer conn.Close()
	line := Line(time.Now(), SevInfo, hostname, os.Getpid(), TestMessage, MaxLineBytes)
	payload := line
	if cfg.Protocol != ProtoUDP {
		payload = Frame(line)
	}
	_ = conn.SetWriteDeadline(time.Now().Add(WriteTimeout))
	if _, err := conn.Write(payload); err != nil {
		return TestResult{Text: Describe(cfg, &writeError{err: err})}
	}
	target, proto := cfg.Target(), ProtocolName(cfg.Protocol)
	if cfg.Protocol == ProtoUDP {
		// A computer with nothing on that port usually answers "refused" at
		// once; wait a moment for that, since UDP has no other answer.
		if err := refusal(conn, 500*time.Millisecond); err != nil {
			return TestResult{Text: Describe(cfg, err)}
		}
		return TestResult{OK: true, Text: "Sent a test line to " + target + " (UDP). UDP can't tell whether it arrived: look for \"HOPS test line\" on your syslog server."}
	}
	return TestResult{OK: true, Text: "Sent a test line to " + target + " (" + proto + "). Look for \"HOPS test line\" on your syslog server."}
}
