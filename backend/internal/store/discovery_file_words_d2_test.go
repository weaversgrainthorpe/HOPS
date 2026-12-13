package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d2: a name the name server says doesn't exist and a name HOPS got no answer about are worded apart, each
// with what to do.
func TestFileNameNotFoundAndNoAnswerAreWordedApart(t *testing.T) {
	nf := fileEntryWords(FileEntry{Group: discovery.FileGroupLookup, Address: "http://gone.example.com", Reason: scanfacts.FileNameNotFound})
	na := fileEntryWords(FileEntry{Group: discovery.FileGroupLookup, Address: "http://slow.example.com", Reason: scanfacts.FileLookupFailed})
	if nf != discovery.NameNotFoundText || na != discovery.LookupFailedText || nf == na {
		t.Errorf("no such name %q, no answer %q", nf, na)
	}
}
