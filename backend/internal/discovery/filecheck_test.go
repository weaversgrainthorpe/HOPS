package discovery

import (
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeFileDNS answers names from a table; anything else is a failed lookup.
// Every test site is on this computer (127.0.0.1, or 127.0.0.2 marked as an
// internet site), and an answer outside it is never dialled (TestMain's rule).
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

// checkCounts is where a file check's addresses went, worked out from what it wrote into the tables (its
// scan's upload facts, its rows and its entries), as the tables work them out: Rows are the file's own
// addresses that became a row; PathsFound the sites found by trying a path word, counted apart.
type checkCounts struct {
	Found, Rows, SamePage, BehindProxy, LookupFailed, NoAnswer, NotPage, NotChecked, NotRead int
	PathsFound                                                                               int
	// Stopped: the check didn't end complete. EntriesUnsaved: it said its lists couldn't be saved.
	Stopped, EntriesUnsaved bool
}

// Accounted is the sum of the groups: equal to Found when nothing is lost.
func (c checkCounts) Accounted() int {
	return c.Rows + c.SamePage + c.BehindProxy + c.LookupFailed + c.NoAnswer + c.NotPage + c.NotChecked + c.NotRead
}

// fileNotes is what a file check wrote: its counts, and each group's entries in order.
type fileNotes struct {
	Summary *checkCounts
	Groups  map[string][]scanfacts.FileEntry
}

// notesOf is what o's latest file check wrote into its sink.
func notesOf(t *testing.T, o *Orchestrator) *fileNotes {
	t.Helper()
	d := sinkOf(t, o).snapshot()
	if d.scan == nil || d.scan.Source != scanfacts.SourceFile || d.scan.File == nil {
		t.Fatalf("the latest scan isn't a file check: %+v", d.scan)
	}
	c := &checkCounts{Found: d.scan.File.Found, Stopped: d.state != StateComplete,
		EntriesUnsaved: hasWarning(d.warnings, scanfacts.WarnFileEntriesNotSaved)}
	for _, r := range d.results {
		if !r.PathWord {
			c.Rows++
			continue
		}
		c.PathsFound += 1 + len(r.Paths) // a path word's finds: each one checked
	}
	n := &fileNotes{Summary: c, Groups: map[string][]scanfacts.FileEntry{}}
	for _, e := range d.entries {
		n.Groups[e.Group] = append(n.Groups[e.Group], e)
		switch e.Group {
		case FileGroupSamePage:
			c.SamePage++
		case FileGroupBehind:
			c.BehindProxy++
		case FileGroupLookup:
			c.LookupFailed++
		case FileGroupNoAnswer:
			c.NoAnswer++
		case FileGroupNotPage:
			c.NotPage++
		case FileGroupNotChecked:
			c.NotChecked++
		case FileGroupNotRead:
			c.NotRead++
		default:
			t.Errorf("an entry in no group the check has: %+v", e)
		}
	}
	// The addresses not read are listed once for each host (at most 1,000): their count is the upload's, as
	// the tables count them.
	c.NotRead = d.scan.File.NotRead
	return n
}

// reasonIn is address's entry in group of o's latest file check (ok false: it isn't there).
func reasonIn(t *testing.T, o *Orchestrator, group, address string) (scanfacts.FileEntry, bool) {
	t.Helper()
	for _, e := range notesOf(t, o).Groups[group] {
		if e.Address == address {
			return e, true
		}
	}
	return scanfacts.FileEntry{}, false
}

// leftOutOf is o's latest file check's addresses that answered without a page (its not-page group), by
// host:port.
func leftOutOf(t *testing.T, o *Orchestrator) map[string]scanfacts.FileEntry {
	t.Helper()
	out := map[string]scanfacts.FileEntry{}
	for _, e := range notesOf(t, o).Groups[FileGroupNotPage] {
		u, err := url.Parse(e.Address)
		if err != nil {
			t.Fatal(err)
		}
		out[u.Host] = e
	}
	return out
}

// addsUp fails when the check's counts don't add up to what the file held.
func addsUp(t *testing.T, s *checkCounts) {
	t.Helper()
	if s.Accounted() != s.Found {
		t.Errorf("counts add up to %d, the file had %d: %+v", s.Accounted(), s.Found, s)
	}
}

// runFileCheckFor runs a file check of addrs with paths to its end on a new orchestrator, and answers it, the
// check's key, what its record sink holds then (the check, ended) and the rows it wrote.
func runFileCheckFor(t *testing.T, addrs []FileAddress, paths []string) (*Orchestrator, string, sinkData, []scanfacts.NewResult) {
	t.Helper()
	o, _ := newLimitsOrchestrator(t)
	return runFileCheckOn(t, o, addrs, paths)
}

// runFileCheckOn runs a file check of addrs with paths to its end on o, as runFileCheckFor.
func runFileCheckOn(t *testing.T, o *Orchestrator, addrs []FileAddress, paths []string) (*Orchestrator, string, sinkData, []scanfacts.NewResult) {
	t.Helper()
	return submitPlanAndWait(t, o, &FilePlan{Addresses: addrs, Paths: paths})
}

// submitPlanAndWait runs a file check of plan through StartFileCheck to its end, its upload facts counting its
// addresses as the upload's handler does, as runFileCheckFor.
func submitPlanAndWait(t *testing.T, o *Orchestrator, plan *FilePlan) (*Orchestrator, string, sinkData, []scanfacts.NewResult) {
	t.Helper()
	countUpload(plan)
	key, d := checkToEnd(t, o, plan)
	return o, key, d, d.results
}

// countUpload fills plan's upload facts (Found and NotRead) as the upload's handler counts them (FileAddressCount),
// unless set.
func countUpload(plan *FilePlan) {
	if plan != nil && plan.Upload.Found == 0 {
		plan.Upload.Found, plan.Upload.NotRead = len(plan.Addresses)+copiesOf(plan.Copies)+notWebsites(plan.Favourites)+len(plan.TurnedOff)+plan.NotRead, plan.NotRead
	}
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
	o, _, d, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if d.state != StateComplete || d.scan.Source != scanfacts.SourceFile || d.scan.Ranges != "" || d.scan.File == nil {
		t.Fatalf("scan = %s %+v", d.state, d.scan)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	r := rows[0]
	if r.Name != "Home Wiki" || r.URL != fmt.Sprintf("http://grafana.lan:%d/", port) {
		t.Errorf("row = %q %q", r.Name, r.URL)
	}
	if r.Detector != FileSiteDetectorID {
		t.Errorf("detector = %q, want %q", r.Detector, FileSiteDetectorID)
	}
	if r.FileAddress != FileAddressText(a) || r.HTTPCode != 200 || r.NameSource != NameFromTitle {
		t.Errorf("row = %+v", r)
	}
	// The page's own icon: its address in the tables, its picture held for Add.
	if icon, ok := o.FoundIcon(1); !ok || !strings.HasPrefix(icon.DataURL(), "data:image/png") || r.PageIconURL == "" || icon.URL != r.PageIconURL {
		t.Errorf("no picture: %+v (held %v)", r, ok)
	}
	if d := sinkOf(t, o).snapshot(); d.state != StateComplete || d.scan.Source != scanfacts.SourceFile {
		t.Errorf("the check in the tables: %s %+v", d.state, d.scan)
	}
	if n := notesOf(t, o); n.Summary.Rows != 1 || n.Summary.Found != 1 {
		t.Errorf("summary = %+v", n.Summary)
	}
	// The last count is the addresses checked alone (1 of 1), never names plus addresses (I3).
	if d.progress != [2]int{1, 1} {
		t.Errorf("progress %d/%d, want 1/1 (one address checked)", d.progress[0], d.progress[1])
	}
}

func TestFileCheckSignInCounts(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, "<title>Sign in</title>")
	}))
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if len(rows) != 1 || rows[0].HTTPCode != 401 || rows[0].Detector != FileSiteDetectorID {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestFileCheckNoAnswer(t *testing.T) {
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: closedPort(t)}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("a closed port gave rows: %+v", rows)
	}
	// Listed in its group with why, never only counted.
	if why, ok := reasonIn(t, o, FileGroupNoAnswer, FileAddressText(a)); !ok || why.NoAnswer != scanfacts.NoAnswerRefused {
		t.Errorf("not listed as didn't answer (%+v, %v)", why, ok)
	}
	s := notesOf(t, o).Summary
	if s.NoAnswer != 1 || s.Found != 1 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)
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
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, []string{"/grafana", "/pgadmin4"})
	if len(rows) != 1 || !strings.HasSuffix(rows[0].URL, "/pgadmin4/") || !rows[0].PathWord {
		t.Fatalf("rows = %+v", rows)
	}
	// The main page (404) is listed with why; the path find is counted apart.
	s := notesOf(t, o).Summary
	if s.PathsFound != 1 || s.NotPage != 1 || s.Rows != 0 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, s)

	// At most 10 tries per name.
	tries.Store(0)
	var many []string
	for i := range 30 {
		many = append(many, fmt.Sprintf("/app%d", i))
	}
	o, _, _, rows = runFileCheckFor(t, []FileAddress{a}, many)
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.LeftOutStatus || why.HTTPCode != 404 {
		t.Errorf("not a page = %+v", why)
	}
	if n := tries.Load(); n != maxFilePathTries {
		t.Errorf("tried %d paths, want %d", n, maxFilePathTries)
	}
	if len(rows) != 0 {
		t.Errorf("no path answered: a 404 isn't a page to open, want no row, got %+v", rows)
	}
}

func TestFileCheckBareHost(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Synology</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"nas.lan": {"127.0.0.1"}})
	a := FileAddress{Host: "nas.lan", Port: port}
	_, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 1 || rows[0].URL != fmt.Sprintf("http://nas.lan:%d/", port) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestFileCheckRedirectOutsideRefused(t *testing.T) {
	for _, target := range []string{"http://public.example.com/login", "http://203.0.113.9/"} {
		t.Run(target, func(t *testing.T) {
			port := loopSite(t, http.RedirectHandler(target, http.StatusFound))
			dns := withFakeFileDNS(t, map[string][]string{"public.example.com": {"203.0.113.5"}})
			a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
			o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
			// Not a page on its own host (Task 114): no row; its group says why.
			if len(rows) != 0 {
				t.Fatalf("rows = %+v", rows)
			}
			if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileOutside {
				t.Errorf("not a page = %+v", why)
			}
			_ = dns
		})
	}
}

// A home site's dial never connects to a public address, whatever a name says:
// a public IP or name is refused, and a name with mixed answers is dialled
// only at its home address (filecheck_zones_test.go: each zone's dial).
func TestFileDialRefusesOutside(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	withFakeFileDNS(t, map[string][]string{
		"public.example.com": {"203.0.113.6"},
		"mixed.example.com":  {"203.0.113.6", "127.0.0.1"},
	})
	fr := newFileResolver()
	dial := fr.dialIn(FileZoneHome)
	for _, addr := range []string{"203.0.113.6:80", "public.example.com:80", "[::ffff:203.0.113.6]:80", "[64:ff9b::cb00:7106]:80"} {
		if _, err := dial(context.Background(), "tcp", addr); err == nil {
			t.Errorf("%s: dialled", addr)
		}
	}
	conn, err := dial(context.Background(), "tcp", net.JoinHostPort("mixed.example.com", fmt.Sprint(port)))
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
		a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
		o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
		if why, ok := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); len(rows) != 0 || !ok || why.Reason == "" {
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
	if len(rows) != 1 || rows[0].Name != "Site" {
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
	o, _ := newLimitsOrchestrator(t)
	plan := &FilePlan{Addresses: addrs}
	countUpload(plan)
	run, err := o.StartFileCheck(plan)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !o.CancelRun(run.Token) {
		t.Fatal("Cancel found no worker for the running check")
	}
	o.wg.Wait() // its worker has ended
	if d := sinkOf(t, o).snapshot(); d.token != run.Token || d.state != StateCancelled {
		t.Errorf("in the tables: %s, want cancelled", d.state)
	}
	n := notesOf(t, o)
	c := n.Summary
	if c.Found != 40 || c.NotChecked == 0 || !c.Stopped {
		t.Fatalf("summary = %+v", c)
	}
	addsUp(t, c)
	if g := n.Groups[FileGroupNotChecked]; len(g) != c.NotChecked || g[0].Reason != scanfacts.FileNotChecked {
		t.Errorf("not checked group = %+v", g)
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
	o, _, _, _ := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, []string{"/wiki"})
	c := notesOf(t, o).Summary
	if c.Found != 1 || c.NotPage != 1 || c.PathsFound != 1 {
		t.Errorf("summary = %+v", c)
	}
	addsUp(t, c)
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
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileRedirectNoAnswer ||
		why.NoAnswer == "" || why.Target != fmt.Sprintf("127.0.0.1:%d", port) {
		t.Errorf("not a page = %+v", why)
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
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port}}, nil)
	if targetHits.Load() == 0 {
		t.Error("the same host on another port was not followed")
	}
	if len(rows) != 1 || rows[0].Name != "Grafana" {
		t.Fatalf("rows = %+v", rows)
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
	a := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if n := targetHits.Load(); n != 0 {
		t.Errorf("the other host got %d requests", n)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(a)); why.Reason != scanfacts.FileOtherAddress ||
		why.Target != fmt.Sprintf("another.home.example:%d", target) {
		t.Errorf("not a page = %+v", why)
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
	b := FileAddress{Scheme: "http", Host: "127.0.0.1", Port: same}
	o, _, _, _ = runFileCheckFor(t, []FileAddress{b}, nil)
	if why, _ := reasonIn(t, o, FileGroupNotPage, FileAddressText(b)); why.Reason != scanfacts.LeftOutTwoHops {
		t.Errorf("two redirects: not a page = %+v", why)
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
	o, _, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if why, _ := reasonIn(t, o, FileGroupNoAnswer, FileAddressText(a)); why.NoAnswer != scanfacts.NoAnswerBadPort {
		t.Errorf("didn't answer = %+v", why)
	}
}

func TestFileCheckDetectorRecognises(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Jellyfin</title></head><body>jellyfin-web</body></html>")
	}))
	_, _, _, rows := runFileCheckFor(t, []FileAddress{{Scheme: "http", Host: "127.0.0.1", Port: port, Path: "/media"}}, nil)
	if len(rows) != 1 || rows[0].Name != "Jellyfin" || rows[0].Detector == FileSiteDetectorID {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].URL != fmt.Sprintf("http://127.0.0.1:%d/media", port) || rows[0].FileAddress != fmt.Sprintf("http://127.0.0.1:%d/media", port) {
		t.Errorf("row = %+v", rows[0])
	}
}

// A check stopped while it looks names up lists each name it had no answer about as not looked up, never as one that
// couldn't be looked up.
func TestFileCheckStoppedBeforeItsNamesWereLookedUp(t *testing.T) {
	withFastFilePacer(t)
	oldQ := fileQuery
	t.Cleanup(func() { fileQuery = oldQ })
	asking := make(chan struct{}, 1)
	fileQuery = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
		select {
		case asking <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	var addrs []FileAddress
	for _, n := range manyNames(40) {
		addrs = append(addrs, FileAddress{Host: strings.Replace(n, "home.example", "example.com", 1)})
	}
	o, _ := newLimitsOrchestrator(t)
	plan := &FilePlan{Addresses: addrs}
	countUpload(plan)
	run, err := o.StartFileCheck(plan)
	if err != nil {
		t.Fatal(err)
	}
	<-asking
	if !o.CancelRun(run.Token) {
		t.Fatal("Cancel found no worker for the running check")
	}
	o.wg.Wait() // its worker has ended
	n := notesOf(t, o)
	if g := n.Groups[FileGroupLookup]; len(g) != 40 || n.Summary.LookupFailed != 40 || !n.Summary.Stopped {
		t.Fatalf("%d listed, summary %+v, want all 40", len(g), n.Summary)
	}
	for _, e := range n.Groups[FileGroupLookup] {
		if e.Reason != scanfacts.FileNotLookedUp {
			t.Errorf("%s: %q, want %q", e.Address, e.Reason, scanfacts.FileNotLookedUp)
		}
	}
	addsUp(t, n.Summary)
}

// Every address is sorted into its zone and checked there: a home name, an internet name and an internet
// address each become a row; a name with no address and one leading only to addresses HOPS never opens are
// listed with why (phase 3.7c c1: no public group, every address is checked).
func TestFileCheckClassifiesThenChecks(t *testing.T) {
	withInternetAt(t, "127.0.0.2")
	var hits atomic.Int32
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		fmt.Fprint(w, "<title>Wiki</title>")
	})
	port := loopSiteAt(t, "127.0.0.1", 0, h)
	loopSiteAt(t, "127.0.0.2", port, h)
	withFakeFileDNS(t, map[string][]string{
		"wiki.home.example":  {"127.0.0.1"},
		"public.example.com": {"127.0.0.2"},
		"empty.example.com":  {},
		"meta.example.com":   {"169.254.169.254"},
	})
	home := FileAddress{Scheme: "http", Host: "wiki.home.example", Port: port}
	public := FileAddress{Scheme: "http", Host: "public.example.com", Port: port}
	empty := FileAddress{Scheme: "http", Host: "empty.example.com"}
	meta := FileAddress{Scheme: "http", Host: "meta.example.com"}
	pubIP := FileAddress{Scheme: "http", Host: "127.0.0.2", Port: port, Path: "/w"}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{home, public, empty, meta, pubIP}, nil)
	var got []string
	for _, r := range rows {
		got = append(got, r.URL)
	}
	slices.Sort(got)
	want := []string{fileURLWith(pubIP, "http"), fileURLWith(public, "http"), fileURLWith(home, "http")}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if why, _ := reasonIn(t, o, FileGroupLookup, FileAddressText(empty)); why.Reason != scanfacts.FileNoAddress {
		t.Errorf("empty name: %+v", why)
	}
	if why, _ := reasonIn(t, o, FileGroupLookup, FileAddressText(meta)); why.Reason != scanfacts.FileNameBlocked {
		t.Errorf("a name leading only to addresses HOPS never opens: %+v", why)
	}
	n := notesOf(t, o)
	if c := n.Summary; c.Rows != 3 || c.LookupFailed != 2 || hits.Load() != 3 {
		t.Errorf("summary = %+v, %d requests", c, hits.Load())
	}
	addsUp(t, n.Summary)
}

func TestFileCheckLookupFailedSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{}, "flaky.example.com")
	a := FileAddress{Scheme: "http", Host: "flaky.example.com"}
	o, key, _, rows := runFileCheckFor(t, []FileAddress{a}, nil)
	if len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	// Listed in its group with why; not as a warning too.
	if why, _ := reasonIn(t, o, FileGroupLookup, FileAddressText(a)); why.Reason != scanfacts.FileLookupFailed {
		t.Errorf("lookup group = %+v", why)
	}
	for _, w := range o.Warnings(key) {
		if w.Kind == scanfacts.WarnNamesMissing {
			t.Errorf("said as a warning as well: %+v", w)
		}
	}
	if c := notesOf(t, o).Summary; c.LookupFailed != 1 || c.Rows != 0 {
		t.Errorf("summary = %+v", c)
	}
}

func TestFileCheckNothingKeptSaid(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"meta.example.com": {"169.254.169.254"}})
	o, key, d, _ := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "meta.example.com"}}, nil)
	if d.state != StateComplete {
		t.Errorf("state %s", d.state)
	}
	// Task 126: the results page says it from the check's own counts.
	if c := notesOf(t, o).Summary; c.Rows != 0 || c.LookupFailed != 1 {
		t.Errorf("the check's own counts = %+v, want 0 rows, 1 name never opened", c)
	}
	if w := o.Warnings(key); len(w) != 0 {
		t.Errorf("warnings = %v, want none (the note says it)", w)
	}
}

// Task 126 (phase 3.7a): what was skipped is never lost. The check's counts are in the tables from its
// start and its entries, never kept apart (so they can't fail to be kept apart): the file's 2 addresses, no
// result, 1 name leading only to addresses HOPS never opens and 1 name HOPS couldn't look up, which store's
// file-counts words read (store's TestAFileChecksCountsAreWordedFromTheTables).
func TestFileCheckCountsAreInTheTables(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"meta.example.com": {"169.254.169.254"}}, "flaky.example.com")
	addrs := []FileAddress{{Scheme: "https", Host: "meta.example.com"}, {Scheme: "http", Host: "flaky.example.com"}}
	o, _ := newLimitsOrchestrator(t)
	_, _, d, rows := runFileCheckOn(t, o, addrs, nil)
	if d.state != StateComplete || d.scan.File.Found != 2 || len(rows) != 0 {
		t.Fatalf("check %s, found %d, rows %+v", d.state, d.scan.File.Found, rows)
	}
	want := []scanfacts.FileEntry{
		{Group: FileGroupLookup, Address: "https://meta.example.com", Reason: scanfacts.FileNameBlocked},
		{Group: FileGroupLookup, Address: "http://flaky.example.com", Reason: scanfacts.FileLookupFailed},
	}
	if !slices.Equal(d.entries, want) {
		t.Errorf("entries = %+v\nwant      %+v", d.entries, want)
	}
	if c := notesOf(t, o).Summary; c.Found != 2 || c.Rows != 0 || c.LookupFailed != 2 {
		t.Errorf("counts = %+v", c)
	}
	if w := savedWarnings(t, o); len(w) != 0 {
		t.Errorf("warnings = %+v, want none: the counts are in the tables", w)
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
	if want := fmt.Sprintf("home_assistant (port %d)", port); len(rows) != 1 || rows[0].Name != want {
		t.Fatalf("rows = %+v, want named %q", rows, want)
	}
}

// Owner 2026-12-13 (was Task 142's one row per site): each address of a site that answers with a page is a result
// of its own, with no other addresses from the file; a main page that isn't found isn't one when another address of
// the site is.
func TestFileCheckEachPathOfASiteIsItsOwnResult(t *testing.T) {
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "<title>Grafana</title>")
	}))
	withFakeFileDNS(t, map[string][]string{"grafana.home.example": {"127.0.0.1"}})
	at := func(p string) FileAddress {
		return FileAddress{Scheme: "http", Host: "grafana.home.example", Port: port, Path: p}
	}
	o, _, _, rows := runFileCheckFor(t, []FileAddress{at("/d/long-dashboard"), at(""), at("/d/a")}, nil)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	base := fmt.Sprintf("http://grafana.home.example:%d", port)
	urls := map[string]bool{}
	for _, r := range rows {
		urls[r.URL] = true
		if len(r.Paths) != 0 {
			t.Errorf("%s offers other addresses: %+v", r.URL, r.Paths)
		}
	}
	if !urls[base+"/d/a"] || !urls[base+"/d/long-dashboard"] {
		t.Errorf("rows = %v, want one for each path with a page", urls)
	}
	n := notesOf(t, o)
	if s := n.Summary; s.Rows != 2 || s.SamePage != 0 || s.NotPage != 1 || s.Found != 3 {
		t.Errorf("summary = %+v", s)
	}
	addsUp(t, n.Summary)
	if why, _ := reasonIn(t, o, FileGroupNotPage, base); why.Reason != scanfacts.LeftOutStatus || why.HTTPCode != 404 {
		t.Errorf("main page: %+v", why)
	}
}

// Task 142: every address of a mixed file is counted once, in a row or a
// group with why, and the groups add up to what the file held.
func TestFileCheckMixedFileAddsUp(t *testing.T) {
	page := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Home Wiki</title>")
	}))
	api := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	withInternetAt(t, "127.0.0.2")
	cloud := loopSiteAt(t, "127.0.0.2", 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Cloud</title>")
	}))
	withFakeFileDNS(t, map[string][]string{
		"wiki.home.example": {"127.0.0.1"}, "proxied.home.example": {"127.0.0.1"}, "public.example.com": {"127.0.0.2"},
	}, "flaky.example.com")
	wiki := func(p string) FileAddress {
		return FileAddress{Scheme: "http", Host: "wiki.home.example", Port: page, Path: p}
	}
	proxied := FileAddress{Scheme: "http", Host: "proxied.home.example", Port: page}
	upstream := FileAddress{Host: "127.0.0.1", Port: 8003}
	plan := &FilePlan{
		Addresses: []FileAddress{
			wiki(""), wiki("/a"), wiki("/b"), // three rows: three pages (the same title, different addresses)
			proxied, upstream, // one row, one behind
			{Scheme: "http", Host: "public.example.com", Port: cloud}, {Scheme: "http", Host: "public.example.com", Port: cloud, Path: "/x"}, // an internet site: two rows
			{Scheme: "https", Host: "169.254.169.254"},               // never opened
			{Scheme: "http", Host: "flaky.example.com"},              // lookup failed
			{Scheme: "http", Host: "127.0.0.1", Port: closedPort(t)}, // no answer
			{Scheme: "http", Host: "127.0.0.1", Port: api},           // not a page
		},
		Proxies:      []ProxyPair{{Name: "proxied.home.example", Upstream: upstream}},
		NotRead:      2,
		NotReadHosts: map[string][]string{scanfacts.FileNotReadTooMany: {"late.example.com"}},
	}
	o, _ := newLimitsOrchestrator(t)
	_, _, _, rows := submitPlanAndWait(t, o, plan)
	if len(rows) != 6 {
		t.Fatalf("rows = %+v", rows)
	}
	n := notesOf(t, o)
	s := n.Summary
	want := checkCounts{Found: 13, Rows: 6, SamePage: 0, BehindProxy: 1, LookupFailed: 1, NoAnswer: 2, NotPage: 1, NotRead: 2}
	if *s != want {
		t.Errorf("summary = %+v\nwant      %+v", *s, want)
	}
	addsUp(t, s)
	// Every group lists what it counts (not read by host name, once each).
	for g, total := range map[string]int{FileGroupSamePage: 0, FileGroupBehind: 1, FileGroupLookup: 1,
		FileGroupNoAnswer: 2, FileGroupNotPage: 1, FileGroupNotRead: 1, FileGroupNotChecked: 0} {
		if got := len(n.Groups[g]); got != total {
			t.Errorf("%s lists %d, want %d", g, got, total)
		}
	}
	if why, _ := reasonIn(t, o, FileGroupNotRead, "late.example.com"); why.Reason != scanfacts.FileNotReadTooMany {
		t.Errorf("not read: %+v", why)
	}
	if why, _ := reasonIn(t, o, FileGroupBehind, FileAddressText(upstream)); why.Name != "proxied.home.example" {
		t.Errorf("behind: %+v", why)
	}
}

// Task 161 (M5): when a check's lists couldn't be saved, it says so on its page (the lists, and the counts
// worked out from them, are missing addresses), so the page never explains the empty lists as a copy restored
// from a backup, nor counts them as none.
func TestFileCheckEntriesUnsavedKept(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"meta.example.com": {"169.254.169.254"}})
	o, _ := newLimitsOrchestrator(t)
	sink := sinkOf(t, o)
	sink.mu.Lock()
	sink.failEntries = errors.New("disk full")
	sink.mu.Unlock()
	runFileCheckOn(t, o, []FileAddress{{Scheme: "https", Host: "meta.example.com"}}, nil)
	if d := sink.snapshot(); !hasWarning(d.warnings, scanfacts.WarnFileEntriesNotSaved) || len(d.entries) != 0 || d.state != StateComplete {
		t.Errorf("check %s, entries %+v, warnings %+v: want the lists said as unsaved", d.state, d.entries, d.warnings)
	}
	// A check whose lists were saved doesn't say it.
	sink.mu.Lock()
	sink.failEntries = nil
	sink.mu.Unlock()
	runFileCheckOn(t, o, []FileAddress{{Scheme: "https", Host: "meta.example.com"}}, nil)
	if s := notesOf(t, o).Summary; s.EntriesUnsaved || s.LookupFailed != 1 {
		t.Errorf("summary = %+v, lists saved but said unsaved", s)
	}
}
