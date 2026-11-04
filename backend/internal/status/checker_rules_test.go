package status

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// ruleEntry builds a one-tile v3 document (tile "r1" at url) with the given
// statusCheck extras and dashboard timeout, then returns the checker and the
// tile's Entry as getEntriesFromConfig produces it.
func ruleEntry(t *testing.T, url string, dashTimeout int, rules configdoc.Obj) (*Checker, Entry) {
	t.Helper()
	v2 := `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"id":"t1","groups":[{"id":"g1","entries":[
		{"id":"r1","url":"` + url + `","statusCheck":{"enabled":true}}]}]}]}]}`
	_, doc := mustMigrate(t, v2)
	dash := doc["dashboards"].([]any)[0].(configdoc.Obj)
	dash["settings"] = configdoc.Obj{"statusCheckTimeoutSeconds": dashTimeout}
	n := 0
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		if node["id"] == "r1" {
			sc, _ := node["statusCheck"].(configdoc.Obj)
			for k, v := range rules {
				sc[k] = v
			}
			n++
		}
		return true
	})
	if n != 1 {
		t.Fatalf("tile r1 found %d times", n)
	}
	c, _, _ := newTestCheckerDoc(t, doc)
	entries, err := c.getEntriesFromConfig()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
	return c, entries[0]
}

func mustMigrate(t *testing.T, v2json string) (struct{}, configdoc.Obj) {
	t.Helper()
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(v2json), &v2); err != nil {
		t.Fatal(err)
	}
	doc, err := configdoc.MigrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	return struct{}{}, doc
}

func stall(d time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(d):
		}
	}
}

func TestCheck_TileTimeoutOverridesDashboard(t *testing.T) {
	srv := httptest.NewServer(stall(2 * time.Second))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL, 10, configdoc.Obj{"timeoutSeconds": 1})
	if e.TimeoutSeconds != 1 {
		t.Fatalf("entry timeout %d, want 1", e.TimeoutSeconds)
	}
	res := c.checkEntry(e)
	if res.status != "down" || res.detail != "timed out after 1 s" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_TimeoutDetailForDashboardTimeout(t *testing.T) {
	srv := httptest.NewServer(stall(4 * time.Second))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL, 1, nil)
	res := c.checkEntry(e)
	if res.status != "down" || res.detail != "timed out after 1 s" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func codeServer(t *testing.T, code int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheck_UpCodesList404IsUp(t *testing.T) {
	c, e := ruleEntry(t, codeServer(t, 404).URL, 10, configdoc.Obj{"upCodes": "200-299, 404"})
	if res := c.checkEntry(e); res.status != "up" || res.detail != "" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_UpCodesListExcludes401(t *testing.T) {
	c, e := ruleEntry(t, codeServer(t, 401).URL, 10, configdoc.Obj{"upCodes": "200-299"})
	if res := c.checkEntry(e); res.status != "error" || res.detail != "unexpected answer 401" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_RedirectFollowedFinalCodeJudged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/gone", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL+"/start", 10, configdoc.Obj{"upCodes": "404"})
	if res := c.checkEntry(e); res.status != "up" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func methodServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	var heads, gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			heads.Add(1)
		case http.MethodGet:
			gets.Add(1)
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &heads, &gets
}

func TestCheck_MustContainUsesOneGetNoHead(t *testing.T) {
	srv, heads, gets := methodServer(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) })
	c, e := ruleEntry(t, srv.URL, 10, configdoc.Obj{"mustContain": "hello"})
	if res := c.checkEntry(e); res.status != "up" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
	if heads.Load() != 0 || gets.Load() != 1 {
		t.Errorf("heads=%d gets=%d, want 0 and 1", heads.Load(), gets.Load())
	}
}

func bodyServer(t *testing.T, body string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheck_MustContainFound(t *testing.T) {
	c, e := ruleEntry(t, bodyServer(t, "<h1>Welcome Home</h1>").URL, 10, configdoc.Obj{"mustContain": "welcome home"})
	if res := c.checkEntry(e); res.status != "up" || res.detail != "" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_MustContainNotFound(t *testing.T) {
	c, e := ruleEntry(t, bodyServer(t, "nothing here").URL, 10, configdoc.Obj{"mustContain": "welcome"})
	if res := c.checkEntry(e); res.status != "down" || res.detail != "text not found in the first 256 KB" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_MustContainPastCapNotFound(t *testing.T) {
	past := strings.Repeat("x", maxMatchBody+10) + "NEEDLE"
	c, e := ruleEntry(t, bodyServer(t, past).URL, 10, configdoc.Obj{"mustContain": "needle"})
	if res := c.checkEntry(e); res.status != "down" || res.detail != "text not found in the first 256 KB" {
		t.Errorf("past cap: got %q/%q", res.status, res.detail)
	}
	atCap := strings.Repeat("x", maxMatchBody-6) + "NEEDLE"
	c, e = ruleEntry(t, bodyServer(t, atCap).URL, 10, configdoc.Obj{"mustContain": "needle"})
	if res := c.checkEntry(e); res.status != "up" {
		t.Errorf("ending at cap: got %q/%q", res.status, res.detail)
	}
}

func TestCheck_MustContainCodeFailsFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("welcome"))
	}))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL, 10, configdoc.Obj{"mustContain": "welcome"})
	res := c.checkEntry(e)
	if res.status != "down" || res.detail != "HTTP 500" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_MustContainBodyReadFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(200)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL, 10, configdoc.Obj{"mustContain": "welcome"})
	res := c.checkEntry(e)
	if res.status != "down" || !strings.HasPrefix(res.detail, "couldn't read the page") {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_MustContainSlowBodyTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(200)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	c, e := ruleEntry(t, srv.URL, 10, configdoc.Obj{"mustContain": "welcome", "timeoutSeconds": 1})
	res := c.checkEntry(e)
	if res.status != "down" || res.detail != "timed out after 1 s" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

func TestCheck_NoRulesBehavesAsBefore(t *testing.T) {
	srv, heads, gets := methodServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	c, e := ruleEntry(t, srv.URL, 10, nil)
	res := c.checkEntry(e)
	if res.status != "up" || res.detail != "HTTP 401 (asks for login)" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
	if heads.Load() != 1 || gets.Load() != 0 {
		t.Errorf("heads=%d gets=%d", heads.Load(), gets.Load())
	}
}

// fullBacklogListener returns a loopback address whose accept queue is full,
// so further connection attempts hang (SYNs are dropped) without the LAN.
func fullBacklogListener(t *testing.T) string {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Skipf("socket: %v", err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Skipf("bind: %v", err)
	}
	if err := syscall.Listen(fd, 0); err != nil {
		t.Skipf("listen: %v", err)
	}
	sa, _ := syscall.Getsockname(fd)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(sa.(*syscall.SockaddrInet4).Port))
	// Fill the queue; stop once an attempt no longer completes quickly.
	for i := 0; i < 8; i++ {
		c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if err != nil {
			return addr
		}
		t.Cleanup(func() { c.Close() })
	}
	t.Skip("could not fill the accept backlog")
	return ""
}

func TestCheck_SSHOnlyTimeout(t *testing.T) {
	addr := fullBacklogListener(t)
	c, e := ruleEntry(t, "ssh://"+addr, 10,
		configdoc.Obj{"upCodes": "500", "mustContain": "x", "timeoutSeconds": 1})
	if e.TimeoutSeconds != 1 {
		t.Fatalf("ssh entry timeout %d, want 1", e.TimeoutSeconds)
	}
	start := time.Now()
	res := c.checkEntry(e)
	if res.status != "down" || res.detail != "timed out after 1 s" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

// A reachable ssh tile ignores stored HTTP rules.
func TestCheck_SSHIgnoresHTTPRules(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	c, e := ruleEntry(t, "ssh://"+ln.Addr().String(), 10,
		configdoc.Obj{"upCodes": "500", "mustContain": "x", "timeoutSeconds": 3})
	if res := c.checkEntry(e); res.status != "up" || res.detail != "" {
		t.Errorf("got %q/%q", res.status, res.detail)
	}
}

// The transport must not cap a dial below the longest allowed timeout.
func TestClient_DialNotCappedBelowRequestTimeout(t *testing.T) {
	c, _, _ := newTestCheckerRaw(t, `{}`)
	if d := c.dialer(0); d.Timeout != 0 {
		t.Errorf("dialer timeout %v, want 0 (context bounds it)", d.Timeout)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	// Body-less sanity: a dial with a 45 s context to a live listener works.
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	conn, err := c.client.Transport.(*http.Transport).DialContext(ctx, "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestRuleSignature_UrlAndTimeoutChangeIt(t *testing.T) {
	base := Entry{ID: "e1", URL: "http://a.test", TimeoutSeconds: 5}
	same := ruleSignature(base)
	if ruleSignature(base) != same {
		t.Fatal("not stable")
	}
	u := base
	u.URL = "http://b.test"
	if ruleSignature(u) == same {
		t.Error("URL change not in signature")
	}
	to := base
	to.TimeoutSeconds = 9
	if ruleSignature(to) == same {
		t.Error("timeout change not in signature")
	}
}

func TestRulesChanged_UrlOrTimeoutChange(t *testing.T) {
	c, _, _ := newTestChecker(t, `{"dashboards":[]}`)
	e := Entry{ID: "e1", URL: "http://a.test", TimeoutSeconds: 5}
	c.markChecked(e, time.Now())
	if c.rulesChanged(e) {
		t.Fatal("unchanged entry reported changed")
	}
	e.URL = "http://b.test"
	if !c.rulesChanged(e) {
		t.Error("URL change not noticed")
	}
}
