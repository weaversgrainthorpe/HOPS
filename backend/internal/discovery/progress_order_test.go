package discovery

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// reorderSink is a recordSink whose progress writes can land out of order, as the tables' can when several
// workers write at once: a write of a count short of the total is held until a higher count has been written
// (or a short wait passes), then written after it. Every count written is kept, in the order written.
type reorderSink struct {
	*recordSink
	mu      sync.Mutex
	highest int
	higher  chan struct{} // closed when a higher count than any held one is written
	written []int
}

func newReorderSink() *reorderSink {
	return &reorderSink{recordSink: newRecordSink(), higher: make(chan struct{})}
}

func (s *reorderSink) Progress(ctx context.Context, run scanfacts.Run, done, total int) error {
	if done < total {
		s.mu.Lock()
		wait := s.higher
		s.mu.Unlock()
		select {
		case <-wait:
		case <-time.After(20 * time.Millisecond): // the writes are kept in order: nothing higher comes first
		}
	}
	s.mu.Lock()
	s.written = append(s.written, done)
	if done > s.highest {
		s.highest = done
		close(s.higher)
		s.higher = make(chan struct{})
	}
	s.mu.Unlock()
	return s.recordSink.Progress(ctx, run, done, total)
}

// A file check's workers count the addresses they have checked at once. The count shown never goes backwards,
// and a finished check shows its full count: never "1 of 2" for a check of 2 that is done (seen as a flake of
// TestAFileCheckRunsInTheTablesWithItsCounts, when two workers' writes landed out of order).
func TestAFileChecksCountNeverGoesBackwards(t *testing.T) {
	const workers = 8
	o, _, _ := newLimitsOrchestrator(t)
	sink := newReorderSink()
	o.sink = sink
	run, err := sink.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceFile, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	key := runKey(run.Token)
	o.mu.Lock()
	o.runs[key] = run
	o.mu.Unlock()

	r := &fileCheckRun{o: o, scanID: key, total: workers}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			<-start
			r.progress(1)
		})
	}
	close(start)
	wg.Wait()

	sink.mu.Lock()
	written := append([]int(nil), sink.written...)
	sink.mu.Unlock()
	for i := 1; i < len(written); i++ {
		if written[i] < written[i-1] {
			t.Fatalf("the counts written = %v: the count went backwards", written)
		}
	}
	if got := sink.snapshot().progress; got != [2]int{workers, workers} {
		t.Fatalf("finished check shows %d of %d (written %v), want %d of %d", got[0], got[1], written, workers, workers)
	}
}
