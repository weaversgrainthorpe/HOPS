package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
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

// recordDials stands in for the network: each literal the Dialer dials is noted, after the Dialer's own Control has
// judged it as it judges the socket's address. The dial is answered with a pipe.
func recordDials(t *testing.T) *[]string {
	t.Helper()
	old := dialLiteral
	t.Cleanup(func() { dialLiteral = old })
	var dialled []string
	dialLiteral = func(d *net.Dialer, _ context.Context, network, address string) (net.Conn, error) {
		dialled = append(dialled, address)
		if d.Control == nil {
			t.Errorf("%s dialled with no check at the socket", address)
		} else if err := d.Control(network, address, nil); err != nil {
			return nil, err
		}
		if err := d.Control(network, "169.254.169.254:80", nil); !errors.Is(err, ErrBlocked) {
			t.Errorf("the check at the socket lets a blocked address through: %v", err)
		}
		ours, theirs := net.Pipe()
		t.Cleanup(func() { _ = ours.Close(); _ = theirs.Close() })
		return ours, nil
	}
	return &dialled
}

// answering is a Dialer whose every name has these addresses.
func answering(answer ...string) *Dialer {
	return &Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, a := range answer {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	}}
}

// A name that answers with an allowed address and a blocked one is dialled at the allowed one, and never at the
// blocked one, whatever their order or spelling (owner, 2026-12-30).
func TestDialerDialsOnlyTheUnblockedAddressOfAMixedAnswerInEitherOrder(t *testing.T) {
	for _, answer := range [][]string{
		{"192.0.2.10", "169.254.169.254"},
		{"169.254.169.254", "192.0.2.10"},
		{"192.0.2.10", "64:ff9b::a9fe:a9fe"},
		{"::ffff:169.254.169.254", "192.0.2.10"},
		{"192.0.2.10", "fe80::1%eth0"},
		{"fe80::1%eth0", "192.0.2.10"},
	} {
		dialled := recordDials(t)
		if _, err := answering(answer...).DialContext(context.Background(), "tcp", "mixed.example.invalid:80"); err != nil {
			t.Errorf("answer %v: %v, want the allowed address dialled", answer, err)
		}
		if !slices.Equal(*dialled, []string{"192.0.2.10:80"}) {
			t.Errorf("answer %v: dialled %v, want 192.0.2.10 alone", answer, *dialled)
		}
	}
}

// The case met on a Mac: its own .local name answers with a link-local IPv6 address (blocked), 2 home IPv6 addresses
// and its IPv4 one (all 3 allowed). Each allowed one is tried in turn, as listed; the link-local one never is.
func TestDialerTriesEveryUnblockedAddressOfAHomeName(t *testing.T) {
	dialled := recordDials(t)
	answered := dialLiteral
	dialLiteral = func(d *net.Dialer, ctx context.Context, network, address string) (net.Conn, error) {
		c, err := answered(d, ctx, network, address)
		if err == nil && address != "192.168.1.26:80" {
			return nil, errors.New("nothing is listening there")
		}
		return c, err
	}
	d := answering("fe80::1c2d:3e4f:5a6b:7c8d%en0", "fd12:3456:789a::10", "fd12:3456:789a::11", "192.168.1.26")
	if _, err := d.DialContext(context.Background(), "tcp", "mac.local:80"); err != nil {
		t.Errorf("mac.local: %v, want its IPv4 address dialled", err)
	}
	if want := []string{"[fd12:3456:789a::10]:80", "[fd12:3456:789a::11]:80", "192.168.1.26:80"}; !slices.Equal(*dialled, want) {
		t.Errorf("dialled %v, want %v", *dialled, want)
	}
}

// A name whose every answer is blocked is refused, in the same words, with nothing dialled.
func TestDialerRefusesANameWithOnlyBlockedAddresses(t *testing.T) {
	for _, answer := range [][]string{{"169.254.169.254"}, {"fe80::1%eth0", "169.254.169.254"}, {"::ffff:169.254.169.254", "ff02::1", "0.0.0.0"}} {
		dialled := recordDials(t)
		_, err := answering(answer...).DialContext(context.Background(), "tcp", "rebind.example.invalid:80")
		want := ErrBlocked.Error() + ": rebind.example.invalid resolves to " + Normalize(netip.MustParseAddr(answer[0])).String()
		if !errors.Is(err, ErrBlocked) || err.Error() != want {
			t.Errorf("answer %v: %v, want %s", answer, err, want)
		}
		if len(*dialled) != 0 {
			t.Errorf("answer %v: dialled %v, want nothing", answer, *dialled)
		}
	}
}

// An address typed as numbers is judged on its own, with no lookup: a blocked one refused before any dial, an allowed one dialled.
func TestDialerJudgesALiteralOnItsOwn(t *testing.T) {
	d := &Dialer{Lookup: func(context.Context, string) ([]netip.Addr, error) {
		t.Fatal("a literal reached the resolver")
		return nil, nil
	}}
	dialled := recordDials(t)
	for _, a := range []string{"169.254.169.254:80", "[fe80::1%eth0]:80", "[fd00:ec2::254]:80", "0xa9fea9fe:80"} {
		if _, err := d.DialContext(context.Background(), "tcp", a); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v, want ErrBlocked", a, err)
		}
	}
	if _, err := d.DialContext(context.Background(), "tcp", "192.168.1.26:80"); err != nil {
		t.Errorf("192.168.1.26: %v, want it dialled", err)
	}
	if !slices.Equal(*dialled, []string{"192.168.1.26:80"}) {
		t.Errorf("dialled %v, want 192.168.1.26 alone", *dialled)
	}
}
