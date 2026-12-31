package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// The reads HOPS's pages repeat by themselves (each from a page's own timer) stay out of the log at Info, so a page
// left open overnight doesn't push an error out of Settings › Logs (Task 9.10, A10-1). One that fails, and anything a
// person did at the same address, is logged as before.
func TestAPagesRepeatingReadsLeaveTheLogAlone(t *testing.T) {
	buf := logbuf.New(100, time.Now())
	prev := slog.Default()
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), buf, &slog.LevelVar{}))) // Info, HOPS's default
	t.Cleanup(func() { slog.SetDefault(prev) })
	answer := http.StatusOK
	h := (&Router{}).loggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(answer) }))
	ask := func(method, address string) {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, address, nil))
	}
	logged := func() (lines []string) {
		for _, rec := range buf.Snapshot().Records {
			lines = append(lines, rec.Message)
		}
		return lines
	}

	addresses := []string{
		"/api/version",                      // network.ts and backendStatus.ts, every 30 s
		"/api/status?id=a&id=b",             // status.ts, every 30 s
		"/api/runs?dashboardId=d",           // runs.ts
		"/api/runs/computers?dashboardId=d", // computerDots.ts, every 15 s
		"/api/helpers",                      // Settings › HOPS helpers, every 5 s
		"/api/logs?limit=500",               // Settings › Logs, every 5 s
		"/api/discovery/scan",               // Settings › Discovery, while a scan runs
		"/api/backups/check",                // Settings › Database, every second while a check runs
		"/api/dead-links/check-all?id=c",    // Dead links, every second while a check runs
		"/api/version/latest",               // About HOPS, every 2 s while HOPS asks
		"/api/health",                       // restartHops.ts, while HOPS restarts
	}
	slog.Error("the backup failed")
	for i := 0; i < 1000; i++ {
		ask(http.MethodGet, addresses[i%len(addresses)])
	}
	if got := logged(); !slices.Equal(got, []string{"the backup failed"}) {
		t.Errorf("after 1,000 repeating reads the log holds %d lines, the error among them: %v; want the error alone",
			len(got), slices.Contains(got, "the backup failed"))
	}

	answer = http.StatusInternalServerError
	was := len(logged())
	for _, a := range addresses {
		ask(http.MethodGet, a)
	}
	if n := len(logged()) - was; n != len(addresses) {
		t.Errorf("%d of %d failed reads are in the log", n, len(addresses))
	}
	answer = http.StatusOK
	was = len(logged())
	ask(http.MethodPost, "/api/discovery/scan")
	ask(http.MethodGet, "/api/settings")
	if n := len(logged()) - was; n != 2 {
		t.Errorf("a scan started and Settings read: %d lines, want 2", n)
	}
}
