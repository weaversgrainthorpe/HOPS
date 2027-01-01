package link

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
)

// ---- a fake HOPS -------------------------------------------------------------

type wireReport struct {
	Hello   *Hello `json:"hello"`
	Actions *struct {
		ID      string          `json:"id"`
		Listing actions.Listing `json:"listing"`
	} `json:"actions"`
	Events []Event `json:"events"`
}

type fakeConn struct {
	cmds chan string
	drop chan struct{}
}

type fakeHOPS struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	links    int
	conn     *fakeConn
	auths    []string
	reports  []wireReport // accepted (204) reports, in order
	received int          // every report, accepted or not
	// linkStatus/linkBody, when set, answer GET /api/helpers/link.
	linkStatus int
	linkBody   string
	// hook decides each report's status (204 when nil); it runs with mu held.
	hook func(r wireReport) int
}

func newFake(t *testing.T) *fakeHOPS {
	f := &fakeHOPS{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/helpers/link", f.link)
	mux.HandleFunc("POST /api/helpers/report", f.report)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeHOPS) link(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	if f.linkStatus != 0 {
		st, body := f.linkStatus, f.linkBody
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		io.WriteString(w, body)
		return
	}
	f.links++
	c := &fakeConn{cmds: make(chan string, 16), drop: make(chan struct{})}
	if f.conn != nil {
		close(f.conn.drop) // a second link replaces the first
	}
	f.conn = c
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	w.(http.Flusher).Flush()
	for {
		select {
		case line := <-c.cmds:
			io.WriteString(w, line+"\n")
			w.(http.Flusher).Flush()
		case <-c.drop:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (f *fakeHOPS) report(w http.ResponseWriter, r *http.Request) {
	var rep wireReport
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
		f.t.Errorf("report isn't JSON: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	f.received++
	st := http.StatusNoContent
	if f.hook != nil {
		st = f.hook(rep)
	}
	if st == http.StatusNoContent {
		f.reports = append(f.reports, rep)
	}
	f.mu.Unlock()
	w.WriteHeader(st)
}

// send puts a command on the current link.
func (f *fakeHOPS) send(line string) {
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if c == nil {
		f.t.Fatal("no link to send on")
	}
	c.cmds <- line
}

// dropLocked ends the current link; call with mu held.
func (f *fakeHOPS) dropLocked() {
	if f.conn != nil {
		close(f.conn.drop)
		f.conn = nil
	}
}

func (f *fakeHOPS) snapshot() (links int, reps []wireReport) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.links, append([]wireReport(nil), f.reports...)
}

// events are the accepted events for runID, in the order HOPS took them.
func (f *fakeHOPS) events(runID string) []Event {
	_, reps := f.snapshot()
	var out []Event
	for _, r := range reps {
		for _, e := range r.Events {
			if e.RunID == runID {
				out = append(out, e)
			}
		}
	}
	return out
}

func (f *fakeHOPS) ended(runID string) *runner.EndInfo {
	for _, e := range f.events(runID) {
		if e.Kind == "end" {
			return e.End
		}
	}
	return nil
}

func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ---- the client under test ---------------------------------------------------

type harness struct {
	c      *Client
	folder string
	cur    atomic.Value // the folder the client sees
	done   chan error
	cancel context.CancelFunc

	logMu sync.Mutex
	logs  []string
}

func (h *harness) logged(sub string) bool {
	h.logMu.Lock()
	defer h.logMu.Unlock()
	for _, l := range h.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func newClient(t *testing.T, hops string, httpc *http.Client) *harness {
	h := &harness{folder: t.TempDir(), done: make(chan error, 1)}
	h.cur.Store(h.folder)
	h.c = &Client{
		HOPS: hops, HelperID: "h1", Secret: "s3cret",
		Runner: runner.New(1 << 20),
		Folder: func() string { return h.cur.Load().(string) },
		Hello:  Hello{Version: "3.2.0-test", OS: runtime.GOOS, Arch: runtime.GOARCH, Account: "jo"},
		HTTP:   httpc,
		Now:    time.Now,
		Logf: func(format string, args ...any) {
			h.logMu.Lock()
			h.logs = append(h.logs, fmt.Sprintf(format, args...))
			h.logMu.Unlock()
		},
	}
	h.c.tick = 5 * time.Millisecond
	h.c.backoffMin = 10 * time.Millisecond
	h.c.backoffMax = 40 * time.Millisecond
	h.c.retry = 10 * time.Millisecond
	return h
}

func (h *harness) start(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- h.c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(5 * time.Second):
			t.Error("Run didn't return after its context ended")
		}
	})
}

func (h *harness) script(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.folder, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func needSh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh scripts")
	}
}

// linked starts the client and waits for its hello.
func linked(t *testing.T) (*fakeHOPS, *harness) {
	f := newFake(t)
	h := newClient(t, f.srv.URL, f.srv.Client())
	h.start(t)
	waitFor(t, "the hello", 5*time.Second, func() bool {
		_, reps := f.snapshot()
		return len(reps) > 0
	})
	return f, h
}

// ---- tests -------------------------------------------------------------------

// A refusal is shown in HOPS's own words, with no web status and no code of
// HOPS's; an answer without a message (something else answering) keeps them.
func TestRefusalIsHOPSsWords(t *testing.T) {
	const words = "This computer's pairing doesn't match what HOPS has for it. Remove the computer in HOPS (Settings › HOPS helpers), then run a new command from Add a computer."
	for _, c := range []struct {
		status     int
		body, want string
	}{
		{http.StatusUnauthorized, `{"error":"repair-refused","message":"` + words + `"}`, words},
		{http.StatusBadGateway, "<html>nginx</html>", "HOPS answered 502 Bad Gateway"},
		{http.StatusMethodNotAllowed, `{"error":"method-not-allowed"}`, "HOPS answered 405 Method Not Allowed: method-not-allowed"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			io.WriteString(w, c.body)
		}))
		_, _, err := Pair(context.Background(), srv.URL, "code", Hello{Name: "nas"})
		srv.Close()
		if err == nil || err.Error() != c.want {
			t.Errorf("%d %s: %v, want %q", c.status, c.body, err, c.want)
		}
	}
	if strings.Contains(ErrNotKnown.Error(), "helper-removed") {
		t.Errorf("not known: %q", ErrNotKnown)
	}
}

// Unpair sends the helper's own credential to POST /api/helpers/unpair;
// 204 is done, anything else is an error with HOPS's words.
func TestUnpair(t *testing.T) {
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/helpers/unpair" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		a := r.Header.Get("Authorization")
		auth = append(auth, a)
		switch a {
		case "HOPS-Helper h-1.sec-1":
			w.WriteHeader(http.StatusNoContent)
		case "HOPS-Helper h-1.used":
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"established","message":"This computer has already linked to HOPS."}`)
		case "HOPS-Helper h-1.gone":
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"helper-removed"}`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":"server-error","message":"HOPS couldn't remove it. See HOPS's log."}`)
		}
	}))
	defer srv.Close()
	if err := Unpair(context.Background(), srv.URL+"/", "h-1", "sec-1"); err != nil {
		t.Errorf("Unpair: %v", err)
	}
	if err := Unpair(context.Background(), srv.URL, "h-1", "gone"); err == nil || errors.Is(err, ErrRemoved) ||
		!errors.Is(err, ErrNotKnown) {
		t.Errorf("refused: %v", err)
	}
	if err := Unpair(context.Background(), srv.URL, "h-1", "used"); !errors.Is(err, ErrEstablished) || err.Error() != "HOPS keeps a computer that has already linked to it" {
		t.Errorf("established: %v", err)
	}
	if err := Unpair(context.Background(), srv.URL, "h-1", "x"); err == nil || !strings.Contains(err.Error(), "HOPS couldn't remove it") {
		t.Errorf("server error: %v", err)
	}
	if err := Unpair(context.Background(), "http://unreachable.invalid", "h-1", "sec-1"); !errors.Is(err, ErrUnreachable) || !strings.HasPrefix(err.Error(), "can't reach HOPS at \"http://unreachable.invalid\": ") {
		t.Errorf("unreachable: %v", err)
	}
	if len(auth) != 4 || auth[0] != "HOPS-Helper h-1.sec-1" {
		t.Errorf("auth sent %q", auth)
	}
}

func TestPairSendsHelloAndStoresNothing(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/helpers/pair" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&got)
		if got["code"] == "PROXY" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "<html>sign in</html>")
			return
		}
		if got["code"] == "USED-1" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"code-invalid"}`)
			return
		}
		io.WriteString(w, `{"helperId":"h-42","secret":"sec-42"}`)
	}))
	defer srv.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	hello := Hello{Name: "pgdev", Version: "3.2.0", OS: "linux", Arch: "amd64", Account: "jo", Folder: "/home/jo/HOPS actions"}
	id, secret, err := Pair(context.Background(), srv.URL+"/", "K7Q-ABC", hello)
	if err != nil || id != "h-42" || secret != "sec-42" {
		t.Fatalf("Pair = %q %q %v", id, secret, err)
	}
	want := map[string]any{"code": "K7Q-ABC", "name": "pgdev", "os": "linux", "arch": "amd64", "account": "jo", "version": "3.2.0", "folder": "/home/jo/HOPS actions"}
	if len(got) != len(want) {
		t.Errorf("body %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("body %s = %v, want %v", k, got[k], v)
		}
	}
	if auth != "" {
		t.Errorf("pairing sent Authorization %q", auth)
	}
	// Pair keeps nothing itself: storing the link is the caller's job.
	if ents, _ := os.ReadDir(home); len(ents) != 0 {
		t.Errorf("Pair wrote %d entries under HOME", len(ents))
	}

	_, _, err = Pair(context.Background(), srv.URL, "USED-1", hello)
	if !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("used code: %v, want ErrCodeInvalid", err)
	}
	if !strings.Contains(err.Error(), "This command has been used or is over an hour old.") {
		t.Errorf("wording %q", err)
	}

	// A 401 that isn't HOPS's code-invalid (a sign-in page in front of
	// HOPS) is not blamed on the code.
	_, _, err = Pair(context.Background(), srv.URL, "PROXY", hello)
	if err == nil || errors.Is(err, ErrCodeInvalid) || !strings.Contains(err.Error(), "401") {
		t.Errorf("proxy 401: %v", err)
	}

	if _, _, err := Pair(context.Background(), "hops.example.lan:8080", "X", hello); err == nil {
		t.Error("an address without http:// was accepted")
	}
}

func TestHelloFirstThenCommands(t *testing.T) {
	f, h := linked(t)
	_, reps := f.snapshot()
	hello := reps[0].Hello
	if hello == nil {
		t.Fatalf("first report %+v, want hello", reps[0])
	}
	want := Hello{Version: "3.2.0-test", OS: runtime.GOOS, Arch: runtime.GOARCH, Account: "jo", Folder: h.folder, Link: 1, Runs: []string{}}
	if fmt.Sprintf("%#v", *hello) != fmt.Sprintf("%#v", want) {
		t.Errorf("hello %+v, want %+v", *hello, want)
	}
	f.mu.Lock()
	for _, a := range f.auths {
		if a != "HOPS-Helper h1.s3cret" {
			t.Errorf("Authorization %q", a)
		}
	}
	f.mu.Unlock()

	f.send(`{"type":"ping"}`)
	f.send(`{"type":"list","id":"q1"}`)
	waitFor(t, "the listing", 5*time.Second, func() bool {
		_, reps := f.snapshot()
		return len(reps) == 2
	})

	// After a lost link, hello comes first again.
	f.mu.Lock()
	f.dropLocked()
	f.mu.Unlock()
	waitFor(t, "a second hello", 5*time.Second, func() bool {
		links, reps := f.snapshot()
		return links == 2 && len(reps) == 3
	})
	_, reps = f.snapshot()
	if reps[2].Hello == nil || reps[2].Hello.Link != 1 {
		t.Errorf("report after reconnect %+v, want hello", reps[2])
	}
}

func TestListCommandReportsListing(t *testing.T) {
	f, h := linked(t)
	name := "say-hi.sh" // a script type this system runs
	if runtime.GOOS == "windows" {
		name = "say-hi.bat"
	}
	h.script(t, name, "echo hi\n")
	os.WriteFile(filepath.Join(h.folder, "notes.txt"), []byte("x"), 0o644)
	// A file it can't look at (a link to nothing): listed as ignored in plain
	// words; the OS error goes to the helper's log, never to HOPS (R29).
	unreadable := runtime.GOOS != "windows"
	if unreadable {
		if err := os.Symlink(filepath.Join(h.folder, "nowhere"), filepath.Join(h.folder, "broken.sh")); err != nil {
			t.Fatal(err)
		}
	}
	f.send(`{"type":"list","id":"r1"}`)
	var rep wireReport
	waitFor(t, "the listing", 5*time.Second, func() bool {
		_, reps := f.snapshot()
		for _, r := range reps {
			if r.Actions != nil {
				rep = r
				return true
			}
		}
		return false
	})
	want := actions.List(h.folder, runtime.GOOS)
	gotJSON, _ := json.Marshal(rep.Actions.Listing)
	wantJSON, _ := json.Marshal(want)
	if rep.Actions.ID != "r1" || string(gotJSON) != string(wantJSON) {
		t.Errorf("actions %s %s, want r1 %s", rep.Actions.ID, gotJSON, wantJSON)
	}
	wantIgnored := 1
	if unreadable {
		wantIgnored = 2
		if strings.Contains(string(gotJSON), "no such file") ||
			!h.logged("Couldn't read broken.sh in the HOPS actions folder "+h.folder+": no such file or directory") {
			t.Errorf("sent %s; the OS error not (only) in the helper's log", gotJSON)
		}
	}
	if len(want.Actions) != 1 || want.Actions[0].Name != "say-hi" || len(want.Ignored) != wantIgnored {
		t.Errorf("fixture listing %+v", want)
	}

	// A folder that has gone says so; never an empty list that looks fine.
	h.cur.Store(filepath.Join(h.folder, "gone"))
	f.send(`{"type":"list","id":"r2"}`)
	waitFor(t, "the second listing", 5*time.Second, func() bool {
		_, reps := f.snapshot()
		for _, r := range reps {
			if r.Actions != nil && r.Actions.ID == "r2" {
				rep = r
				return true
			}
		}
		return false
	})
	if rep.Actions.Listing.FolderError == "" {
		t.Errorf("missing folder listed as %+v", rep.Actions.Listing)
	}
	// HOPS gets the plain words; the OS error goes to the helper's log.
	gone := actions.List(filepath.Join(h.folder, "gone"), runtime.GOOS)
	if strings.Contains(rep.Actions.Listing.FolderError, gone.Detail) ||
		!h.logged("Couldn't list the HOPS actions folder "+filepath.Join(h.folder, "gone")+": "+gone.Detail) {
		t.Errorf("sent %q; the OS error %q not in the log", rep.Actions.Listing.FolderError, gone.Detail)
	}
}

func TestRunStreamsEventsInOrder(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "fail-three.sh", "echo a\nsleep 0.4\necho b\nsleep 0.2\necho c >&2\nsleep 0.2\nexit 3\n")
	start := time.Now()
	f.send(`{"type":"run","runId":"run-1","action":"fail-three"}`)

	// The first line arrives while the script still runs: batches are sent
	// every 100 ms, not held until the end.
	waitFor(t, "line a", 5*time.Second, func() bool { return len(f.events("run-1")) > 0 })
	if el := time.Since(start); el > 350*time.Millisecond {
		t.Errorf("first line took %v to arrive", el)
	}
	if f.ended("run-1") != nil {
		t.Error("ended before the script did")
	}

	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("run-1") != nil })
	evs := f.events("run-1")
	type ev struct {
		seq        uint64
		kind, line string
	}
	want := []ev{{1, "out", "a"}, {2, "out", "b"}, {3, "err", "c"}, {4, "end", ""}}
	if len(evs) != len(want) {
		t.Fatalf("events %+v", evs)
	}
	for i, w := range want {
		if evs[i].Seq != w.seq || evs[i].Kind != w.kind || evs[i].Line != w.line {
			t.Errorf("event %d = %+v, want %+v", i, evs[i], w)
		}
	}
	end := evs[3].End
	if end.Status != runner.StatusFailed || end.ExitCode == nil || *end.ExitCode != 3 {
		t.Errorf("end %+v", end)
	}
}

func TestRunOfUnknownActionEndsMissingAction(t *testing.T) {
	f, _ := linked(t)
	f.send(`{"type":"run","runId":"run-2","action":"no-such-thing"}`)
	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("run-2") != nil })
	if end := f.ended("run-2"); end.Status != runner.StatusMissingAction || !strings.Contains(end.Reason, "no-such-thing") {
		t.Errorf("end %+v", end)
	}
	// A path is not an action name: it can't reach outside the folder.
	f.send(`{"type":"run","runId":"run-3","action":"../../bin/sh"}`)
	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("run-3") != nil })
	if end := f.ended("run-3"); end.Status != runner.StatusMissingAction {
		t.Errorf("end %+v", end)
	}
}

// A press of a script other users can change ends could-not-start with the
// sentence saying why and how to fix it, never "has no script called".
// An untrusted folder ends with the folder sentence.
func TestRunOfUntrustedScriptOrFolderEndsCouldNotStart(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "loose.sh", "echo should-not-run\n")
	p := filepath.Join(h.folder, "loose.sh")
	if err := os.Chmod(p, 0o777); err != nil {
		t.Fatal(err)
	}
	f.send(`{"type":"run","runId":"run-u1","action":"loose"}`)
	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("run-u1") != nil })
	want := "Other users can change " + p + ", so the helper won't run it. Make it yours alone (for example: chmod go-w " + p + ")."
	end := f.ended("run-u1")
	if end.Status != runner.StatusCouldNotStart || !strings.Contains(end.Reason, want) {
		t.Errorf("untrusted script end %+v, want could-not-start with %q", end, want)
	}
	for _, e := range f.events("run-u1") {
		if e.Line == "should-not-run" {
			t.Error("the untrusted script ran")
		}
	}

	// The folder: every press ends with the folder sentence.
	h.script(t, "fine.sh", "echo should-not-run\n")
	if err := os.Chmod(h.folder, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(h.folder, 0o700) })
	for i, name := range []string{"fine", "loose"} {
		id := fmt.Sprintf("run-u%d", i+2)
		f.send(`{"type":"run","runId":"` + id + `","action":"` + name + `"}`)
		waitFor(t, "the end", 5*time.Second, func() bool { return f.ended(id) != nil })
		end := f.ended(id)
		if end.Status != runner.StatusCouldNotStart || !strings.Contains(end.Reason, "Other users can change the HOPS actions folder "+h.folder) {
			t.Errorf("%s in an untrusted folder ended %+v", name, end)
		}
	}
}

// Task 7.25: the folder sentence says what makes HOPS look again, and names
// no button that isn't there. It is true: once the folder is put right, the
// next list (the tile's dialog, Settings › HOPS helpers) and the next run both
// read the folder again, with nothing pressed in between.
func TestAFolderPutRightIsReadAgain(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "fine.sh", "echo ran\n")
	ask := func(id string) actions.Listing {
		t.Helper()
		var l actions.Listing
		f.send(`{"type":"list","id":"` + id + `"}`)
		waitFor(t, "the listing "+id, 5*time.Second, func() bool {
			_, reps := f.snapshot()
			for _, r := range reps {
				if r.Actions != nil && r.Actions.ID == id {
					l = r.Actions.Listing
					return true
				}
			}
			return false
		})
		return l
	}
	if err := os.Chmod(h.folder, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(h.folder, 0o700) })
	l := ask("f1")
	if len(l.Actions) != 0 || strings.Contains(l.FolderError, "Refresh") ||
		!strings.HasSuffix(l.FolderError, " Then run the script, open the tile's Edit… again, or reload Settings › HOPS helpers: HOPS looks at the folder again each time.") {
		t.Errorf("listing %+v", l)
	}
	if err := os.Chmod(h.folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if l := ask("f2"); l.FolderError != "" || len(l.Actions) != 1 {
		t.Errorf("after the folder was put right: %+v", l)
	}
	f.send(`{"type":"run","runId":"run-f","action":"fine"}`)
	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("run-f") != nil })
	if end := f.ended("run-f"); end.Status != runner.StatusFinished {
		t.Errorf("end %+v", end)
	}
}

func TestStopCommandStops(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "long.sh", "echo started\nsleep 30\n")
	f.send(`{"type":"run","runId":"run-4","action":"long"}`)
	waitFor(t, "started", 5*time.Second, func() bool { return len(f.events("run-4")) > 0 })
	f.send(`{"type":"stop","runId":"run-4"}`)
	waitFor(t, "the end", 10*time.Second, func() bool { return f.ended("run-4") != nil })
	if end := f.ended("run-4"); end.Status != runner.StatusStopped {
		t.Errorf("end %+v", end)
	}
	// A run command for a run it already has starts nothing new.
	f.send(`{"type":"run","runId":"run-4","action":"long"}`)
	f.send(`{"type":"stop","runId":"nobody"}`)
	waitFor(t, "the unknown stop logged", 5*time.Second, func() bool { return h.logged("nobody") })
	for _, ri := range h.c.Runner.Runs() {
		if ri.State == runner.StateRunning {
			t.Errorf("a repeated run command started %+v", ri)
		}
	}
}

func TestStopAfterSecondsIsATimeLimit(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.c.TimeScale = 10 // 1 s becomes 100 ms
	h.script(t, "long.sh", "sleep 30\n")
	f.send(`{"type":"run","runId":"run-5","action":"long","stopAfterSeconds":1}`)
	waitFor(t, "the end", 10*time.Second, func() bool { return f.ended("run-5") != nil })
	if end := f.ended("run-5"); end.Status != runner.StatusTimedOut {
		t.Errorf("end %+v", end)
	}
}

func TestReconnectResendsUnacked(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "count.sh", "echo 1\nsleep 0.3\necho 2\nsleep 0.3\necho 3\nsleep 0.3\necho 4\n")
	refused := false
	f.mu.Lock()
	f.hook = func(r wireReport) int {
		for _, e := range r.Events {
			if e.Seq == 2 && !refused {
				// HOPS goes away: this batch isn't taken and the link drops.
				refused = true
				f.dropLocked()
				return http.StatusServiceUnavailable
			}
		}
		return http.StatusNoContent
	}
	f.mu.Unlock()
	f.send(`{"type":"run","runId":"run-6","action":"count"}`)
	waitFor(t, "the end", 10*time.Second, func() bool { return f.ended("run-6") != nil })

	evs := f.events("run-6")
	var seqs []uint64
	for _, e := range evs {
		seqs = append(seqs, e.Seq)
	}
	if fmt.Sprint(seqs) != "[1 2 3 4 5]" {
		t.Errorf("seqs HOPS took %v, want [1 2 3 4 5] (no gap, no duplicate)", seqs)
	}
	for i, l := range []string{"1", "2", "3", "4"} {
		if i < len(evs) && evs[i].Line != l {
			t.Errorf("event %d line %q", i, evs[i].Line)
		}
	}
	if links, _ := f.snapshot(); links < 2 || !refused {
		t.Errorf("links %d refused %v: the link never dropped", links, refused)
	}
}

func TestSilentLinkIsLostAfter60s(t *testing.T) {
	f := newFake(t)
	h := newClient(t, f.srv.URL, f.srv.Client())
	var mu sync.Mutex
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	h.c.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	h.start(t)
	waitFor(t, "the link", 5*time.Second, func() bool { l, reps := f.snapshot(); return l == 1 && len(reps) == 1 })

	advance(59 * time.Second)
	time.Sleep(100 * time.Millisecond) // many watchdog ticks
	if l, _ := f.snapshot(); l != 1 {
		t.Fatalf("reconnected after 59 s of quiet (links %d)", l)
	}
	f.send(`{"type":"ping"}`) // a line resets the clock
	time.Sleep(50 * time.Millisecond)
	advance(59 * time.Second)
	time.Sleep(100 * time.Millisecond)
	if l, _ := f.snapshot(); l != 1 {
		t.Fatalf("a ping didn't count as a line (links %d)", l)
	}
	advance(2 * time.Second)
	waitFor(t, "a new link", 5*time.Second, func() bool { l, _ := f.snapshot(); return l == 2 })
}

func TestRemovedStops(t *testing.T) {
	f := newFake(t)
	f.linkStatus, f.linkBody = http.StatusUnauthorized, `{"error":"helper-removed"}`
	h := newClient(t, f.srv.URL, f.srv.Client())
	err := h.c.Run(context.Background())
	if !errors.Is(err, ErrRemoved) {
		t.Fatalf("Run = %v, want ErrRemoved", err)
	}
	// helper.log has it. The command that linked this computer is used up, so it asks for a new one (R22-2).
	if want := "HOPS no longer knows this helper: it was removed in Settings › HOPS helpers. To link it again, get a new command in " +
		"HOPS (Settings › HOPS helpers › Add a computer) and run it on this computer."; err.Error() != want {
		t.Errorf("it says %q, want %q", err, want)
	}
	f.mu.Lock()
	tries := len(f.auths)
	f.mu.Unlock()
	if tries != 1 {
		t.Errorf("%d tries; a removed helper stops trying", tries)
	}

	// Removed while linked: HOPS refuses a report.
	f2, h2 := linked(t)
	f2.mu.Lock()
	f2.hook = func(wireReport) int { return http.StatusUnauthorized }
	f2.mu.Unlock()
	// A 401 without helper-removed (a sign-in proxy, say) is not removal.
	f2.send(`{"type":"list","id":"x"}`)
	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-h2.done:
		t.Fatalf("Run ended on a plain 401: %v", err)
	default:
	}
	f2.mu.Lock()
	f2.hook = nil
	f2.linkStatus, f2.linkBody = http.StatusUnauthorized, `{"error":"helper-removed"}`
	f2.dropLocked()
	f2.mu.Unlock()
	select {
	case err := <-h2.done:
		h2.done <- err // for the cleanup
		if !errors.Is(err, ErrRemoved) {
			t.Errorf("Run = %v, want ErrRemoved", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't end after removal")
	}
}

func TestUntrustedCertWording(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("a request got through an untrusted certificate")
	}))
	defer srv.Close()
	const wording = "HOPS's certificate isn't trusted on this computer"

	_, _, err := Pair(context.Background(), srv.URL, "K7Q", Hello{Name: "pgdev"})
	if !errors.Is(err, ErrUntrustedCert) || !strings.Contains(err.Error(), wording) ||
		!strings.Contains(err.Error(), "Use HOPS's own http address for helpers (Settings › HOPS helpers).") {
		t.Fatalf("Pair = %v", err)
	}

	// A running helper says it in its log, and keeps trying.
	h := newClient(t, srv.URL, nil)
	h.start(t)
	waitFor(t, "the log line", 5*time.Second, func() bool { return h.logged(wording) })
}

// A burst of output goes in reports of about 64 KiB, every line once.
func TestLargeOutputIsSentInPieces(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	// Control bytes take 6 bytes each in JSON: the limit is on the encoding.
	h.script(t, "burst.sh", `i=0; while [ $i -lt 3000 ]; do printf 'line %d \001\001\001\001\001\001\001\001\001\001\001\001\001\001\001\001\001\001\001\001 "quoted"\n' $i; i=$((i+1)); done`+"\n")
	f.send(`{"type":"run","runId":"run-7","action":"burst"}`)
	waitFor(t, "the end", 20*time.Second, func() bool { return f.ended("run-7") != nil })
	_, reps := f.snapshot()
	batches := 0
	for _, r := range reps {
		if len(r.Events) == 0 {
			continue
		}
		batches++
		if b, _ := json.Marshal(r.Events); len(b) > batchBytes+64 {
			t.Errorf("one report carried %d bytes of JSON events", len(b))
		}
	}
	evs := f.events("run-7")
	for i, e := range evs {
		if e.Seq != uint64(i+1) {
			t.Fatalf("event %d has seq %d", i, e.Seq)
		}
	}
	if len(evs) != 3001 || batches < 8 || !strings.Contains(evs[0].Line, "\x01") {
		t.Errorf("%d events in %d reports", len(evs), batches)
	}
}

// waits records the client's backoff waits without waiting; after n it
// blocks until the context ends.
type waits struct {
	mu sync.Mutex
	d  []time.Duration
	n  int
	at func(i int) // called with the index of each wait, mu not held
}

func (w *waits) sleep(ctx context.Context, d time.Duration) bool {
	w.mu.Lock()
	w.d = append(w.d, d)
	i := len(w.d)
	w.mu.Unlock()
	if w.at != nil {
		w.at(i)
	}
	if i >= w.n {
		<-ctx.Done()
		return false
	}
	return true
}

func (w *waits) got() []time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]time.Duration(nil), w.d...)
}

// A link HOPS takes and drops at once (two computers sharing one secret)
// backs off 1 s, 2 s, 4 s … like any failure; only a link that stayed up
// 30 s starts the backoff again from 1 s.
func TestBackoffGrowsWhenLinksDropAtOnce(t *testing.T) {
	f := newFake(t)
	h := newClient(t, f.srv.URL, f.srv.Client())
	var mu sync.Mutex
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	stayUp := false
	h.c.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	h.c.backoffMin, h.c.backoffMax = time.Second, 8*time.Second
	w := &waits{n: 7, at: func(i int) {
		if i == 5 { // from now on each link lasts 31 s
			mu.Lock()
			stayUp = true
			mu.Unlock()
		}
	}}
	h.c.sleep = w.sleep
	f.hook = func(r wireReport) int {
		if r.Hello != nil {
			mu.Lock()
			up := stayUp
			mu.Unlock()
			if !up {
				f.dropLocked()
				return http.StatusNoContent
			}
			go func() { // the link lasts 31 s, then drops
				time.Sleep(30 * time.Millisecond)
				mu.Lock()
				now = now.Add(31 * time.Second)
				mu.Unlock()
				f.mu.Lock()
				f.dropLocked()
				f.mu.Unlock()
			}()
		}
		return http.StatusNoContent
	}
	h.start(t)
	waitFor(t, "seven waits", 10*time.Second, func() bool { return len(w.got()) >= 7 })
	s := time.Second
	if got := fmt.Sprint(w.got()[:7]); got != fmt.Sprint([]time.Duration{s, 2 * s, 4 * s, 8 * s, 8 * s, s, s}) {
		t.Errorf("waits %s, want 1s 2s 4s 8s 8s then 1s 1s once links last", got)
	}
	if !h.logged("Trying again in 4s") {
		t.Error("a backoff step wasn't logged")
	}
}

// A report HOPS refuses (not removal) is tried again with growing waits,
// each one logged; once HOPS takes it, the run's end gets through.
func TestRefusedReportBacksOffAndIsLogged(t *testing.T) {
	f, h := linked(t)
	h.c.retry, h.c.backoffMax = time.Second, 4*time.Second
	w := &waits{n: 100, at: func(i int) {
		if i == 4 {
			f.mu.Lock()
			f.hook = nil
			f.mu.Unlock()
		}
	}}
	h.c.sleep = w.sleep
	f.mu.Lock()
	f.hook = func(r wireReport) int {
		if len(r.Events) > 0 {
			return http.StatusRequestEntityTooLarge
		}
		return http.StatusNoContent
	}
	f.mu.Unlock()
	f.send(`{"type":"run","runId":"run-8","action":"no-such-thing"}`)
	waitFor(t, "the end", 10*time.Second, func() bool { return f.ended("run-8") != nil })
	s := time.Second
	if got := fmt.Sprint(w.got()); got != fmt.Sprint([]time.Duration{s, 2 * s, 4 * s, 4 * s}) {
		t.Errorf("waits %s", got)
	}
	h.logMu.Lock()
	n := 0
	for _, l := range h.logs {
		if strings.Contains(l, "Couldn't send run run-8's output") && strings.Contains(l, "413") {
			n++
		}
	}
	h.logMu.Unlock()
	if n != 4 {
		t.Errorf("%d refusals logged, want 4 (one per wait)", n)
	}
}

// Ruling E: each hello lists the runs whose end HOPS hasn't acknowledged:
// one still running, and one that ended while its end couldn't be sent.
func TestHelloListsUnfinishedRuns(t *testing.T) {
	needSh(t)
	f, h := linked(t)
	h.script(t, "long.sh", "echo started\nsleep 30\n")
	f.mu.Lock()
	f.hook = func(r wireReport) int {
		for _, e := range r.Events {
			if e.RunID == "run-b" {
				return http.StatusServiceUnavailable
			}
		}
		return http.StatusNoContent
	}
	f.mu.Unlock()
	f.send(`{"type":"run","runId":"run-a","action":"long"}`)
	f.send(`{"type":"run","runId":"run-b","action":"no-such-thing"}`) // ends at once
	waitFor(t, "run-a started", 5*time.Second, func() bool { return len(f.events("run-a")) > 0 })

	lastHello := func() *Hello {
		_, reps := f.snapshot()
		for i := len(reps) - 1; i >= 0; i-- {
			if reps[i].Hello != nil {
				return reps[i].Hello
			}
		}
		return nil
	}
	f.mu.Lock()
	f.dropLocked()
	f.mu.Unlock()
	waitFor(t, "a second hello", 5*time.Second, func() bool { l, _ := f.snapshot(); return l == 2 })
	waitFor(t, "its hello", 5*time.Second, func() bool { return fmt.Sprint(lastHello().Runs) == "[run-a run-b]" })

	f.mu.Lock()
	f.hook = nil
	f.mu.Unlock()
	f.send(`{"type":"stop","runId":"run-a"}`)
	waitFor(t, "both ends", 10*time.Second, func() bool { return f.ended("run-a") != nil && f.ended("run-b") != nil })
	waitFor(t, "both finished", 5*time.Second, func() bool { return len(h.c.unfinished()) == 0 })
	f.mu.Lock()
	f.dropLocked()
	f.mu.Unlock()
	waitFor(t, "a third hello", 5*time.Second, func() bool { l, _ := f.snapshot(); return l == 3 })
	waitFor(t, "its hello", 5*time.Second, func() bool { h := lastHello(); return h.Runs != nil && len(h.Runs) == 0 })
}

// Re-pairing sends the current id and a proof of its secret (ruling I),
// never the secret; both or neither.
func TestPairSendsCurrentPairing(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"helperId":"h-42","secret":"sec-new"}`)
	}))
	defer srv.Close()
	hello := Hello{Name: "pgdev", Version: "3.2.0", OS: "linux", Arch: "amd64", HelperID: "h-42", Secret: "sec-old"}
	if _, _, err := Pair(context.Background(), srv.URL, "K7Q-ABC", hello); err != nil {
		t.Fatal(err)
	}
	if got["helperId"] != "h-42" || got["moveProof"] != MoveProof("sec-old", "K7Q-ABC") {
		t.Errorf("body %v", got)
	}
	if _, has := got["proof"]; has {
		t.Errorf("the old v1 proof was sent: %v", got)
	}
	if strings.Contains(fmt.Sprint(got), "sec-old") {
		t.Errorf("the secret was sent: %v", got)
	}
	if _, has := got["secret"]; has {
		t.Errorf("the secret was sent: %v", got)
	}
	hello.Secret = ""
	if _, _, err := Pair(context.Background(), srv.URL, "K7Q-ABC", hello); err != nil {
		t.Fatal(err)
	}
	if _, has := got["helperId"]; has {
		t.Errorf("id sent without a secret: %v", got)
	}
	if _, has := got["moveProof"]; has {
		t.Errorf("proof sent without a secret: %v", got)
	}
	// Neither ever goes in a hello report.
	b, _ := json.Marshal(Hello{HelperID: "h-42", Secret: "sec-old"})
	if strings.Contains(string(b), "h-42") || strings.Contains(string(b), "sec-old") {
		t.Errorf("hello report carries the pairing: %s", b)
	}
}

// The Move key is Ed25519 from the seed HMAC-SHA256("test-secret-0001",
// "hops-helper-move-key-v2"); the proof is its signature of
// "hops-helper-move-v2 K7Q1-ABCD". The same vector is pinned in the
// server's tests (helpers.TestMoveKeyVector), so the two can't drift.
func TestMoveProofVector(t *testing.T) {
	pub := MoveKey("test-secret-0001").Public().(ed25519.PublicKey)
	if got := hex.EncodeToString(pub); got != moveVectorPublic {
		t.Errorf("MoveKey public = %s, want %s", got, moveVectorPublic)
	}
	if got := MoveProof("test-secret-0001", "K7Q1-ABCD"); got != moveVectorProof {
		t.Errorf("MoveProof = %s, want %s", got, moveVectorProof)
	}
	// Pair sends it as moveProof, never "proof", never the secret.
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"helperId":"h-1","secret":"sec-new"}`)
	}))
	defer srv.Close()
	hello := Hello{Name: "pgdev", HelperID: "h-1", Secret: "test-secret-0001"}
	if _, _, err := Pair(context.Background(), srv.URL, "K7Q1-ABCD", hello); err != nil {
		t.Fatal(err)
	}
	if got["moveProof"] != moveVectorProof {
		t.Errorf("Pair sent %v", got)
	}
	if _, has := got["proof"]; has || strings.Contains(fmt.Sprint(got), "test-secret-0001") {
		t.Errorf("Pair sent the old proof or the secret: %v", got)
	}
}

const (
	moveVectorPublic = "5e0accf5176c4243e2abeafd3ace4a0b7423473e11b005c8c048566e0cb9130e"
	moveVectorProof  = "fa7aa6b7937c2fc474627bcd9d5fe6f6f28101fada39f7e4cbc72a0669d7b05972b96aa78375bef473d53b759b93602feb294955b7e204792b6031524233f902"
)

func TestLinkRunCapEndsCouldNotStart(t *testing.T) {
	needSh(t)
	f := newFake(t)
	h := newClient(t, f.srv.URL, f.srv.Client())
	for i := 0; i < runner.DefaultMaxRunning; i++ {
		h.script(t, fmt.Sprintf("slow%d.sh", i), "sleep 30\n")
	}
	h.script(t, "extra.sh", "echo hi\n")
	h.start(t)
	t.Cleanup(func() { h.c.Runner.StopAll(time.Second) })
	waitFor(t, "the hello", 5*time.Second, func() bool { l, _ := f.snapshot(); return l > 0 })
	for i := 0; i < runner.DefaultMaxRunning; i++ {
		f.send(fmt.Sprintf(`{"type":"run","runId":"cap-%d","action":"slow%d"}`, i, i))
	}
	waitFor(t, "all running", 10*time.Second, func() bool { return len(h.c.Runner.Runs()) == runner.DefaultMaxRunning })
	f.send(`{"type":"run","runId":"cap-x","action":"extra"}`)
	waitFor(t, "the end", 5*time.Second, func() bool { return f.ended("cap-x") != nil })
	end := f.ended("cap-x")
	if end.Status != runner.StatusCouldNotStart || end.Reason != "That computer is already running 16 scripts for HOPS, so this one didn't start. Wait for one to finish, then try again." {
		t.Errorf("end = %+v", end)
	}
}
