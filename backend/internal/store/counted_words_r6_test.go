package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Review 3.6c list r5, R5-5: every count a reader sees agrees with it at 1 (R5-5a) and is in the one number style
// over 999 (R5-5b, tenet 12).
func TestEveryCountInTheseWordsIsRightAtOneAndInTheNumberStyle(t *testing.T) {
	// The file check's summary, the store's twin of discovery's: right at 1, "results" in both twins (the store's words never say "row").
	counts := map[string]int{discovery.FileGroupOtherPath: 1, discovery.FileGroupBehind: 1, discovery.FileGroupPublic: 1,
		discovery.FileGroupLookup: 1, discovery.FileGroupNoAnswer: 1, discovery.FileGroupNotPage: 1,
		discovery.FileGroupNotChecked: 1, discovery.FileGroupNotRead: 1}
	w, _ := warningWordsIn(Warning{Kind: "file-counts"}, warningContext{noun: "check", found: 9, rows: 1, counts: counts})
	for _, want := range []string{"1 became a result", "1 is another path of a result", "1 is behind your proxy", "1 is a public site",
		"1 wasn't checked", "1 wasn't read"} {
		if !strings.Contains(w, want) {
			t.Errorf("file counts at 1: %q lacks %q", w, want)
		}
	}
	if strings.Contains(w, " row") {
		t.Errorf("file counts say rows where the twins say results: %q", w)
	}
	for k := range counts {
		counts[k] = 1500
	}
	w, _ = warningWordsIn(Warning{Kind: "file-counts"}, warningContext{noun: "check", found: 15000, rows: 1500, counts: counts})
	if strings.Contains(w, "1500") || !strings.Contains(w, "15,000 addresses: 1,500 became results, 1,500 are other paths of a result") {
		t.Errorf("file counts over 999: %q", w)
	}

	// The links by name: one result is "it", "that tile" (one wording with discovery's).
	for kind, want := range map[string]string{
		"name-link-not-reverted": "1 result still uses its link by name, although another machine has the same name: HOPS couldn't " +
			"change it back to the address. Change it in the Tile address box.",
		"name-link-added": "1 result was already added as a tile with a link by name that another machine also has. Check that " +
			"tile's link on your dashboard.",
	} {
		if w, _ := warningWords(Warning{Kind: kind, Count: 1}); !strings.HasPrefix(w, want) {
			t.Errorf("%s at 1: %q, want %q", kind, w, want)
		}
		if w, _ := warningWords(Warning{Kind: kind, Count: 1500}); !strings.HasPrefix(w, "1,500 results") {
			t.Errorf("%s at 1,500: %q", kind, w)
		}
	}
	for kind, want := range map[string]string{
		"names-missing": "Some device names may be missing: 1,500 of 2,000 addresses couldn't be looked up.",
		"mdns-partial":  "Some devices that announce themselves (Apple TV, AirPlay, printers) may be missing: HOPS couldn't send 1,500 of its 2,000 questions for them.",
	} {
		if w, _ := warningWords(Warning{Kind: kind, Count: 1500, Total: 2000}); w != want {
			t.Errorf("%s: %q, want %q", kind, w, want)
		}
	}

	// A refusal's "and N more problems".
	c := &checker{more: 1}
	if r, ok := c.err().(*Refusal); !ok || r.Problems[len(r.Problems)-1].Rule != "1 more problem like this" {
		t.Errorf("one more: %+v", c.err())
	}
	c = &checker{more: 1500}
	if r, ok := c.err().(*Refusal); !ok || r.Problems[len(r.Problems)-1].Rule != "1,500 more problems like these" {
		t.Errorf("1,500 more: %+v", c.err())
	}

	// Built-in backgrounds whose size HOPS couldn't read.
	if w := builtInSizesUnread(1); w != "HOPS couldn't read the size of 1 of its built-in backgrounds, so its preview doesn't "+
		"say it. Every background still works" {
		t.Errorf("one unread: %q", w)
	}
	if w := builtInSizesUnread(1500); !strings.Contains(w, "1,500 of its built-in backgrounds, so their previews don't say it") {
		t.Errorf("1,500 unread: %q", w)
	}
}
