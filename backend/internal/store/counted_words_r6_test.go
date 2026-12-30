package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Review 3.6c list r5, R5-5: every count a reader sees agrees with it at 1 (R5-5a) and is in the one number style
// over 999 (R5-5b, tenet 12).
func TestEveryCountInTheseWordsIsRightAtOneAndInTheNumberStyle(t *testing.T) {
	// The file check's counts line (phase 3.7b, b5): right at 1, "results" (the store's words never say "row").
	counts := map[string]int{discovery.FileGroupSamePage: 1, discovery.FileGroupBehind: 1, discovery.FileGroupLookup: 1, discovery.FileGroupNoAnswer: 1, discovery.FileGroupNotPage: 1,
		discovery.FileGroupNotChecked: 1, discovery.FileGroupNotRead: 1}
	w := fileCountsWords(8, 1, counts, 0)
	for _, want := range []string{"1 became a result", "1 opened the same page as another address", "1 is behind your proxy",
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
	w = fileCountsWords(15000, 1500, counts, 0)
	if strings.Contains(w, "1500") || !strings.Contains(w, "15,000 addresses: 1,500 became results, 1,500 opened the same page as another address") {
		t.Errorf("file counts over 999: %q", w)
	}

	// The links by name: one result is "it", "that tile" (one wording with discovery's).
	for kind, want := range map[string]string{
		"name-link-not-reverted": "1 result still uses its link by name, although another machine has the same name: HOPS couldn't " +
			"change it back to the address. Change it under Tile address.",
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
		"ssdp-partial":  "Some smart TVs and media players may be missing: HOPS couldn't send 1,500 of its 2,000 questions for them.",
		"ssdp-capped":   "Some smart TVs and media players may be missing: more than 1,500 devices answered, and HOPS asks only the first 1,500 what they are.",
		"snmp-not-asked": "Printers, switches and UPSes may be missing: HOPS ran out of time before it had asked 1,500 of the 2,000 addresses. " +
			"To ask them all, click New scan on Settings › Discovery and scan a smaller range.",
		"ssdp-unread": "Some smart TVs and media players may be missing: 2,000 devices answered, but 1,500 of them didn't say what they are in a " +
			"way HOPS can read. If one you want isn't in the results, add its tile yourself while editing a dashboard.",
	} {
		if w, _ := warningWords(Warning{Kind: kind, Count: 1500, Total: 2000}); w != want {
			t.Errorf("%s: %q, want %q", kind, w, want)
		}
	}

	// One device is "it" (Task 9.13, A13-04).
	for w, want := range map[Warning]string{
		{Kind: "ssdp-unread", Count: 1, Total: 7}: "7 devices answered, but 1 of them didn't say what it is in a way HOPS can read. If one",
		{Kind: "ssdp-unread", Count: 1, Total: 1}: "1 device answered, but it didn't say what it is in a way HOPS can read. If one",
	} {
		if got, _ := warningWords(w); !strings.Contains(got, "may be missing: "+want) {
			t.Errorf("%+v: %q, want %q", w, got, want)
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

// Review 3.6c list r5, R5-5b (tenet 12), for an import's settings HOPS doesn't know, after it and in its preview, on the
// tables (was the api's TestTheseCountsAreInTheOneNumberStyle on the old copy's unknownFieldsText; phase 3.9 b12c; the
// "and N more" tail of a list of them is converters' TestTheImportNotesCountInTheOneNumberStyle, keyListN).
func TestUnknownSettingsCountIsInTheOneNumberStyle(t *testing.T) {
	tab := Place{Dashboard: "Home", Tab: "Main", Kind: PlaceTab, Name: "Main"}
	for _, before := range []bool{false, true} {
		w := unknownFieldWords(Change{Place: tab, beforeImport: before}, 1500)
		if !strings.Contains(w, "1,500 settings saved that HOPS doesn't know") || strings.Contains(w, "1500") {
			t.Errorf("preview %v: %q", before, w)
		}
	}
}
