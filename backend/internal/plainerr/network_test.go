package plainerr

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
)

// Task 5.B3: each way a connection fails is told by the computer's own number, wrapped as the net package wraps it.
func TestWhyAConnectionFailedIsToldOnEveryComputer(t *testing.T) {
	was := onWindows
	t.Cleanup(func() { onWindows = was })
	dial := func(n syscall.Errno) error {
		return fmt.Errorf("Get: %w", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", n)})
	}
	asks := map[string]func(error) bool{"refused": ConnRefused, "reset": ConnReset, "host": HostUnreachable, "net": NetUnreachable}
	for _, c := range []struct {
		name          string
		unix, windows syscall.Errno
	}{
		{"refused", syscall.ECONNREFUSED, 10061}, {"reset", syscall.ECONNRESET, 10054}, {"reset", syscall.ECONNRESET, 10053},
		{"host", syscall.EHOSTUNREACH, 10065}, {"host", syscall.EHOSTUNREACH, 10060}, {"net", syscall.ENETUNREACH, 10051},
		{"host", syscall.EHOSTDOWN, 10065}, // a Mac says "host is down" of a computer that is switched off (A20-9)
	} {
		for name, ask := range asks {
			want := name == c.name
			onWindows = false
			if got := ask(dial(c.unix)); got != want {
				t.Errorf("%s asked of %s: %v", name, c.name, got)
			}
			if ask(dial(c.windows)) {
				t.Errorf("Windows' number %d counted as %s away from Windows", c.windows, name)
			}
			onWindows = true
			if got := ask(dial(c.windows)); got != want {
				t.Errorf("on Windows, %s asked of %d: %v", name, c.windows, got)
			}
			if ask(nil) {
				t.Errorf("no error counted as %s", name)
			}
		}
	}
}

// A refused UDP line comes back as "connection reset" on Windows (WSAECONNRESET, 10054): it is told as refused there too
// (R21-6). Anything else isn't a refusal.
func TestAUDPRefusalIsToldOnEveryComputer(t *testing.T) {
	was := onWindows
	t.Cleanup(func() { onWindows = was })
	read := func(n syscall.Errno) error {
		return &net.OpError{Op: "read", Net: "udp", Err: os.NewSyscallError("wsarecv", n)}
	}
	for _, c := range []struct {
		windows bool
		err     error
		want    bool
	}{
		{false, read(syscall.ECONNREFUSED), true}, {true, read(10054), true}, {true, read(10061), true},
		{false, read(10054), false}, {true, read(10065), false}, {false, os.ErrDeadlineExceeded, false}, {true, nil, false},
	} {
		onWindows = c.windows
		got := UDPRefused(c.err)
		if (got != nil) != c.want || c.want && (!ConnRefused(got) || ConnReset(got)) {
			t.Errorf("windows %v, %v: %v", c.windows, c.err, got)
		}
	}
}

// A connection that is really refused is told so on the computer the tests run on.
func TestARealRefusedConnectionIsToldAsRefused(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	c, err := net.Dial("tcp", addr)
	if err == nil {
		_ = c.Close()
		t.Fatal("something else took the port")
	}
	if !ConnRefused(err) || ConnReset(err) || HostUnreachable(err) || NetUnreachable(err) {
		t.Fatalf("%v: refused %v", err, ConnRefused(err))
	}
}

// One place reads these errors, so no other place forgets Windows.
func TestNoCodeReadsAConnectionErrorItself(t *testing.T) {
	bad := regexp.MustCompile(`errors\.Is\([^)]*syscall\.(ECONNREFUSED|ECONNRESET|ECONNABORTED|EHOSTUNREACH|ENETUNREACH)`)
	if !bad.MatchString("case errors.Is(err, syscall.ECONNREFUSED):") {
		t.Fatal("the check doesn't see what it looks for")
	}
	read := 0
	for _, root := range []string{filepath.Join("..", "..", "internal"), filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			read++
			if bad.Match(b) && !strings.HasSuffix(filepath.ToSlash(p), "plainerr/network.go") {
				t.Errorf("%s reads a connection error itself: use plainerr.ConnRefused and its like", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 100 {
		t.Fatalf("read only %d files", read)
	}
}
