package discovery

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingPacer counts Wait calls and never delays.
type countingPacer struct{ n atomic.Int32 }

func (p *countingPacer) Wait(ctx context.Context) error {
	p.n.Add(1)
	return ctx.Err()
}

// withFastFilePacer swaps the file check's pacer for a counting, no-delay one.
func withFastFilePacer(t *testing.T) *countingPacer {
	t.Helper()
	p := &countingPacer{}
	old := fileDNSPacer
	fileDNSPacer = p
	t.Cleanup(func() { fileDNSPacer = old })
	return p
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "files", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func hasAddr(ex Extracted, want FileAddress) bool {
	return slices.Contains(ex.Addresses, want)
}

func hostPorts(ex Extracted) []string {
	var out []string
	for _, a := range ex.Addresses {
		out = append(out, fmt.Sprintf("%s|%s|%d|%s", a.Scheme, a.Host, a.Port, a.Path))
	}
	return out
}

func TestExtract_Caddyfile(t *testing.T) {
	ex := ExtractAddresses(readFixture(t, "Caddyfile"))
	for _, want := range []FileAddress{
		{Host: "immich.home.example"},
		{Host: "postgres.home.example"},
		{Host: "grafana.home.example"},
		{Host: "10.20.0.123", Port: 2283},
	} {
		if !hasAddr(ex, want) {
			t.Errorf("missing %+v in %v", want, hostPorts(ex))
		}
	}
	if !slices.Contains(ex.Paths, "/pgadmin4") {
		t.Errorf("Paths %v lacks /pgadmin4", ex.Paths)
	}
	for _, a := range ex.Addresses {
		switch a.Host {
		case "home.example": // only ever written as *.home.example or admin@home.example
			t.Errorf("wildcard or email domain taken as a host: %+v", a)
		case "env.cf", "access.log", "caddy":
			t.Errorf("noise taken as a host: %+v", a)
		}
	}
	for _, p := range ex.Paths {
		if strings.HasPrefix(p, "/var/") {
			t.Errorf("deep file path kept as a path word: %q", p)
		}
	}
	if ex.NmapOther != 0 {
		t.Errorf("NmapOther = %d for a Caddyfile", ex.NmapOther)
	}
}

func TestExtract_Bookmarks(t *testing.T) {
	ex := ExtractAddresses(readFixture(t, "bookmarks.html"))
	for _, want := range []FileAddress{
		{Scheme: "http", Host: "nas.lan", Port: 5000, Path: "/x"},
		{Scheme: "https", Host: "grafana.home.example", Path: "/d/abc/overview"},
		{Scheme: "http", Host: "10.20.0.9", Port: 8123},
		{Scheme: "https", Host: "fd00::9", Port: 8443, Path: "/admin"},
		{Scheme: "https", Host: "www.example.com", Path: "/news"},
		{Scheme: "https", Host: "docs.example.org"},
	} {
		if !hasAddr(ex, want) {
			t.Errorf("missing %+v in %v", want, hostPorts(ex))
		}
	}
	if len(ex.Addresses) != 6 {
		t.Errorf("got %d addresses, want 6: %v", len(ex.Addresses), hostPorts(ex))
	}
	for _, a := range ex.Addresses {
		s := fmt.Sprintf("%+v", a)
		for _, secret := range []string{"token", "u:p", "orgId", "refresh", "#f"} {
			if strings.Contains(s, secret) {
				t.Errorf("credential/query/fragment kept: %s", s)
			}
		}
	}
}

func TestExtract_BookmarksMostlyPublic(t *testing.T) {
	var b strings.Builder
	b.WriteString("<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n")
	for i := range 5000 {
		fmt.Fprintf(&b, "    <DT><A HREF=\"https://site%d.example.com/page/%d?ref=x\" ADD_DATE=\"17000%05d\">Site number %d</A>\n", i, i, i, i)
		if i == 100 {
			b.WriteString("    <DT><A HREF=\"http://nas.lan:5000/\">NAS</A>\n")
		}
		if i == 2500 {
			b.WriteString("    <DT><A HREF=\"https://10.20.0.9:8443/\">Router</A>\n")
		}
		if i == 4900 {
			b.WriteString("    <DT><A HREF=\"http://grafana.lan/d/x\">Grafana</A>\n")
		}
	}
	b.WriteString("</DL><p>\n")
	text := b.String()

	start := time.Now()
	ex := ExtractAddresses(text)
	took := time.Since(start)
	if took > 5*time.Second {
		t.Errorf("extraction took %v, want under 5s", took)
	}
	if len(ex.Addresses) != 5003 {
		t.Fatalf("got %d addresses, want 5003", len(ex.Addresses))
	}
	if ex.Addresses[0].Host != "site0.example.com" || ex.Addresses[101].Host != "nas.lan" {
		t.Errorf("not in first-seen order: %+v %+v", ex.Addresses[0], ex.Addresses[101])
	}
}

func TestExtract_Unbound(t *testing.T) {
	ex := ExtractAddresses(readFixture(t, "unbound.conf"))
	for _, h := range []string{"nas.home.example", "printer.home.example", "wiki.home.example", "10.20.0.5"} {
		if !slices.ContainsFunc(ex.Addresses, func(a FileAddress) bool { return a.Host == h }) {
			t.Errorf("missing %s in %v", h, hostPorts(ex))
		}
	}
	for _, a := range ex.Addresses {
		if a.Host == "10.0.0.0" || a.Host == "0.0.0.0" || strings.HasSuffix(a.Host, ".conf") {
			t.Errorf("noise taken as a host: %+v", a)
		}
	}
}

func checkNmapResult(t *testing.T, ex Extracted) {
	t.Helper()
	var ports []int
	for _, a := range ex.Addresses {
		if a.Host != "10.20.0.5" {
			t.Errorf("unexpected host %+v", a)
		}
		ports = append(ports, a.Port)
	}
	slices.Sort(ports)
	if !slices.Equal(ports, []int{80, 443, 8080}) {
		t.Errorf("ports = %v, want [80 443 8080] (not 22, 445 or the closed 9999)", ports)
	}
	if !hasAddr(ex, FileAddress{Scheme: "https", Host: "10.20.0.5", Port: 443}) {
		t.Errorf("443 ssl/http not https: %v", hostPorts(ex))
	}
	if !hasAddr(ex, FileAddress{Scheme: "http", Host: "10.20.0.5", Port: 80}) {
		t.Errorf("80 not http: %v", hostPorts(ex))
	}
	if ex.NmapOther != 2 {
		t.Errorf("NmapOther = %d, want 2", ex.NmapOther)
	}
}

func TestExtract_NmapXML(t *testing.T) {
	checkNmapResult(t, ExtractAddresses(readFixture(t, "nmap.xml")))

	t.Run("entities are not expanded", func(t *testing.T) {
		evil := `<?xml version="1.0"?>
<!DOCTYPE nmaprun [
  <!ENTITY lol "lol">
  <!ENTITY lol2 "&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;">
  <!ENTITY sneaky "expanded.lan">
]>
<nmaprun><host><address addr="10.20.0.8" addrtype="ipv4"/>
<hostnames><hostname name="&sneaky;"/></hostnames>
<ports><port protocol="tcp" portid="80"><state state="open"/><service name="&lol2;"/></port>
<port protocol="tcp" portid="22"><state state="open"/><service name="ssh"/></port></ports></host></nmaprun>`
		if _, err := parseNmapXML(evil); err == nil {
			t.Fatal("an entity reference parsed without error; want a strict refusal")
		}
		ex := ExtractAddresses(evil)
		// Dropped to the generic text scan: no nmap pairing, so no port count.
		if ex.NmapOther != 0 {
			t.Errorf("NmapOther = %d after falling back to the text scan", ex.NmapOther)
		}
		if !ex.NmapUnreadable {
			t.Error("NmapUnreadable not set: the fallback must be said")
		}
		if !slices.ContainsFunc(ex.Addresses, func(a FileAddress) bool { return a.Host == "10.20.0.8" }) {
			t.Errorf("the text scan did not run on the fallback: %v", hostPorts(ex))
		}
		for _, a := range ex.Addresses {
			if strings.Contains(a.Host, "lollol") {
				t.Errorf("entity expanded: %+v", a)
			}
		}
	})
}

func TestExtract_NmapGrepable(t *testing.T) {
	checkNmapResult(t, ExtractAddresses(readFixture(t, "nmap.gnmap")))
}

func TestExtract_Binary(t *testing.T) {
	ex := ExtractAddresses(readFixture(t, "random.png"))
	if len(ex.Addresses) != 0 {
		t.Errorf("addresses from a picture: %v", hostPorts(ex))
	}
	for _, text := range []string{"", "   \n\t", "\x00\x01\xff\xfe", strings.Repeat("\xff", 10000)} {
		if ex := ExtractAddresses(text); len(ex.Addresses) != 0 || len(ex.Paths) != 0 || ex.NmapOther != 0 {
			t.Errorf("ExtractAddresses(%q) = %+v, want nothing", text, ex)
		}
	}
}

func TestExtract_NoiseWords(t *testing.T) {
	text := `version 1.2.3.4.5 and v2.0.1, release 3.14
mail a@b.lan or first.last@c.lan
see x.conf, docker-compose.yml, README.md and backup.tar.gz
time 12:30:45, ratio 4.5, ip-ish 999.1.1.1
real one: nas.lan:8080 and 10.20.0.3`
	ex := ExtractAddresses(text)
	got := hostPorts(ex)
	want := []string{"|nas.lan|8080|", "|10.20.0.3|0|"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestExtract_PathWordsBounded(t *testing.T) {
	var b strings.Builder
	for i := range 80 {
		fmt.Fprintf(&b, "handle_path /app%d* {\n", i)
	}
	b.WriteString("handle_path /app1* {\n")
	ex := ExtractAddresses(b.String())
	if len(ex.Paths) != 50 {
		t.Errorf("got %d path words, want the cap of 50", len(ex.Paths))
	}
	if ex.Paths[0] != "/app0" || ex.Paths[1] != "/app1" {
		t.Errorf("paths not unique/first-seen: %v", ex.Paths[:3])
	}
}

func TestIsHomeIP(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		want bool
	}{
		{"10.1.2.3", true}, {"172.16.0.1", true}, {"172.31.255.255", true}, {"172.32.0.1", false},
		{"192.168.1.1", true}, {"100.64.0.1", true}, {"100.127.255.255", true}, {"100.128.0.1", false},
		{"127.0.0.1", true}, {"::1", true}, {"fd00::1", true}, {"fc00::1", true},
		{"::ffff:10.0.0.1", true},
		{"169.254.169.254", false}, {"fe80::1", false}, {"8.8.8.8", false}, {"2001:db8::1", false},
		{"0.0.0.0", false},
	} {
		if got := IsHomeIP(net.ParseIP(tc.ip)); got != tc.want {
			t.Errorf("IsHomeIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
	if IsHomeIP(nil) {
		t.Error("IsHomeIP(nil) = true")
	}
}

// The names' lookups run 16 at a time, one that never answers is cut at its own time limit, and once the check has
// ended no name is looked up.
func TestLookUpNames_Bounded(t *testing.T) {
	withFastFilePacer(t)
	in := manyNames(40)
	// The file check's own lookup (fileResolve): each DNS question has its
	// own time limit, so a server that never answers one is cut, not waited on.
	var cur, peak atomic.Int32
	oldQ := fileQuery
	t.Cleanup(func() { fileQuery = oldQ })
	fileQuery = func(ctx context.Context, network, name string) ([]netip.Addr, error) {
		n := cur.Add(1)
		defer cur.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		if name == "n0.home.example" {
			<-ctx.Done() // a question that never answers is cut at its own time limit
			return nil, ctx.Err()
		}
		time.Sleep(20 * time.Millisecond)
		if network == "ip6" {
			return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
		}
		return []netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil
	}
	var answered, failed atomic.Int32
	slow := func(ctx context.Context, name string) {
		if got, err := fileResolve(ctx, name); err != nil {
			failed.Add(1)
		} else if len(got) == 1 {
			answered.Add(1)
		}
	}
	start := time.Now()
	lookUpNames(context.Background(), in, slow)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v; a stuck question must be cut at 500 ms", took)
	}
	if p := peak.Load(); p > 16 {
		t.Errorf("peak concurrent lookups = %d, want at most 16", p)
	}
	if answered.Load() != 39 || failed.Load() != 1 {
		t.Errorf("answered %d, failed %d, want 39 and 1", answered.Load(), failed.Load())
	}

	// A cancelled context: nothing more is looked up.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	lookUpNames(ctx, in, func(_ context.Context, name string) { t.Errorf("cancelled, but %s was looked up", name) })
}

func manyNames(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("n%d.home.example", i)
	}
	return out
}

func TestLookUpNames_EachOnce(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	names := manyNames(2500)
	lookUpNames(context.Background(), names, func(_ context.Context, name string) {
		mu.Lock()
		asked[name]++
		mu.Unlock()
	})
	for _, n := range names {
		if asked[n] != 1 {
			t.Fatalf("%s looked up %d times, want once", n, asked[n])
		}
	}
}

func TestFileCheckLookupsUseTheSharedPacer(t *testing.T) {
	if fileDNSPacer != HomeDNSPacer {
		t.Fatal("the file check's lookups must wait on the shared HomeDNSPacer by default")
	}
}

// Task 9.12, R12-3: a name with one of the 6 home endings is a home one without a lookup; a name with another ending, or
// with one of them only inside it, isn't.
func TestHomeEndings(t *testing.T) {
	for host, want := range map[string]bool{
		"nas.lan": true, "nas.local": true, "nas.home.arpa": true, "nas.internal": true, "nas.home": true,
		"nas.localdomain": true, "nas.example.com": false, "nas.lan.example.com": false,
	} {
		if got := hasHomeSuffix(host); got != want {
			t.Errorf("%s: a home name %v, want %v", host, got, want)
		}
	}
}
