package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

// Task 5.A4b §1: every cloud-metadata address is refused in each odd spelling a resolver or a URL parser might
// accept (IPv4-mapped, NAT64, IPv4-compatible, zone ids, octal, hex, a bare integer, short forms, IPv6 written
// out in full), by Blocked, by CheckHost and by the Dialer (with no lookup: a literal never reaches DNS).
func TestMetadataRefusedInEveryForm(t *testing.T) {
	forms := map[string][]string{
		"169.254.169.254": {"169.254.169.254", "::ffff:169.254.169.254", "[::ffff:a9fe:a9fe]", "64:ff9b::a9fe:a9fe",
			"::169.254.169.254", "0251.0376.0251.0376", "0xa9fea9fe", "0xA9.0xFE.0xA9.0xFE", "2852039166",
			"169.254.43518", "169.16689662", "0251.0xfe.43518", "169.254.169.254."},
		"fd00:ec2::254": {"fd00:ec2::254", "FD00:EC2::254", "fd00:0ec2:0000:0000:0000:0000:0000:0254", "fd00:ec2:0:0:0:0:0:254",
			"[fd00:ec2::254]", "fd00:ec2::254%eth0", "[fd00:ec2::254%25eth0]"},
		"100.100.100.200": {"100.100.100.200", "::ffff:100.100.100.200", "::ffff:6464:64c8", "64:ff9b::6464:64c8",
			"::100.100.100.200", "0144.0144.0144.0310", "0x646464c8", "0x64.0x64.0x64.0xc8", "1684301000", "100.100.25800",
			"100.6579400"},
		"192.0.0.192": {"192.0.0.192", "::ffff:192.0.0.192", "0xc00000c0", "3221225664", "192.192"},
	}
	d := &Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) {
		t.Fatal("a literal reached the resolver")
		return nil, nil
	}}
	for want, spellings := range forms {
		for _, s := range spellings {
			a, ok := ParseIP(s)
			if !ok || !Blocked(a) {
				t.Errorf("%s (%s): parsed %v,%v; want it read as an address and refused", s, want, a, ok)
				continue
			}
			if a.WithZone("").String() != netip.MustParseAddr(want).String() {
				t.Errorf("%s: read as %s, want %s", s, a, want)
			}
			if err := CheckHost(s); !errors.Is(err, ErrBlocked) {
				t.Errorf("CheckHost(%s) = %v, want ErrBlocked", s, err)
			}
			host := s
			if len(host) > 0 && host[0] == '[' {
				host = host[1 : len(host)-1]
			}
			if _, err := d.DialContext(context.Background(), "tcp", net.JoinHostPort(host, "80")); !errors.Is(err, ErrBlocked) {
				t.Errorf("dial %s: %v, want ErrBlocked", s, err)
			}
		}
	}
}

// The Dialer refuses a name when any of its answers is refused, whatever their order or spelling, and connects
// only to an answer it checked: a resolver that answers an allowed address and a refused one together never gets
// the allowed one dialled either (no round-robin into a mixed answer).
func TestDialerRefusesAMixedAnswerInEitherOrder(t *testing.T) {
	dialled := false
	for _, answer := range [][]netip.Addr{
		{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("169.254.169.254")},
		{netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("192.0.2.10")},
		{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("64:ff9b::a9fe:a9fe")},
		{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("fe80::1%eth0")},
	} {
		d := &Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) { return answer, nil }}
		_, err := d.DialContext(context.Background(), "tcp", "rebind.example.invalid:80")
		if !errors.Is(err, ErrBlocked) {
			t.Errorf("answer %v: %v, want ErrBlocked before any dial", answer, err)
		}
		var oe *net.OpError
		if errors.As(err, &oe) {
			dialled = true
		}
	}
	if dialled {
		t.Error("a mixed answer was dialled")
	}
}
