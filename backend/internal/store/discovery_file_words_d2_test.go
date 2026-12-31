package store

import (
	"strings"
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

// A favourite that isn't a website says what it is, from the reader's side, and that there's nothing to make a tile
// of (or how to make one); a favourite of another kind names how its address starts. Every one is a sentence.
func TestFavouritesThatArentWebsitesAreWorded(t *testing.T) {
	seen := map[string]bool{}
	for _, why := range []string{scanfacts.FileFavouriteScript, scanfacts.FileFavouriteList, scanfacts.FileFavouriteBrowser,
		scanfacts.FileFavouriteFile, scanfacts.FileFavouriteOther, scanfacts.FileFavouriteEmpty, scanfacts.FileFavouriteUnreadable} {
		e := FileEntry{Group: discovery.FileGroupNotChecked, Address: "a favourite", Reason: why}
		if why == scanfacts.FileFavouriteOther {
			e.Target = "mailto:"
		}
		w := fileEntryWords(e)
		if !fileEntryOK(e) || seen[w] || !strings.HasSuffix(w, ".") || strings.Contains(w, "recognise") || strings.Contains(w, "javascript") {
			t.Errorf("%s: %q (ok %v)", why, w, fileEntryOK(e))
		}
		seen[w] = true
	}
	if w := fileEntryWords(FileEntry{Group: discovery.FileGroupNotChecked, Address: "a favourite", Reason: scanfacts.FileFavouriteOther, Target: "ssh:"}); !strings.Contains(w, `"ssh:"`) {
		t.Errorf("other: %q", w)
	}
	if w := fileEntryWords(FileEntry{Reason: scanfacts.FileFavouriteScript}); w != "A favourite that runs a script, not a website, so there's nothing to make a tile of." {
		t.Errorf("script: %q", w)
	}
}

// Task 9.11, A11-01: an address HOPS couldn't read in a file that isn't a favourites file is said as an address.
func TestFileEntryWordsAnAddressThatIsntAFavourite(t *testing.T) {
	w := fileEntryWords(FileEntry{Group: discovery.FileGroupNotChecked, Address: "nas.lan:99999", Reason: scanfacts.FileFavouriteUnreadable})
	if strings.Contains(w, "favourite") || !strings.Contains(w, "in your file") {
		t.Errorf("%q", w)
	}
	for _, name := range []string{`"NAS"`, "a favourite"} {
		w := fileEntryWords(FileEntry{Group: discovery.FileGroupNotChecked, Address: name, Reason: scanfacts.FileFavouriteUnreadable})
		if !strings.Contains(w, "this favourite's address") {
			t.Errorf("%s: %q", name, w)
		}
	}
}

// Task 9.11, A11-d3: a range of addresses in a file is said as one, naming the part that makes it so.
func TestFileEntryWordsARange(t *testing.T) {
	w := fileEntryWords(FileEntry{Group: discovery.FileGroupNotChecked, Address: "192.168.1.0/24", Reason: scanfacts.FileFavouriteUnreadable})
	if !strings.HasPrefix(w, "The /24 at its end makes this a range of addresses, not one site") || strings.Contains(w, "couldn't read") {
		t.Errorf("%q", w)
	}
	// A favourite's title may hold a "/".
	if w := fileEntryWords(FileEntry{Group: discovery.FileGroupNotChecked, Address: `"TV/Radio"`, Reason: scanfacts.FileFavouriteUnreadable}); !strings.Contains(w, "this favourite's address") {
		t.Errorf("%q", w)
	}
}
