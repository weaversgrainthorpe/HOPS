package api

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Task 5.B1b, W2: a helper link whose computer goes without a word (switched off, its network lost) ends once HOPS's
// ping has gone unacknowledged for linkDropAfter, by the system's own limit (TCP_USER_TIMEOUT on Linux), so the
// tile's dot turns red within about 30 seconds (PingEvery 10 s + 10 s + the dot's ask every 15 s), never minutes.
func TestHelperLinkEndsWhenItsComputerStopsAnswering(t *testing.T) {
	if linkDropAfter.Seconds() != 10 {
		t.Fatalf("linkDropAfter %s, want 10s", linkDropAfter)
	}
	// The mechanism: on a request's own TCP connection, the limit is the system's, read back from it.
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := dropDeadLink(req); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		raw, err := req.Context().Value(connKey{}).(*net.TCPConn).SyscallConn()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		var v int
		var gerr error
		_ = raw.Control(func(fd uintptr) { v, gerr = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT) })
		if gerr != nil {
			http.Error(w, gerr.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, v)
	}))
	srv.Config.ConnContext = WithConn
	srv.Start()
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "10000" {
		t.Fatalf("TCP_USER_TIMEOUT on the link's connection: %d %q, want 10000 ms", resp.StatusCode, body)
	}

	// A request without its connection (a server with no ConnContext) is an error, never a quiet pass.
	if err := dropDeadLink(httptest.NewRequest("GET", "/api/helpers/link", nil)); !errors.Is(err, errNoTCP) {
		t.Errorf("no connection: %v, want errNoTCP", err)
	}

	// The link itself sets it: served as main.go serves (the rig's ConnContext), it logs no "can't limit" warning.
	rec := &warnRecorder{}
	prev := slog.Default()
	slog.SetDefault(slog.New(rec))
	defer slog.SetDefault(prev)
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(1)
	if !g.rt.helperReg.Online(f.id) {
		t.Fatal("not online")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, r := range rec.recs {
		if strings.Contains(r["msg"].String(), "can't limit") {
			t.Errorf("the link couldn't set its limit: %v", r)
		}
	}
}
