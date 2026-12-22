package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// A helper's computer that is switched off, or loses its network, sends nothing: no end to its link. HOPS's pings
// (helpers.PingEvery) then go unanswered, and without a limit the computer's system keeps trying to deliver them for
// many minutes (about 15 on Linux) before the link ends and the tile's dot turns red. linkDropAfter is that limit: a
// link whose computer hasn't acknowledged what HOPS sent for this long is closed by HOPS's own system, so the dot
// changes within about 30 seconds (a ping at most PingEvery after the computer went, this long, and the dot's next
// ask; USER_GUIDE "Is its computer connected?"). Task 5.B1b, W2: a test of a lost network took 87 s, and a computer
// switched off at the wall would have kept its green dot for minutes. It costs nothing between pings: the system
// keeps the time, HOPS runs nothing.
const linkDropAfter = 10 * time.Second

type connKey struct{}

// WithConn is the server's ConnContext: it keeps the connection each request came in on, for the helper link
// (dropDeadLink).
func WithConn(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}

// errNoTCP: the request's connection isn't a TCP connection HOPS accepted itself (a test's server, or a listener
// that wraps its connections), so no limit can be set on it.
var errNoTCP = errors.New("the request's connection isn't a TCP connection HOPS can set a limit on")

// dropDeadLink asks the system to close req's connection once what HOPS sends on it stays unacknowledged for
// linkDropAfter (setDropAfter: TCP_USER_TIMEOUT on Linux, its likes on macOS and Windows).
func dropDeadLink(req *http.Request) error {
	tc, ok := req.Context().Value(connKey{}).(*net.TCPConn)
	if !ok {
		return errNoTCP
	}
	raw, err := tc.SyscallConn()
	if err != nil {
		return err
	}
	var set error
	if err := raw.Control(func(fd uintptr) { set = setDropAfter(fd, linkDropAfter) }); err != nil {
		return err
	}
	return set
}
