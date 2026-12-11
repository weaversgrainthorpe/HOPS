package store

import (
	"context"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The file check's read side (phase 3.7b, b5; review 3.7a N4): the counts line is worded from the tables' counts,
// public sites are listed once per host, and a group whose count isn't known reads "an unknown number", never 0.

// fileCheckFor starts a file check of a file of found addresses, with these entries.
func fileCheckFor(t *testing.T, found int, entries []FileEntry) (*ScanSink, Run) {
	t.Helper()
	return fileCheckOf(t, discovery.FileUploadNotes{Found: found}, entries)
}

// fileCheckOf starts a file check of an upload that read these facts from the file, with these entries.
func fileCheckOf(t *testing.T, upload discovery.FileUploadNotes, entries []FileEntry) (*ScanSink, Run) {
	t.Helper()
	ctx := context.Background()
	sink := &ScanSink{DB: created(t)}
	scan := &discovery.Scan{CIDR: discovery.FileScanCIDR, Intensity: discovery.IntensityFile}
	run, err := sink.Start(ctx, discovery.NewScanOf(scan, &discovery.FilePlan{Upload: upload}, 100))
	must(t, err)
	if len(entries) > 0 {
		must(t, sink.AddFileEntries(ctx, run, entries))
	}
	return sink, run
}

func readLatest(t *testing.T, sink *ScanSink) *LatestScan {
	t.Helper()
	got, err := ReadScan(context.Background(), sink.DB)
	must(t, err)
	if got == nil || got.File == nil {
		t.Fatalf("no file check read: %+v", got)
	}
	return got
}

// The counts line is said once the check has ended (while it runs, its groups are still filling); it adds up what
// the file held from the tables: the file's own addresses that became results (a path word's find isn't one) and
// each group's count.
func TestTheFileCountsLineIsWordedFromTheTablesOnceTheCheckEnds(t *testing.T) {
	ctx := context.Background()
	sink, run := fileCheckFor(t, 3, []FileEntry{
		{Group: discovery.FileGroupPublic, Address: "public.example.com"},
		{Group: discovery.FileGroupLookup, Address: "http://flaky.example.com", Reason: scanfacts.FileLookupFailed},
	})
	_, err := sink.AddResult(ctx, run, NewResult{Host: "192.168.1.20", Port: 80, URL: "http://192.168.1.20/",
		Detector: discovery.FileSiteDetectorID, Confidence: discovery.ConfidenceMedium, Name: "Wiki",
		FileAddress: "http://192.168.1.20/"})
	must(t, err)
	_, err = sink.AddResult(ctx, run, NewResult{Host: "192.168.1.21", Port: 80, URL: "http://192.168.1.21/wiki/",
		Detector: discovery.FileSiteDetectorID, Confidence: discovery.ConfidenceMedium, Name: "Wiki 2", PathWord: true,
		FileAddress: "http://192.168.1.21/wiki/"})
	must(t, err)
	if got := readLatest(t, sink); got.File.CountsWords != "" {
		t.Errorf("a check still running says its counts: %q", got.File.CountsWords)
	}
	_, err = sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)
	want := "Your file had 3 addresses: 1 became a result, 0 are other paths of a result, 0 are behind your proxy, " +
		"1 is a public site, 1 had a name HOPS couldn't look up, 0 didn't answer, 0 answered without a page, " +
		"0 weren't checked and 0 weren't read."
	got := readLatest(t, sink)
	if got.File.CountsWords != want {
		t.Errorf("counts line\n%q\nwant\n%q", got.File.CountsWords, want)
	}
	plainWords(t, got.File.CountsWords)
	if w := wireOf(t, ScanAnswer{Scan: got}); w["scan"].(map[string]any)["file"].(map[string]any)["countsWords"] != want {
		t.Errorf("the counts line isn't sent as file.countsWords: %v", w["scan"].(map[string]any)["file"])
	}
	// A network scan has no counts line.
	net := created(t)
	r2 := startNetwork(t, net)
	_, err = FinishScan(ctx, net, r2, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)
	if n, err := ReadScan(ctx, net); err != nil || n.File != nil {
		t.Errorf("a network scan read with file facts: %+v, %v", n.File, err)
	}
}

// A public site is one entry per address (so the count is per address) but listed once per host.
func TestPublicSitesAreListedOncePerHost(t *testing.T) {
	ctx := context.Background()
	sink, run := fileCheckFor(t, 3, []FileEntry{
		{Group: discovery.FileGroupPublic, Address: "a.example.com"},
		{Group: discovery.FileGroupPublic, Address: "b.example.com"},
		{Group: discovery.FileGroupPublic, Address: "a.example.com"},
	})
	_, err := sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)
	got := readLatest(t, sink)
	var hosts []string
	for _, e := range got.FileEntries {
		hosts = append(hosts, e.Address)
	}
	if strings.Join(hosts, " ") != "a.example.com b.example.com" {
		t.Errorf("public sites listed as %v, want each host once", hosts)
	}
	if n := got.FileGroupCounts[discovery.FileGroupPublic]; n != 3 {
		t.Errorf("public sites counted %d, want 3 (one for each address)", n)
	}
	if !strings.Contains(got.File.CountsWords, "3 are public sites") {
		t.Errorf("counts line: %q", got.File.CountsWords)
	}
}

// When some of the file's addresses couldn't be saved (file-entries-not-saved), no group counted from them is known:
// each is absent and the counts line says "an unknown number", never 0; the warning says the counts aren't known.
// The addresses not read are still counted: that number is the upload's own, not the saved addresses'. The same
// when that warning is one HOPS holds in memory because the tables couldn't take it either.
func TestAFileCheckWhoseAddressesWerentSavedCountsNoGroup(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, got *LatestScan, words string) {
		t.Helper()
		if len(got.FileGroupCounts) != 1 || got.FileGroupCounts[discovery.FileGroupNotRead] != 4 {
			t.Errorf("groups counted %v, want only the 4 not read (the upload's count) known", got.FileGroupCounts)
		}
		w := got.File.CountsWords
		for _, bad := range []string{"0 are", "0 had", "0 didn't", "0 answered", "0 weren't checked", "1 is a public"} {
			if strings.Contains(w, bad) {
				t.Errorf("counts line %q says %q", w, bad)
			}
		}
		for _, want := range []string{"Your file had 6 addresses: 0 became results, an unknown number are other paths of a result",
			"an unknown number are public sites", "an unknown number weren't checked and 4 weren't read."} {
			if !strings.Contains(w, want) {
				t.Errorf("counts line %q lacks %q", w, want)
			}
		}
		want := "HOPS couldn't save some of what this check found, so the lists below may be missing addresses, and the " +
			"counts that come from those lists aren't known. Check the file again on Settings › Discovery › Sites from a " +
			"file to see them all. Settings › Logs has the technical reason, until HOPS next restarts."
		if words != want {
			t.Errorf("warning\n%q\nwant\n%q", words, want)
		}
		plainWords(t, w)
		plainWords(t, words)
	}
	t.Run("saved warning", func(t *testing.T) {
		sink, run := fileCheckOf(t, discovery.FileUploadNotes{Found: 6, NotRead: 4}, []FileEntry{{Group: discovery.FileGroupPublic, Address: "a.example.com"}})
		_, err := sink.AddWarning(ctx, run, Warning{Kind: scanfacts.WarnFileEntriesNotSaved})
		must(t, err)
		_, err = sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200})
		must(t, err)
		got := readLatest(t, sink)
		check(t, got, got.Warnings[0].Words)
	})
	t.Run("held in memory", func(t *testing.T) {
		sink, run := fileCheckOf(t, discovery.FileUploadNotes{Found: 6, NotRead: 4}, []FileEntry{{Group: discovery.FileGroupPublic, Address: "a.example.com"}})
		_, err := sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200})
		must(t, err)
		got := readLatest(t, sink)
		if !strings.Contains(got.File.CountsWords, "1 is a public site") {
			t.Fatalf("before: %q", got.File.CountsWords)
		}
		held := got.TakeUnsaved([]Warning{{Kind: scanfacts.WarnFileEntriesNotSaved}})
		check(t, got, held[0].Words)
	})
}
