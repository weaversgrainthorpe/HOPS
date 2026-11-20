package discovery

import (
	"context"
	"errors"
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
}

func withFakeFileDNS(t *testing.T, answers map[string][]string, fail ...string) *fakeFileDNS {
	t.Helper()
	f := &fakeFileDNS{answers: answers, fail: map[string]bool{}}
	for _, n := range fail {
		f.fail[n] = true
	}
	old := fileResolve
	fileResolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, host)
		if f.fail[host] {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		}
		ips, ok := f.answers[host]
		if !ok {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		var out []netip.Addr
		for _, s := range ips {
			out = append(out, netip.MustParseAddr(s))
		}
		return out, nil
	}
	t.Cleanup(func() { fileResolve = old })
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

// runFileCheckFor remembers addrs, runs a file check with paths and waits
// for it to end.
func runFileCheckFor(t *testing.T, addrs []FileAddress, paths []string) (*Orchestrator, *Store, *Scan, []*Result) {
	t.Helper()
	o, store, _ := newLimitsOrchestrator(t)
	return runFileCheckOn(t, o, store, addrs, paths)
}

func runFileCheckOn(t *testing.T, o *Orchestrator, store *Store, addrs []FileAddress, paths []string) (*Orchestrator, *Store, *Scan, []*Result) {
	t.Helper()
	if _, err := store.SaveFileAddresses(addrs); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("scan slot busy")
	}
	id := NewID()
	if _, err := store.CreateScan(id, FileScanCIDR, IntensityFile, "From your file", "", 0); err != nil {
		t.Fatal(err)
	}
	o.SubmitFileCheck(id, paths)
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
	if sc.ProgressTotal == 0 || sc.ProgressDone != sc.ProgressTotal {
		t.Errorf("progress %d/%d", sc.ProgressDone, sc.ProgressTotal)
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
	_, _, _, rows = runFileCheckFor(t, []FileAddress{a}, many)
	if n := tries.Load(); n != maxFilePathTries {
		t.Errorf("tried %d paths, want %d", n, maxFilePathTries)
	}
	if len(rows) != 1 || rows[0].RawFingerprint["httpStatus"] != float64(404) {
		t.Errorf("no path answered: want the main page's 404 row, got %+v", rows)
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
			if len(rows) != 1 {
				t.Fatalf("rows = %+v", rows)
			}
			fp := rows[0].RawFingerprint
			if fp["error"] != OutsideHomeText || fp["httpStatus"] != float64(302) || fp["state"] != FileCheckOutside {
				t.Errorf("raw = %v", fp)
			}
			if s := fileSiteState(t, store, FileAddress{Scheme: "http", Host: "127.0.0.1", Port: port}); s.LastState != FileCheckOutside {
				t.Errorf("remembered = %+v", s)
			}
			_ = dns
		})
	}
}

// homeDial never connects to a public address, whatever a name says.
func TestFileDialRefusesOutside(t *testing.T) {
	withFakeFileDNS(t, map[string][]string{"mixed.example.com": {"203.0.113.6"}})
	if _, err := homeDial(context.Background(), "tcp", "203.0.113.6:80"); !errors.Is(err, errOutsideHome) {
		t.Errorf("public IP: %v", err)
	}
	if _, err := homeDial(context.Background(), "tcp", "mixed.example.com:80"); !errors.Is(err, errOutsideHome) {
		t.Errorf("public name: %v", err)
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
	for a, want := range map[FileAddress]string{home: FileStateKept, public: FileStatePublic, empty: FileStateNoAddress, pubIP: FileStatePublic} {
		if s := fileSiteState(t, store, a); s.State != want {
			t.Errorf("%s: state %q, want %q", a.Host, s.State, want)
		}
	}
	if s := fileSiteState(t, store, public); s.LastState != "" {
		t.Errorf("a public address was checked: %+v", s)
	}
	sum, _ := store.FileUploadSummary()
	if c := sum.LastCheck; c.Kept != 1 || c.Public != 2 || c.NoAddress != 1 || c.Answered != 1 {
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
	if s := fileSiteState(t, store, a); s.State != FileStateLookupFail {
		t.Errorf("state = %q, want %q", s.State, FileStateLookupFail)
	}
	said := false
	for _, w := range o.Warnings(sc.ID) {
		if strings.Contains(w, "couldn't look up") {
			said = true
		}
	}
	if !said {
		t.Errorf("not said: %v", o.Warnings(sc.ID))
	}
	sum, _ := store.FileUploadSummary()
	if sum.LastCheck.LookupFailed != 1 || sum.LastCheck.Public != 0 {
		t.Errorf("summary = %+v", sum.LastCheck)
	}
}

func TestFileCheckNothingKeptSaid(t *testing.T) {
	o, _, sc, _ := runFileCheckFor(t, []FileAddress{{Scheme: "https", Host: "8.8.8.8"}}, nil)
	if sc.State != StateComplete {
		t.Errorf("state %s", sc.State)
	}
	said := false
	for _, w := range o.Warnings(sc.ID) {
		said = said || strings.Contains(w, "None of the remembered addresses")
	}
	if !said {
		t.Errorf("zero kept not said: %v", o.Warnings(sc.ID))
	}
}
