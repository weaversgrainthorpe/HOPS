package runner

// Helpers shared by the Linux and Windows runner tests.

import (
	"strings"
	"testing"
	"time"
)

const testCap = 1 << 20

// collect subscribes and gathers every event until end, or fails after limit.
func collect(t *testing.T, r *Runner, id string, limit time.Duration) []Event {
	t.Helper()
	replay, live, cancel, ok := r.Subscribe(id)
	if !ok {
		t.Fatalf("Subscribe(%s): not found", id)
	}
	defer cancel()
	events := append([]Event(nil), replay...)
	if n := len(events); n > 0 && events[n-1].Kind == "end" {
		return events
	}
	deadline := time.After(limit)
	for {
		select {
		case ev, open := <-live:
			if !open {
				// Cut off for lagging: resubscribe; the replay has what is kept.
				return collect(t, r, id, limit)
			}
			events = append(events, ev)
			if ev.Kind == "end" {
				return events
			}
		case <-deadline:
			t.Fatalf("no end event within %s; got %d events", limit, len(events))
		}
	}
}

func endOf(t *testing.T, events []Event) EndInfo {
	t.Helper()
	if len(events) == 0 || events[len(events)-1].Kind != "end" || events[len(events)-1].End == nil {
		t.Fatalf("last event is not an end: %+v", events)
	}
	return *events[len(events)-1].End
}

func lines(events []Event, kind string) []string {
	var out []string
	for _, e := range events {
		if e.Kind == kind {
			out = append(out, e.Line)
		}
	}
	return out
}

// gather follows a run from the start to its end, resubscribing when cut
// off and joining replay and live by Seq. A trimmed note is a declared gap:
// the lines it stands for are counted in skipped. Any other gap, or a repeat,
// fails the test.
func gather(t *testing.T, r *Runner, id string, limit time.Duration) (got []Event, skipped int) {
	t.Helper()
	var last uint64
	deadline := time.After(limit)
	add := func(e Event) bool {
		if e.Seq <= last {
			return false // already have it
		}
		if e.Seq != last+1 {
			if !strings.HasPrefix(e.Line, "… earlier output trimmed (") {
				t.Fatalf("Seq gap: after %d got %d", last, e.Seq)
			}
		}
		if strings.HasPrefix(e.Line, "… earlier output trimmed (") {
			skipped += int(e.Seq - last) // the note borrows the last dropped line's Seq
			last = e.Seq
			return false
		}
		last = e.Seq
		got = append(got, e)
		return e.Kind == "end"
	}
	for {
		replay, live, cancel, ok := r.Subscribe(id)
		if !ok {
			t.Fatal("subscribe failed")
		}
		for _, e := range replay {
			if add(e) {
				cancel()
				return got, skipped
			}
		}
	drain:
		for {
			select {
			case e, open := <-live:
				if !open {
					break drain
				}
				if add(e) {
					cancel()
					return got, skipped
				}
			case <-deadline:
				t.Fatal("run did not end")
			}
		}
		cancel()
	}
}

// kept reports what a run holds: events, their output bytes and cap cost,
// and the backing array's capacity.
func kept(r *Runner, id string) (events, outBytes, cost, capacity int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ru := r.runs[id]
	for _, e := range ru.events[ru.head:] {
		outBytes += len(e.Line) + 1
	}
	events = len(ru.events) - ru.head
	return events, outBytes, ru.cost, cap(ru.events)
}
