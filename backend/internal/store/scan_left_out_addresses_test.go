package store

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The addresses left out of a file because a user name or password may stand beside them are listed as one line that
// says how many they are, and each one is counted (Task 9.09, R09-4 and R09-6).
func TestTheAddressesLeftOutAreCountedInOneLine(t *testing.T) {
	const why = " here, because a user name or password may stand beside "
	const then = ". If one of your sites is missing from the results, add its tile yourself while editing a dashboard."
	leftOut := FileEntry{Group: discovery.FileGroupNotChecked, Address: discovery.UnnamedAddress, Reason: scanfacts.FileFavouriteUnreadable}
	wrong := FileEntry{Group: discovery.FileGroupNotChecked, Address: "nas.lan:99999", Reason: scanfacts.FileFavouriteUnreadable}
	for _, c := range []struct {
		entries               []FileEntry
		address, words, count string
	}{
		{[]FileEntry{leftOut}, "an address", "HOPS left out 1 address" + why + "it" + then,
			"The address in your file didn't become a result: it wasn't checked. Open the group below to see why."},
		{[]FileEntry{leftOut, wrong, leftOut, leftOut}, "3 addresses", "HOPS left out 3 addresses" + why + "them" + then,
			"None of the 4 addresses in your file became a result: 4 weren't checked. Open the group below to see why."},
	} {
		sink, run := fileCheckFor(t, len(c.entries), c.entries)
		_, err := sink.Finish(context.Background(), run, ScanEnd{State: discovery.StateComplete, At: 200})
		must(t, err)
		got := readLatest(t, sink)
		if len(got.FileEntries) != min(2, len(c.entries)) || got.FileEntries[0].Address != c.address || got.FileEntries[0].Words != c.words {
			t.Errorf("%d addresses: listed %+v", len(c.entries), got.FileEntries)
		}
		if n := got.FileGroupCounts[discovery.FileGroupNotChecked]; n != len(c.entries) || got.File.CountsWords != c.count {
			t.Errorf("%d addresses: %d not checked: %s", len(c.entries), n, got.File.CountsWords)
		}
		plainWords(t, got.FileEntries[0].Words)
	}
}
