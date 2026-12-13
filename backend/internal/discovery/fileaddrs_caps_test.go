package discovery

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"
	"testing"
	"time"
)

// fiveMB repeats line(i) until the text is about 5 MB.
func fiveMB(line func(i int) string) string {
	var b strings.Builder
	for i := 0; b.Len() < 5<<20; i++ {
		b.WriteString(line(i))
	}
	return b.String()
}

// extractMeasured runs ExtractAddresses and reports the bytes allocated in
// all and the peak growth of the live heap while it ran (sampled every
// millisecond), the result still held.
func extractMeasured(text string) (ex Extracted, allocated, peak uint64) {
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	base := sample[0].Value.Uint64()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	done := make(chan struct{})
	peakCh := make(chan uint64)
	go func() {
		var max uint64
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			metrics.Read(s)
			if v := s[0].Value.Uint64(); v > max {
				max = v
			}
			select {
			case <-done:
				peakCh <- max
				return
			case <-tick.C:
			}
		}
	}()
	ex = ExtractAddresses(text)
	close(done)
	max := <-peakCh
	runtime.ReadMemStats(&after)
	if max > base {
		peak = max - base
	}
	runtime.KeepAlive(ex)
	return ex, after.TotalAlloc - before.TotalAlloc, peak
}

// I1: 5 MB of distinct addresses gives exactly the cap, the rest counted, and
// memory that does not grow with the file.
func TestExtract_AddressCap(t *testing.T) {
	for name, line := range map[string]func(int) string{
		"home names": func(i int) string { return fmt.Sprintf("a%d.lan ", i) },
		"names":      func(i int) string { return fmt.Sprintf("a%d.bc ", i) },
		"ip ports":   func(i int) string { return fmt.Sprintf("10.%d.%d.%d:%d ", i>>16&255, i>>8&255, i&255, 1+i%60000) },
		"urls":       func(i int) string { return fmt.Sprintf("http://a.lan/x%d ", i) },
		"v6 ports":   func(i int) string { return fmt.Sprintf("[fd00::%x:%x]:%d ", i>>16, i&0xffff, 1+i%60000) },
	} {
		t.Run(name, func(t *testing.T) {
			text := fiveMB(line)
			ex, allocated, peak := extractMeasured(text)
			if len(ex.Addresses) != maxFileAddresses {
				t.Fatalf("got %d addresses, want the cap %d", len(ex.Addresses), maxFileAddresses)
			}
			if ex.NotRead < 100000 {
				t.Errorf("NotRead = %d, want the cut addresses counted", ex.NotRead)
			}
			// The heap (garbage included, as it is between collections)
			// never holds more than about 50 MB beyond the text itself.
			if peak > 50<<20 {
				t.Errorf("heap grew to %d MB over the text, want under 50 MB", peak>>20)
			}
			t.Logf("addresses %d, not read %d, allocated %d MB in all, heap peak +%d MB", len(ex.Addresses), ex.NotRead, allocated>>20, peak>>20)
		})
	}
}

func TestExtract_RepeatsNotCountedTwice(t *testing.T) {
	var b strings.Builder
	for i := range maxFileAddresses + 5 {
		fmt.Fprintf(&b, "h%d.lan\n", i)
	}
	for range 3 {
		b.WriteString("h10001.lan h10002.lan\n")
	}
	ex := ExtractAddresses(b.String())
	if len(ex.Addresses) != maxFileAddresses || ex.NotRead != 5 {
		t.Errorf("addresses %d, NotRead %d; want %d and 5", len(ex.Addresses), ex.NotRead, maxFileAddresses)
	}
}

// C1: many addresses on one nmap host times many open web ports.
func TestExtract_NmapCrossProductBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><nmaprun><host>`)
	for i := range 2000 {
		fmt.Fprintf(&b, `<address addr="10.20.%d.%d" addrtype="ipv4"/>`, i>>8, i&255)
	}
	b.WriteString(`<ports>`)
	for i := range 2000 {
		fmt.Fprintf(&b, `<port protocol="tcp" portid="%d"><state state="open"/><service name="http"/></port>`, 1000+i)
	}
	b.WriteString(`</ports></host></nmaprun>`)
	ex, _, peak := extractMeasured(b.String())
	if ex.NmapUnreadable {
		t.Fatal("read as unreadable nmap")
	}
	if want := maxNmapAddrsPerHost * maxNmapWebPortsPerHost; len(ex.Addresses) != want {
		t.Errorf("got %d addresses, want %d (4 addresses × 16 web ports)", len(ex.Addresses), want)
	}
	if want := maxNmapAddrsPerHost * (2000 - maxNmapWebPortsPerHost); ex.NotRead != want {
		t.Errorf("NotRead = %d, want %d", ex.NotRead, want)
	}
	if peak > 50<<20 {
		t.Errorf("heap grew %d MB, want under 50 MB", peak>>20)
	}
}

func TestExtract_NmapManyHostsCapped(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Nmap 7.94 scan initiated Tue Nov 14 10:00:00 2026 as: nmap -oG x 10.20.0.0/16\n")
	for i := range 12000 {
		fmt.Fprintf(&b, "Host: 10.20.%d.%d ()\tPorts: 80/open/tcp//http///, 53/open/udp//domain///\n", i>>8, i&255)
	}
	ex := ExtractAddresses(b.String())
	if len(ex.Addresses) != maxFileAddresses || ex.NotRead != 2000 {
		t.Errorf("addresses %d, NotRead %d; want %d and 2000", len(ex.Addresses), ex.NotRead, maxFileAddresses)
	}
	if ex.NmapOther != 12000 {
		t.Errorf("NmapOther = %d, want 12000 (the open UDP ports)", ex.NmapOther)
	}
}

// M2: open UDP ports and hosts with no usable address are counted.
func TestExtract_NmapOtherCounts(t *testing.T) {
	gnmap := "# Nmap 7.94 scan initiated Tue Nov 14 10:00:00 2026 as: nmap -oG x 10.20.0.0/24\n" +
		"Host: 10.20.0.1 ()\tPorts: 53/open/udp//domain///\n" +
		"Host: not-an-ip ()\tPorts: 80/open/tcp//http///\n"
	ex := ExtractAddresses(gnmap)
	if ex.NmapOther != 1 || ex.NmapSkipped != 1 || len(ex.Addresses) != 0 {
		t.Errorf("got %+v, want NmapOther 1, NmapSkipped 1, no addresses", ex)
	}
	xml := `<nmaprun><host><address addr="aa:bb:cc:dd:ee:ff" addrtype="mac"/><ports>
<port protocol="tcp" portid="80"><state state="open"/><service name="http"/></port></ports></host></nmaprun>`
	if ex := ExtractAddresses(xml); ex.NmapSkipped != 1 || ex.NmapUnreadable {
		t.Errorf("MAC-only host: %+v, want NmapSkipped 1", ex)
	}
}

// I2: a notes file that mentions nmap still gets the generic scan.
func TestExtract_NotNmapNotSuppressed(t *testing.T) {
	ex := ExtractAddresses("# Nmap notes\nHost: foo\nhttp://grafana.lan/\n")
	if !hasAddr(ex, FileAddress{Scheme: "http", Host: "grafana.lan"}) {
		t.Errorf("generic scan suppressed: %v", hostPorts(ex))
	}
	// A real header but no Ports: line is not nmap results either.
	ex = ExtractAddresses("# Nmap 7.94 scan initiated Tue as: nmap\nHost: 10.20.0.1 ()\tStatus: Up\nsee http://nas.lan:5000/\n")
	if !hasAddr(ex, FileAddress{Scheme: "http", Host: "nas.lan", Port: 5000}) {
		t.Errorf("generic scan suppressed: %v", hostPorts(ex))
	}
}

// I3, M4: paths are stored escaped; control characters refuse the address;
// an encoded "?" stays encoded; path parameters are cut.
func TestExtract_PathsSafe(t *testing.T) {
	ex := ExtractAddresses("http://nas.lan/%0d%0aSet-Cookie:x/%2e%2e/ http://nas.lan/x%3Ftoken=secret http://pi.lan/a;jsessionid=SECRET http://nas.lan/ok%20dir/")
	for _, a := range ex.Addresses {
		if strings.ContainsAny(a.Path, "?#;\r\n\x00") || strings.Contains(a.Path, "token=secret") && !strings.Contains(a.Path, "%3F") {
			t.Errorf("unsafe path stored: %q", a.Path)
		}
		if strings.Contains(a.Path, "SECRET") || strings.Contains(a.Path, "Set-Cookie") {
			t.Errorf("secret or header kept: %q", a.Path)
		}
	}
	for _, want := range []FileAddress{
		{Scheme: "http", Host: "nas.lan", Path: "/x%3Ftoken=secret"},
		{Scheme: "http", Host: "pi.lan", Path: "/a"},
		{Scheme: "http", Host: "nas.lan", Path: "/ok%20dir/"},
	} {
		if !hasAddr(ex, want) {
			t.Errorf("missing %+v in %v", want, hostPorts(ex))
		}
	}
}

// M3, M9: zones are dropped and mapped addresses unmapped in URLs.
func TestExtract_IPv6Forms(t *testing.T) {
	ex := ExtractAddresses("http://[fd00::1%25eth0]/ http://[::ffff:10.0.0.1]:8080/")
	got := hostPorts(ex)
	want := []string{"http|fd00::1|0|", "http|10.0.0.1|8080|"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestIsHomeIP_Edges(t *testing.T) {
	for ip, want := range map[string]bool{
		"::ffff:169.254.1.1": false, "100.63.255.255": false, "100.64.0.0": true,
		"172.15.255.255": false, "fbff::1": false, "fdff::1": true,
	} {
		if got := IsHomeIP(net.ParseIP(ip)); got != want {
			t.Errorf("IsHomeIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

// M5: a name that looks up to no address at all is its own count.
func TestKeepHome_NoAddressCounted(t *testing.T) {
	withFastFilePacer(t)
	res := KeepHome(context.Background(), []FileAddress{{Host: "empty.example.com"}, {Host: "pub.example.com"}},
		func(_ context.Context, name string) ([]net.IP, error) {
			if name == "empty.example.com" {
				return nil, nil
			}
			return []net.IP{net.ParseIP("203.0.113.7")}, nil
		})
	if res.NoAddress != 1 || res.LookupFailed != 0 || len(res.Ignored) != 2 {
		t.Errorf("got %+v, want NoAddress 1 of 2 ignored", res)
	}
}

// Owner 2026-12-13: each further time a file names an address is kept (checked once, listed as the same page), and
// counts toward the most addresses HOPS reads from one file.
func TestExtract_RepeatsKeptWithinTheCap(t *testing.T) {
	ex := ExtractAddresses("http://nas.lan/\nhttp://nas.lan/\nhttp://wiki.lan/\nhttp://nas.lan/\n")
	if len(ex.Addresses) != 2 || len(ex.Copies) != 2 || ex.Copies[0] != 2 || ex.Copies[1] != 0 || FileAddressCount(ex) != 4 {
		t.Errorf("addresses %+v, copies %v, count %d", ex.Addresses, ex.Copies, FileAddressCount(ex))
	}
	var b strings.Builder
	for i := range maxFileAddresses - 1 {
		fmt.Fprintf(&b, "h%d.lan\n", i)
	}
	b.WriteString("h0.lan\nh0.lan\nlate.lan\n")
	ex = ExtractAddresses(b.String())
	if len(ex.Addresses) != maxFileAddresses-1 || copiesOf(ex.Copies) != 1 || ex.NotRead != 2 {
		t.Errorf("addresses %d, copies %d, not read %d; want %d, 1 and 2", len(ex.Addresses), copiesOf(ex.Copies), ex.NotRead, maxFileAddresses-1)
	}
}
