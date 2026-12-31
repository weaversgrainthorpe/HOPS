package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
)

// Task 156 rulings and fix round 2 (M5): only a DNS failure, a refused connection or no route mean
// "network not reachable"; a name that doesn't exist (NXDOMAIN), a timeout and a refused address are
// answers. No network is used: the errors are made here.
func TestFetchErrorReason(t *testing.T) {
	for _, tc := range []struct {
		err       error
		reason    string
		unreached bool
	}{
		{&net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}, "that site's name doesn't exist", false},
		{&net.DNSError{Err: "server misbehaving", Name: "x.example", IsTemporary: true}, "the name couldn't be looked up", true},
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), "nothing is listening at that address", true},
		{fmt.Errorf("dial: %w", syscall.EHOSTUNREACH), "HOPS can't reach that address from the computer it runs on", true},
		{fmt.Errorf("dial: %w", syscall.ENETUNREACH), "HOPS can't reach that address from the computer it runs on", true},
		{context.DeadlineExceeded, "no answer within 5 seconds", false},
		{errors.New("something else"), "the server did not answer properly", false},
	} {
		reason, unreached := fetchErrorReason(tc.err)
		if reason != tc.reason || unreached != tc.unreached {
			t.Errorf("%v: %q %v, want %q %v", tc.err, reason, unreached, tc.reason, tc.unreached)
		}
	}
}
