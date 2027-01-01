package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c c2: the file check's new reasons (E3 an internet site's redirect into your home network, E4 the
// per-file site limit, the dev test build's "only this computer") are kept in their groups and worded.
func TestFileCheckLimitAndRedirectReasonsWorded(t *testing.T) {
	for _, tc := range []struct {
		group, reason, want string
	}{
		{discovery.FileGroupNotChecked, scanfacts.FileAddressLimit, "Not checked: past the first 1,000 addresses in your file, the most HOPS checks from one file"},
		{discovery.FileGroupNotChecked, scanfacts.FileTestBuildOnly, "This test build of HOPS opens only addresses on this computer"},
		{discovery.FileGroupNotPage, scanfacts.FileTestBuildOnly, "This test build of HOPS opens only addresses on this computer"},
		{discovery.FileGroupNotPage, scanfacts.FileIntoHome, "Sends visitors into your home network, which HOPS doesn't follow from an internet site"},
	} {
		e := FileEntry{Group: tc.group, Address: "https://example.com", Reason: tc.reason}
		if !fileEntryOK(e) {
			t.Errorf("%s in %s: refused", tc.reason, tc.group)
		}
		if got := fileEntryWords(e); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.reason, got, tc.want)
		}
	}
}

// Owner 2026-12-13: an address that opens the same page as another address of the file shares that one's result,
// and says so (R29: what happened to it, in the reader's words; nothing to do).
func TestFileCheckSamePageReasonWorded(t *testing.T) {
	e := FileEntry{Group: discovery.FileGroupSamePage, Address: "http://192.168.1.10", Reason: scanfacts.FileSamePage,
		Link: "http://192.168.1.10/photos"}
	if !fileEntryOK(e) {
		t.Fatal("refused")
	}
	want := "Opens the same page as \"http://192.168.1.10/photos\", so they share one result."
	if got := fileEntryWords(e); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	for _, w := range []string{"path", "address box", "Not checked"} {
		if strings.Contains(fileEntryWords(e), w) {
			t.Errorf("says %q", w)
		}
	}
}
