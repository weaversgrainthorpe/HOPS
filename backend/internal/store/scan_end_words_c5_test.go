package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// R3.7c c5: a scan's or a check's ending says where to start it again (New scan on Settings › Discovery), and a time
// limit names the real setting and its place (Settings › Global settings › Discovery › Longest scan), in the one
// wording of a length of time; word for word.
func TestAScansEndSaysWhereToStartItAgain(t *testing.T) {
	const newScan = "click New scan on Settings › Discovery"
	const file = "Give HOPS the file again on Settings › Discovery › Sites from a file" // c9: "on", HOPS's one form
	for _, f := range []struct {
		kind, source string
		minutes      int
		want         string
	}{
		{"shutdown", scanfacts.SourceNetwork, 30, "The scan was stopped because HOPS shut down, so it didn't finish. To scan again, " + newScan},
		{"time-limit", scanfacts.SourceNetwork, 30, "The scan stopped after reaching its time limit of 30 minutes, so it is " +
			"incomplete; the results found so far are kept. To give scans more time: Settings › Global settings › Discovery › " +
			"Longest scan, change it, and click Save; then " + newScan},
		{"time-limit", scanfacts.SourceNetwork, 1, "The scan stopped after reaching its time limit of 1 minute, so it is " +
			"incomplete; the results found so far are kept. To give scans more time: Settings › Global settings › Discovery › " +
			"Longest scan, change it, and click Save; then " + newScan},
		{"time-limit", scanfacts.SourceNetwork, 90, "The scan stopped after reaching its time limit of 1 hour 30 minutes, so " +
			"it is incomplete; the results found so far are kept. To give scans more time: Settings › Global settings › " +
			"Discovery › Longest scan, change it, and click Save; then " + newScan},
		{"invalid-targets", scanfacts.SourceNetwork, 30, "HOPS couldn't start this scan: its addresses aren't ones HOPS can " +
			"scan. Click New scan on Settings › Discovery and type the addresses again"},
		{"restarted", scanfacts.SourceNetwork, 30, "HOPS restarted before this scan finished. To scan again, " + newScan + "."},
		{"stopped", scanfacts.SourceNetwork, 30, "HOPS stopped working on this scan before it finished, so it is marked as " +
			"failed. If you need it, " + newScan + " to scan again."},
		{"zzz", scanfacts.SourceNetwork, 30, `The scan failed for a reason this HOPS doesn't recognise ("zzz"). To scan again, ` + newScan},
		{"time-limit", scanfacts.SourceFile, 30, "The check of your file's addresses stopped after reaching its time limit of " +
			"30 minutes, so it is incomplete; the sites found so far are kept, and the rest are under Not checked. To give " +
			"checks more time: Settings › Global settings › Discovery › Longest scan, change it, and click Save; then " +
			strings.ToLower(file[:1]) + file[1:]},
		{"shutdown", scanfacts.SourceFile, 30, "The check of your file's addresses was stopped because HOPS shut down, so " +
			"it didn't finish. " + file},
		{"restarted", scanfacts.SourceFile, 30, "HOPS restarted before the check of your file's addresses finished. " + file + "."},
		{"stopped", scanfacts.SourceFile, 30, "HOPS stopped working on the check of your file's addresses before it " +
			"finished, so it is marked as failed. " + file + " if you need it checked."},
	} {
		if got := scanFailureWords(f.kind, f.source, f.minutes); got != f.want {
			t.Errorf("%s (%s):\ngot  %s\nwant %s", f.kind, f.source, got, f.want)
		}
	}
}

// R3.7c c5: a scan's domain HOPS can't use says where to type it again.
func TestAnUnusableDomainSaysWhereToTypeItAgain(t *testing.T) {
	w := warningKinds[scanfacts.WarnDomainUnusable](Warning{}, warningContext{})
	if !strings.HasPrefix(w, "HOPS didn't try links on your domain: this scan's domain isn't one HOPS can use. Click New "+
		"scan on Settings › Discovery and type it again in Your domain. ") {
		t.Errorf("%q", w)
	}
}
