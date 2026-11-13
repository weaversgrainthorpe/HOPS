package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
)

// Windows' own numbers for these (WSAECONNREFUSED, WSAECONNRESET,
// WSAECONNABORTED, WSAETIMEDOUT): Go's syscall.ECONNREFUSED and friends
// are other values there, so a "connectex" refusal doesn't match them. No
// Unix errno is this high, so the check is the same on every system.
const (
	wsaConnRefused = 10061
	wsaConnReset   = 10054
	wsaConnAborted = 10053
	wsaTimedOut    = 10060
)

// NetWords says in plain words why a network request to HOPS failed:
// refused, no answer in time, a name that wasn't found, an untrusted
// certificate, a connection cut off. Anything else keeps its original
// text ("a network error: …"), so nothing is hidden. It is a phrase to put
// after "Couldn't reach HOPS at …: ", and may end with "?".
func NetWords(err error) string {
	var (
		dns   *net.DNSError
		errno syscall.Errno
		cve   *tls.CertificateVerificationError
		uae   x509.UnknownAuthorityError
		cie   x509.CertificateInvalidError
		he    x509.HostnameError
		ne    net.Error
	)
	hasErrno := errors.As(err, &errno)
	switch {
	case err == nil:
		return "no error"
	case errors.As(err, &cve) || errors.As(err, &uae) || errors.As(err, &cie) || errors.As(err, &he):
		return "its certificate isn't trusted"
	case errors.As(err, &dns) && dns.IsNotFound:
		return fmt.Sprintf("the name %s wasn't found — check the address", dns.Name)
	case hasErrno && (errno == syscall.ECONNREFUSED || errno == wsaConnRefused):
		return "nothing answered at that address — is HOPS running, and is the address and port right?"
	case hasErrno && (errno == syscall.ECONNRESET || errno == syscall.ECONNABORTED || errno == wsaConnReset || errno == wsaConnAborted),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection was cut off"
	case errors.Is(err, context.DeadlineExceeded),
		hasErrno && (errno == syscall.ETIMEDOUT || errno == wsaTimedOut),
		errors.As(err, &ne) && ne.Timeout():
		return "no answer within 30 seconds — is that computer on, and does the network let it through?"
	}
	return "a network error: " + err.Error()
}

// unreachableError is a failure to reach HOPS, worded by NetWords; it
// matches ErrUnreachable and unwraps to the network error.
type unreachableError struct {
	hops string
	err  error
}

func (e *unreachableError) Error() string {
	return ErrUnreachable.Error() + " at " + e.hops + ": " + NetWords(e.err)
}
func (e *unreachableError) Unwrap() []error { return []error{ErrUnreachable, e.err} }

// Unreachable is the error for a failure to reach HOPS at hops: it
// matches ErrUnreachable, and says why with NetWords.
func Unreachable(hops string, err error) error { return &unreachableError{hops, err} }

// UnreachableWords is the plain-words reason in an error that matches
// ErrUnreachable (as NetWords says it), or "" for any other error.
func UnreachableWords(err error) string {
	var ue *unreachableError
	if errors.As(err, &ue) {
		return NetWords(ue.err)
	}
	return ""
}
