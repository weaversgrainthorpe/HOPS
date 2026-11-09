//go:build !windows

package api

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/prompt"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

const hops = "http://hops.lan"

type fakeAsker struct {
	mu       sync.Mutex
	allowFn  func(origin string) (bool, error) // if set, used instead of allow/askErr, unlocked
	allow    bool
	askErr   error
	asked    []string
	folder   string
	chooseEr error
	opened   []string
}

func (f *fakeAsker) AskAllow(origin string) (bool, error) {
	f.mu.Lock()
	f.asked = append(f.asked, origin)
	fn := f.allowFn
	f.mu.Unlock()
	if fn != nil {
		return fn(origin)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.allow, f.askErr
}

func (f *fakeAsker) askedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func (f *fakeAsker) ChooseFolder(start string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.folder, f.chooseEr
}

func (f *fakeAsker) OpenFolder(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, path)
	return nil
}

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	store  *settings.Store
	asker  *fakeAsker
	folder string
	api    *Server
}

func newHarness(t *testing.T) *harness { return newHarnessScaled(t, 1) }

func newHarnessScaled(t *testing.T, scale float64) *harness {
	t.Helper()
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := store.SetFolder(folder); err != nil {
		t.Fatal(err)
	}
	asker := &fakeAsker{allow: true}
	srv := httptest.NewUnstartedServer(nil)
	s := New(Config{
		Version: "3.2.0-test", Account: "jo", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Store: store, Runner: runner.New(1 << 20), Asker: asker, TimeScale: scale,
		Port: srv.Listener.Addr().(*net.TCPAddr).Port,
	})
	srv.Config.Handler = s
	srv.Start()
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, store: store, asker: asker, folder: folder, api: s}
}

// do sends a request with an Origin (if not "") and a token (if not "").
func (h *harness) do(method, path, origin, token, body string, hdr ...string) (*http.Response, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if token != "" {
		req.Header.Set("X-HOPS-Helper-Token", token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	if len(raw) > 0 && raw[0] == '{' {
		if err := json.Unmarshal(raw, &m); err != nil {
			h.t.Fatalf("%s %s: bad JSON %q", method, path, raw)
		}
	}
	return res, m
}

func (h *harness) pair(origin string) string {
	h.t.Helper()
	tok, _ := h.pairID(origin)
	return tok
}

// pairID connects origin and returns the token and its tokenId.
func (h *harness) pairID(origin string) (string, string) {
	h.t.Helper()
	res, m := h.do("POST", "/v1/pair", origin, "", "")
	if res.StatusCode != 200 {
		h.t.Fatalf("pair = %d %v", res.StatusCode, m)
	}
	tok, _ := m["token"].(string)
	id, _ := m["tokenId"].(string)
	if tok == "" || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) || len(m) != 2 {
		h.t.Fatalf("pair gave %v, want {token, tokenId}", m)
	}
	return tok, id
}

func (h *harness) script(name, body string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.folder, name), []byte(body), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

func wantError(t *testing.T, res *http.Response, m map[string]any, code int, errName string) {
	t.Helper()
	if res.StatusCode != code || m["error"] != errName {
		t.Errorf("got %d %v, want %d {error:%s}", res.StatusCode, m, code, errName)
	}
}

func TestHelloNoToken(t *testing.T) {
	h := newHarness(t)
	res, m := h.do("GET", "/v1/hello", hops, "", "")
	if res.StatusCode != 200 {
		t.Fatalf("hello = %d", res.StatusCode)
	}
	// Without a valid token: no account name (privacy ruling).
	if len(m) != 5 || m["app"] != "hops-helper" || m["version"] != "3.2.0-test" || m["os"] != runtime.GOOS ||
		m["arch"] != runtime.GOARCH || m["connected"] != false {
		t.Errorf("hello = %v, want only app, version, os, arch, connected", m)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != hops || res.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Errorf("CORS headers %v", res.Header)
	}
	// connected is true for this origin with its token, and for no other.
	tok := h.pair(hops)
	if _, m := h.do("GET", "/v1/hello", hops, tok, ""); m["connected"] != true || m["account"] != "jo" {
		t.Errorf("hello with token = %v", m)
	}
	if _, m := h.do("GET", "/v1/hello", "http://other.lan", tok, ""); m["connected"] != false || m["account"] != nil {
		t.Errorf("hello from another origin = %v", m)
	}
	if _, m := h.do("GET", "/v1/hello", hops, "", ""); m["connected"] != false {
		t.Errorf("hello without the token = %v", m)
	}
}

func TestPairAllowReturnsTokenStoredHashed(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	if got := h.asker.asked; len(got) != 1 || got[0] != hops {
		t.Errorf("asked %v", got)
	}
	raw, err := os.ReadFile(h.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tok) || !strings.Contains(string(raw), settings.HashToken(tok)) {
		t.Errorf("settings file holds %s", raw)
	}
	if res, _ := h.do("GET", "/v1/actions", hops, tok, ""); res.StatusCode != 200 {
		t.Errorf("token not accepted: %d", res.StatusCode)
	}
}

func TestPairDenied403(t *testing.T) {
	h := newHarness(t)
	h.asker.allow = false
	res, m := h.do("POST", "/v1/pair", hops, "", "")
	wantError(t, res, m, 403, "denied")
	if h.store.HasOrigin(hops) {
		t.Error("a denied origin was stored")
	}
	// Straight after a Deny, the same origin is refused without a new dialog.
	res, m = h.do("POST", "/v1/pair", hops, "", "")
	wantError(t, res, m, 403, "denied")
	if n := len(h.asker.asked); n != 1 {
		t.Errorf("asked %d times, want 1", n)
	}
}

func TestPairCouldNotAsk(t *testing.T) {
	h := newHarness(t)
	h.asker.askErr = &prompt.CouldNotAsk{What: "the Allow step", Tried: []string{"zenity"},
		Errs: []error{errors.New("zenity: secret local detail")}}
	res, m := h.do("POST", "/v1/pair", hops, "", "")
	reason := fmt.Sprint(m["reason"])
	if res.StatusCode != 500 || m["error"] != "could-not-ask" || !strings.Contains(reason, "couldn't show the Allow step") ||
		!strings.Contains(reason, "zenity") {
		t.Errorf("got %d %v", res.StatusCode, m)
	}
	// pair needs no token, so local error text is not sent to the site.
	if strings.Contains(reason, "secret local detail") {
		t.Errorf("internal error text sent to any site: %q", reason)
	}
	h.asker.askErr = errors.New("something odd")
	if _, m := h.do("POST", "/v1/pair", hops, "", ""); m["error"] != "could-not-ask" || strings.Contains(fmt.Sprint(m["reason"]), "odd") {
		t.Errorf("plain error: %v", m)
	}
}

func TestPairBadOrigin(t *testing.T) {
	h := newHarness(t)
	for _, o := range []string{"", "null", "file://", "http://hops.lan/path", "ftp://hops.lan", "http://a b"} {
		res, m := h.do("POST", "/v1/pair", o, "", "")
		wantError(t, res, m, 400, "bad-origin")
	}
	if len(h.asker.asked) != 0 {
		t.Errorf("asked for %v", h.asker.asked)
	}
}

func TestUnknownOrigin403(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	for _, o := range []string{"http://other.lan", ""} {
		for _, p := range []string{"GET /v1/actions", "GET /v1/runs", "POST /v1/unpair", "POST /v1/folder/open"} {
			method, path, _ := strings.Cut(p, " ")
			res, m := h.do(method, path, o, tok, "")
			wantError(t, res, m, 403, "origin-not-allowed")
		}
	}
}

func TestMissingToken401(t *testing.T) {
	h := newHarness(t)
	h.pair(hops)
	for _, tok := range []string{"", "not-the-token"} {
		for _, p := range []string{"GET /v1/actions", "GET /v1/runs", "POST /v1/runs", "POST /v1/folder/choose", "POST /v1/folder/open", "POST /v1/unpair", "GET /v1/runs/x/stream", "POST /v1/runs/x/stop"} {
			method, path, _ := strings.Cut(p, " ")
			res, m := h.do(method, path, hops, tok, "")
			wantError(t, res, m, 401, "not-connected")
		}
	}
}

func TestPNAHeadersOnPreflight(t *testing.T) {
	h := newHarness(t)
	res, _ := h.do("OPTIONS", "/v1/runs", hops, "", "",
		"Access-Control-Request-Method", "POST",
		"Access-Control-Request-Headers", "content-type,x-hops-helper-token",
		"Access-Control-Request-Private-Network", "true")
	if res.StatusCode != 204 {
		t.Errorf("preflight = %d", res.StatusCode)
	}
	hd := res.Header
	if hd.Get("Access-Control-Allow-Private-Network") != "true" || hd.Get("Access-Control-Allow-Origin") != hops ||
		!strings.Contains(hd.Get("Access-Control-Allow-Headers"), "X-HOPS-Helper-Token") ||
		!strings.Contains(hd.Get("Access-Control-Allow-Headers"), "Last-Event-ID") ||
		!strings.Contains(hd.Get("Access-Control-Allow-Methods"), "POST") || !strings.Contains(hd.Get("Vary"), "Origin") {
		t.Errorf("preflight headers %v", hd)
	}
	// Errors carry them too, so the page can read why.
	res, _ = h.do("GET", "/v1/actions", hops, "", "")
	if res.Header.Get("Access-Control-Allow-Private-Network") != "true" || res.Header.Get("Access-Control-Allow-Origin") != hops {
		t.Errorf("error response headers %v", res.Header)
	}
}

func TestBadHostRefused(t *testing.T) {
	// DNS rebinding: a page on evil.example resolving to 127.0.0.1.
	h := newHarness(t)
	req, _ := http.NewRequest("GET", h.srv.URL+"/v1/hello", nil)
	req.Host = "evil.example:47821"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Errorf("hello via a foreign Host = %d", res.StatusCode)
	}
	// The right name with another port (a same-host proxy) is refused too.
	for host, want := range map[string]int{"127.0.0.1:1": 403, "localhost:1": 403, h.srv.Listener.Addr().String(): 200} {
		req, _ := http.NewRequest("GET", h.srv.URL+"/v1/hello", nil)
		req.Host = host
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("Host %s = %d, want %d", host, res.StatusCode, want)
		}
	}
}

func TestActionsListing(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	h.script("backup.sh", "#!/bin/sh\n")
	os.WriteFile(filepath.Join(h.folder, "notes.txt"), nil, 0o644)
	res, m := h.do("GET", "/v1/actions", hops, tok, "")
	if res.StatusCode != 200 || m["folder"] != h.folder {
		t.Fatalf("%d %v", res.StatusCode, m)
	}
	acts, _ := m["actions"].([]any)
	ign, _ := m["ignored"].([]any)
	if len(acts) != 1 || acts[0].(map[string]any)["name"] != "backup" || len(ign) != 1 || m["folderError"] != nil {
		t.Errorf("listing %v", m)
	}
	os.RemoveAll(h.folder)
	_, m = h.do("GET", "/v1/actions", hops, tok, "")
	if fe, _ := m["folderError"].(string); !strings.Contains(fe, h.folder) {
		t.Errorf("missing folder gave %v", m)
	}
}

func TestFolderChooseAndOpen(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	chosen := t.TempDir()
	h.asker.folder = chosen
	res, m := h.do("POST", "/v1/folder/choose", hops, tok, "")
	if res.StatusCode != 200 || m["folder"] != chosen || h.store.Folder() != chosen {
		t.Errorf("choose = %d %v, stored %q", res.StatusCode, m, h.store.Folder())
	}
	h.asker.chooseEr = prompt.ErrCancelled
	res, m = h.do("POST", "/v1/folder/choose", hops, tok, "")
	wantError(t, res, m, 409, "cancelled")
	if h.store.Folder() != chosen {
		t.Error("a cancel changed the folder")
	}

	if res, _ := h.do("POST", "/v1/folder/open", hops, tok, ""); res.StatusCode != 204 || len(h.asker.opened) != 1 || h.asker.opened[0] != chosen {
		t.Errorf("open = %d, opened %v", res.StatusCode, h.asker.opened)
	}
	os.RemoveAll(chosen)
	res, m = h.do("POST", "/v1/folder/open", hops, tok, "")
	if res.StatusCode != 409 || m["error"] != "no-folder" || m["reason"] == nil {
		t.Errorf("open a gone folder = %d %v", res.StatusCode, m)
	}
}

// sseEvent is one parsed server-sent event.
type sseEvent struct {
	id    uint64
	event string
	data  map[string]any
}

// stream opens a run's SSE stream and returns a channel of its events. The
// channel closes when the response ends.
func (h *harness) stream(origin, token, runID string, lastID string) (*http.Response, <-chan sseEvent) {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.srv.URL+"/v1/runs/"+runID+"/stream", nil)
	req.Header.Set("Origin", origin)
	req.Header.Set("X-HOPS-Helper-Token", token)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	ch := make(chan sseEvent, 64)
	go func() {
		defer close(ch)
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.event != "" {
					ch <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, "id: "):
				ev.id, _ = strconv.ParseUint(line[4:], 10, 64)
			case strings.HasPrefix(line, "event: "):
				ev.event = line[7:]
			case strings.HasPrefix(line, "data: "):
				json.Unmarshal([]byte(line[6:]), &ev.data)
			}
		}
	}()
	return res, ch
}

func next(t *testing.T, ch <-chan sseEvent) sseEvent {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("stream ended early")
		}
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("no event within 10s")
	}
	return sseEvent{}
}

func (h *harness) startRun(origin, token, body string) (string, bool) {
	h.t.Helper()
	res, m := h.do("POST", "/v1/runs", origin, token, body)
	if res.StatusCode != 200 {
		h.t.Fatalf("start = %d %v", res.StatusCode, m)
	}
	id, _ := m["runId"].(string)
	existing, _ := m["existing"].(bool)
	return id, existing
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never appeared", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRunStreamReplayThenLive(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	sync := t.TempDir()
	h.script("talk.sh", fmt.Sprintf(`#!/bin/sh
echo a
sleep 0.2 # stdout and stderr are separate pipes: keep their order certain
echo b >&2
touch %[1]s/ready
while [ ! -e %[1]s/go ]; do sleep 0.02; done
echo c
`, sync))
	id, existing := h.startRun(hops, tok, `{"action":"talk","tileKey":"d1/t1"}`)
	if id == "" || existing {
		t.Fatalf("runId %q existing %v", id, existing)
	}
	waitFile(t, filepath.Join(sync, "ready"))
	time.Sleep(50 * time.Millisecond) // a and b are recorded

	res, ch := h.stream(hops, tok, id, "")
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type %q", ct)
	}
	// Replay first.
	if e := next(t, ch); e.event != "out" || e.data["line"] != "a" || e.id != 1 {
		t.Errorf("first = %+v", e)
	}
	if e := next(t, ch); e.event != "err" || e.data["line"] != "b" || e.id != 2 {
		t.Errorf("second = %+v", e)
	}
	// Then live.
	os.WriteFile(filepath.Join(sync, "go"), nil, 0o644)
	if e := next(t, ch); e.event != "out" || e.data["line"] != "c" || e.id != 3 {
		t.Errorf("live = %+v", e)
	}
	// Then the end, and the stream closes.
	e := next(t, ch)
	if e.event != "end" || e.data["status"] != "finished" || e.data["exitCode"] != 0.0 || e.data["durationMs"] == nil || e.id != 4 {
		t.Errorf("end = %+v", e)
	}
	if _, open := <-ch; open {
		t.Error("stream did not close after end")
	}

	// A reconnect with Last-Event-ID resumes after it: no repeats.
	_, ch = h.stream(hops, tok, id, "2")
	if e := next(t, ch); e.data["line"] != "c" || e.id != 3 {
		t.Errorf("resumed first = %+v", e)
	}
	if e := next(t, ch); e.event != "end" {
		t.Errorf("resumed second = %+v", e)
	}
}

func TestOneActiveRunPerTileKey(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	h.script("wait.sh", "#!/bin/sh\nsleep 30\n")
	type got struct {
		id       string
		existing bool
	}
	results := make(chan got, 10)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, m := h.do("POST", "/v1/runs", hops, tok, `{"action":"wait","tileKey":"d1/t1"}`)
			if res.StatusCode != 200 {
				t.Errorf("start = %d %v", res.StatusCode, m)
			}
			id, _ := m["runId"].(string)
			ex, _ := m["existing"].(bool)
			results <- got{id, ex}
		}()
	}
	wg.Wait()
	close(results)
	ids, fresh := map[string]bool{}, 0
	for r := range results {
		ids[r.id] = true
		if !r.existing {
			fresh++
		}
	}
	if len(ids) != 1 || fresh != 1 {
		t.Fatalf("%d run IDs, %d new; want 1 and 1", len(ids), fresh)
	}
	var id string
	for k := range ids {
		id = k
	}

	res, err := http.DefaultClient.Do(func() *http.Request {
		r, _ := http.NewRequest("GET", h.srv.URL+"/v1/runs", nil)
		r.Header.Set("Origin", hops)
		r.Header.Set("X-HOPS-Helper-Token", tok)
		return r
	}())
	if err != nil {
		t.Fatal(err)
	}
	var runs []map[string]any
	json.NewDecoder(res.Body).Decode(&runs)
	res.Body.Close()
	if len(runs) != 1 || runs[0]["runId"] != id || runs[0]["tileKey"] != "d1/t1" || runs[0]["action"] != "wait" ||
		runs[0]["state"] != "running" || runs[0]["startedAt"] == nil {
		t.Errorf("runs = %v", runs)
	}

	// Stop: 204, and the stream ends stopped.
	if res, _ := h.do("POST", "/v1/runs/"+id+"/stop", hops, tok, ""); res.StatusCode != 204 {
		t.Errorf("stop = %d", res.StatusCode)
	}
	_, ch := h.stream(hops, tok, id, "")
	if e := next(t, ch); e.event != "end" || e.data["status"] != "stopped" {
		t.Errorf("after stop = %+v", e)
	}
	// Ended: a new start makes a new run.
	if id2, ex := h.startRun(hops, tok, `{"action":"wait","tileKey":"d1/t1"}`); id2 == id || ex {
		t.Errorf("restart gave %q existing %v", id2, ex)
	} else {
		h.do("POST", "/v1/runs/"+id2+"/stop", hops, tok, "")
	}
}

func TestRunsAreSeparatePerOrigin(t *testing.T) {
	h := newHarness(t)
	a, b := h.pair(hops), h.pair("https://other.lan")
	h.script("wait.sh", "#!/bin/sh\nsleep 30\n")
	idA, _ := h.startRun(hops, a, `{"action":"wait","tileKey":"d1/t1"}`)
	idB, exB := h.startRun("https://other.lan", b, `{"action":"wait","tileKey":"d1/t1"}`)
	if idA == idB || exB {
		t.Errorf("the same tile key on two HOPS addresses shared a run")
	}
	// Neither sees, streams or stops the other's run.
	if res, m := h.do("POST", "/v1/runs/"+idA+"/stop", "https://other.lan", b, ""); res.StatusCode != 404 || m["error"] != "no-such-run" {
		t.Errorf("foreign stop = %d %v", res.StatusCode, m)
	}
	if res, _ := h.stream("https://other.lan", b, idA, ""); res.StatusCode != 404 {
		t.Errorf("foreign stream = %d", res.StatusCode)
	}
	h.do("POST", "/v1/runs/"+idA+"/stop", hops, a, "")
	h.do("POST", "/v1/runs/"+idB+"/stop", "https://other.lan", b, "")
}

func TestRunBadRequests(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	for _, body := range []string{
		``, `{`, `{"action":"","tileKey":"d/t"}`, `{"action":"a/b","tileKey":"d/t"}`, `{"action":"a\\b","tileKey":"d/t"}`,
		`{"action":"` + strings.Repeat("x", 201) + `","tileKey":"d/t"}`, `{"action":"x","tileKey":""}`,
		`{"action":"x","tileKey":"d/t","stopAfterSeconds":0}`, `{"action":"x","tileKey":"d/t","stopAfterSeconds":-5}`,
		`{"action":"x","tileKey":"d/t","stopAfterSeconds":604801}`,
	} {
		res, m := h.do("POST", "/v1/runs", hops, tok, body)
		if res.StatusCode != 400 || m["error"] != "bad-request" || m["reason"] == nil {
			t.Errorf("%s: %d %v", body, res.StatusCode, m)
		}
	}
	if res, m := h.do("GET", "/v1/runs/nope/stream", hops, tok, ""); res.StatusCode != 404 || m["error"] != "no-such-run" {
		t.Errorf("unknown stream = %d %v", res.StatusCode, m)
	}
}

func TestMissingActionAndScaledStopAfter(t *testing.T) {
	h := newHarnessScaled(t, 60) // as the dev-only --test-time-scale 60: a minute is a second
	tok := h.pair(hops)
	id, _ := h.startRun(hops, tok, `{"action":"nothing","tileKey":"d/1"}`)
	_, ch := h.stream(hops, tok, id, "")
	if e := next(t, ch); e.event != "end" || e.data["status"] != "missing-action" || e.data["reason"] == nil {
		t.Errorf("missing = %+v", e)
	}

	h.script("wait.sh", "#!/bin/sh\nsleep 30\n")
	start := time.Now()
	id, _ = h.startRun(hops, tok, `{"action":"wait","tileKey":"d/2","stopAfterSeconds":60}`)
	_, ch = h.stream(hops, tok, id, "")
	if e := next(t, ch); e.event != "end" || e.data["status"] != "timed-out" {
		t.Errorf("stopAfter = %+v", e)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("timed out after %v, want about 1s", d)
	}
}

func TestUnpairRevokes(t *testing.T) {
	h := newHarness(t)
	a := h.pair(hops)
	b := h.pair(hops) // a second browser
	if res, _ := h.do("POST", "/v1/unpair", hops, a, ""); res.StatusCode != 204 {
		t.Fatalf("unpair = %d", res.StatusCode)
	}
	res, m := h.do("GET", "/v1/actions", hops, a, "")
	wantError(t, res, m, 401, "not-connected")
	if res, _ := h.do("GET", "/v1/actions", hops, b, ""); res.StatusCode != 200 {
		t.Errorf("the other browser's token stopped working: %d", res.StatusCode)
	}
	h.do("POST", "/v1/unpair", hops, b, "")
	res, m = h.do("GET", "/v1/actions", hops, b, "")
	wantError(t, res, m, 403, "origin-not-allowed")
	if _, m := h.do("GET", "/v1/hello", hops, b, ""); m["connected"] != false {
		t.Errorf("hello after unpair = %v", m)
	}
}

func TestPortFallback(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:47821")
	if err != nil {
		t.Skipf("can't hold 47821 for the test (in use already?): %v", err)
	}
	defer busy.Close()
	ln, err := Listen(DefaultPorts)
	if err != nil {
		t.Skipf("47822 and 47823 are in use here too: %v", err)
	}
	defer ln.Close()
	if got := ln.Addr().String(); got != "127.0.0.1:47822" {
		t.Errorf("bound %s, want 127.0.0.1:47822", got)
	}

	// All three busy: an error that names them.
	var held []net.Listener
	var ports []int
	for i := 0; i < 3; i++ {
		l, _ := net.Listen("tcp4", "127.0.0.1:0")
		held = append(held, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	defer func() {
		for _, l := range held {
			l.Close()
		}
	}()
	if _, err := Listen(ports); err == nil || !strings.Contains(err.Error(), strconv.Itoa(ports[2])) {
		t.Errorf("all busy: %v", err)
	}
}

func TestListensLoopbackOnly(t *testing.T) {
	l, _ := net.Listen("tcp4", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ln, err := Listen([]int{port})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if ip := ln.Addr().(*net.TCPAddr).IP; !ip.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("listening on %v", ip)
	}
	go http.Serve(ln, http.NotFoundHandler())
	addrs, _ := net.InterfaceAddrs()
	tried := 0
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil {
			continue
		}
		tried++
		c, err := net.DialTimeout("tcp4", net.JoinHostPort(ipn.IP.String(), strconv.Itoa(port)), time.Second)
		if err == nil {
			c.Close()
			t.Errorf("reachable on %v", ipn.IP)
		}
	}
	if tried == 0 {
		t.Skip("no non-loopback IPv4 address on this machine to try from; only the bind address was checked")
	}
}

// A loud script and a slow reader: the runner cuts the stream's subscription
// off, the handler resubscribes, and the client still sees ids in order with
// no repeats, any gap marked by the trimmed note, and the end.
func TestStreamSurvivesCutOff(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	h.script("loud.sh", "#!/bin/sh\ni=0\nwhile [ $i -lt 200000 ]; do echo line$i; i=$((i+1)); done\n")
	id, _ := h.startRun(hops, tok, `{"action":"loud","tileKey":"d/1"}`)
	_, ch := h.stream(hops, tok, id, "")
	time.Sleep(300 * time.Millisecond) // fall behind
	var last uint64
	lines, gaps := 0, 0
	for {
		e := next(t, ch)
		if e.id <= last {
			t.Fatalf("id %d after %d", e.id, last)
		}
		trimmed := strings.HasPrefix(fmt.Sprint(e.data["line"]), "… earlier output trimmed")
		if e.id != last+1 && !trimmed {
			t.Fatalf("gap after %d: %d (%+v)", last, e.id, e)
		}
		if trimmed {
			gaps++
		}
		last = e.id
		if e.event == "end" {
			if e.data["status"] != "finished" {
				t.Errorf("end = %+v", e)
			}
			break
		}
		lines++
		if lines%2000 == 0 {
			time.Sleep(time.Millisecond) // stay slow
		}
	}
	if last != 200001 {
		t.Errorf("last id %d, want 200001", last)
	}
	t.Logf("%d lines received, %d trimmed gaps", lines, gaps)
}

// I2: while one Allow dialog is up, more pair requests are refused at once
// (409 busy), not queued to pop up one after another; after a Deny, other
// sites wait a few seconds too.
func TestPairWhileDialogUpIsBusy(t *testing.T) {
	h := newHarness(t)
	release := make(chan bool)
	h.asker.allowFn = func(string) (bool, error) { return <-release, nil }
	first := make(chan int, 1)
	go func() {
		res, _ := h.do("POST", "/v1/pair", hops, "", "")
		first <- res.StatusCode
	}()
	for h.asker.askedCount() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, m := h.do("POST", "/v1/pair", fmt.Sprintf("http://a%d.evil.example", i), "", "")
			if res.StatusCode != 409 || m["error"] != "busy" || m["reason"] == nil {
				t.Errorf("queued pair = %d %v", res.StatusCode, m)
			}
		}(i)
	}
	wg.Wait()
	release <- false // Deny
	if code := <-first; code != 403 {
		t.Errorf("denied pair = %d", code)
	}
	if n := h.asker.askedCount(); n != 1 {
		t.Errorf("%d dialogs, want 1", n)
	}
	// Straight after a Deny: another site gets busy, without a dialog.
	h.asker.allowFn = nil
	res, m := h.do("POST", "/v1/pair", "http://b.evil.example", "", "")
	if res.StatusCode != 409 || m["error"] != "busy" {
		t.Errorf("pair just after a Deny = %d %v", res.StatusCode, m)
	}
	if n := h.asker.askedCount(); n != 1 {
		t.Errorf("%d dialogs, want 1", n)
	}
}

// I4: a dialog nobody answers ends at the time limit with could-not-ask
// "no answer", and the next request is not blocked behind it.
func TestDialogTimeLimitFreesTheSlot(t *testing.T) {
	h := newHarness(t)
	h.api.askLimit = 200 * time.Millisecond
	stuck := make(chan struct{})
	defer close(stuck)
	h.asker.allowFn = func(string) (bool, error) { <-stuck; return false, nil }
	start := time.Now()
	res, m := h.do("POST", "/v1/pair", hops, "", "")
	if res.StatusCode != 500 || m["error"] != "could-not-ask" || !strings.Contains(fmt.Sprint(m["reason"]), "No answer") {
		t.Errorf("unanswered pair = %d %v", res.StatusCode, m)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	h.asker.mu.Lock()
	h.asker.allowFn = nil
	h.asker.mu.Unlock()
	if res, m := h.do("POST", "/v1/pair", hops, "", ""); res.StatusCode != 200 {
		t.Errorf("next pair after a time-out = %d %v", res.StatusCode, m)
	}
	// An asker that times out itself says so the same way.
	h.asker.mu.Lock()
	h.asker.allowFn = func(string) (bool, error) { return false, prompt.ErrNoAnswer }
	h.asker.mu.Unlock()
	if _, m := h.do("POST", "/v1/pair", "http://x.lan", "", ""); m["error"] != "could-not-ask" || !strings.Contains(fmt.Sprint(m["reason"]), "No answer") {
		t.Errorf("asker time-out = %v", m)
	}
}

// M7: a folder from any chooser is checked before it is saved.
func TestChosenFolderIsChecked(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	for _, bad := range []string{filepath.Join(h.folder, "gone"), "relative/dir"} {
		h.asker.folder = bad
		res, m := h.do("POST", "/v1/folder/choose", hops, tok, "")
		if res.StatusCode != 500 || m["error"] != "could-not-ask" || m["reason"] == nil {
			t.Errorf("%s: %d %v", bad, res.StatusCode, m)
		}
		if h.store.Folder() != h.folder {
			t.Errorf("a bad folder was saved: %q", h.store.Folder())
		}
	}
}

// The helper's own settings folder can't be chosen as the HOPS actions
// folder, with a reason the person can read.
func TestChoosingTheHelpersOwnFolderIsRefused(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	h.asker.folder = h.store.Dir()
	res, m := h.do("POST", "/v1/folder/choose", hops, tok, "")
	if res.StatusCode != 409 || m["error"] != "own-folder" || m["reason"] != "That's the helper's own settings folder — choose another." {
		t.Errorf("%d %v", res.StatusCode, m)
	}
	if h.store.Folder() != h.folder {
		t.Errorf("the own folder was saved: %q", h.store.Folder())
	}
}

// A reconnect with Last-Event-ID at or past the end's seq gets the end
// again and the stream closes: it never resubscribes in a loop.
func TestStreamResumeAfterEndGivesEndAgain(t *testing.T) {
	h := newHarness(t)
	tok := h.pair(hops)
	h.script("quick.sh", "#!/bin/sh\necho one\n")
	id, _ := h.startRun(hops, tok, `{"action":"quick","tileKey":"d1/t9"}`)
	_, ch := h.stream(hops, tok, id, "")
	var end sseEvent
	for e := next(t, ch); ; e = next(t, ch) {
		if e.event == "end" {
			end = e
			break
		}
	}
	for _, last := range []string{fmt.Sprint(end.id), fmt.Sprint(end.id + 50)} {
		_, ch := h.stream(hops, tok, id, last)
		e := next(t, ch)
		if e.event != "end" || e.id != end.id || e.data["status"] != "finished" {
			t.Errorf("Last-Event-ID %s: got %+v, want the end again", last, e)
		}
		select {
		case _, open := <-ch:
			if open {
				t.Errorf("Last-Event-ID %s: more after the end", last)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("Last-Event-ID %s: the stream didn't close after the end", last)
		}
	}
}

// The proof a real helper gives: HMAC-SHA256 keyed by SHA-256(token) over
// "hops-helper-prove-v1 <port> <challenge>".
func wantProof(token string, port int, challenge string) string {
	key := sha256.Sum256([]byte(token))
	m := hmac.New(sha256.New, key[:])
	fmt.Fprintf(m, "hops-helper-prove-v1 %d %s", port, challenge)
	return hex.EncodeToString(m.Sum(nil))
}

const challenge = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

func (h *harness) prove(origin, body string) (*http.Response, map[string]any) {
	h.t.Helper()
	return h.do("POST", "/v1/prove", origin, "", body)
}

// POST /v1/prove: the helper proves it holds the token's hash for that
// tokenId under this Origin, without the browser sending the token.
func TestProve(t *testing.T) {
	h := newHarness(t)
	tok, id := h.pairID(hops)
	port := h.srv.Listener.Addr().(*net.TCPAddr).Port
	res, m := h.prove(hops, fmt.Sprintf(`{"tokenId":%q,"challenge":%q}`, id, challenge))
	if res.StatusCode != 200 || len(m) != 1 || m["proof"] != wantProof(tok, port, challenge) {
		t.Fatalf("prove = %d %v, want %s", res.StatusCode, m, wantProof(tok, port, challenge))
	}
	// The proof is bound to the port: a program on another port relaying
	// to this helper gets a proof the browser won't accept for its port.
	if m["proof"] == wantProof(tok, port+1, challenge) {
		t.Error("the proof doesn't depend on the port")
	}
	// Another HOPS address's tokenId, and an unknown one: 404, nothing else.
	for _, c := range []struct{ origin, id string }{
		{"http://other.lan", id},
		{hops, "0123456789abcdef0123456789abcdef"},
		{"", id},
	} {
		res, m := h.prove(c.origin, fmt.Sprintf(`{"tokenId":%q,"challenge":%q}`, c.id, challenge))
		if res.StatusCode != 404 || m["error"] != "unknown-connection" || len(m) != 1 {
			t.Errorf("prove(%q, %q) = %d %v, want 404 unknown-connection only", c.origin, c.id, res.StatusCode, m)
		}
	}
	// Badly formed requests.
	for _, body := range []string{
		`{"tokenId":"` + id + `","challenge":"short"}`,
		`{"tokenId":"` + id + `","challenge":"` + strings.ToUpper(challenge) + `"}`,
		`{"tokenId":"x","challenge":"` + challenge + `"}`,
		`{"challenge":"` + challenge + `"}`,
		`not json`,
	} {
		if res, m := h.prove(hops, body); res.StatusCode != 400 || m["error"] != "bad-request" {
			t.Errorf("prove(%s) = %d %v, want 400 bad-request", body, res.StatusCode, m)
		}
	}
}

// A program that answers like the helper but doesn't hold the token (here:
// another helper install with its own connection for the same HOPS address)
// can't give the proof for this browser's tokenId and challenge.
func TestProveImpersonatorCannotProve(t *testing.T) {
	real, other := newHarness(t), newHarness(t)
	tok, id := real.pairID(hops)
	other.pairID(hops)
	port := other.srv.Listener.Addr().(*net.TCPAddr).Port
	res, m := other.prove(hops, fmt.Sprintf(`{"tokenId":%q,"challenge":%q}`, id, challenge))
	if res.StatusCode == 200 && m["proof"] == wantProof(tok, port, challenge) {
		t.Fatal("a helper without the token produced the proof")
	}
	if res.StatusCode != 404 {
		t.Errorf("prove on another install = %d %v", res.StatusCode, m)
	}
}

// No untokened call ever hands out an identifier for this computer.
func TestUntokenedCallsGiveNoID(t *testing.T) {
	h := newHarness(t)
	h.pairID(hops)
	h.asker.allow = false
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/v1/hello", ""},
		{"POST", "/v1/prove", `{"tokenId":"0123456789abcdef0123456789abcdef","challenge":"` + challenge + `"}`},
		{"POST", "/v1/pair", ""}, // denied
		{"GET", "/v1/actions", ""},
	} {
		for _, origin := range []string{hops, "https://tracker.example"} {
			_, m := h.do(c.method, c.path, origin, "", c.body)
			for k := range m {
				switch k {
				case "app", "version", "os", "arch", "connected", "error", "reason":
				default:
					t.Errorf("%s %s from %s gave %q: %v", c.method, c.path, origin, k, m)
				}
			}
		}
	}
}

// prove is rate-limited per HOPS address; other addresses are unaffected.
func TestProveRateLimited(t *testing.T) {
	h := newHarness(t)
	_, id := h.pairID(hops)
	h.api.proveLimit = 3
	body := fmt.Sprintf(`{"tokenId":%q,"challenge":%q}`, id, challenge)
	for i := 0; i < 3; i++ {
		if res, _ := h.prove(hops, body); res.StatusCode != 200 {
			t.Fatalf("prove %d = %d", i, res.StatusCode)
		}
	}
	if res, m := h.prove(hops, body); res.StatusCode != 429 || m["error"] != "rate-limited" {
		t.Errorf("4th prove = %d %v, want 429 rate-limited", res.StatusCode, m)
	}
	if res, _ := h.prove("http://other.lan", body); res.StatusCode != 404 {
		t.Errorf("another address was limited too: %d", res.StatusCode)
	}
}

// N3-M1: only connected HOPS addresses are counted for prove's limit, so
// prove requests from many unconnected Origins can't fill the table and
// lock a real HOPS address out. An unconnected Origin gets the same 404.
func TestProveUnconnectedOriginsAreNotTracked(t *testing.T) {
	h := newHarness(t)
	tok, id := h.pairID(hops)
	port := h.srv.Listener.Addr().(*net.TCPAddr).Port
	body := fmt.Sprintf(`{"tokenId":%q,"challenge":%q}`, id, challenge)
	for i := 0; i < maxProveOrigins+44; i++ {
		res, m := h.prove(fmt.Sprintf("http://n%d.example", i), body)
		if res.StatusCode != 404 || m["error"] != "unknown-connection" || len(m) != 1 {
			t.Fatalf("unconnected prove %d = %d %v, want 404 unknown-connection only", i, res.StatusCode, m)
		}
	}
	h.api.mu.Lock()
	n := len(h.api.proveSeen)
	h.api.mu.Unlock()
	if n != 0 {
		t.Errorf("%d unconnected Origins were tracked", n)
	}
	if res, m := h.prove(hops, body); res.StatusCode != 200 || m["proof"] != wantProof(tok, port, challenge) {
		t.Errorf("the HOPS address was locked out: %d %v", res.StatusCode, m)
	}
}
