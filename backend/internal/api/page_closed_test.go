package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A page closed while HOPS reads its answer is no failure: it is in the log at Info, never as an ERROR about the
// dashboards or pictures. A read that fails for a page still there is an ERROR (Task 9.10, A10-5).
func TestAPageClosedMidReadIsNoError(t *testing.T) {
	for _, tc := range []struct{ name, address string }{
		{"the status dots", "/api/status?id=e1"},
		{"a picture", "/pictures/" + strings.Repeat("a", 64) + ".png"},
		{"the remote script tiles' computers", "/api/runs/computers?dashboardId=d1"},
		{"the dashboards", "/api/config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, h, db := setupTestRouterInDir(t, t.TempDir())
			ask := func(ctx context.Context) string {
				log := captureLog(t)
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tc.address, nil).WithContext(ctx))
				return log.String()
			}
			closed, cancel := context.WithCancel(context.Background())
			cancel()
			if log := ask(closed); strings.Contains(log, "level=ERROR") || !strings.Contains(log, "a page closed before HOPS had read") {
				t.Errorf("a closed page: the log says %s", log)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if log := ask(context.Background()); !strings.Contains(log, "level=ERROR") || strings.Contains(log, "a page closed") {
				t.Errorf("a read that failed: want an ERROR, the log says %s", log)
			}
		})
	}
}
