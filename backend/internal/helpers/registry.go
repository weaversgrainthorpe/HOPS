package helpers

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// PingEvery is how often the link sends a ping (the helper treats 60 s of
// silence as a lost link). Each ping is also how HOPS learns the helper's
// computer has gone: one it doesn't acknowledge ends the link (api
// linkDropAfter), so the tile's dot changes within about 30 seconds. Task
// 5.B1b, W2: 25 s before, which with no limit took minutes.
const PingEvery = 10 * time.Second

// queueLen bounds each link's command queue: a link that can't take this
// many commands is treated as gone.
const queueLen = 64

var (
	// ErrOffline: the helper has no live link.
	ErrOffline = errors.New("the computer isn't connected to HOPS")
	// ErrOutdated: the helper speaks another link protocol; it gets no
	// commands.
	ErrOutdated = errors.New("the helper is too old (or too new) for this HOPS")
	// ErrNoAnswer: the helper is connected but didn't answer a list request within the wait.
	ErrNoAnswer = errors.New("the computer didn't answer in time")
)

// Listing is a helper's actions listing, as the helper sent it. It passes through memory only, to whoever asked
// (ListActions); HOPS never stores it.
type Listing = json.RawMessage

// Command is one line of a link.
type Command struct {
	Type             string `json:"type"` // ping | list | run | stop
	ID               string `json:"id,omitempty"`
	RunID            string `json:"runId,omitempty"`
	Action           string `json:"action,omitempty"`
	StopAfterSeconds *int64 `json:"stopAfterSeconds,omitempty"`
}

// Conn is one live link.
type Conn struct {
	HelperID string
	gen      uint64
	cmds     chan Command
	done     chan struct{}
	doneOnce sync.Once
	link     int // the hello's protocol version; 0 until the hello
}

// Commands is the queue the link writes out.
func (c *Conn) Commands() <-chan Command { return c.cmds }

// Done is closed when another link from the same helper replaced this one,
// or the helper was removed.
func (c *Conn) Done() <-chan struct{} { return c.done }

func (c *Conn) close() { c.doneOnce.Do(func() { close(c.done) }) }

// Registry is the helpers' live links.
type Registry struct {
	// OfflineGrace is how long a helper may stay away before OnGone is
	// called (its runs can't be followed any more).
	OfflineGrace time.Duration
	// OnGone is called (without the registry's lock) when a helper has had
	// no link for OfflineGrace.
	OnGone func(helperID string)
	// NewTicker makes the ping ticker; tests inject their own.
	NewTicker func(d time.Duration) (<-chan time.Time, func())
	// After makes a list request's wait (ListActions); tests inject their own.
	After func(d time.Duration) <-chan time.Time

	mu      sync.Mutex
	gen     uint64
	conns   map[string]*Conn
	grace   map[string]*time.Timer
	pending map[string]pendingList // list request id -> waiter
}

type pendingList struct {
	helperID string
	ch       chan Listing
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		OfflineGrace: 5 * time.Minute,
		NewTicker: func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		},
		After:   time.After,
		conns:   map[string]*Conn{},
		grace:   map[string]*time.Timer{},
		pending: map[string]pendingList{},
	}
}

// Connect registers a new link for a helper, replacing (and closing) any
// older one.
func (r *Registry) Connect(helperID string) *Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gen++
	c := &Conn{HelperID: helperID, gen: r.gen, cmds: make(chan Command, queueLen), done: make(chan struct{})}
	if old := r.conns[helperID]; old != nil {
		old.close()
	}
	r.conns[helperID] = c
	if t := r.grace[helperID]; t != nil {
		t.Stop()
		delete(r.grace, helperID)
	}
	return c
}

// Disconnect drops a link that ended. If it was the helper's current one,
// the helper is offline, and OnGone follows after OfflineGrace unless it
// links again.
func (r *Registry) Disconnect(c *Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c.close()
	if r.conns[c.HelperID] != c {
		return
	}
	delete(r.conns, c.HelperID)
	r.startGraceLocked(c.HelperID)
}

// startGraceLocked (re)starts a helper's offline countdown. Each timer
// acts only if it is still the helper's current one when it fires, so a
// stale timer can never end runs early.
func (r *Registry) startGraceLocked(id string) {
	if r.OnGone == nil {
		return
	}
	if old := r.grace[id]; old != nil {
		old.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(r.OfflineGrace, func() {
		r.mu.Lock()
		_, back := r.conns[id]
		current := r.grace[id] == t
		if current {
			delete(r.grace, id)
		}
		r.mu.Unlock()
		if current && !back {
			r.OnGone(id)
		}
	})
	r.grace[id] = t
}

// Kick closes a helper's link at once (it paired again: its old secret is
// no longer good). Like any dropped link it starts the offline countdown,
// so if the helper never links again its runs end offline.
func (r *Registry) Kick(helperID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.conns[helperID]; c != nil {
		c.close()
		delete(r.conns, helperID)
	}
	r.startGraceLocked(helperID)
}

// Forget closes a removed helper's link at once, with no countdown (the
// caller ends its runs).
func (r *Registry) Forget(helperID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.conns[helperID]; c != nil {
		c.close()
		delete(r.conns, helperID)
	}
	if t := r.grace[helperID]; t != nil {
		t.Stop()
		delete(r.grace, helperID)
	}
}

// Online reports whether a helper has a live link.
func (r *Registry) Online(helperID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conns[helperID] != nil
}

// Hello records the protocol version a helper's current link speaks and
// returns that link's generation (0 if it has no link).
func (r *Registry) Hello(helperID string, link int) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.conns[helperID]
	if c == nil {
		return 0
	}
	c.link = link
	return c.gen
}

// Send queues a command on a helper's link. It never blocks: no link is
// ErrOffline, a full queue (a link that stopped taking commands) too, and a
// helper whose hello named another protocol is ErrOutdated.
func (r *Registry) Send(helperID string, cmd Command) error {
	_, err := r.send(helperID, cmd)
	return err
}

// send is Send, also returning the generation of the link it was queued on.
func (r *Registry) send(helperID string, cmd Command) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.conns[helperID]
	if c == nil {
		return 0, ErrOffline
	}
	if c.link != 0 && c.link != ProtocolVersion {
		return 0, ErrOutdated
	}
	select {
	case c.cmds <- cmd:
		return c.gen, nil
	default:
		return 0, ErrOffline
	}
}

// ListActions asks an online helper for its actions listing and waits for it at most wait (ErrNoAnswer), or
// until ctx ends (the asker went: ctx's error). A listing that comes after is handed to nobody (Deliver).
func (r *Registry) ListActions(ctx context.Context, helperID string, wait time.Duration) (Listing, error) {
	reqID, err := NewID()
	if err != nil {
		return nil, err
	}
	ch := make(chan Listing, 1)
	r.mu.Lock()
	r.pending[reqID] = pendingList{helperID: helperID, ch: ch}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, reqID)
		r.mu.Unlock()
	}()
	if err := r.Send(helperID, Command{Type: "list", ID: reqID}); err != nil {
		return nil, err
	}
	select {
	case l := <-ch:
		return l, nil
	case <-r.After(wait):
		return nil, ErrNoAnswer
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Deliver hands a helper's actions report to whoever asked. False: nobody
// from that helper is waiting for it (late, or not asked); the caller drops it.
func (r *Registry) Deliver(helperID, reqID string, l Listing) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pending[reqID]
	if !ok || p.helperID != helperID {
		return false
	}
	delete(r.pending, reqID)
	p.ch <- l // buffered 1, sent once
	return true
}
