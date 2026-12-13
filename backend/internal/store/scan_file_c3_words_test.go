package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c3 (owner feedback 2026-12-12: the results page didn't say why nothing was added, and the summary
// listed nine zero counts): the counts line names only the groups that aren't 0, in digits (R30), still says a
// group whose count isn't known (never 0, never left out, R2), and when no address became a result it leads with
// that and why, and says what the admin can do.

// groups is a counts map with every group known at 0, then these counts.
func groups(set map[string]int) map[string]int {
	out := map[string]int{}
	for _, g := range FileGroups {
		out[g] = 0
	}
	for g, n := range set {
		out[g] = n
	}
	return out
}

func TestTheCountsLineNamesOnlyTheGroupsThatArentZero(t *testing.T) {
	for _, c := range []struct {
		name               string
		found, rows, limit int
		counts             map[string]int
		want               string
	}{
		{"one address that didn't answer", 1, 0, 0, groups(map[string]int{discovery.FileGroupNoAnswer: 1}),
			"The address in your file didn't become a result: it didn't answer. Open the group below to see why. " +
				"If a site should answer, check it is running and that its address in your file is right."},
		{"one address with a name HOPS couldn't use", 1, 0, 0, groups(map[string]int{discovery.FileGroupLookup: 1}),
			"The address in your file didn't become a result: it had a name that didn't lead to an address HOPS can open. Open the group " +
				"below to see why. If a name should work, check it is spelt right in your file."},
		{"one address that answered without a page", 1, 0, 0, groups(map[string]int{discovery.FileGroupNotPage: 1}),
			"The address in your file didn't become a result: it answered without a page. Open the group below to see why."},
		{"nothing became a result, two groups", 5, 0, 0, groups(map[string]int{discovery.FileGroupNoAnswer: 3, discovery.FileGroupNotPage: 2}),
			"None of the 5 addresses in your file became a result: 3 didn't answer and 2 answered without a page. Open " +
				"each group below to see why. If a site should answer, check it is running and that its address in your " +
				"file is right."},
		{"nothing became a result, three groups", 6, 0, 0, groups(map[string]int{discovery.FileGroupLookup: 1, discovery.FileGroupNoAnswer: 1, discovery.FileGroupNotChecked: 4}),
			"None of the 6 addresses in your file became a result: 1 had a name that didn't lead to an address HOPS can open, 1 didn't " +
				"answer and 4 weren't checked. Open each group below to see why. If a name should work, check it is spelt " +
				"right in your file. If a site should answer, check it is running and that its address in your file is right."},
		{"some results", 12, 3, 0, groups(map[string]int{discovery.FileGroupSamePage: 2, discovery.FileGroupNoAnswer: 7}),
			"Your file had 12 addresses: 3 became results, 2 opened the same page as another address and 7 didn't answer."},
		{"one result, one other group", 2, 1, 0, groups(map[string]int{discovery.FileGroupBehind: 1}),
			"Your file had 2 addresses: 1 became a result and 1 is behind your proxy."},
		{"every address a result", 3, 3, 0, groups(nil),
			"Your file had 3 addresses, and each one became a result."},
		{"the one address a result", 1, 1, 0, groups(nil),
			"Your file had 1 address, and it became a result."},
		{"every group 0 but one", 4, 0, 0, groups(map[string]int{discovery.FileGroupNotRead: 4}),
			"None of the 4 addresses in your file became a result: 4 weren't read. Open the group below to see why."},
		{"over 999 (R30)", 15000, 1500, 0, groups(map[string]int{discovery.FileGroupSamePage: 1000, discovery.FileGroupNoAnswer: 12500}),
			"Your file had 15,000 addresses: 1,500 became results, 1,000 opened the same page as another address and 12,500 didn't answer."},
		{"past the address limit", 1012, 990, 12, groups(map[string]int{discovery.FileGroupNotChecked: 12, discovery.FileGroupNoAnswer: 10}),
			"Your file had 1,012 addresses: 990 became results, 10 didn't answer and 12 weren't checked. HOPS checks at " +
				"most 1,000 addresses from one file, so 12 of them weren't checked: to check " +
				"them, put them in a file of their own and check it on Settings › Discovery › Sites from a file."},
		{"past the address limit, 1 address", 1001, 1000, 1, groups(map[string]int{discovery.FileGroupNotChecked: 1}),
			"Your file had 1,001 addresses: 1,000 became results and 1 wasn't checked. HOPS checks at most 1,000 " +
				"addresses from one file, so 1 of them wasn't checked: to check it, put it in a " +
				"file of its own and check it on Settings › Discovery › Sites from a file."},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := fileCountsWords(c.found, c.rows, c.counts, c.limit)
			if got != c.want {
				t.Errorf("counts line\n%q\nwant\n%q", got, c.want)
			}
			if strings.Contains(got, " 0 ") {
				t.Errorf("a 0 count is named: %q", got)
			}
			plainWords(t, got)
		})
	}
}

// A group whose count isn't known (its addresses couldn't be saved) is still said, as an unknown number, never 0 and
// never left out; the limit's sentence then says no number it doesn't know.
func TestTheCountsLineStillSaysAGroupWhoseCountIsntKnown(t *testing.T) {
	counts := map[string]int{discovery.FileGroupNotRead: 4} // only the upload's own count is known
	got := fileCountsWords(6, 0, counts, 0)
	want := "None of the 6 addresses in your file became a result: an unknown number opened the same page as another address, an " +
		"unknown number are behind your proxy, an unknown number had a name that didn't lead to an address HOPS can open, an unknown " +
		"number didn't answer, an unknown number answered without a page, an unknown number weren't checked and 4 " +
		"weren't read. Open each group below to see why."
	if got != want {
		t.Errorf("unknown groups\n%q\nwant\n%q", got, want)
	}
	got = fileCountsWords(1010, 1000, map[string]int{}, 3)
	want = "Your file had 1,010 addresses: 1,000 became results, an unknown number opened the same page as another address, an " +
		"unknown number are behind your proxy, an unknown number had a name that didn't lead to an address HOPS can open, an unknown " +
		"number didn't answer, an unknown number answered without a page, an unknown number weren't checked and an " +
		"unknown number weren't read. HOPS checks at most 1,000 addresses from one file, so the " +
		"rest weren't checked: to check them, put them in a file of their own and check it on " +
		"Settings › Discovery › Sites from a file."
	if got != want {
		t.Errorf("unknown with the limit\n%q\nwant\n%q", got, want)
	}
}

// The counts line counts the addresses past the address limit from the check's own entries.
func TestTheCountsLineSaysTheAddressLimitFromTheEntries(t *testing.T) {
	ctx := t.Context()
	sink, run := fileCheckFor(t, 2, []FileEntry{
		{Group: discovery.FileGroupNotChecked, Address: "http://b.example.com", Reason: scanfacts.FileAddressLimit},
		{Group: discovery.FileGroupNoAnswer, Address: "http://192.168.1.9", NoAnswer: "refused"},
	})
	_, err := sink.Finish(ctx, run, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)
	got := readLatest(t, sink).File.CountsWords
	want := "None of the 2 addresses in your file became a result: 1 didn't answer and 1 wasn't checked. Open each " +
		"group below to see why. If a site should answer, check it is running and that its address in your file is " +
		"right. HOPS checks at most 1,000 addresses from one file, so 1 of them wasn't " +
		"checked: to check it, put it in a file of its own and check it on Settings › Discovery › Sites from a file."
	if got != want {
		t.Errorf("counts line\n%q\nwant\n%q", got, want)
	}
}

// c1/c2's new reasons, worded from the reader's side (R29).
func TestTheNewReasonsAreWordedForTheAdmin(t *testing.T) {
	for _, c := range []struct {
		e    FileEntry
		want string
	}{
		{FileEntry{Group: discovery.FileGroupLookup, Reason: scanfacts.FileNameBlocked},
			"Its name leads only to kinds of address HOPS never connects to, for safety. If it is one of your own sites, give it an address on your home network."},
		{FileEntry{Group: discovery.FileGroupNotPage, Reason: scanfacts.FileIntoHome},
			"Sends visitors into your home network, which HOPS doesn't follow from an internet site"},
		{FileEntry{Group: discovery.FileGroupNotChecked, Reason: scanfacts.FileAddressLimit},
			"Not checked: past the first 1,000 addresses in your file, the most HOPS checks from one file"},
		{FileEntry{Group: discovery.FileGroupNotChecked, Reason: scanfacts.FileNotChecked},
			"Not checked: the check stopped first"},
	} {
		if got := fileEntryWords(c.e); got != c.want {
			t.Errorf("%s: %q, want %q", c.e.Reason, got, c.want)
		}
		plainWords(t, fileEntryWords(c.e))
	}
}
