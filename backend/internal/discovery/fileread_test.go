package discovery

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

// Phase 3.7c c2b (owner 2026-12-12): Sites from a file reads up to the Largest import file setting (50 MB by
// default, 200 MB at most), so reading is lean enough for a Pi Zero: one copy of the text, data: pictures dropped as
// they are read, nothing held for the whole file beyond the text itself.

// readText is what readFileText keeps of text, sent in pieces of n bytes.
func readText(t *testing.T, text string, n int) string {
	t.Helper()
	got, err := readFileText(iotest.OneByteReader(strings.NewReader(text)), int64(len(text)))
	if n > 1 {
		got, err = readFileText(&piecesReader{s: text, n: n}, int64(len(text)))
	}
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// piecesReader hands out s n bytes at a time, so a data: address is cut across pieces.
type piecesReader struct {
	s string
	n int
}

func (p *piecesReader) Read(b []byte) (int, error) {
	if p.s == "" {
		return 0, io.EOF
	}
	k := copy(b[:min(len(b), p.n)], p.s)
	p.s = p.s[k:]
	return k, nil
}

func TestReadFileTextDropsDataPictures(t *testing.T) {
	icon := "data:image/png;base64," + strings.Repeat("iVBORw0KGgo+/=", 50)
	cases := map[string]string{
		// in: want
		`<A HREF="https://nas.lan/" ICON="` + icon + `">NAS</A>`:  `<A HREF="https://nas.lan/" ICON="">NAS</A>`,
		`<A HREF="https://nas.lan/" icon='` + icon + `'>NAS</A>`:  `<A HREF="https://nas.lan/" icon=''>NAS</A>`,
		`a { background: url(` + icon + `) } http://grafana.lan/`: `a { background: url() } http://grafana.lan/`,
		`<img src=` + icon + ` alt=x> 192.168.1.20:8080`:          `<img src= alt=x> 192.168.1.20:8080`,
		`ICON="DATA:image/png;base64,AAAA" http://nas.lan/`:       `ICON="" http://nas.lan/`,
		`"data:,plain text" http://nas.lan/`:                      `"" http://nas.lan/`,
		`"data:;base64,AAAA" x`:                                   `"" x`,
		// not a data: address: kept as written
		`metadata: http://nas.lan/`:                  `metadata: http://nas.lan/`,
		`"data: http://nas.lan/"`:                    `"data: http://nas.lan/"`,
		`"database.lan" "dat" "d" "da`:               `"database.lan" "dat" "d" "da`,
		`data:image/png;base64,AAAA http://nas.lan/`: `data:image/png;base64,AAAA http://nas.lan/`,
		`"datum:x" ("data") =d`:                      `"datum:x" ("data") =d`,
		// a broken one never runs past its line
		`ICON="data:image/png;base64,AAAA` + "\n" + `http://nas.lan/`: `ICON=` + "\"\n" + `http://nas.lan/`,
	}
	for in, want := range cases {
		for _, n := range []int{1, 3, 7, len(in)} {
			if got := readText(t, in, n); got != want {
				t.Errorf("pieces of %d:\n in  %q\n got %q\nwant %q", n, in, got, want)
			}
		}
	}
}

// A bookmarks export whose pictures are most of it: only its addresses are read, and what is kept is about the
// size of the file without its pictures.
func TestReadAddressesBookmarksWithPictures(t *testing.T) {
	icon := `ICON="data:image/png;base64,` + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAB", 120) + `"`
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&b, `<DT><A HREF="https://site%d.example.com/" ADD_DATE="1700000000" %s>Site %d</A>`+"\n", i, icon, i)
	}
	text, err := readFileText(strings.NewReader(b.String()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(text) > b.Len()/10 {
		t.Errorf("kept %d of %d bytes: the pictures weren't dropped", len(text), b.Len())
	}
	ex, err := ReadAddresses(strings.NewReader(b.String()), int64(b.Len()))
	if err != nil || len(ex.Addresses) != 2000 || ex.NotRead != 0 {
		t.Errorf("addresses %d, not read %d, err %v", len(ex.Addresses), ex.NotRead, err)
	}
}

// A read that fails (cut off, or over the caller's limit) is returned as it is, and nothing is read.
func TestReadAddressesReadError(t *testing.T) {
	cut := errors.New("cut off")
	ex, err := ReadAddresses(io.MultiReader(strings.NewReader("http://nas.lan/ "), iotest.ErrReader(cut)), 0)
	if !errors.Is(err, cut) || len(ex.Addresses) != 0 {
		t.Errorf("%+v, %v", ex, err)
	}
}

// ReadAddresses puts the collector's target back as it was.
func TestReadAddressesRestoresTheCollector(t *testing.T) {
	old := debug.SetGCPercent(73)
	defer debug.SetGCPercent(old)
	if _, err := ReadAddresses(strings.NewReader("http://nas.lan/"), 0); err != nil {
		t.Fatal(err)
	}
	if got := debug.SetGCPercent(73); got != 73 {
		t.Errorf("collector target left at %d", got)
	}
}

// peakHeapDuring is the most heap in use (Go's own count of live and not yet collected objects) while f runs,
// sampled every 2 ms, less what was in use before.
func peakHeapDuring(f func()) uint64 {
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	read := func() uint64 { metrics.Read(sample); return sample[0].Value.Uint64() }
	base := read()
	var peak uint64
	var mu sync.Mutex
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(2 * time.Millisecond)
		defer tick.Stop()
		for {
			v := read()
			mu.Lock()
			peak = max(peak, v)
			mu.Unlock()
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	})
	f()
	close(stop)
	wg.Wait()
	peak = max(peak, read())
	if peak < base {
		return 0
	}
	return peak - base
}

// peakLiveDuring is the most heap still reachable while f runs, less what was reachable before (Task 5.A7c): a
// collection is forced about every millisecond while f runs, and what it found reachable is read. It needs every
// collection to stop the program while it marks (GODEBUG=gcstoptheworld=1, set for the measuring child): a
// collection that runs beside the reader counts what the reader allocates meanwhile as reachable too, so the
// collector's timing would add to the figure. Stopped, the figure is exactly what is reachable at that moment, never
// garbage, and never more than the reader really held; a peak between two collections can only be missed (lower).
func peakLiveDuring(f func()) uint64 {
	runtime.GC()
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	read := func() uint64 { metrics.Read(sample); return sample[0].Value.Uint64() }
	base := read()
	var peak uint64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			runtime.GC()
			peak = max(peak, read())
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	})
	f()
	close(stop)
	wg.Wait()
	if peak < base {
		return 0
	}
	return peak - base
}

// Realistic big files and files built to be big, read as the upload is (ReadAddresses): the most heap in use stays
// within the file's text plus a fixed amount (the address and pair limits' own memory), and grows in step with the
// size, never faster. A Pi Zero has 512 MB in all; at the 200 MB a file may be (Largest import file's most), that
// is about 200 MB plus maxReadExtra. Measured at 1 MB and 4 MB (bigger only slows the tests; the figures at 50 and
// 200 MB are in the phase log).
const maxReadExtra = 64 << 20

// maxReadGrowth: how much more may be reachable beyond the text at 4 MB than at 1 MB.
const maxReadGrowth = 3 << 19 // 1.5 MB

// memoryTestFiles: the crafted files and realistic big ones, each made at a given size.
func memoryTestFiles() map[string]func(size int) string {
	files := craftedFiles()
	build := func(size int, line string) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, line, i)
		}
		return b.String()
	}
	icon := `ICON="data:image/png;base64,` + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAB", 120) + `"`
	files["bookmarks with pictures"] = func(n int) string {
		return build(n, `<DT><A HREF="https://site%d.example.com/" ADD_DATE="1700000000" `+icon+`>Site</A>`+"\n")
	}
	files["bookmarks"] = func(n int) string {
		return build(n, `<DT><A HREF="https://site%d.example.com/" ADD_DATE="1700000000">Site</A>`+"\n")
	}
	// Phase 3.7c d2: a real export's shape, read for its links only: folders, notes, titles with names in them, and
	// bookmarklets whose code is never read (each listed once, by title, within the file's limit). Short lines, so
	// the 10,000 a file is read for are full at 1 MB too, and what grows beyond them is what grows with the file.
	files["bookmarks export with bookmarklets"] = func(n int) string {
		return "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n" + build(n, `<DT><H3>F%[1]d f.example.net</H3>`+"\n"+
			`<DT><A HREF="https://s%[1]d.example.com/a?x=1">S%[1]d.example.co.uk</A>`+"\n"+`<DD>n%[1]d.example.lan`+"\n"+
			`<DT><A HREF="javascript:l.href=location.origin+location.href">T%[1]d</A>`+"\n")
	}
	files["caddyfile"] = func(n int) string { return build(n, "s%d.example.com {\n\treverse_proxy 192.0.2.1:8080\n}\n") }
	files["nginx"] = func(n int) string {
		return build(n, "server {\n listen 443 ssl;\n server_name s%d.example.com;\n location / { proxy_pass http://192.0.2.1:8080; }\n}\n")
	}
	files["traefik"] = func(n int) string {
		return "http:\n  routers:\n" + build(n, "    r%[1]d:\n      rule: Host(`s%[1]d.example.com`)\n      service: s%[1]d\n")
	}
	files["nmap xml"] = func(n int) string {
		return `<?xml version="1.0"?><nmaprun scanner="nmap">` + build(n, `<host><status state="up"/><address addr="10.0.%[1]d.1" addrtype="ipv4"/>`+
			`<ports><port protocol="tcp" portid="80"><state state="open"/><service name="http"/></port></ports></host>`+"\n") + "</nmaprun>\n"
	}
	// Phase 3.7c d6: Pi-hole's settings, read value by value; AdGuard Home's, with long lists of DNS servers skipped.
	files["pihole toml"] = func(n int) string {
		return "# Pi-hole configuration file\n[dns]\n  hosts = [\n" + build(n, "    \"192.168.%[1]d.10 host%[1]d.lan\",\n") + "  ]\n"
	}
	files["adguard yaml"] = func(n int) string {
		return "dns:\n  upstream_dns:\n" + build(n, "    - 192.0.2.%[1]d\n")
	}
	files["csv"] = func(n int) string {
		return "name,ip,url\n" + build(n, "host%[1]d,192.168.1.%[1]d,http://host%[1]d.lan:8080/\n")
	}
	files["short lines"] = func(n int) string { return strings.Repeat("a\n", n/2) }
	return files
}

// memoryChild marks the child process that measures, and says what it measures (process env for the test only,
// never a setting): "in use" (the heap in use, garbage not yet collected included, against maxReadExtra) or
// "reachable" (what the reader holds, against maxReadGrowth).
const memoryChild = "HOPS_DISCOVERY_MEMORY_CHILD"

// TestReadAddressesMemoryInStepWithTheFile measures in child processes of this test binary (Task 5.A7), as
// iconsets' TestMemoryAndFirstIcon does: the heap is the whole process's, so goroutines an earlier test in this
// package left finishing (a scan's, a server's) would count as the reader's.
//
// Task 5.A7c: whether memory grows with the file is measured as what is reachable, in a child whose collections
// stop the program (peakLiveDuring). The heap in use (peakHeapDuring) counts garbage the collector hasn't reached
// yet, so how much of it a read showed swung with the collector's timing: the same 4 MB file of "caddy, one host
// matcher with many names used many times" read 5,546 to 8,082 KB beyond the text over 20 reads, and 1 MB 5,105 to
// 7,414 KB, so the lower of two reads at each size was sometimes over 1.5 MB apart: 3 failures in 25 runs of that
// case, where what is reachable, measured in the same runs, read 4,922 to 5,001 KB at 1 MB and 4,912 to 4,930 KB
// at 4 MB. The reader's own lists and maps are the same for 4 times the file, as every allocation it makes is (the
// same objects at both sizes, only more of the short-lived ones); a list that does grow is caught (one of the
// limits' maps left uncapped: "caddyfile" 5,107 KB reachable at 1 MB, 7,664 KB at 4 MB). The heap in use is still
// held to maxReadExtra.
func TestReadAddressesMemoryInStepWithTheFile(t *testing.T) {
	if what := os.Getenv(memoryChild); what != "" {
		readAddressesMemoryInStep(t, what)
		return
	}
	const name = "TestReadAddressesMemoryInStepWithTheFile"
	for _, what := range []string{"in use", "reachable"} {
		cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.count=1", "-test.v", "-test.timeout=30m")
		cmd.Env = append(os.Environ(), memoryChild+"="+what)
		if what == "reachable" {
			cmd.Env = append(cmd.Env, "GODEBUG=gcstoptheworld=1")
		}
		out, err := cmd.CombinedOutput()
		t.Logf("the child measuring the heap %s:\n%s", what, out)
		if err != nil {
			t.Fatalf("the child measuring the heap %s failed: %v", what, err)
		}
		if !strings.Contains(string(out), "--- PASS: "+name) {
			t.Fatalf("the child measuring the heap %s ran no measurement (it couldn't check)", what)
		}
	}
}

// readAddressesMemoryInStep reads every file of memoryTestFiles as the upload is (ReadAddresses) and measures it:
// "in use" holds the heap in use beyond the 4 MB file's text to maxReadExtra; "reachable" holds what is reachable
// beyond the text at 4 MB to no more than maxReadGrowth over what it is at 1 MB.
func readAddressesMemoryInStep(t *testing.T, what string) {
	if what == "reachable" && !strings.Contains(os.Getenv("GODEBUG"), "gcstoptheworld=1") {
		t.Fatal("what is reachable is measured only when collections stop the program (GODEBUG=gcstoptheworld=1)")
	}
	files := memoryTestFiles()
	// The limits' own lists and maps fill at 100,000 names; at 2,000 they are full at both sizes, so what grows
	// beyond them is what grows with the file.
	defer func(n int) { maxFileOverflowTracked = n }(maxFileOverflowTracked)
	maxFileOverflowTracked = 2000
	// The collector's leftovers grow with what is kept (20% of it while a file is read, the text included); at 2%
	// the heap in use is mostly what the readers hold.
	defer func(n int) { fileReadGCPercent = n }(fileReadGCPercent)
	fileReadGCPercent = 2
	// One processor while the heap in use is measured (Task 5.A7). The heap in use counts what the collector
	// hasn't reached yet; with a processor for each core, the collector's workers are threads of their own, and
	// when other programs keep the computer's cores busy they wait while the reader goes on, so garbage piles up.
	// On one processor the collector and the reader take turns on the same thread. What is reachable is measured
	// on two, so the collections forced to measure it run beside the reader, not only when it gives up the thread.
	procs := 1
	if what == "reachable" {
		procs = 2
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(procs))
	const small, big = 1 << 20, 4 << 20
	for name, mk := range files {
		// beyond: the most heap in use (or reachable) beyond the file's text, read as the upload is.
		beyond := func(size int) uint64 {
			text := mk(size)
			n := uint64(len(text))
			var ex Extracted
			var err error
			read := func() { ex, err = ReadAddresses(strings.NewReader(text), int64(len(text))) }
			var peak uint64
			if what == "reachable" {
				peak = peakLiveDuring(read)
			} else {
				peak = peakHeapDuring(read)
			}
			// The file as sent stays in use until after: freed once read, it would hide as much again.
			runtime.KeepAlive(text)
			// Refused (built to use up memory) is right only for the files made to be refused.
			if err != nil || ex.Refused != "" && !strings.Contains(name, "nmap") && !strings.Contains(name, "json") {
				t.Errorf("%s: %v %q", name, err, ex.Refused)
			}
			return max(peak, n) - n
		}
		if what != "reachable" {
			// The lower of two reads: the collector's timing only ever adds to the heap in use.
			b := min(beyond(big), beyond(big))
			t.Logf("%s: %d KB in use beyond the 4 MB file's text", name, b>>10)
			if b > maxReadExtra {
				t.Errorf("%s: %d MB in use beyond the 4 MB file's text, over %d MB", name, b>>20, maxReadExtra>>20)
			}
			continue
		}
		// The higher of two reads at each size: what is reachable is never over what the reader held, and a peak
		// between two collections can only be missed.
		s, b := max(beyond(small), beyond(small)), max(beyond(big), beyond(big))
		t.Logf("%s: %d KB reachable beyond the text at 1 MB, %d KB at 4 MB", name, s>>10, b>>10)
		// Not in step with the file (c2c): what is reachable beyond the text (the limits' own lists and maps) is the
		// same for 4 times the file; every list or map that grew with a crafted file is capped.
		if b > s+maxReadGrowth {
			t.Errorf("%s: %d KB reachable beyond the text at 4 MB, %d KB at 1 MB: it grows with the file", name, b>>10, s>>10)
		}
	}
}

// c2c: nothing makes a second copy of the file while it is read: no allocation as big as a quarter of the file but
// the text itself (readFileText's). A copy that is soon let go (a lower-case copy to look for a word) is hidden from
// the heap samples above by what the readers keep; the allocation profile sees each one.
func TestReadAddressesMakesNoSecondCopy(t *testing.T) {
	files := memoryTestFiles()
	defer func(r int) { runtime.MemProfileRate = r }(runtime.MemProfileRate)
	runtime.MemProfileRate = 32 << 10 // an allocation of 512 KB is missed about once in 9 million
	const size = 2 << 20
	big := func() map[string][2]int64 { // stack → objects, bytes allocated in objects of a quarter of the file or more
		runtime.GC()
		runtime.GC()
		var recs []runtime.MemProfileRecord
		for n, ok := runtime.MemProfile(nil, true); !ok; n, ok = runtime.MemProfile(recs, true) {
			recs = make([]runtime.MemProfileRecord, n+50)
		}
		out := map[string][2]int64{}
		for _, r := range recs {
			if r.AllocObjects == 0 {
				continue
			}
			var where []string
			frames := runtime.CallersFrames(r.Stack())
			for f, more := frames.Next(); more; f, more = frames.Next() {
				where = append(where, f.Function)
			}
			k := strings.Join(where, " < ")
			out[k] = [2]int64{r.AllocObjects, r.AllocBytes}
		}
		return out
	}
	for name, mk := range files {
		text := mk(size)
		before := big()
		if _, err := ReadAddresses(strings.NewReader(text), int64(len(text))); err != nil {
			t.Fatal(err)
		}
		after := big()
		runtime.KeepAlive(text)
		for k, a := range after {
			b := before[k]
			objs, bytes := a[0]-b[0], a[1]-b[1]
			if objs <= 0 || bytes/objs < size/4 || strings.Contains(k, "discovery.readFileText") ||
				!strings.Contains(k, "discovery.ReadAddresses") {
				continue
			}
			t.Errorf("%s: %d allocations of about %d KB each, as big as the file: %s", name, objs, bytes/objs>>10, k)
		}
	}
}
