package syslogsend

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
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
	gen     uint64 // bumped by every Apply that changes cfg
	ring    []item // QueueSize slots
	head, n int
	seq     uint64
	dropped uint64
	// state for Status, for the current gen
	lastSent     time.Time
	failingSince time.Time
	reason       string
	detail       string

	wake    chan struct{} // a line was queued
	changed chan struct{} // the settings changed
	stop    chan struct{}
	done    chan struct{}
	stopped sync.Once

	backoffMin, backoffMax time.Duration
	now                    func() time.Time
}

// New returns a stopped-until-Start sender that is off until Apply turns it
// on. hostname is this computer's name (RFC 5424 HOSTNAME).
func New(hostname string) *Sender {
	return &Sender{
		hostname:   hostname,
		pid:        os.Getpid(),
		ring:       make([]item, QueueSize),
		wake:       make(chan struct{}, 1),
		changed:    make(chan struct{}, 1),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		backoffMin: BackoffMin,
		backoffMax: BackoffMax,
		now:        time.Now,
	}
}

// Hostname is this computer's name as the lines carry it.
func (s *Sender) Hostname() string { return s.hostname }

// Start runs the sending goroutine until Stop.
func (s *Sender) Start() { go s.run() }

// Stop ends the goroutine (queued lines are not sent) and waits for it.
func (s *Sender) Stop() {
	s.stopped.Do(func() { close(s.stop) })
	<-s.done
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
		s.lastSent, s.failingSince, s.reason, s.detail = time.Time{}, time.Time{}, "", ""
		s.dropped = 0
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
	if !s.cfg.Enabled || r.SlogLevel() < s.cfg.MinLevel {
		s.mu.Unlock()
		return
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
	s.mu.Unlock()
	signal(s.wake)
}

// Status is the sender's state now.
func (s *Sender) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Enabled: s.cfg.Enabled, Protocol: s.cfg.Protocol, Waiting: s.n, Dropped: s.dropped,
		LastSent: s.lastSent, FailingSince: s.failingSince, Reason: s.reason, Detail: s.detail}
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
// dropped meanwhile) and records the moment.
func (s *Sender) sent(gen, seq uint64) {
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	if s.n > 0 && s.ring[s.head].seq == seq {
		s.ring[s.head] = item{}
		s.head = (s.head + 1) % len(s.ring)
		s.n--
	}
	s.lastSent = s.now()
	recovered := !s.failingSince.IsZero()
	target := s.cfg.Target()
	s.failingSince, s.reason, s.detail = time.Time{}, "", ""
	s.mu.Unlock()
	if recovered {
		// Said on this computer only: the sender never sends its own lines.
		slog.InfoContext(logbuf.LocalOnly(context.Background()), "syslog: sending log lines again", "component", "syslog", "server", target)
	}
}

// fail records a failure for gen (ignored when the settings changed since).
func (s *Sender) fail(gen uint64, cfg Config, err error) {
	reason, detail := Reason(err), Describe(cfg, err)
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	first := s.failingSince.IsZero()
	if first {
		s.failingSince = s.now()
	}
	changed := s.detail != detail
	s.reason, s.detail = reason, detail
	s.mu.Unlock()
	if first || changed {
		// Logged on this computer only (never sent through itself), once per
		// failure, not once per attempt.
		slog.WarnContext(logbuf.LocalOnly(context.Background()), "syslog: can't send log lines; they wait (up to 1000) and HOPS keeps trying",
			"component", "syslog", "server", cfg.Target(), "protocol", cfg.Protocol, "error", detail)
	}
}

func (s *Sender) run() {
	defer close(s.done)
	var conn net.Conn
	var connGen uint64
	closeConn := func() {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
	}
	defer closeConn()
	backoff := s.backoffMin
	// wait sleeps for the backoff; a settings change or Stop ends it early.
	wait := func() bool {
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
			select {
			case <-s.wake:
			case <-s.changed:
				backoff = s.backoffMin
			case <-s.stop:
				return
			}
			continue
		}
		if conn == nil {
			c, err := cfg.dial(context.Background())
			if err != nil {
				s.fail(gen, cfg, err)
				if !wait() {
					return
				}
				continue
			}
			conn, connGen = c, gen
		}
		payload := it.line
		if cfg.Protocol == ProtoUDP {
			if len(payload) > MaxUDPBytes {
				payload = recut(payload, MaxUDPBytes)
			}
		} else {
			payload = Frame(payload)
		}
		_ = conn.SetWriteDeadline(time.Now().Add(WriteTimeout))
		if _, err := conn.Write(payload); err != nil {
			closeConn()
			s.fail(gen, cfg, &writeError{err: err})
			if !wait() {
				return
			}
			continue
		}
		backoff = s.backoffMin
		s.sent(gen, it.seq)
		select {
		case <-s.stop:
			return
		default:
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
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		var b [1]byte
		if _, err := conn.Read(b[:]); errors.Is(err, syscall.ECONNREFUSED) {
			return TestResult{Text: Describe(cfg, err)}
		}
		return TestResult{OK: true, Text: "Sent a test line to " + target + " (UDP). UDP can't tell whether it arrived: look for \"HOPS test line\" on your syslog server."}
	}
	return TestResult{OK: true, Text: "Sent a test line to " + target + " (" + proto + "). Look for \"HOPS test line\" on your syslog server."}
}
