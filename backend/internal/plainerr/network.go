package plainerr

import (
	"errors"
	"fmt"
	"syscall"
)

// Why a connection failed, told the same on every computer HOPS runs on (Task 5.B3, found on Windows 11: a tile whose
// program had stopped said only "couldn't connect"). Windows has numbers of its own for these, and Go's
// syscall.ECONNREFUSED and its like are made-up numbers there that no real error carries, so they are recognised by
// Windows' number too. Everything that names a connection's failure asks here, never errors.Is itself
// (TestNoCodeReadsAConnectionErrorItself).

// Windows' numbers (Winsock): the helper has its own copy (helper/internal/link/networds.go), as it is a program of its own.
const (
	wsaConnAborted = 10053 // WSAECONNABORTED: the connection was cut off on this computer
	wsaConnReset   = 10054 // WSAECONNRESET
	wsaConnRefused = 10061 // WSAECONNREFUSED
	wsaNetUnreach  = 10051 // WSAENETUNREACH
	wsaConnTimeout = 10060 // WSAETIMEDOUT: Windows itself gave up on that computer, after about 21 seconds
	wsaHostUnreach = 10065 // WSAEHOSTUNREACH
)

// ConnRefused: the computer answered, and nothing listens at that port.
func ConnRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || windowsErrno(err, wsaConnRefused)
}

// ConnReset: the other end cut the connection off.
func ConnReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || windowsErrno(err, wsaConnReset, wsaConnAborted)
}

// HostUnreachable: no way to that computer; a Mac says "host is down" of one that is switched off. Windows giving up on
// it counts: that comes before HOPS's own wait only when the wait is long (a status check may wait 120 seconds), so "no
// answer within 120 seconds" would be untrue.
func HostUnreachable(err error) bool {
	return errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.EHOSTDOWN) || windowsErrno(err, wsaHostUnreach, wsaConnTimeout)
}

// NetUnreachable: no way to that network.
func NetUnreachable(err error) bool {
	return errors.Is(err, syscall.ENETUNREACH) || windowsErrno(err, wsaNetUnreach)
}

// UDPRefused is err as a refusal, if it says that nothing listens where an earlier UDP line went; else nil. Windows says
// "connection reset" of that, which UDP, having no connection, never means any other way.
func UDPRefused(err error) error {
	switch {
	case ConnRefused(err):
		return err
	case ConnReset(err):
		return fmt.Errorf("%w (%v)", syscall.ECONNREFUSED, err)
	}
	return nil
}
