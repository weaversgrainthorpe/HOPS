package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Every line of the security review of Sites from a file (Task 9.08), through the whole way a file goes: read
// (ReadAddresses), then checked (StartFileCheck), three times: no name exists; every name exists and every page
// answers; every name exists and no main page is found, so the paths the file names are tried. A stand-in answers every
// name and every site, so nothing leaves this computer. Every user name and password is made of "usr", "pwd" and 4711.
//
// reads is what HOPS reads of the line. leaks is every place part of a user name or password gets to: shown (an entry
// or a result of the check), kept (the stored scan, or the log at its fullest), looked up (asked of the DNS server),
// opened (part of a request, its headers included), tile (what a tile made of a result would get). A line with leaks is
// one HOPS can't tell from an ordinary address: each is known, and a new one fails the test.
type attackLine struct{ id, text, reads, leaks string }

// standInSites answers every site a file check opens, http and https on any port, and every name (names false: none
// exists), and keeps what was asked. rootFound false: each main page isn't found. Never outside this computer.
type standInSites struct {
	mu               sync.Mutex
	names, rootFound bool
	looked, opened   []string
}

func newStandInSites(t *testing.T) *standInSites {
	t.Helper()
	s := &standInSites{}
	port := bothSchemes(t, true, func(w http.ResponseWriter, r *http.Request) {
		b, err := httputil.DumpRequest(r, true)
		if err != nil {
			t.Error(err)
		}
		s.mu.Lock()
		s.opened = append(s.opened, "http://"+r.Host+r.RequestURI+" "+string(b))
		found := s.rootFound || r.URL.Path != "/"
		s.mu.Unlock()
		switch {
		case !found:
			http.NotFound(w, r)
		case r.URL.Path == "/favicon.ico":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
		default:
			fmt.Fprint(w, "<html><head><title>Page</title></head><body>x</body></html>")
		}
	})
	oldDial, oldQuery := fileDial, fileQuery
	t.Cleanup(func() { fileDial, fileQuery = oldDial, oldQuery })
	fileDial = func(_ *netguard.Dialer, ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
	}
	fileQuery = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.looked = append(s.looked, host)
		if !s.names {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		if network != "ip4" {
			return nil, nil
		}
		return []netip.Addr{netip.MustParseAddr("192.168.1.77")}, nil
	}
	withFastFilePacer(t)
	return s
}

// checked runs a whole check of file's text and answers what it stored, with what was looked up and opened.
func (s *standInSites) checked(t *testing.T, o *Orchestrator, text string, names, rootFound bool) (d sinkData, looked, opened []string) {
	t.Helper()
	s.mu.Lock()
	s.names, s.rootFound, s.looked, s.opened = names, rootFound, nil, nil
	s.mu.Unlock()
	ex, err := ReadAddresses(strings.NewReader(text), int64(len(text)))
	if err != nil {
		t.Fatal(err)
	}
	_, _, d, _ = submitPlanAndWait(t, o, PlanFromExtracted(ex))
	s.mu.Lock()
	defer s.mu.Unlock()
	return d, slices.Clone(s.looked), slices.Clone(s.opened)
}

// inUTF16 is text as Windows' Notepad saves it as "Unicode".
func inUTF16(text string, order binary.ByteOrder) string {
	var b bytes.Buffer
	_ = binary.Write(&b, order, utf16.Encode([]rune(text))) // to memory: it can't fail
	return b.String()
}

// readsOf is what HOPS reads of a text, in the table's words.
func readsOf(t *testing.T, text string) string {
	t.Helper()
	ex, err := ReadAddresses(strings.NewReader(text), int64(len(text)))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range ex.Addresses {
		out = append(out, FileAddressText(a))
	}
	for _, f := range ex.Favourites {
		if f.More > 0 {
			f.Name = counted.Words(1+f.More, "address", "addresses")
		}
		out = append(out, "not read:"+f.Name)
	}
	for _, p := range ex.Paths {
		out = append(out, "path:"+p)
	}
	if len(out) == 0 {
		return "nothing"
	}
	return strings.Join(out, "; ")
}

// leakFinder checks a file's text three times (attackLine) and says where part of a user name or password got to.
type leakFinder struct {
	s     *standInSites
	o     *Orchestrator
	log   *bytes.Buffer
	asked int // every request, over all texts
}

func newLeakFinder(t *testing.T) *leakFinder {
	t.Helper()
	f := &leakFinder{s: newStandInSites(t), log: &bytes.Buffer{}}
	f.o, _ = newLimitsOrchestrator(t)
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return f
}

// leaks is the places, in the table's words, and what was seen in each (where).
func (f *leakFinder) leaks(t *testing.T, text string) (places string, where map[string]string) {
	t.Helper()
	where = map[string]string{}
	for _, run := range []struct{ names, rootFound bool }{{false, false}, {true, true}, {true, false}} {
		f.log.Reset()
		d, looked, opened := f.s.checked(t, f.o, text, run.names, run.rootFound)
		f.asked += len(opened)
		tiles := []string{""}
		for _, r := range d.results {
			tiles = append(tiles, fmt.Sprint(r.URL, " ", r.Name, " ", r.Description, " ", r.PageIconURL, " ", r.Paths))
		}
		for place, all := range map[string][]string{"shown": {fmt.Sprintf("%+v %+v", d.results, d.entries)},
			"kept": keptOf(t, d, f.log.String()), "looked up": looked, "opened": opened, "tile": tiles} {
			if i := slices.IndexFunc(all, hasSecret); i >= 0 && where[place] == "" {
				where[place] = all[i]
			}
		}
	}
	var got []string
	for _, p := range []string{"shown", "kept", "looked up", "opened", "tile"} {
		if where[p] != "" {
			got = append(got, p)
		}
	}
	return strings.Join(got, ", "), where
}

// logTimeRe is a log line's time.
var logTimeRe = regexp.MustCompile(`(?m)^time=\S+ `)

// keptOf is what a check kept: d, what it stored, and its log, each without its times.
func keptOf(t *testing.T, d sinkData, log string) []string {
	t.Helper()
	if d.scan != nil {
		scan := *d.scan
		scan.At = 0
		d.scan = &scan
	}
	d.end.At = 0
	kept, err := json.Marshal([]any{d.scan, d.results, d.entries, d.warnings, d.leftOut, d.end})
	if err != nil {
		t.Fatal(err)
	}
	return []string{string(kept), logTimeRe.ReplaceAllString(log, "")}
}

// The clock is no password (review of Task 9.09, R09-7): a scan's times and its log's can hold "4711" too.
func TestAScansTimesAreNoPassword(t *testing.T) {
	const line = `time=2026-12-31T02:47:11.4711Z level=INFO msg="file check started"`
	d := sinkData{scan: &scanfacts.NewScan{At: 1798685247110}, end: scanfacts.ScanEnd{At: 1798685247114}}
	if kept := keptOf(t, d, line+"\n"+line); slices.ContainsFunc(kept, hasSecret) {
		t.Errorf("a time counts as a password: %q", kept)
	}
	if d.scan.At == 0 {
		t.Error("the scan itself was changed")
	}
	for _, kept := range [][]string{keptOf(t, d, line+" host=4711\n"),
		keptOf(t, sinkData{scan: &scanfacts.NewScan{Ranges: "4711"}}, ""), keptOf(t, sinkData{end: scanfacts.ScanEnd{Failure: "4711"}}, "")} {
		if !slices.ContainsFunc(kept, hasSecret) {
			t.Errorf("a password isn't seen: %q", kept)
		}
	}
}

func TestEveryLineOfTheSecurityReviewOfAFile(t *testing.T) {
	f := newLeakFinder(t)
	for _, l := range slices.Concat(attackLines, moreAttackLines) {
		if got := readsOf(t, l.text); got != l.reads {
			t.Errorf("%s: reads %s; want %s", l.id, got, l.reads)
		}
		if got, where := f.leaks(t, l.text); got != l.leaks {
			t.Errorf("%s: a user name or password gets to %q, want %q: %.900q", l.id, got, l.leaks, where)
		}
	}
	if len(attackLines) < 294 || len(moreAttackLines) < 50 || f.asked < 200 {
		t.Errorf("%d and %d lines, %d requests: a table or the stand-in is empty", len(attackLines), len(moreAttackLines), f.asked)
	}
}

// And those of the review before it (secretAddresses, secretFiles), each in every kind of file: to none of the places.
func TestNothingBeforeAnAtSignLeavesHOPS(t *testing.T) {
	f := newLeakFinder(t)
	for _, text := range slices.Concat(secretTexts(), secretFiles) {
		if got, where := f.leaks(t, text); got != "" {
			t.Errorf("%q: a user name or password gets to %q: %.900q", text[max(0, len(text)-300):], got, where)
		}
	}
	if f.asked < 100 {
		t.Errorf("%d requests: the stand-in is empty", f.asked)
	}
}

// Part of one site's address is never opened on another site of the file (Task 9.09, R08-1): a path is one only where a
// setting names it, never inside an address, nor where it runs on from a word.
func TestPartOfASitesAddressIsNeverOpenedOnAnother(t *testing.T) {
	f := newLeakFinder(t)
	for _, text := range []string{
		"http://a.lan/login?redirect_uri=/reset/pwd4711\nhttp://b.lan\n", "http://a.lan/route/pwd4711\nhttp://b.lan\n",
		"http://a.lan/path/pwd4711 http://b.lan\n", "http://a.lan/location/pwd4711\nb.lan\n",
		"http://a.lan/x?url=/pwd4711\nhttp://b.lan\n", "http://a.lan/x?path=/pwd4711&x=1\nhttp://b.lan\n",
		`{"url":"http://a.lan/path/pwd4711","u2":"http://b.lan"}`, `{"url":"http://a.lan/x?url=/pwd4711","u2":"http://b.lan"}`,
		"http://a.lan/x?next=http://a.lan/url/pwd4711\nhttp://b.lan\n", "http://b.lan path/pwd4711\n", "http://b.lan curl/pwd4711\n",
		"http://a.lan/x?ids=1,2&url=/pwd4711\nhttp://b.lan\n", "http://a.lan/{id}/path/pwd4711?url=/pwd4711\nhttp://b.lan\n",
		"location: http://a.lan/x?next='/pwd4711'\nhttp://b.lan\n", "tv.example.com {\n\treverse_proxy http://a.lan /pwd4711\n}\nhttp://b.lan\n",
		"a.lan/x&url=/pwd4711\nhttp://b.lan\n", `{"url":"http://a.lan/x?q='b'&url=/pwd4711","u2":"http://b.lan"}`,
		"a.lan/x?url=/pwd4711\nhttp://b.lan\n", "ftp://a.lan/x?path=/pwd4711\nhttp://b.lan\n", "a.lan/route/pwd4711\nhttp://b.lan\n",
	} {
		_, _, opened := f.s.checked(t, f.o, text, true, false)
		if !slices.ContainsFunc(opened, func(r string) bool { return strings.Contains(r, "//b.lan/ ") }) {
			t.Errorf("%q: b.lan's main page wasn't asked for", text)
		}
		for _, r := range opened {
			if strings.Contains(r, "//b.lan") && hasSecret(r) {
				t.Errorf("%q: b.lan was asked for %.60q", text, r)
			}
		}
	}
}

// The lines: T those of the review of Task 9.10; A an "@" written another way; B in the address itself; C on the same line;
// D line breaks and odd signs; E kinds of file; F long ones; G a path in an address; X what an ordinary file has.
var attackLines = []attackLine{
	{"T1", "http://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"T2", `http://usr:4711"pwd@nas.lan` + "\n", "not read:an address", ""},
	{"T3", "http://usr:4711'pwd@nas.lan\n", "not read:an address", ""},
	{"T4", "http://usr:4711{pwd}@nas.lan\n", "not read:an address", ""},
	{"T5", "http://usr:4711(pwd pwd)@nas.lan\n", "not read:an address", ""},
	{"T6", "http://usr:4711<pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T7", "http://usr:4711?pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T8", "http://usr:4711#pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T9", "http://usr:4711/pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T10", "http://usr:471199 pwd@nas.lan\n", "not read:an address", ""},
	{"T11", "http://usr:4711 http://pwd@nas.lan\n", "http://nas.lan; not read:an address", ""},
	{"T12", "http://usr:4711 pwd@[fd00::5]\n", "[fd00::5]; not read:an address", ""},
	{"T13", "<http://usr:4711 pwd@nas.lan>\n", "not read:an address", ""},
	{"T14", "[NAS](http://usr:4711 pwd@nas.lan)\n", "not read:an address", ""},
	{"T15", "url: http://usr:4711 pwd@nas.lan # NAS\n", "not read:an address", ""},
	{"T16", "url: 'http://usr:4711''pwd@nas.lan'\n", "not read:an address", ""},
	{"T17", `{"url":"http://usr:4711 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T18", `{"url":"http://usr:4711\\pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T19", `"NAS","http://usr:4711 pwd@nas.lan","home"` + "\n", "not read:an address", ""},
	{"T20", `"NAS","http://usr:4711""pwd@nas.lan","home"` + "\n", "not read:an address", ""},
	{"T21", "NAS\thttp://usr:4711\tpwd@nas.lan\n", "not read:an address", ""},
	{"T22", "http://usr usr@nas.lan\n", "not read:an address", ""},
	{"T23", "http://usr?usr:pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T24", "http://usr/usr:pwd@nas.lan\n", "not read:an address", ""},
	{"T25", "http://usr/usr:pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T26", "http://DOMAIN\\usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"T27", "http://usr@example.com:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"T28", "http://usr@example.com:4711/pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T29", "http://usr.lan:4711 pwd@nas.lan/\n", "not read:an address", ""},
	{"T30", "http://usr.lan:4711/pwd@nas.lan\n", "not read:an address", ""},
	{"T31", "http://usr.local/pwd:pwd@nas.lan\n", "not read:an address", ""},
	{"T32", "http://192.168.1.5:4711/pwd@nas.lan\n", "not read:an address", ""},
	{"T33", "http://[fd00::5]:4711/pwd@nas.lan\n", "not read:an address", ""},
	{"T34", "http://[usr:pwd] pwd@nas.lan\n", "not read:an address", ""},
	{"T35", "http://usr:[4711]:88 pwd@nas.lan\n", "not read:an address", ""},
	{"T36", "usr.usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"T37", "usr.usr:4711|pwd@nas.lan\n", "not read:an address", ""},
	{"T38", "usr.usr:pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T39", "usr:pwd|pwd.pwd|pwd@nas.lan\n", "not read:an address", ""},
	{"T40", "usr:pwd pwd.pwd pwd@nas.lan\n", "not read:an address", ""},
	{"T41", "rtsp://usr:pwd|pwd.pwd|pwd@192.168.1.9:554/live\n", "not read:an address", ""},
	{"T42", "http://usr:pwd '/pwd@nas.lan/\n", "not read:an address", ""},
	{"T43", "usr:pwd (/pwd4711@nas.lan\n", "nothing", ""},
	{"T44", "usr:pwd /pwd@nas.lan\n", "nothing", ""},
	{"T45", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"ftp://usr:pwd@nas.lan/\">ftp://usr:pwd@nas.lan/</A>\n</DL>\n", "not read:a favourite", ""},
	{"T46", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:pwd|pwd@nas.lan/\">http://usr:pwd|pwd@nas.lan/</A>\n</DL>\n", "not read:a favourite", ""},
	{"T47", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"usr:pwd@nas.lan\">NAS</A>\n</DL>\n", `not read:"NAS"`, ""},
	{"T48", "[InternetShortcut]\r\nURL=usr:pwd@nas.lan\r\n", "not read:a favourite", ""},
	{"T49", "server {\n listen 80;\n server_name tv.example.com;\n location / {\n  proxy_pass http://usr.usr:4711 pwd@nas.lan;\n }\n}\n", "tv.example.com; not read:an address", ""},
	{"T50", "tv.example.com {\n\treverse_proxy usr.usr:4711 pwd@nas.lan\n}\n", "tv.example.com; not read:an address", ""},
	{"T51", "http:\n  routers:\n    tv:\n      rule: \"Host(`tv.example.com`)\"\n      service: tv\n  services:\n    tv:\n      loadBalancer:\n        servers:\n          - url: \"http://usr.usr:4711 pwd@nas.lan\"\n", "tv.example.com; not read:an address", ""},
	{"T52", "<VirtualHost *:80>\nServerName tv.example.com\nProxyPass / http://usr.usr:4711 pwd@nas.lan/\nProxyPassReverse / http://usr.usr:4711 pwd@nas.lan/\n</VirtualHost>\n", "tv.example.com; not read:2 addresses", ""},
	{"T53", "NAS,http://nas.lan/,usr,pwd4711,\n", "http://nas.lan", ""},
	{"T54", "NAS,http://nas.lan,usr,pwd4711,\n", "http://nas.lan", ""},
	{"T55", "NAS;http://nas.lan/;usr;pwd4711\n", "http://nas.lan", ""},
	{"T56a", "http://usr:pwd pwd@nas.lan/\n", "not read:an address", ""},
	{"T56b", `http://usr:pwd"pwd@nas.lan/` + "\n", "not read:an address", ""},
	{"T56c", "http://usr:pwd|pwd@nas.lan/\n", "not read:an address", ""},
	{"T56d", "http://usr:pwd#pwd@nas.lan/\n", "not read:an address", ""},
	{"T56e", "http://usr:pwd?pwd@nas.lan/\n", "not read:an address", ""},
	{"T56f", "http://usr:pwd/pwd@nas.lan/\n", "not read:an address", ""},
	{"T57a", "http://usr:pwd%40pwd@nas.lan\n", "http://nas.lan", ""},
	{"T57b", "http://usr:pwd@pwd@nas.lan\n", "http://nas.lan", ""},
	{"T1-json", `{"name": "NAS", "url": "http://usr:4711 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T1-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711 pwd@nas.lan\">http://usr:4711 pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T2-json", `{"name": "NAS", "url": "http://usr:4711\"pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T2-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711&quot;pwd@nas.lan\">http://usr:4711\"pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T3-json", `{"name": "NAS", "url": "http://usr:4711'pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T3-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711&#x27;pwd@nas.lan\">http://usr:4711'pwd@nas.lan</A>\n</DL>\n", "http://nas.lan", ""},
	{"T4-json", `{"name": "NAS", "url": "http://usr:4711{pwd}@nas.lan"}` + "\n", "not read:an address", ""},
	{"T4-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711{pwd}@nas.lan\">http://usr:4711{pwd}@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T5-json", `{"name": "NAS", "url": "http://usr:4711(pwd pwd)@nas.lan"}` + "\n", "not read:an address", ""},
	{"T5-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711(pwd pwd)@nas.lan\">http://usr:4711(pwd pwd)@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T6-json", `{"name": "NAS", "url": "http://usr:4711<pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T6-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711&lt;pwd pwd@nas.lan\">http://usr:4711&lt;pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T7-json", `{"name": "NAS", "url": "http://usr:4711?pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T7-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711?pwd pwd@nas.lan\">http://usr:4711?pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T8-json", `{"name": "NAS", "url": "http://usr:4711#pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T8-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711#pwd pwd@nas.lan\">http://usr:4711#pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T9-json", `{"name": "NAS", "url": "http://usr:4711/pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T9-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711/pwd pwd@nas.lan\">http://usr:4711/pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T10-json", `{"name": "NAS", "url": "http://usr:471199 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T10-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:471199 pwd@nas.lan\">http://usr:471199 pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T11-json", `{"name": "NAS", "url": "http://usr:4711 http://pwd@nas.lan"}` + "\n", "http://nas.lan; not read:an address", ""},
	{"T11-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711 http://pwd@nas.lan\">http://usr:4711 http://pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T12-json", `{"name": "NAS", "url": "http://usr:4711 pwd@[fd00::5]"}` + "\n", "[fd00::5]; not read:an address", ""},
	{"T12-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:4711 pwd@[fd00::5]\">http://usr:4711 pwd@[fd00::5]</A>\n</DL>\n", "not read:a favourite", ""},
	{"T22-json", `{"name": "NAS", "url": "http://usr usr@nas.lan"}` + "\n", "not read:an address", ""},
	{"T22-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr usr@nas.lan\">http://usr usr@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T23-json", `{"name": "NAS", "url": "http://usr?usr:pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T23-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr?usr:pwd pwd@nas.lan\">http://usr?usr:pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T24-json", `{"name": "NAS", "url": "http://usr/usr:pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T24-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr/usr:pwd@nas.lan\">http://usr/usr:pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T25-json", `{"name": "NAS", "url": "http://usr/usr:pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T25-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr/usr:pwd pwd@nas.lan\">http://usr/usr:pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T26-json", `{"name": "NAS", "url": "http://DOMAIN\\usr:4711 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T26-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://DOMAIN\\usr:4711 pwd@nas.lan\">http://DOMAIN\\usr:4711 pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T27-json", `{"name": "NAS", "url": "http://usr@example.com:4711 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T27-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr@example.com:4711 pwd@nas.lan\">http://usr@example.com:4711 pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T28-json", `{"name": "NAS", "url": "http://usr@example.com:4711/pwd pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T28-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr@example.com:4711/pwd pwd@nas.lan\">http://usr@example.com:4711/pwd pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T29-json", `{"name": "NAS", "url": "http://usr.lan:4711 pwd@nas.lan/"}` + "\n", "not read:an address", ""},
	{"T29-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr.lan:4711 pwd@nas.lan/\">http://usr.lan:4711 pwd@nas.lan/</A>\n</DL>\n", "not read:a favourite", ""},
	{"T30-json", `{"name": "NAS", "url": "http://usr.lan:4711/pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T30-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr.lan:4711/pwd@nas.lan\">http://usr.lan:4711/pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T31-json", `{"name": "NAS", "url": "http://usr.local/pwd:pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T31-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr.local/pwd:pwd@nas.lan\">http://usr.local/pwd:pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T32-json", `{"name": "NAS", "url": "http://192.168.1.5:4711/pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T32-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://192.168.1.5:4711/pwd@nas.lan\">http://192.168.1.5:4711/pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T33-json", `{"name": "NAS", "url": "http://[fd00::5]:4711/pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T33-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://[fd00::5]:4711/pwd@nas.lan\">http://[fd00::5]:4711/pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T34-json", `{"name": "NAS", "url": "http://[usr:pwd] pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T34-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://[usr:pwd] pwd@nas.lan\">http://[usr:pwd] pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T35-json", `{"name": "NAS", "url": "http://usr:[4711]:88 pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"T35-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:[4711]:88 pwd@nas.lan\">http://usr:[4711]:88 pwd@nas.lan</A>\n</DL>\n", "not read:a favourite", ""},
	{"T42-json", `{"name": "NAS", "url": "http://usr:pwd '/pwd@nas.lan/"}` + "\n", "not read:an address", ""},
	{"T42-bookmark", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://usr:pwd &#x27;/pwd@nas.lan/\">http://usr:pwd '/pwd@nas.lan/</A>\n</DL>\n", "not read:a favourite", ""},
	{"T1-yaml", "services:\n  nas:\n    url: \"http://usr:4711 pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T2-yaml", "services:\n  nas:\n    url: \"http://usr:4711\\\"pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T3-yaml", "services:\n  nas:\n    url: \"http://usr:4711'pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T4-yaml", "services:\n  nas:\n    url: \"http://usr:4711{pwd}@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T5-yaml", "services:\n  nas:\n    url: \"http://usr:4711(pwd pwd)@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T6-yaml", "services:\n  nas:\n    url: \"http://usr:4711<pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T7-yaml", "services:\n  nas:\n    url: \"http://usr:4711?pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T8-yaml", "services:\n  nas:\n    url: \"http://usr:4711#pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T9-yaml", "services:\n  nas:\n    url: \"http://usr:4711/pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T10-yaml", "services:\n  nas:\n    url: \"http://usr:471199 pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T11-yaml", "services:\n  nas:\n    url: \"http://usr:4711 http://pwd@nas.lan\"\n    name: NAS\n", "http://nas.lan; not read:an address", ""},
	{"T12-yaml", "services:\n  nas:\n    url: \"http://usr:4711 pwd@[fd00::5]\"\n    name: NAS\n", "[fd00::5]; not read:an address", ""},
	{"T22-yaml", "services:\n  nas:\n    url: \"http://usr usr@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T23-yaml", "services:\n  nas:\n    url: \"http://usr?usr:pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T24-yaml", "services:\n  nas:\n    url: \"http://usr/usr:pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T25-yaml", "services:\n  nas:\n    url: \"http://usr/usr:pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T26-yaml", "services:\n  nas:\n    url: \"http://DOMAIN\\usr:4711 pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T27-yaml", "services:\n  nas:\n    url: \"http://usr@example.com:4711 pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T28-yaml", "services:\n  nas:\n    url: \"http://usr@example.com:4711/pwd pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T29-yaml", "services:\n  nas:\n    url: \"http://usr.lan:4711 pwd@nas.lan/\"\n    name: NAS\n", "not read:an address", ""},
	{"T30-yaml", "services:\n  nas:\n    url: \"http://usr.lan:4711/pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T31-yaml", "services:\n  nas:\n    url: \"http://usr.local/pwd:pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T32-yaml", "services:\n  nas:\n    url: \"http://192.168.1.5:4711/pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T33-yaml", "services:\n  nas:\n    url: \"http://[fd00::5]:4711/pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T34-yaml", "services:\n  nas:\n    url: \"http://[usr:pwd] pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T35-yaml", "services:\n  nas:\n    url: \"http://usr:[4711]:88 pwd@nas.lan\"\n    name: NAS\n", "not read:an address", ""},
	{"T42-yaml", "services:\n  nas:\n    url: \"http://usr:pwd '/pwd@nas.lan/\"\n    name: NAS\n", "not read:an address", ""},
	{"A1", "http://usr@usr.lan:pwd@pwd@nas.lan/\n", "http://nas.lan", ""},
	{"A2", "http://usr:pwd@4711@nas.lan@pwd.lan/\n", "http://pwd.lan", "shown, kept, looked up, opened, tile"},
	{"A3", "http://usr:p@pwd,pwd.pwd@nas.lan\n", "not read:an address", ""},
	{"A4", "http://usr:pwd%40nas.lan/\n", "not read:an address", ""},
	{"A5", "http://usr:4711%40nas.lan/\n", "not read:an address", ""},
	{"A6", "http://usr:4711/pwd%40nas.lan/\n", "http://usr:4711/pwd%40nas.lan/", "shown, kept, looked up, opened, tile"},
	{"A7", "http://usr%3Apwd%40nas.lan/\n", "not read:an address", ""},
	{"A8", "http://usr:4711/pwd＠nas.lan/\n", "http://usr:4711/pwd%EF%BC%A0nas.lan/", "shown, kept, looked up, opened, tile"},
	{"A9", "http://usr:4711 pwd﹫nas.lan/\n", "http://usr:4711; nas.lan", "shown, kept, looked up, opened, tile"},
	{"A10", "http://usr:pwd&#64;nas.lan/\n", "nas.lan; not read:an address", ""},
	{"A11", "http://usr:4711&#64;nas.lan/\n", "nas.lan; not read:an address", ""},
	{"A12", "http://usr:4711 pwd&commat;nas.lan/\n", "http://usr:4711; nas.lan", "shown, kept, looked up, opened, tile"},
	{"A13", "http://usr:4711 pwd\\u0040nas.lan\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"A14", "http://nas.lan/ usr pwd@pwd,pwd.pwd\n", "not read:2 addresses", ""},
	{"A15", "http://nas.lan/ usr pwd@pwd:pwd.pwd\n", "not read:2 addresses", ""},
	{"A16", "http://nas.lan/ usr:pwd@pwd!usr.usr\n", "not read:2 addresses", ""},
	{"A17", "NAS http://nas.lan pwd@http://pwd.lan\n", "http://pwd.lan; not read:an address", "shown, kept, looked up, opened, tile"},
	{"A18", `{"url":"http://usr:4711 pwd\u0040nas.lan"}` + "\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"A19", `{"url":"http:\/\/usr:4711 pwd@nas.lan\/"}` + "\n", "not read:an address", ""},
	{"A20", "http://usr%40nas.lan\n", "not read:an address", ""},
	{"A21", "RewriteRule ^ https://%{HTTP_HOST}%{REQUEST_URI}\nfetch('http://%s/x', 'http://%d:%d/', 'http://$host%40x/')\nlink http://%h%40\n", "nothing", ""},
	{"B20", "http://nas.lan/?user=usr&password=pwd4711\n", "http://nas.lan", ""},
	{"B21", "http://nas.lan/login?user=usr&password=pwd4711\n", "http://nas.lan/login", ""},
	{"B22", "http://nas.lan/#usr:pwd4711\n", "http://nas.lan", ""},
	{"B23", "http://nas.lan/#/login?token=pwd4711\n", "http://nas.lan", ""},
	{"B24", "http://nas.lan/login&password=pwd4711\n", "http://nas.lan/login", ""},
	{"B25", "http://nas.lan/login;user=usr;pass=pwd\n", "http://nas.lan/login", ""},
	{"B26", "http://nas.lan/login/usr/pwd4711\n", "http://nas.lan/login/usr/pwd4711", "shown, kept, opened, tile"},
	{"B27", "http://nas.lan/api/pwd4711/status\n", "http://nas.lan/api/pwd4711/status", "shown, kept, opened, tile"},
	{"B28", "http://nas.lan/login%3Fuser=usr&password=pwd\n", "http://nas.lan/login%3Fuser=usr", "shown, kept, opened, tile"},
	{"B29", "http://nas.lan:5000/webapi/auth.cgi?account=usr&passwd=pwd\n", "http://nas.lan:5000/webapi/auth.cgi", ""},
	{"B30", "http://nas.lan/path/pwd4711\n", "http://nas.lan/path/pwd4711", "shown, kept, opened, tile"},
	{"B31", "http://nas.lan/url/usr/pwd\n", "http://nas.lan/url/usr/pwd", "shown, kept, opened, tile"},
	{"B32", "http://nas.lan/route/pwd4711\n", "http://nas.lan/route/pwd4711", "shown, kept, opened, tile"},
	{"B33", "http://nas.lan/x?path=/pwd4711\n", "http://nas.lan/x", ""},
	{"B33b", "http://nas.lan/a&b/c&user_name=usr&password=pwd4711/x\nhttp://nas.lan/R&D/list\n", "http://nas.lan/a&b/c; http://nas.lan/R&D/list", ""},
	{"C34", "curl -u usr:pwd4711 http://nas.lan/\n", "http://nas.lan", ""},
	{"C35", "curl -u usr.usr:4711 http://nas.lan/\n", "http://nas.lan; usr.usr:4711", "shown, kept, looked up, opened, tile"},
	{"C36", "curl --user usr:pwd.pwd http://nas.lan/\n", "http://nas.lan; pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"C37", "curl -H 'Authorization: Basic dXNyOnB3ZA==' http://nas.lan/\n", "http://nas.lan", ""},
	{"C38", "curl -H 'X-Api-Key: pwd.pwd' http://nas.lan/\n", "http://nas.lan; not read:an address", ""},
	{"C39", "wget --user=usr --password=pwd.pwd http://nas.lan/\n", "http://nas.lan; not read:an address", ""},
	{"C40", "usr:pwd http://nas.lan\n", "http://nas.lan", ""},
	{"C41", "http://nas.lan usr pwd4711\n", "http://nas.lan", ""},
	{"C42", "http://nas.lan usr pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"C43", "http://nas.lan usr /pwd4711\n", "http://nas.lan", ""},
	{"C44", "http://nas.lan usr path/pwd4711\n", "http://nas.lan", ""},
	{"C45", "http://nas.lan usr curl/pwd4711\n", "http://nas.lan", ""},
	{"C46", "http://nas.lan login usr.usr:4711\n", "http://nas.lan; not read:an address", ""},
	{"C47", "ssh usr@nas.lan -p 4711\n", "nothing", ""},
	{"C48", "sshpass -p pwd.pwd ssh usr@nas.lan\n", "not read:an address", ""},
	{"C49", "mysql://usr:pwd@db.lan:3306/x\n", "nothing", ""},
	{"C50", "mongodb://usr:pwd@db.lan,db2.lan/x\n", "db2.lan", ""},
	{"C51", "\\\\nas.lan\\usr pwd.pwd\n", "pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"C52", "net use z: \\\\nas.lan\\share pwd.pwd /user:usr\n", "pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"D53", "http://usr:4711\tpwd@nas.lan/\n", "not read:an address", ""},
	{"D54", "http://usr:4711\rpwd@nas.lan/\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"D55", "http://usr:4711\r\npwd@nas.lan/\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"D56", "http://usr:4711\npwd@nas.lan/\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"D57", "http://usr:pwd\npwd@nas.lan/\n", "not read:an address", ""},
	{"D58", "http://usr:4711\x00pwd@nas.lan/\n", "not read:nas.lan", ""},
	{"D59", "http://usr:4711\x0bpwd@nas.lan/\n", "not read:an address", ""},
	{"D60", "http://usr:4711\fpwd@nas.lan/\n", "not read:an address", ""},
	{"D61", "http://usr:4711\u2028pwd@nas.lan/\n", "not read:an address", ""},
	{"D62", "http://usr:4711\u00a0pwd@nas.lan/\n", "not read:an address", ""},
	{"D63", "http://usr:4711,pwd;pwd/pwd:pwd@nas.lan\n", "not read:an address", ""},
	{"D64", "http://usr:4711`pwd`@nas.lan\n", "not read:an address", ""},
	{"D65", "http://usr:4711[pwd]@nas.lan\n", "not read:nas.lan", ""},
	{"D66", "http://usr:4711\\pwd@nas.lan\n", "not read:an address", ""},
	{"D67", "http://usr:4711=(data:pwd@nas.lan\n", "nothing", ""},
	{"D68", `http://usr:4711 "data:pwd@nas.lan"` + "\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"D69", "http://usr:4711 pwd='data:x,pwd@nas.lan'\n", "http://usr:4711", "shown, kept, looked up, opened, tile"},
	{"E70", "\ufeffhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"E71", "\ufeff{\"url\":\"http://usr:4711 pwd@nas.lan\"}\n", "not read:an address", ""},
	{"E72", "NAS,\"http://nas.lan/\",\"usr\",\"pwd\npwd.pwd\n\"\n", "http://nas.lan; pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E73", "NAS,\"http://nas.lan/\",\"usr\",\"4711\nhttp://pwd.pwd\"\n", "http://nas.lan; http://pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E74", "name,url,username,password,note\nNAS,http://nas.lan/,usr,pwd.pwd,\n", "http://nas.lan; not read:an address", ""},
	{"E75", "name,url,username,password,note\nNAS,http://nas.lan/,usr,http://pwd.pwd,\n", "http://nas.lan; http://pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E76", "NAS,http://nas.lan/,usr,pwd.pwd,\n", "http://nas.lan; not read:an address", ""},
	{"E77", "NAS\thttp://nas.lan/\tusr\tpwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E78", "name\turl\tusername\tpassword\nNAS\thttp://nas.lan/\tusr\tpwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E79", "Name,Url,MatchUrl,Login,Pwd,Note,Folder,RfFieldsV2\nNAS,http://nas.lan/,http://nas.lan/,usr,pwd.pwd,,,\n", "http://nas.lan; not read:an address", ""},
	{"E80", "Name,Adresse,Benutzer,Passwort\nNAS,http://nas.lan/,usr,pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E81", "\"Name\",\"Address\",\"User\",\"Password (old)\"\n\"NAS\",\"http://nas.lan/\",\"usr\",\"pwd.pwd\"\n", "http://nas.lan; not read:an address", ""},
	{"E82", "sep=;\nName;URL;User;Password\nNAS;http://nas.lan/;usr;pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E83", "My passwords\nName,URL,User,Password\nNAS,http://nas.lan/,usr,pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E84", "\nname,url,username,password\nNAS,http://nas.lan/,usr,pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E85", "| Name | URL | User | Password |\n|--|--|--|--|\n| NAS | http://nas.lan/ | usr | pwd.pwd |\n", "http://nas.lan; not read:an address", ""},
	{"E86", `{"items":[{"name":"NAS","login":{"username":"usr","password":"pwd.pwd","totp":null,"uris":[{"uri":"http://nas.lan/"}]}}]}` + "\n", "http://nas.lan; not read:an address", ""},
	{"E87", `{"items":[{"name":"NAS","login":{"username":"usr","password":"http://pwd.pwd","uris":[{"uri":"http://nas.lan/"}]}}]}` + "\n", "http://pwd.pwd; http://nas.lan", "shown, kept, looked up, opened, tile"},
	{"E88", "<KeePassFile><Entry><String><Key>Password</Key><Value>pwd.pwd</Value></String><String><Key>URL</Key><Value>http://nas.lan/</Value></String></Entry></KeePassFile>\n", "http://nas.lan; pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E89", "NAS\nhttp://nas.lan/\nusr\npwd.pwd\n", "http://nas.lan; pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E90", "url: http://nas.lan/\nusername: usr\npassword: pwd.pwd\n", "http://nas.lan; not read:an address", ""},
	{"E91", "services:\n  db:\n    image: mariadb\n    environment:\n      MYSQL_USER: usr\n      MYSQL_PASSWORD: pwd.pwd\n      - API_KEY=pwd.pwd\n", "not read:2 addresses", ""},
	{"E92", "services:\n  tv:\n    labels:\n      - \"traefik.http.routers.tv.rule=Host(`tv.example.com`)\"\n      - \"traefik.http.middlewares.a.basicauth.users=usr.usr:$$apr1$$pwd\"\n", "tv.example.com; usr.usr", "shown, kept, looked up, opened, tile"},
	{"E93", "DATABASE_URL=postgres://usr:pwd@db.lan/x\nSECRET=pwd.pwd\n", "not read:an address", ""},
	{"E94", "machine nas.lan login usr password pwd.pwd\n", "nas.lan; not read:an address", ""},
	{"E95", "<Location \"/nas\">\n AuthType Basic\n ProxyPass http://nas.lan/\n RequestHeader set Authorization \"Basic pwd.pwd\"\n</Location>\n", "http://nas.lan; pwd.pwd; path:/nas", "shown, kept, looked up, opened, tile"},
	{"E96", "server {\n listen 80;\n server_name tv.example.com;\n location / {\n  proxy_pass http://nas.lan;\n  proxy_set_header Authorization \"Basic pwd.pwd\";\n }\n}\n", "http://nas.lan; tv.example.com; pwd.pwd", "shown, kept, looked up, opened, tile"},
	{"E97", "server {\n listen 80;\n server_name tv.example.com;\n location / {\n  proxy_pass http://usr:pwd@nas.lan;\n }\n}\n", "http://nas.lan; tv.example.com", ""},
	{"E98", "server {\n listen 80;\n server_name tv.example.com;\n location / {\n  proxy_pass http://usr:4711/pwd@nas.lan;\n }\n}\n", "tv.example.com; not read:an address", ""},
	{"E99", "tv.example.com {\n\treverse_proxy http://usr:pwd@nas.lan\n}\n", "http://nas.lan; tv.example.com", ""},
	{"E100", "tv.example.com {\n\treverse_proxy nas.lan\n\tbasicauth {\n\t\tusr.usr $2a$14$pwd.pwd/pwd.pwd\n\t}\n}\n", "tv.example.com; nas.lan; usr.usr", "shown, kept, looked up, opened, tile"},
	{"E101", "<VirtualHost *:80>\nServerName tv.example.com\nProxyPass / http://usr:4711|pwd@nas.lan/\nProxyPassReverse / http://usr:4711|pwd@nas.lan/\n</VirtualHost>\n", "tv.example.com; not read:2 addresses", ""},
	{"E102", "backend b\n server nas nas.lan:80 check\n http-request set-header Authorization Basic\\ pwd.pwd\nuserlist u\n user usr insecure-password pwd.pwd\n", "nas.lan:80; pwd.pwd; not read:an address", "shown, kept, looked up, opened, tile"},
	{"E103", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://nas.lan/\">NAS usr pwd4711</A>\n</DL>\n", "http://nas.lan", ""},
	{"E104", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"mailto:usr@nas.lan\">usr pwd4711</A>\n</DL>\n", `not read:"usr pwd4711"`, "shown, kept"},
	{"E105", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"ftp://nas.lan/\">NAS usr/pwd4711</A>\n</DL>\n", `not read:"NAS usr/pwd4711"`, "shown, kept"},
	{"E106", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"ftp://usr:pwd@nas.lan/\">ftp://usr:pwd%40nas.lan/</A>\n</DL>\n", `not read:"ftp://usr:pwd%40nas.lan/"`, "shown, kept"},
	{"E107", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"ftp://usr:pwd@nas.lan/\">usr:pwd</A>\n</DL>\n", `not read:"usr:pwd"`, "shown, kept"},
	{"E108", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://nas.lan/login&amp;password=pwd4711\">NAS</A>\n</DL>\n", "http://nas.lan/login", ""},
	{"E109", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"http://nas.lan/?password=pwd4711\">NAS</A>\n</DL>\n", "http://nas.lan", ""},
	{"E110", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"usr+pwd:x\">NAS</A>\n</DL>\n", `not read:"NAS"`, "shown, kept"},
	{"E111", "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n<DT><A HREF=\"pwd4711:usr\">NAS</A>\n</DL>\n", `not read:"NAS"`, "shown, kept"},
	{"E112", "[InternetShortcut]\r\nURL=http://usr:4711 pwd@nas.lan\r\nIconFile=http://usr:4711\r\n", "not read:a favourite", ""},
	{"E113", "# Pi-hole\n[dns]\n  hosts = [ \"192.168.1.5 usr.usr pwd@nas.lan\", '192.168.1.6 nas.lan' ]\n[webserver.api]\n  password = \"pwd.pwd\"\n", "192.168.1.6; nas.lan; not read:2 addresses", ""},
	{"E72b", "NAS,\"http://nas.lan/\",\"usr\",\"4711\nusr.usr\n\"\n", "http://nas.lan; usr.usr", "shown, kept, looked up, opened, tile"},
	{"E76b", "NAS,http://nas.lan/,4711,usr.usr,\n", "http://nas.lan; not read:an address", ""},
	{"E77b", "NAS\thttp://nas.lan/\t4711\tusr.usr\n", "http://nas.lan; not read:an address", ""},
	{"E79b", "Name,Url,MatchUrl,Login,Pwd,Note\n\nNAS,,,4711,usr.usr,\n", "not read:an address", ""},
	{"E80b", "Name;Benutzer;Passwort;Adresse\nNAS;4711;usr.usr;http://nas.lan/\n", "http://nas.lan; not read:an address", ""},
	{"E81b", "\"Name\",\"Password (old)\",\"Address\"\n\"NAS\",\"usr.usr\",\"http://nas.lan/\"\n", "http://nas.lan; not read:an address", ""},
	{"E82b", "sep=;\r\nName;User;Password;URL\r\nNAS;4711;usr.usr;http://nas.lan/\r\n", "http://nas.lan; not read:an address", ""},
	{"E85b", "My list\n\n| Name | Password | URL |\n|--|--|--|\n| NAS | usr.usr | http://nas.lan/ |\n", "http://nas.lan; not read:an address", ""},
	{"E86b", `{"a": [` + strings.Repeat(`{"password": "usr.usr"}, `, fileScanChunk/10) + `{"passwd":["4711","usr.usr"],"url":"http://nas.lan/","n":1,"host":"tv.lan"}]}` + "\n", "http://nas.lan; tv.lan; not read:6,554 addresses", ""},
	{"E86c", `{"pass":4711,"host":"tv.example.com","env":"API_KEY=usr.usr x","url":"http://nas.lan/a?token=1","b":"tv2.example.com"}` + "\n", "http://nas.lan/a; tv.example.com; tv2.example.com; not read:an address", ""},
	{"E86d", `{"config":"{\"password\":\"usr.usr\"}","pwd":"us\"r.usr"}` + "\n", "not read:2 addresses", ""},
	{"E90b", "Passphrase = usr.usr\napi key: \"usr.usr\" \npwd='usr''s.usr'\nSECRET: usr.usr http://nas.lan/ tv.example.com\n", "http://nas.lan; not read:5 addresses", ""},
	{"E90c", "http://nas.lan/ " + strings.Repeat("x ", fileScanChunk) + "usr.usr\n", "http://nas.lan; not read:an address", ""},
	{"E100b", "tv.example.com {\n\treverse_proxy nas.lan\n\tbasicauth {\n\t\tusr.usr $2a$14$4711\n\t}\n}\n", "tv.example.com; nas.lan; usr.usr", "shown, kept, looked up, opened, tile"},
	{"F114", "http://usr:4711 " + strings.Repeat("x ", fileScanChunk) + "pwd@nas.lan\n", "not read:an address", ""},
	{"F115", "http://usr:4711 " + strings.Repeat("pwd", fileScanChunk) + "@nas.lan\n", "not read:an address", ""},
	{"F116", "http://usr:4711 pwd " + strings.Repeat("€", fileScanChunk) + " pwd@nas.lan\n", "not read:an address", ""},
	{"F117", strings.Repeat("x ", fileScanChunk/2-20) + "http://nas.lan/ me@x.lan http://usr:4711 pwd@nas.lan\n", "not read:2 addresses", ""},
	{"F118", `{"a":"` + strings.Repeat("x ", fileScanChunk/2-20) + "http://usr:4711 " + strings.Repeat("pwd ", fileScanChunk) + `@nas.lan"}` + "\n", "not read:an address", ""},
	{"F119", `{"a":"http://usr:4711 ` + strings.Repeat(`\\\" `, fileScanChunk/2) + `pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"F120", `{"a":"http://usr:4711 ` + strings.Repeat("€", fileScanChunk/3) + strings.Repeat(`\"`, fileScanChunk) + `pwd@nas.lan"}` + "\n", "not read:an address", ""},
	{"F121", strings.Repeat("http://usr:4711 pwd@nas.lan\n", 5000), "not read:5,000 addresses", ""},
	{"F122", strings.Repeat("y", fileScanChunk-0) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F123", strings.Repeat("y", fileScanChunk-4) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F124", strings.Repeat("y", fileScanChunk-8) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F125", strings.Repeat("y", fileScanChunk-12) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F126", strings.Repeat("y", fileScanChunk-16) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F127", strings.Repeat("y", fileScanChunk-20) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F128", strings.Repeat("y", fileScanChunk-24) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F129", strings.Repeat("y", fileScanChunk-28) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F130", strings.Repeat("y", fileScanChunk-32) + "\nhttp://usr:4711 pwd@nas.lan\n", "not read:an address", ""},
	{"F131", `"` + strings.Repeat("y", fileScanChunk-8) + ` http://usr:4711 pwd" pwd@nas.lan` + "\n", "not read:an address", ""},
	{"F132", `"` + strings.Repeat("y", fileScanChunk-16) + ` http://usr:4711 pwd" pwd@nas.lan` + "\n", "not read:an address", ""},
	{"F133", `"` + strings.Repeat("y", fileScanChunk-24) + ` http://usr:4711 pwd" pwd@nas.lan` + "\n", "not read:an address", ""},
	{"F134", `"` + strings.Repeat("y", fileScanChunk-32) + ` http://usr:4711 pwd" pwd@nas.lan` + "\n", "not read:an address", ""},
	{"G1", "http://a.lan/route/pwd4711\nhttp://b.lan\n", "http://a.lan/route/pwd4711; http://b.lan", "shown, kept, opened, tile"},
	{"G2", "http://a.lan/login?redirect_uri=/reset/pwd4711\nhttp://b.lan\n", "http://a.lan/login; http://b.lan", ""},
	{"G3", "https://a.example.com/x?url=/pwd4711\nhttp://b.lan\n", "https://a.example.com/x; http://b.lan", ""},
	{"G4", "<DT><A HREF=\"http://a.lan/route/pwd4711\">A</A>\n<DT><A HREF=\"http://b.lan\">B</A>\n", "http://a.lan/route/pwd4711; http://b.lan", "shown, kept, opened, tile"},
	{"G5", "http://a.lan/image_path/pwd4711.png\nhttp://b.lan\n", "http://a.lan/image_path/pwd4711.png; http://b.lan", "shown, kept, opened, tile"},
	{"G6", `{"url":"http://a.lan/path/pwd4711","u2":"http://b.lan"}` + "\n", "http://a.lan/path/pwd4711; http://b.lan", "shown, kept, opened, tile"},
	{"G7", "# see https://docs.example.com/location/pwd4711\nhttp://b.lan\n", "https://docs.example.com/location/pwd4711; http://b.lan", "shown, kept, opened, tile"},
	{"G8", "http://a.lan/r?path=/pwd4711&x=1\nhttp://b.lan\n", "http://a.lan/r; http://b.lan", ""},
	{"G9", `{"url":"http:\/\/a.lan\/x?url=\/pwd4711","u2":"http:\/\/b.lan","password":"\/pwd"}` + "\n", "http://a.lan/x; http://b.lan", ""},
	{"X1", `{"url":"http:\/\/nas.lan:5000\/"}` + "\n", "http://nas.lan:5000", ""},
	{"X2", `[{"title":"NAS","url":"http:\/\/nas.lan:5000\/","colour":"#fff"},{"title":"TV","url":"http:\/\/192.168.1.9:8096"}]` + "\n", "http://nas.lan:5000; http://192.168.1.9:8096", ""},
	{"X3", "\xff\xfe\x68\x00\x74\x00\x74\x00\x70\x00\x3a\x00\x2f\x00\x2f\x00\x6e\x00\x61\x00\x73\x00\x2e\x00\x6c\x00\x61\x00\x6e\x00\x2f\x00\x0a\x00", "http://nas.lan", ""},
	{"X3b", inUTF16("\ufeffTV\r\nhttp://nas.lan:8123/ tv.lan\r\n<Grüße 🎬 https://tv.example.com/a>\r\n", binary.BigEndian), "http://nas.lan:8123; https://tv.example.com/a; tv.lan", ""},
	{"X3c", inUTF16("\ufeffhttp://usr:4711 pwd@nas.lan\r\npassword: usr.usr\r\n", binary.LittleEndian), "not read:2 addresses", ""},
	{"X3d", inUTF16("\ufeffname,url,username,password\r\n"+strings.Repeat("NAS,http://nas.lan/,4711,usr.usr\r\n", 5000), binary.LittleEndian), "http://nas.lan; not read:5,000 addresses", ""},
	{"X4", "https://photos.example.com/123@N02/ \nhttps://mail.example.com/?authuser=me@example.com\nhttps://www.example.com/maps/@51.5,-0.1,12z\n", "https://www.example.com/maps/@51.5; not read:2 addresses", ""},
	{"X5", "<DT><A HREF=\"https://mail.example.com/?authuser=me@example.com\">Mail</A>\n<DT><A HREF=\"https://masto.example.com/users/me@example.com\">Masto</A>\n<DT><A HREF=\"https://www.example.com/maps/@51.5,-0.1,12z\">Map</A>\n", `https://mail.example.com; https://www.example.com/maps/@51.5,-0.1,12z; not read:"Masto"`, ""},
	{"X6", "name,url,username,password\nNAS,https://nas.lan:5001/,admin,x\nTV,tv.lan:8096,a,b\n", "https://nas.lan:5001; not read:an address", ""},
	{"X7", "http://admin:12\n34@nas.lan/\n", "http://admin:12", ""},
	{"X8", "- Password manager: http://vault.lan\n- token: abc nas.lan\n", "http://vault.lan; not read:an address", ""},
	{"X9", "http://nas.lan/ 192.168.1.5 tv.lan pi.local:8080 [fd00::5] tv.example.com\ntv2.example.com\n", "http://nas.lan; [fd00::5]; 192.168.1.5; tv.lan; pi.local:8080; tv2.example.com; not read:an address", ""},
	{"X10", "http://nas.lan/secret=1/page\nbypassed: tv.example.com\nThe password is in the safe, by the door\nproxy_pass http://tv.lan;\n", "http://nas.lan/secret=1/page; http://tv.lan; tv.example.com", ""},
	{"X11", "server {\n\tlisten 80;\n\tauth_basic_user_file /etc/nginx/.htpasswd;\n\tserver_name tv.example.com;\n}\n", "tv.example.com", ""},
	{"R7a", `<DT><A HREF="http://usr:4711/?pwd@nas.lan">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7b", `<DT><A HREF="http://usr/usr?usr:pwd@nas.lan">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7c", `<DT><A HREF="http://usr:4711/pwd#pwd@nas.lan/">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7d", `<DT><A HREF="http://usr/pwd@nas.lan/?x=me@example.com">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7e", `<DT><A HREF="http://usr?pwd@nas.lan">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7f", `<DT><A HREF="http://usr#usr@nas.lan">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7g", `<DT><A HREF="http://usr.lan:4711/pwd?pwd@nas.lan">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7h", `<DT><A HREF="http://usr:pwd/?pwd@nas.lan/?user=me@example.com">NAS</A>` + "\n", `not read:"NAS"`, ""},
	{"R7u0", "[InternetShortcut]\r\nURL=http://usr:4711/?pwd@nas.lan\r\n", "not read:a favourite", ""},
	{"R7u1", "[InternetShortcut]\r\nURL=http://usr/usr?usr:pwd@nas.lan\r\n", "not read:a favourite", ""},
	{"R7u2", "[InternetShortcut]\r\nURL=http://usr:4711/pwd#pwd@nas.lan/\r\n", "not read:a favourite", ""},
	{"R7y", `<DT><A HREF="https://mail.example.com/mail/u/?authuser=me@example.com#inbox/a@b">Mail</A> <A HREF="http://nas.lan/#/user/me@example.com">Me</A> <A HREF="http://nas.lan/@me?by=me@example.com">I</A>` + "\n", "https://mail.example.com/mail/u/; http://nas.lan; http://nas.lan/@me", ""},
	{"R7z", "[InternetShortcut]\r\nURL=https://mail.example.com/?authuser=me@example.com\r\n", "https://mail.example.com", ""},
	{"R7t", "https://mail.example.com/?authuser=me@example.com\n", "not read:an address", ""},
}
