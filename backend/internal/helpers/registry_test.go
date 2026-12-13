package helpers

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRegistryNewLinkReplacesOld(t *testing.T) {
	r := NewRegistry()
	a := r.Connect("h1")
	b := r.Connect("h1")
	select {
	case <-a.Done():
	default:
		t.Fatal("the older link wasn't closed")
	}
	select {
	case <-b.Done():
		t.Fatal("the new link is closed")
	default:
	}
	// The old link ending doesn't take the helper offline.
	r.Disconnect(a)
	if !r.Online("h1") {
		t.Fatal("offline after the replaced link ended")
	}
	if err := r.Send("h1", Command{Type: "ping"}); err != nil {
		t.Fatal(err)
	}
	if got := <-b.Commands(); got.Type != "ping" {
		t.Errorf("got %+v", got)
	}
	r.Disconnect(b)
	if r.Online("h1") {
		t.Error("online with no link")
	}
	if err := r.Send("h1", Command{Type: "ping"}); !errors.Is(err, ErrOffline) {
		t.Errorf("Send offline: %v", err)
	}
}

func TestRegistrySendNeverBlocks(t *testing.T) {
	r := NewRegistry()
	r.Connect("h1")
	for i := 0; i < queueLen; i++ {
		if err := r.Send("h1", Command{Type: "ping"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Send("h1", Command{Type: "ping"}); !errors.Is(err, ErrOffline) {
		t.Errorf("full queue: %v", err)
	}
}

func TestRegistryOutdatedGetsNoCommands(t *testing.T) {
	r := NewRegistry()
	r.Connect("h1")
	if gen := r.Hello("h1", 2); gen == 0 {
		t.Fatal("no generation")
	}
	if err := r.Send("h1", Command{Type: "ping"}); !errors.Is(err, ErrOutdated) {
		t.Errorf("Send to link 2: %v", err)
	}
	if r.Hello("nobody", 1) != 0 {
		t.Error("a hello without a link has a generation")
	}
}

func TestRegistryListActions(t *testing.T) {
	r := NewRegistry()
	c := r.Connect("h1")
	go func() {
		cmd := <-c.Commands()
		if cmd.Type != "list" || cmd.ID == "" {
			t.Errorf("command %+v", cmd)
		}
		if r.Deliver("h2", cmd.ID, Listing(`{"x":2}`)) {
			t.Error("another helper answered a list request")
		}
		r.Deliver("h1", cmd.ID, Listing(`{"x":1}`))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	l, err := r.ListActions(ctx, "h1", time.Hour)
	if err != nil || string(l) != `{"x":1}` {
		t.Fatalf("ListActions = %s %v", l, err)
	}
	if _, err := r.ListActions(ctx, "h2", time.Hour); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	// The asker went (its request ended): ctx ends it.
	short, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	if _, err := r.ListActions(short, "h1", time.Hour); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("asker gone: %v", err)
	}
}

// No answer within the wait (its timer from After, injected here): ErrNoAnswer, said apart from offline. A
// listing that comes after is handed to nobody (Deliver false): HOPS doesn't wait for it or keep it.
func TestRegistryListActionsNoAnswer(t *testing.T) {
	r := NewRegistry()
	fire := make(chan time.Time, 1)
	waits := make(chan time.Duration, 1)
	r.After = func(d time.Duration) <-chan time.Time { waits <- d; return fire }
	c := r.Connect("h1")
	asked := make(chan string, 1)
	go func() {
		cmd := <-c.Commands()
		asked <- cmd.ID
		fire <- time.Now()
	}()
	if _, err := r.ListActions(context.Background(), "h1", 10*time.Second); !errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrOffline) {
		t.Fatalf("no answer: %v", err)
	}
	if d := <-waits; d != 10*time.Second {
		t.Errorf("waited %s, want 10s", d)
	}
	if r.Deliver("h1", <-asked, Listing(`{"late":true}`)) {
		t.Error("a listing that came after HOPS stopped waiting was handed on")
	}
	r.mu.Lock()
	n := len(r.pending)
	r.mu.Unlock()
	if n != 0 {
		t.Errorf("%d list requests still pending", n)
	}
}

func TestRegistryGoneAfterGrace(t *testing.T) {
	r := NewRegistry()
	r.OfflineGrace = 20 * time.Millisecond
	gone := make(chan string, 2)
	r.OnGone = func(id string) { gone <- id }

	// Back within the grace: not gone.
	r.Disconnect(r.Connect("h1"))
	r.Connect("h1")
	select {
	case id := <-gone:
		t.Fatalf("%s gone although it came back", id)
	case <-time.After(60 * time.Millisecond):
	}
	r.Disconnect(r.Connect("h2"))
	select {
	case id := <-gone:
		if id != "h2" {
			t.Errorf("gone %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never gone")
	}
}

// I2: a kicked link (the helper paired again) starts the offline countdown
// like any dropped link; a removed helper's doesn't (its runs are ended by
// the caller).
func TestRegistryKickStartsGraceForgetDoesNot(t *testing.T) {
	r := NewRegistry()
	r.OfflineGrace = 10 * time.Millisecond
	gone := make(chan string, 4)
	r.OnGone = func(id string) { gone <- id }
	r.Connect("h1")
	r.Kick("h1")
	select {
	case id := <-gone:
		if id != "h1" {
			t.Errorf("gone %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a kicked helper that never came back was never gone")
	}
	r.Connect("h2")
	r.Forget("h2")
	select {
	case id := <-gone:
		t.Errorf("%s gone after Forget", id)
	case <-time.After(50 * time.Millisecond):
	}
}

// A replaced countdown never fires early: only the current timer acts.
func TestRegistryStaleGraceTimerDoesNothing(t *testing.T) {
	r := NewRegistry()
	r.OfflineGrace = time.Hour
	gone := make(chan string, 1)
	r.OnGone = func(id string) { gone <- id }
	r.Disconnect(r.Connect("h1"))
	r.mu.Lock()
	stale := r.grace["h1"]
	r.mu.Unlock()
	r.Connect("h1")
	r.Disconnect(r.Connect("h1")) // a new countdown, an hour long
	// The old timer's callback runs late (as if it had been waiting for
	// the lock): it must not end anything.
	stale.Reset(time.Millisecond)
	select {
	case id := <-gone:
		t.Errorf("%s gone early by a stale timer", id)
	case <-time.After(50 * time.Millisecond):
	}
}
