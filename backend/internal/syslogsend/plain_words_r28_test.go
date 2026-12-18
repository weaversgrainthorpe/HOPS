package syslogsend

import (
	"fmt"
	"net"
	"regexp"
	"syscall"
	"testing"
)

// Review R27-2 (tenet 12, R4): Send a test line and the sender's state on Settings › Logs say a failed connection
// in the one shared phrase per cause (plainerr's Net… words), as the tile badge and Discovery do, with no network term.
func TestSyslogWords_AreTheSharedPhrases(t *testing.T) {
	technical := regexp.MustCompile(`(?i)refused|reset|unreachable|no route|dial|tcp:|eof|errno|connect:`)
	c := Config{Host: "192.168.1.5", Port: 514, Protocol: ProtoTCP}
	for _, k := range []struct {
		err              error
		reason, describe string
	}{
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), "nothing is listening at that address",
			"Couldn't connect to 192.168.1.5:514: nothing is listening at that address. Check that your syslog server is running " +
				"and takes TCP on port 514, then click Send a test line on Settings › Global settings."},
		{fmt.Errorf("dial: %w", syscall.EHOSTUNREACH), "HOPS can't reach that address from the computer it runs on",
			"Couldn't connect to 192.168.1.5:514: HOPS can't reach that address from the computer it runs on. Check that the " +
				"computer at that address is switched on and connected, then click Send a test line on Settings › Global settings."},
		{fmt.Errorf("dial: %w", syscall.ENETUNREACH), "HOPS can't reach that address from the computer it runs on", ""},
		{fmt.Errorf("read: %w", syscall.ECONNRESET), "the server cut the connection off before it answered",
			"Couldn't connect to 192.168.1.5:514: the server cut the connection off before it answered. Check that your syslog " +
				"server takes TCP on port 514, then click Send a test line on Settings › Global settings."},
		{&writeError{fmt.Errorf("write: %w", syscall.EPIPE)}, "the server cut the connection off before it answered",
			"Connected to 192.168.1.5:514, but sending failed: the server cut the connection off before it answered. Check " +
				"that your syslog server is running and takes TCP on port 514, then click Send a test line on Settings › Global settings."},
		{&net.DNSError{Err: "no such host", Name: "x.example", IsNotFound: true}, "the name couldn't be found", ""},
	} {
		if got := Reason(k.err); got != k.reason {
			t.Errorf("%v: Reason %q, want %q", k.err, got, k.reason)
		} else if technical.MatchString(got) {
			t.Errorf("%v: a network term: %q", k.err, got)
		}
		if k.describe != "" {
			if got := Describe(c, k.err); got != k.describe {
				t.Errorf("%v: Describe %q, want %q", k.err, got, k.describe)
			}
		}
	}
}
