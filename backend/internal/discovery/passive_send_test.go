package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Task 161 fix round (N2): the real mDNS browse counts the questions it
// couldn't send (the first one sent), and the real SSDP browse says when
// more devices answered than it asks about. Nothing leaves this machine:
// sends are faked, and the "devices" answer from 127.0.0.1.
func TestMDNSBrowseCountsUnsentQuestions(t *testing.T) {
	old := sendMDNS
	t.Cleanup(func() { sendMDNS = old })
	calls := 0
	sendMDNS = func(*net.UDPConn, *net.UDPAddr, string, dnsmessage.Type) error {
		calls++
		if calls > 1 && calls <= 4 {
			return errors.New("network is unreachable")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := browseMDNSForHosts(ctx, newHostAllowlist([]string{"192.0.2.5"}))
	var partial *partialSendError
	if !errors.As(err, &partial) || partial.unsent != 3 || partial.total != len(commonMDNSTypes) {
		t.Fatalf("err = %v, want 3 of %d unsent", err, len(commonMDNSTypes))
	}
}

func TestSSDPBrowseSaysCap(t *testing.T) {
	old := sendSSDPSearch
	t.Cleanup(func() { sendSSDPSearch = old })
	first := true
	sendSSDPSearch = func(conn *net.UDPConn, _ *net.UDPAddr, _ string) error {
		if !first {
			return nil
		}
		first = false
		port := conn.LocalAddr().(*net.UDPAddr).Port
		from, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return err
		}
		to := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
		for i := 0; i <= ssdpMaxFetches; i++ { // one more than HOPS asks about
			msg := fmt.Sprintf("HTTP/1.1 200 OK\r\nLOCATION: http://127.0.0.1:1/dev%d.xml\r\nSERVER: test\r\n\r\n", i)
			if _, err := from.WriteToUDP([]byte(msg), to); err != nil {
				return err
			}
		}
		return from.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := browseSSDPForHosts(ctx, newHostAllowlist([]string{"127.0.0.1"}))
	var capped *ssdpCapError
	if !errors.As(err, &capped) {
		t.Fatalf("err = %v, want the cap said", err)
	}
}
