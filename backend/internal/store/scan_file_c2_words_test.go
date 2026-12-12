package store

import (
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
		{discovery.FileGroupNotChecked, scanfacts.FileSiteLimit, "Not checked: past the first 1,000 sites in your file, the most HOPS checks from one file"},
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
