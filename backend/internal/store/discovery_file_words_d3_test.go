package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d3: a copy of an address is listed with what happened to its first time. Under Behind your proxy the
// column is "The name its row uses", so the copy says that name, as its first time does, and that the file has the
// address more than once; in a group whose column is Why, the copy says only that.
func TestAFileCopyBehindYourProxySaysItsRowsName(t *testing.T) {
	first := fileEntryWords(FileEntry{Group: discovery.FileGroupBehind, Address: "192.168.1.30:8003", Name: "sonarr.home.example"})
	if first != "sonarr.home.example" {
		t.Fatalf("first time: %q", first)
	}
	copyWords := fileEntryWords(FileEntry{Group: discovery.FileGroupBehind, Address: "192.168.1.30:8003", Name: "sonarr.home.example",
		Reason: scanfacts.FileCopy})
	if want := "sonarr.home.example (" + discovery.FileCopyText + ")"; copyWords != want {
		t.Errorf("copy under Behind your proxy: %q, want %q", copyWords, want)
	}
	other := fileEntryWords(FileEntry{Group: discovery.FileGroupNoAnswer, Address: "192.168.1.22:6379", NoAnswer: scanfacts.NoAnswerBadPort,
		Reason: scanfacts.FileCopy})
	if other != discovery.FileCopyText {
		t.Errorf("copy under Didn't answer: %q", other)
	}
	if discovery.FileCopyText != "Your file has this address more than once. HOPS treated them as one." {
		t.Errorf("copy words: %q", discovery.FileCopyText)
	}
}
