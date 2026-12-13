package api

import (
	"net/http"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7c d2: a favourites file whose only favourite is a bookmarklet has no address to check, but still starts a
// check, so the bookmarklet is listed with why (once, by its title) rather than "No addresses found in this file."
// Its code is never read: no location.href, l.href or the address inside it.
func TestAFavouritesFileOfOnlyABookmarkletListsIt(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n<DL><p>\n"+
		`<DT><A HREF="javascript:(function(){var l=location;l.href='https://share.example.com/?u='+location.href})()">Send to Share</A>`+"\n</DL>\n")
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	if upload, _ := out["upload"].(map[string]any); upload["found"] != float64(1) {
		t.Errorf("upload: %v", out["upload"])
	}
	waitCheckEnded(t, r, &tables)
	scan := latestRead(t, c)
	entries, _ := scan["fileEntries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries %v", scan["fileEntries"])
	}
	e := entries[0].(map[string]any)
	if e["group"] != discovery.FileGroupNotChecked || e["address"] != `"Send to Share"` || e["reason"] != scanfacts.FileFavouriteScript ||
		e["words"] != "A favourite that runs a script, not a website, so there's nothing to make a tile of." {
		t.Errorf("entry %v", e)
	}
}
