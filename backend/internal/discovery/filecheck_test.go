package discovery

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeFileDNS answers names from a table; anything else is a failed lookup.
// Every test site is on 127.0.0.1, and public answers are never dialled.
type fakeFileDNS struct {
	mu      sync.Mutex
	answers map[string][]string
	fail    map[string]bool
	asked   []string
	// questions counts every DNS question (two per name: IPv4 and IPv6).
	questions int
}

func withFakeFileDNS(t *testing.T, answers map[string][]string, fail ...string) *fakeFileDNS {
	t.Helper()
	f := &fakeFileDNS{answers: answers, fail: map[string]bool{}}
	for _, n := range fail {
		f.fail[n] = true
	}
	// The fake answers one DNS question at a time (fileQuery), as the real
	// server does: an A question gets the IPv4 answers, an AAAA question the
	// IPv6 ones, and a name with none of that kind is "no such host".
	old := fileQuery
	fileQuery = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if network == "ip4" {
			f.asked = append(f.asked, host) // one entry per name looked up
		}
		f.questions++
		if f.fail[host] {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		}
		ips, ok := f.answers[host]
		if !ok {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		var out []netip.Addr
		for _, s := range ips {
			a := netip.MustParseAddr(s)
			if a.Is4() == (network == "ip4") {
				out = append(out, a)
			}
		}
		return out, nil // none of this kind: answered with nothing
	}
	t.Cleanup(func() { fileQuery = old })
	withFastFilePacer(t)
	return f
}

// loopSite serves h on 127.0.0.1 and returns its port.
func loopSite(t *testing.T, h http.Handler) int {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

// closedPort is a 127.0.0.1 port nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

// leftOutOf is the last file check's addresses left out (Task 114), by
// host:port.
func leftOutOf(t *testing.T, store *Store) map[string]string {
	t.Helper()
	id, err := store.LastFileScanID()
	if err != nil {
		t.Fatal(err)
	}
	ls, err := store.ListLeftOut(id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, l := range ls {
		out[net.JoinHostPort(l.Host, fmt.Sprint(l.Port))] = l.Reason
	}
	return out
}

// runFileCheckFor remembers addrs, runs a file check with paths and waits
// for it to end.

func runFileCheckFor(t *testing.T, addrs []FileAddress, paths []string) (*Orchestrator, *Store, *Scan, []*Result) {
	t.Helper()
	o, store, _ := newLimitsOrchestrator(t)
	return runFileCheckOn(t, o, store, addrs, paths)
}

func runFileCheckOn(t *testing.T, o *Orchestrator, store *Store, addrs []FileAddress, paths []string) (*Orchestrator, *Store, *Scan, []*Result) {
	t.Helper()
	if _, _, err := store.SaveFileAddresses(addrs); err != nil {
		t.Fatal(err)
	}
	return submitFileCheckAndWait(t, o, store, paths, nil)
}

func submitFileCheckAndWait(t *testing.T, o *Orchestrator, store *Store, paths []string, fileAddrs []FileAddress) (*Orchestrator, *Store, *Scan, []*Result) {
	t.Helper()
	if !o.Reserve() {
		t.Fatal("scan slot busy")
	}
	id := NewID()
	if _, err := store.CreateScan(id, FileScanCIDR, IntensityFile, "From your file", 0); err != nil {
		t.Fatal(err)
	}
	o.SubmitFileCheck(id, paths, fileAddrs)
	deadline := time.Now().Add(30 * time.Second)
	for {
		sc, err := store.GetScan(id)
		if err != nil {
			t.Fatal(err)
		}
		if sc.State != StatePending && sc.State != StateRunning {
			rows, err := store.ListResults(id)
			if err != nil {
				t.Fatal(err)
			}
			return o, store, sc, rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("file check still %s after 30 s", sc.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func fileSiteState(t *testing.T, store *Store, a FileAddress) FileSite {
	t.Helper()
	sites, err := store.FileSites()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sites {
		if s.address() == a {
			return s
		}
	}
	t.Fatalf("%+v not remembered", a)
	return FileSite{}
}

func TestFileCheckAnswered(t *testing.T) {
	icon := pngIcon
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.Header().Set("Content-Type", "image/png")
			w.Write(icon)
			return
		}
		// A title no detector knows: named from the title, with the page's icon.
		fmt.Fprint(w, "<html><head><title>Home Wiki</title></head><body>notes</body></html>")
	}))
	withFakeFileDNS(t, map[string][]string{"grafana.lan": {"127.0.0.1"}})
	a := FileAddress{Scheme: "http", Host: "grafana.lan", Port: port}
	_, store, sc, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if sc.State != StateComplete || sc.Intensity != IntensityFile || sc.CIDR != FileScanCIDR {
		t.Fatalf("scan = %+v", sc)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	r := rows[0]
	if r.SuggestedName != "Home Wiki" || r.SuggestedURL != fmt.Sprintf("http://grafana.lan:%d/", port) {
		t.Errorf("row = %q %q", r.SuggestedName, r.SuggestedURL)
	}
	if r.DetectorID != FileSiteDetectorID {
		t.Errorf("detector = %q, want %q", r.DetectorID, FileSiteDetectorID)
	}
	if r.RawFingerprint["source"] != "file" || r.RawFingerprint["httpStatus"] != float64(200) {
		t.Errorf("raw = %v", r.RawFingerprint)
	}
	if fav, _ := r.RawFingerprint["favicon_data_url"].(string); !strings.HasPrefix(fav, "data:image/png") {
		t.Errorf("no picture: %v", r.RawFingerprint)
	}
	if s := fileSiteState(t, store, a); s.State != FileStateKept || s.LastState != FileCheckAnswered || s.LastStatus != 200 || s.LastCheckedAt == "" {
		t.Errorf("remembered = %+v", s)
	}
	// The last count is the addresses checked alone (1 of 1), never names plus addresses (I3).
	if sc.ProgressTotal != 1 || sc.ProgressDone != 1 {
		t.Errorf("progress %d/%d, want 1/1 (one address checked)", sc.ProgressDone, sc.ProgressTotal)
	}
}

func TestFileCheckSignInCounts(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, "<title>Sign in</title>")
	}))
	_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if len(rows) != 1 || rows[0].RawFingerprint["httpStatus"] != float64(401) || rows[0].RawFingerprint["state"] != FileCheckError {
		t.Fatalf("rows = %+v", rows)
	}
	if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}); s.LastState != FileCheckError || s.LastStatus != 401 {
		t.Errorf("remembered = %+v", s)
	}
}

func TestFileCheckNoAnswer(t *testing.T) {
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: closedPort(t)}
	o, store, sc, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("a closed port gave rows: %+v", rows)
	}
	found := false
	for _, w := range o.Warnings(sc.ID) {
		if strings.Contains(w, FileAddressText(a)) && strings.Contains(w, "didn't answer") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings don't list it: %v", o.Warnings(sc.ID))
	}
	if s := fileSiteState(t, store, a); s.LastState != FileCheckNoAnswer || s.LastError == "" {
		t.Errorf("remembered = %+v", s)
	}
	sum, err := store.FileUploadSummary()
	if err != nil || sum == nil || sum.LastCheck == nil || sum.LastCheck.NoAnswer != 1 || sum.LastCheck.Kept != 1 {
		t.Errorf("summary = %+v, %v", sum, err)
	}
}

func TestFileCheckTriesPaths(t *testing.T) {
	var tries atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/favicon.ico":
			http.NotFound(w, r)
		case "/pgadmin4/":
			tries.Add(1)
			fmt.Fprint(w, "<title>pgAdmin 4</title>")
		case "/":
			http.NotFound(w, r)
		default:
			tries.Add(1)
			http.NotFound(w, r)
		}
	}))
	withFakeFileDNS(t, map[string][]string{"proxy.lan": {"127.0.0.1"}})
	a := FileAddress{Scheme: "http", Host: "proxy.lan", Port: port}
	_, store, _, rows := runFileCheckFor(t, []FileAddress{a}, []string{"/grafana", "/pgadmin4"})
	if len(rows) != 1 || !strings.HasSuffix(rows[0].SuggestedURL, "/pgadmin4/") {
		t.Fatalf("rows = %+v", rows)
	}
	if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "proxy.lan", Port: port, Path: "/pgadmin4/"}); s.State != FileStateKept || s.LastState != FileCheckAnswered {
		t.Errorf("found path not remembered: %+v", s)
	}

	// At most 10 tries per name.
	tries.Store(0)
	var many []string
	for i := range 30 {
		many = append(many, fmt.Sprintf("/app%d", i))
	}
	_, store, _, rows = runFileCheckFor(t, []FileAddress{a}, many)
	if why := leftOutOf(t, store)[net.JoinHostPort("proxy.lan", fmt.Sprint(port))]; why != "Answered, but not with a web page (404 Not Found)" {
		t.Errorf("left out = %q", why)
	}
	if n := tries.Load(); n != maxFilePathTries {
		t.Errorf("tried %d paths, want %d", n, maxFilePathTries)
	}
	if len(rows) != 0 {
		t.Errorf("no path answered: a 404 isn't a page to open, want no row, got %+v", rows)
	}
}

// Check again (no path words) keeps a found path as its own row and gives
// the main page that answers 404 no row.
func TestFileCheckAgainKeepsFoundPaths(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pgadmin4/" {
			fmt.Fprint(w, "<title>pgAdmin 4</title>")
			return
		}
		http.NotFound(w, r)
	}))
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	o, store, _ := newLimitsOrchestrator(t)
	runFileCheckOn(t, o, store, []FileAddress{a}, []string{"/pgadmin4"})
	_, _, _, rows := runFileCheckOn(t, o, store, nil, nil)
	if len(rows) != 1 || !strings.HasSuffix(rows[0].SuggestedURL, "/pgadmin4/") {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestFileCheckBareHost(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Synology</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"nas.lan": {"127.0.0.1"}})
	a := FileAddress{Host: "nas.lan", Port: port}
	_, store, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 1 || rows[0].SuggestedURL != fmt.Sprintf("http://nas.lan:%d/", port) {
		t.Fatalf("rows = %+v", rows)
	}
	if s := fileSiteState(t, store, a); s.LastState != FileCheckAnswered || !strings.HasPrefix(s.LastURL, "http://") {
		t.Errorf("remembered = %+v", s)
	}
}

func TestFileCheckRedirectOutsideRefused(t *testing.T) {
	for _, target := range []string{"http://public.example.com/login", "http://203.0.113.9/"} {
		t.Run(target, func(t *testing.T) {
			port := loopSite(t, http.RedirectHandler(target, http.StatusFound))
			dns := withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}})
			_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
			// Not a page on its own host (Task 114): no row; Diagnostics says why.
			if len(rows) != 0 {
				t.Fatalf("rows = %+v", rows)
			}
			if why := leftOutOf(t, store)[net.JoinHostPort("127.0.0.1", fmt.Sprint(port))]; why != OutsideHomeText {
				t.Errorf("left out = %q", why)
			}
			if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}); s.LastState != FileCheckOutside {
				t.Errorf("remembered = %+v", s)
			}
			_ = dns
		})
	}
}

// The check's dial never connects to a public address, whatever a name says:
// a public IP or name is refused, and a name with mixed answers is dialled
// only at its home address.
func TestFileDialRefusesOutside(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	withFakeFileDNS(t, map[string][]string{
		"public.example.com": {"203.0.113.6"},
		"mixed.example.com":  {"203.0.113.6", "127.0.0.1"},
	})
	fr := newFileResolver()
	for _, addr := range []string{"203.0.113.6:80", "public.example.com:80", "[::ffff:203.0.113.6]:80", "[64:ff9b::cb00:7106]:80"} {
		if _, err := fr.dial(context.Background(), "tcp", addr); err == nil {
			t.Errorf("%s: dialled", addr)
		}
	}
	conn, err := fr.dial(context.Background(), "tcp", net.JoinHostPort("mixed.example.com", fmt.Sprint(port)))
	if err != nil {
		t.Fatalf("mixed name: %v", err)
	}
	if got := conn.RemoteAddr().(*net.TCPAddr).IP.String(); got != "127.0.0.1" {
		t.Errorf("mixed name dialled %s, want only its home address", got)
	}
	conn.Close()
}

// Redirects to public addresses in odd spellings are refused too.
func TestFileCheckRedirectOddSpellings(t *testing.T) {
	for _, target := range []string{
		"http://[::ffff:203.0.113.5]/", "http://3405803781/", "http://0xcb.0.113.5/",
		"http://0313.0.113.5/", "http://[64:ff9b::cb00:7105]/", "http://[::203.0.113.5]/",
	} {
		port := loopSite(t, http.RedirectHandler(target, http.StatusFound))
		withFakeFileDNS(t, map[string][]string{})
		_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
		if len(rows) != 0 || leftOutOf(t, store)[net.JoinHostPort("127.0.0.1", fmt.Sprint(port))] == "" {
			t.Errorf("%s: rows = %+v", target, rows)
		}
	}
}

// One name is looked up once per check, after a turn on the shared pacer,
// and every connection uses that answer (no rebinding in between).
func TestFileCheckLookupsPaced(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/home", http.StatusFound)
			return
		}
		fmt.Fprint(w, "<title>Site</title>")
	}))
	dns := withFakeFileDNS(t, map[string][]string{"rebind.example.com": {"127.0.0.1"}})
	pacer := &countingPacer{}
	fileDNSPacer = pacer // withFakeFileDNS put the fast pacer back on Cleanup
	var addrs []FileAddress
	for i := range 30 {
		addrs = append(addrs, FileAddress{Host: fmt.Sprintf("n%d.lan", i)}) // kept with no lookup, checked https then http
	}
	addrs = append(addrs, FileAddress{Scheme: "http", Host: "rebind.example.com", Port: port})
	// After its first answer the name points outside: the check must not follow.
	dns.mu.Lock()
	dns.answers["rebind.example.com"] = []string{"127.0.0.1"}
	dns.mu.Unlock()
	go func() {
		for {
			dns.mu.Lock()
			if len(dns.asked) > 0 {
				dns.answers["rebind.example.com"] = []string{"203.0.113.7"}
				dns.mu.Unlock()
				return
			}
			dns.mu.Unlock()
			time.Sleep(time.Millisecond)
		}
	}()
	_, _, _, rows := runFileCheckFor(t, addrs, nil)
	dns.mu.Lock()
	asked := len(dns.asked)
	questions := dns.questions
	perName := map[string]int{}
	for _, n := range dns.asked {
		perName[n]++
	}
	dns.mu.Unlock()
	if int(pacer.n.Load()) != 2*asked || questions != 2*asked {
		t.Errorf("pacer waits = %d, questions = %d, lookups = %d; want one wait per question, two per lookup", pacer.n.Load(), questions, asked)
	}
	for n, c := range perName {
		if c != 1 {
			t.Errorf("%s looked up %d times, want once per check", n, c)
		}
	}
	if len(perName) != 31 {
		t.Errorf("%d names looked up, want 31", len(perName))
	}
	if len(rows) != 1 || rows[0].SuggestedName != "Site" {
		t.Errorf("the rebinding name: rows = %+v", rows)
	}
}

// A check stopped part way records every kept address it didn't finish as
// not checked, and the counts add up.
func TestFileCheckCancelCountsAddUp(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	var addrs []FileAddress
	for i := range 40 {
		addrs = append(addrs, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port, Path: fmt.Sprintf("/a%d", i)})
	}
	o, store, _ := newLimitsOrchestrator(t)
	if _, _, err := store.SaveFileAddresses(addrs); err != nil {
		t.Fatal(err)
	}
	o.Reserve()
	id := NewID()
	if _, err := store.CreateScan(id, FileScanCIDR, IntensityFile, "", 0); err != nil {
		t.Fatal(err)
	}
	o.Submit(id)
	time.Sleep(300 * time.Millisecond)
	o.Cancel(id)
	var sc *Scan
	for deadline := time.Now().Add(20 * time.Second); ; {
		sc, _ = store.GetScan(id)
		if sc.State != StateRunning && sc.State != StatePending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still running")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sc.State != StateCancelled {
		t.Errorf("state %s", sc.State)
	}
	sum, _ := store.FileUploadSummary()
	c := sum.LastCheck
	if c == nil || c.Kept != 40 || c.Answered+c.Errors+c.Outside+c.NoAnswer+c.NotChecked != c.Kept || c.NotChecked == 0 || c.Stopped == "" {
		t.Fatalf("summary = %+v", c)
	}
	sites, _ := store.FileSites()
	for _, s := range sites {
		if s.LastState != FileCheckNotChecked || s.LastError != NotCheckedText {
			t.Errorf("%s: %q %q", s.URL, s.LastState, s.LastError)
		}
	}
}

// A path find is counted apart from the addresses: the counts add up.
func TestFileCheckPathsCountedApart(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wiki/" {
			fmt.Fprint(w, "<title>Wiki</title>")
			return
		}
		http.NotFound(w, r)
	}))
	_, store, _, _ := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, []string{"/wiki"})
	sum, _ := store.FileUploadSummary()
	c := sum.LastCheck
	if c.Kept != 1 || c.Errors != 1 || c.Answered != 0 || c.PathsFound != 1 || c.Answered+c.Errors+c.Outside+c.NoAnswer+c.NotChecked != c.Kept {
		t.Errorf("summary = %+v", c)
	}
}

// M1: an address whose same-port redirect leads to nothing is "answered
// with a redirect to somewhere that didn't answer", not "didn't answer". It
// isn't a page to open, so it has no row (Task 114): Diagnostics says why.
func TestFileCheckRedirectToDeadHome(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/gone", http.StatusFound)
			return
		}
		// The page it sends to never answers: the connection is dropped.
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		conn, _, err := hj.Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why := leftOutOf(t, store)[net.JoinHostPort("127.0.0.1", fmt.Sprint(port))]; !strings.Contains(why, "didn't answer") {
		t.Errorf("left out = %q", why)
	}
	if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}); s.LastState != FileCheckError || !strings.Contains(s.LastError, "didn't answer") {
		t.Errorf("remembered = %+v", s)
	}
}

// F6 (controller ruling, fix round 1): the check follows one redirect, only
// to the same host, at any port or scheme. Another port on the same host is
// followed (http to https and 80 to 443 work); another host is never opened,
// nor its query; a second redirect is not followed.
func TestFileCheckRedirectSameHostAnyPort(t *testing.T) {
	var targetHits atomic.Int32
	target := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		fmt.Fprint(w, "<title>Grafana</title>")
	}))
	port := loopSite(t, http.RedirectHandler(fmt.Sprintf("http://127.0.0.1:%d/login", target), http.StatusFound))
	_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if targetHits.Load() == 0 {
		t.Error("the same host on another port was not followed")
	}
	if len(rows) != 1 || rows[0].SuggestedName != "Grafana" {
		t.Fatalf("rows = %+v", rows)
	}
	if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}); s.LastState != FileCheckAnswered || s.LastError != "" {
		t.Errorf("remembered = %+v", s)
	}
}

func TestFileCheckRedirectOtherHostNotFollowed(t *testing.T) {
	var targetHits atomic.Int32
	target := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		fmt.Fprint(w, "<title>Loopback admin</title>")
	}))
	// another.home.example is a home name (it looks up to 127.0.0.1), but it isn't the host of the file's address.
	withFakeFileDNS(t, map[string][]string{"another.home.example": {"127.0.0.1"}})
	port := loopSite(t, http.RedirectHandler(fmt.Sprintf("http://another.home.example:%d/load?secret=x", target), http.StatusFound))
	_, store, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if n := targetHits.Load(); n != 0 {
		t.Errorf("the other host got %d requests", n)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why := leftOutOf(t, store)[net.JoinHostPort("127.0.0.1", fmt.Sprint(port))]; !strings.Contains(why, "same name") {
		t.Errorf("left out = %q", why)
	}
	s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port})
	if s.LastState != FileCheckAnswered || !strings.Contains(s.LastError, "same name") || strings.Contains(s.LastURL, "secret") {
		t.Errorf("remembered = %+v", s)
	}

	// Same host: followed, once.
	var hops atomic.Int32
	same := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hops.Add(1)
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/a", http.StatusFound)
		case "/a":
			http.Redirect(w, r, "/b", http.StatusFound)
		default:
			fmt.Fprint(w, "<title>B</title>")
		}
	}))
	_, store, _, _ = runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: same}}, nil)
	if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: same}); s.LastState != FileCheckError || !strings.Contains(s.LastError, "more than once") {
		t.Errorf("two redirects: remembered = %+v", s)
	}
}

// F6 (review, Important 3): the page's declared icon keeps the same rule: one
// redirect, same host only. A redirect from the icon to another host, or a
// second redirect, is never followed.
func TestFileCheckIconRedirectRule(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"another.home.example": {"127.0.0.1"}})
	for _, tc := range []struct {
		name   string
		target func(port int) string // where /i.png sends the check
		hops   int                   // more redirects on the target before the picture
		want   bool                  // the target is reached
	}{
		{"same host, another port", func(p int) string { return fmt.Sprintf("http://127.0.0.1:%d/icon.png", p) }, 0, true},
		{"another host", func(p int) string { return fmt.Sprintf("http://another.home.example:%d/icon.png?secret=x", p) }, 0, false},
		{"a second redirect", func(p int) string { return fmt.Sprintf("http://127.0.0.1:%d/hop", p) }, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reached atomic.Int32
			target := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/hop" {
					http.Redirect(w, r, "/icon.png", http.StatusFound)
					return
				}
				reached.Add(1)
				w.Header().Set("Content-Type", "image/png")
				w.Write(pngIcon)
			}))
			page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					fmt.Fprint(w, `<html><head><title>Hostile</title><link rel="icon" href="/i.png"></head></html>`)
				case "/i.png":
					http.Redirect(w, r, tc.target(target), http.StatusFound)
				default:
					http.NotFound(w, r)
				}
			}))
			_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: page}}, nil)
			if len(rows) != 1 {
				t.Fatalf("rows = %+v", rows)
			}
			if got := reached.Load() > 0; got != tc.want {
				t.Errorf("icon target reached = %v, want %v", got, tc.want)
			}
		})
	}
}

// M5: ports that aren't for web pages get no request.
func TestFileCheckBadPortNotOpened(t *testing.T) {
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: 6379}
	_, store, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if s := fileSiteState(t, store, a); s.LastState != FileCheckNoAnswer || !strings.Contains(s.LastError, "isn't for web pages") {
		t.Errorf("remembered = %+v", s)
	}
}

// I3: a new check clears the last one first; a check that never finishes
// shows no older summary and no older answers.
func TestFileCheckStartClearsLastCheck(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>A</title>") }))
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	_, store, first, _ := runFileCheckFor(t, []FileAddress{a}, nil)
	if sum, _ := store.FileUploadSummary(); sum.LastCheck == nil || sum.LastCheck.ScanID != first.ID {
		t.Fatalf("first summary = %+v", sum)
	}
	// A second check starts and HOPS stops before it ends.
	if err := store.BeginFileCheck("second"); err != nil {
		t.Fatal(err)
	}
	sum, _ := store.FileUploadSummary()
	if sum.LastCheck != nil || sum.CheckScanID != "second" || sum.CheckStartedAt == "" {
		t.Errorf("after start: %+v", sum)
	}
	// Its old answer is cleared; it stays kept (a home address, judged again), so a
	// backup taken meanwhile still holds it (Task 113 fix round 1).
	if s := fileSiteState(t, store, a); s.State != FileStateKept || s.LastState != "" || s.LastStatus != 0 {
		t.Errorf("old answer kept: %+v", s)
	}
	// The first check's summary can't come back in place of the second.
	if err := store.saveFileCheckSummary(FileCheckSummary{ScanID: first.ID, Kept: 9}); err != nil {
		t.Fatal(err)
	}
	if sum, _ := store.FileUploadSummary(); sum.LastCheck != nil {
		t.Errorf("an older check's summary shown: %+v", sum.LastCheck)
	}
}

// I4: at most 10,000 addresses in all; the rest are counted, not added.
func TestFileSitesCapped(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	batch := func(from, n int) []FileAddress {
		var out []FileAddress
		for i := from; i < from+n; i++ {
			out = append(out, FileAddress{Host: fmt.Sprintf("a%d.lan", i)})
		}
		return out
	}
	if n, cut, err := store.SaveFileAddresses(batch(0, 9000)); err != nil || n != 9000 || cut != 0 {
		t.Fatalf("first: %d %d %v", n, cut, err)
	}
	n, cut, err := store.SaveFileAddresses(append(batch(8990, 10), batch(9000, 1500)...))
	if err != nil || n != 1000 || cut != 500 {
		t.Errorf("second: new %d, not saved %d, %v; want 1000 and 500 (repeats not counted)", n, cut, err)
	}
	sites, _ := store.FileSites()
	if len(sites) != maxFileSites {
		t.Errorf("%d remembered", len(sites))
	}
	page, err := store.FileSitesPage([]string{FileStatePending}, 9990, 50)
	if err != nil || len(page) != 10 {
		t.Errorf("last page: %d %v", len(page), err)
	}
	if ok, _ := store.addFoundPath(FileAddress{Host: "a0.lan"}, FileAddress{Scheme: "http", Host: "a0.lan", Path: "/x/"}); ok {
		t.Error("a found path went past the limit")
	}
}

func TestFileCheckDetectorRecognises(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Jellyfin</title></head><body>jellyfin-web</body></html>")
	}))
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port, Path: "/media"}}, nil)
	if len(rows) != 1 || rows[0].SuggestedName != "Jellyfin" || rows[0].DetectorID == FileSiteDetectorID {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].SuggestedURL != fmt.Sprintf("http://127.0.0.1:%d/media", port) || rows[0].RawFingerprint["source"] != "file" {
		t.Errorf("row = %+v", rows[0])
	}
}

func TestFileCheckClassifiesThenChecks(t *testing.T) {
	var hits atomic.Int32
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "<title>Wiki</title>")
	}))
	withFakeFileDNS(t, map[string][]string{
		"wiki.home.example":  {"127.0.0.1"},
		"public.example.com": {"203.0.113.5"},
		"empty.example.com":  {},
	})
	home := FileAddress{Scheme: "http", Host: "wiki.home.example", Port: port}
	public := FileAddress{Scheme: "http", Host: "public.example.com", Port: port}
	empty := FileAddress{Scheme: "http", Host: "empty.example.com"}
	pubIP := FileAddress{Scheme: "https", Host: "8.8.8.8"}
	_, store, _, rows := runFileCheckFor(t, []FileAddress{home, public, empty, pubIP}, nil)
	if len(rows) != 1 || rows[0].Hostname != "wiki.home.example" {
		t.Fatalf("rows = %+v", rows)
	}
	for a, want := range map[FileAddress]string{home: FileStateKept, empty: FileStateNoAddress} {
		if s := fileSiteState(t, store, a); s.State != want {
			t.Errorf("%s: state %q, want %q", a.Host, s.State, want)
		}
	}
	// Privacy: public addresses are not kept, only counted.
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM file_sites WHERE host IN (?, ?) OR state = ?`, public.Host, pubIP.Host, FileStatePublic).Scan(&n); err != nil || n != 0 {
		t.Errorf("public addresses in the database: %d (err %v), want 0", n, err)
	}
	// 8.8.8.8 was never stored (dropped before saving), so only the public
	// name is counted here.
	sum, _ := store.FileUploadSummary()
	if c := sum.LastCheck; c.Kept != 1 || c.Public != 1 || c.NoAddress != 1 || c.Answered != 1 {
		t.Errorf("summary = %+v", c)
	}
}

func TestFileCheckLookupFailedSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{}, "flaky.example.com")
	a := FileAddress{Scheme: "http", Host: "flaky.example.com"}
	o, store, sc, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	// F2: only the name stays, with "couldn't look it up": the written
	// address (its scheme, port and path) is gone.
	if s := fileSiteState(t, store, FileAddress{Host: a.Host}); s.State != FileStateLookupFail {
		t.Errorf("state = %q, want %q", s.State, FileStateLookupFail)
	}
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM file_sites WHERE host = ?`, a.Host).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d rows for the name (err %v), want 1 (the name only)", n, err)
	}
	// Task 126: said by the results page's note, from the counts kept with
	// the check; not as a warning too.
	notes, err := store.FileCheckNotes(sc.ID)
	if err != nil || notes.Summary == nil || notes.Summary.LookupFailed != 1 {
		t.Errorf("the check's own counts = %+v (err %v), want 1 lookup failed", notes, err)
	}
	for _, w := range o.Warnings(sc.ID) {
		if strings.Contains(w, "couldn't look up") {
			t.Errorf("said as a warning as well: %v", w)
		}
	}
	sum, _ := store.FileUploadSummary()
	if sum.LastCheck.LookupFailed != 1 || sum.LastCheck.Public != 0 {
		t.Errorf("summary = %+v", sum.LastCheck)
	}
}

func TestFileCheckNothingKeptSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}})
	o, store, sc, _ := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "public.example.com"}}, nil)
	if sc.State != StateComplete {
		t.Errorf("state %s", sc.State)
	}
	// Task 126: the results page says it from the check's own counts.
	notes, err := store.FileCheckNotes(sc.ID)
	if err != nil || notes.Summary == nil || notes.Summary.Kept != 0 || notes.Summary.Public != 1 {
		t.Errorf("the check's own counts = %+v (err %v), want 0 kept, 1 public", notes, err)
	}
	if w := o.Warnings(sc.ID); len(w) != 0 {
		t.Errorf("warnings = %v, want none (the note says it)", w)
	}
}

// Task 126: when the check's own counts can't be kept, what was skipped is
// said in the warnings instead, with why the page can't count it: never lost.
func TestFileCheckCountsNotKeptSaidInWarnings(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}}, "flaky.example.com")
	addrs := []FileAddress{{Scheme: "https", Host: "public.example.com"}, {Scheme: "http", Host: "flaky.example.com"}}
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.db.Exec(`DROP TABLE scan_file_check`); err != nil {
		t.Fatal(err)
	}
	_, _, sc, _ := runFileCheckOn(t, o, store, addrs, nil)
	want := []string{fileCheckCountsNotKept, "1 address wasn't checked: they aren't on your home network.",
		"couldn't be looked up, so its addresses weren't", "None of the addresses from your file is on your home network"}
	got := strings.Join(o.Warnings(sc.ID), "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("warnings lack %q:\n%s", w, got)
		}
	}
}

// Task 114: an untitled site from the file is named after its machine with
// its port, never as if the machine's name were the app's.
func TestFileCheckNameSaysPort(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><body>flows</body></html>")
	}))
	withFakeFileDNS(t, map[string][]string{"home_assistant.lan": {"127.0.0.1"}})
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "home_assistant.lan", Port: port}}, nil)
	if want := fmt.Sprintf("home_assistant (port %d)", port); len(rows) != 1 || rows[0].SuggestedName != want {
		t.Fatalf("rows = %+v, want named %q", rows, want)
	}
}

// Task 136: the counts of a check add up. A file with two addresses on one
// name that can't be looked up, one that answers, one that isn't on the home
// network, on top of two addresses remembered from an earlier file.
func TestFileCheckCountsAddUp(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Home Wiki</title></head><body>notes</body></html>")
	}))
	withFakeFileDNS(t, map[string][]string{
		"old.lan": {"127.0.0.1"}, "new.lan": {"127.0.0.1"}, "out.example.com": {"203.0.113.5"},
	}, "flaky.example.com", "older-flaky.example.com")
	earlier := []FileAddress{
		{Scheme: "http", Host: "old.lan", Port: port},
		{Scheme: "http", Host: "older-flaky.example.com"},
	}
	fromFile := []FileAddress{
		{Scheme: "http", Host: "new.lan", Port: port},
		{Scheme: "http", Host: "old.lan", Port: port}, // already remembered
		{Scheme: "http", Host: "flaky.example.com", Port: 8080},
		{Scheme: "http", Host: "flaky.example.com", Port: 9090}, // the same name again
		{Scheme: "https", Host: "out.example.com"},
	}
	o, store, _ := newLimitsOrchestrator(t)
	if _, _, err := store.SaveFileAddresses(earlier); err != nil {
		t.Fatal(err)
	}
	n, notSaved, err := store.SaveFileAddresses(fromFile)
	if err != nil || n != 4 || notSaved != 0 {
		t.Fatalf("saved %d new, %d not saved (err %v), want 4, 0", n, notSaved, err)
	}
	_, store, sc, _ := submitFileCheckAndWait(t, o, store, nil, fromFile)
	notes, err := store.FileCheckNotes(sc.ID)
	if err != nil || notes.Summary == nil {
		t.Fatalf("notes %+v err %v", notes, err)
	}
	s := notes.Summary
	// Checked: new.lan and old.lan, both from this file; the earlier file's old.lan is the same address.
	if s.Kept != 2 || s.KeptFromFile != 2 {
		t.Errorf("kept %d (from this file %d), want 2 and 2", s.Kept, s.KeptFromFile)
	}
	// Names that couldn't be looked up: flaky (this file, twice) and older-flaky (earlier).
	if s.LookupFailed != 2 || s.FileLookupFailed != 1 || s.FileSameName != 1 {
		t.Errorf("lookup failed %d (this file %d, same name %d), want 2, 1, 1", s.LookupFailed, s.FileLookupFailed, s.FileSameName)
	}
	if s.Public != 1 || s.FilePublic != 1 {
		t.Errorf("public %d (this file %d), want 1, 1", s.Public, s.FilePublic)
	}
	// This file's addresses all have a place: kept + skipped (+ same-name) = the file.
	if got := s.KeptFromFile + s.FilePublic + s.FileLookupFailed + s.FileSameName + s.FileNoAddress + s.FileNotLookedUp; got != len(fromFile) {
		t.Errorf("this file's counts add up to %d, want %d", got, len(fromFile))
	}
	// The count is the list it describes.
	rows, err := store.FileSitesPage([]string{FileStateLookupFail}, 0, 100)
	if err != nil || len(rows) != s.LookupFailed {
		t.Errorf("remembered list holds %d lookup-failed rows (err %v), the summary says %d", len(rows), err, s.LookupFailed)
	}
}
