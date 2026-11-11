package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// Probes in these tests only reach local httptest servers or a closed local
// port; nothing leaves the machine.

func scanFixtureJSON(base, closed string) string {
	return `{"dashboards":[{"id":"dl","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
	{"id":"g1","name":"Servers","entries":[
		{"id":"ok","name":"Fine","url":"` + base + `/ok","statusCheck":{"type":"http","enabled":true,"interval":60}},
		{"id":"bad","name":"Broken","url":"` + base + `/503"},
		{"id":"gone","name":"Gone","url":"http://` + closed + `/"},
		{"id":"n","type":"note","name":"A note"},
		{"id":"box","name":"Box","url":"ssh://admin@` + closed + `"}
	]}]}]}]}`
}

func scanRouter(t *testing.T, handler http.HandlerFunc) (*Router, http.Handler, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	r, h, db := setupTestRouterCore(t, scanFixtureJSON(srv.URL, closed), nil, nil, t.TempDir())
	r.SetLinkScanner(status.NewChecker(db, r.settings))
	t.Cleanup(r.stopLinkScan)
	return r, h, srv
}

func scanCall(t *testing.T, h http.Handler, method, id, tok, csrf string) (int, scanView) {
	t.Helper()
	path := "/api/dead-links/check-all"
	if id != "" {
		path += "?id=" + id
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(method, path, nil, tok, csrf))
	var v scanView
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v %s", method, err, w.Body.String())
		}
	}
	return w.Code, v
}

func waitScan(t *testing.T, h http.Handler, id, tok string, until func(scanView) bool) scanView {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		code, v := scanCall(t, h, http.MethodGet, id, tok, "")
		if code != http.StatusOK {
			t.Fatalf("GET scan: %d", code)
		}
		if until(v) {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scan did not reach the expected state in time")
	return scanView{}
}

func TestCheckAll_ReportsFailuresAndWhatWasNotChecked(t *testing.T) {
	_, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/503" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	tok, csrf := loginTestUserWithCSRF(t, h)
	code, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if code != http.StatusOK || v.ID == "" || v.Total != 4 || v.SSHTotal != 1 {
		t.Fatalf("start: %d %+v", code, v)
	}
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	if v.State != scanDone || v.Checked != 4 || v.Answered != 1 || len(v.Failed) != 3 {
		t.Fatalf("done: %+v", v)
	}
	if f := v.Failed[0]; f.ID != "bad" || f.Reason != "HTTP 503" || f.DashboardPath != "/home" || f.TabID != "t1" ||
		len(f.Path) != 3 || f.Path[2] != "Servers" || f.Watched {
		t.Errorf("first failure = %+v", f)
	}
	if f := v.Failed[1]; f.ID != "gone" || f.Reason != "connection refused" {
		t.Errorf("second failure = %+v", f)
	}
	if f := v.Failed[2]; f.ID != "box" || !f.SSH || f.Reason != "connection refused" {
		t.Errorf("ssh failure = %+v", f)
	}
	if v.NotChecked.Notes != 1 || v.NotChecked.Blocked != 0 || v.FinishedAt == "" {
		t.Errorf("not checked = %+v", v.NotChecked)
	}
	// Nothing went into the failure history.
	if got := getDeadLinks(t, h); len(got.Links) != 0 {
		t.Errorf("dead links after a scan: %+v", got.Links)
	}
}

func TestCheckAll_CancelAndUnknownID(t *testing.T) {
	release := make(chan struct{})
	_, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if code, _ := scanCall(t, h, http.MethodGet, "nope", tok, ""); code != http.StatusNotFound {
		t.Errorf("unknown id: %d, want 404", code)
	}
	code, c := scanCall(t, h, http.MethodDelete, v.ID, tok, csrf)
	if code != http.StatusOK || c.State != scanCancelled {
		t.Fatalf("cancel: %d %+v", code, c)
	}
	// A new scan replaces the old one: the old id is gone.
	_, v2 := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if code, _ := scanCall(t, h, http.MethodGet, v.ID, tok, ""); code != http.StatusNotFound {
		t.Errorf("replaced scan still answers: %d", code)
	}
	scanCall(t, h, http.MethodDelete, v2.ID, tok, csrf)
}

// A page that stops asking for progress leaves no scan running.
func TestCheckAll_AbandonedWhenNotPolled(t *testing.T) {
	oldIdle, oldTick := scanIdleLimit, scanWatchTick
	scanIdleLimit, scanWatchTick = 100*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { scanIdleLimit, scanWatchTick = oldIdle, oldTick })
	release := make(chan struct{})
	r, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	scanCall(t, h, http.MethodPost, "", tok, csrf)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.linkScanMu.Lock()
		s := r.linkScan
		r.linkScanMu.Unlock()
		s.mu.Lock()
		st := s.state
		s.mu.Unlock()
		if st == scanAbandoned {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("an unpolled scan kept running")
}

func TestCheckAll_NoScannerAndAuth(t *testing.T) {
	_, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	tok, csrf := loginTestUserWithCSRF(t, h)
	if code, _ := scanCall(t, h, http.MethodPost, "", tok, csrf); code != http.StatusServiceUnavailable {
		t.Errorf("no scanner: %d, want 503", code)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/dead-links/check-all", nil))
	if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
		t.Errorf("signed out: %d", w.Code)
	}
}
