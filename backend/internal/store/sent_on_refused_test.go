package store

import (
	"context"
	"io"
	"strings"
	"testing"
)

// Task 5.A4c: a picture from a website that sent HOPS on to a kind of address HOPS never connects to is listed as that
// (the website sent HOPS on), never as the picture's own address being that kind: on the upgrade's and an import's
// list and on Settings › Database › Removed pictures. A picture at such an address itself keeps its words.
const (
	sentOnOne     = "the website sent HOPS on to a kind of address HOPS never connects to, for safety"
	sentOnSeveral = "the websites sent HOPS on to a kind of address HOPS never connects to, for safety"
)

func TestAPictureWhoseWebsiteSentHOPSOnIsListedAsThat(t *testing.T) {
	if got := RemovalWhy(removalRefusedRedirect); got != sentOnOne {
		t.Errorf("Removed pictures' why: %q, want %q", got, sentOnOne)
	}
	if got := RemovalWhy(removalRefused); got != refusedWords {
		t.Errorf("an address HOPS never connects to itself: %q, want %q", got, refusedWords)
	}
	tile := Change{Kind: ChangeOutsideRemoved, Place: tilePlace, Field: "icon", Reason: removalRefusedRedirect, ShowsNow: reasonGenericIcon}
	if w := pageLine(tile); !strings.Contains(w, "HOPS couldn't copy it ("+sentOnOne+")") || strings.Contains(w, refusedWords) {
		t.Errorf("a tile's line: %q", w)
	}
	list := Change{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "router", Reason: removalRefusedRedirect}
	if w := pageLine(list); !strings.Contains(w, "HOPS couldn't copy it ("+sentOnOne+")") {
		t.Errorf("an icon's line: %q", w)
	}
	two := []Change{
		{Kind: ChangeOutsideRemoved, Place: tabBackground, ID: "t1", Field: "images", Reason: removalRefusedRedirect, ShowsNow: reasonSlideGone},
		{Kind: ChangeOutsideRemoved, Place: tabBackground, ID: "t1", Field: "images", Reason: removalRefusedRedirect, ShowsNow: reasonSlideGone},
	}
	if items := alikeAsOne(two); len(items) != 1 || !strings.Contains(sentenceOf(items[0].Words), "("+sentOnSeveral+")") {
		t.Errorf("2 pictures of one slideshow: %v", items)
	}
}

// Task 5.A4c: the fetch's "refused-redirect" is kept as the picture's reason (never folded into "other").
func TestTheCopyKeepsARefusedRedirectAsItsReason(t *testing.T) {
	fetch := func(context.Context, string, io.Writer) error {
		return &FetchFailed{Reason: "refused-redirect", Detail: "sent on to 169.254.169.254"}
	}
	_, fail := fetchInto(context.Background(), t.TempDir(), "icons", "https://pictures.example.com/a.png", fetch)
	if fail == nil || fail.Reason != removalRefusedRedirect {
		t.Errorf("got %+v, want reason %q", fail, removalRefusedRedirect)
	}
}
