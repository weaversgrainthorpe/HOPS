package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
)

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// W5: a network failure is said in words, never as Go's error text (but
// for anything it doesn't know, which keeps the original so nothing is
// hidden).
func TestNetWords(t *testing.T) {
	const (
		refused = "nothing answered at that address — is HOPS running, and is the address and port right?"
		timeout = "no answer within 30 seconds — is that computer on, and does the network let it through?"
		cut     = "the connection was cut off"
		cert    = "its certificate isn't trusted"
	)
	dial := func(err error) error {
		return &url.Error{Op: "Post", URL: "http://hops.example.lan:8080/api/helpers/unpair",
			Err: &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connectex", Err: err}}}
	}
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"refused", dial(syscall.ECONNREFUSED), refused},
		{"refused on Windows (WSAECONNREFUSED)", dial(syscall.Errno(10061)), refused},
		{"timeout", &url.Error{Op: "Get", URL: "http://x.example.lan", Err: timeoutErr{}}, timeout},
		{"deadline", &url.Error{Op: "Get", URL: "http://x.example.lan", Err: context.DeadlineExceeded}, timeout},
		{"timed out on Windows (WSAETIMEDOUT)", dial(syscall.Errno(10060)), timeout},
		{"name not found", &url.Error{Op: "Get", URL: "http://hops.invalid", Err: &net.OpError{Op: "dial", Net: "tcp",
			Err: &net.DNSError{Err: "no such host", Name: "hops.invalid", IsNotFound: true}}}, "the name hops.invalid wasn't found — check the address"},
		{"certificate", &url.Error{Op: "Get", URL: "https://x.example.lan", Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}}, cert},
		{"hostname", x509.HostnameError{Certificate: &x509.Certificate{}, Host: "x.example.lan"}, cert},
		{"reset", dial(syscall.ECONNRESET), cut},
		{"reset on Windows (WSAECONNRESET)", dial(syscall.Errno(10054)), cut},
		{"EOF", &url.Error{Op: "Post", URL: "http://x.example.lan", Err: io.EOF}, cut},
		{"other", errors.New("something odd"), "a network error: something odd"},
	} {
		if got := NetWords(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The error a failed request returns says it in words, still matches
// ErrUnreachable, and keeps the cause for errors.Is.
func TestUnreachableIsWorded(t *testing.T) {
	cause := &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}
	err := netErr("http://hops.example.lan:8080", &url.Error{Op: "Post", URL: "http://hops.example.lan:8080/api/helpers/unpair", Err: cause})
	want := "can't reach HOPS at http://hops.example.lan:8080: nothing answered at that address — is HOPS running, and is the address and port right?"
	if err.Error() != want || !errors.Is(err, ErrUnreachable) || !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("%q", err)
	}
	if strings.Contains(err.Error(), "dial tcp") || UnreachableWords(err) != strings.TrimPrefix(want, "can't reach HOPS at http://hops.example.lan:8080: ") {
		t.Errorf("raw text shows: %q", err)
	}
	if UnreachableWords(errors.New("x")) != "" {
		t.Error("words for an error that isn't unreachable")
	}
}
