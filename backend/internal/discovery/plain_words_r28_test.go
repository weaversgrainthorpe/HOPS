package discovery

import (
	"fmt"
	"net"
	"regexp"
	"syscall"
	"testing"
)

// Review R27-2 (tenet 12, R4): a lookup's failure reads as the tile badge and syslog say the same cause, in the one
// shared phrase (plainerr's Net… words), with no network term such as "(connection refused)".
func TestLookupWords_AreTheSharedPhrases(t *testing.T) {
	technical := regexp.MustCompile(`(?i)refused|reset|unreachable|dial|tcp|eof|errno|connect:|port|HOPS server`)
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), "nothing is listening at that address"},
		{fmt.Errorf("dial: %w", syscall.EHOSTUNREACH), "HOPS can't reach that address from the computer it runs on"},
		{fmt.Errorf("dial: %w", syscall.ENETUNREACH), "HOPS can't reach that address from the computer it runs on"},
		{fmt.Errorf("read: %w", syscall.ECONNRESET), "the server cut the connection off before it answered"},
		{&net.DNSError{Err: "no such host", Name: "x.example", IsNotFound: true}, "the name couldn't be found"},
	} {
		got := lookupErrorText(c.err)
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
		if technical.MatchString(got) {
			t.Errorf("%v: a network term: %q", c.err, got)
		}
	}
}
