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
	if got := RemovalWhy(removalRefusedRedirect, "https://pictures.example.com/a.png"); got != sentOnOne {
		t.Errorf("Removed pictures' why: %q, want %q", got, sentOnOne)
	}
	if got := RemovalWhy(removalRefused, "https://pictures.example.com/a.png"); got != refusedWords {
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

// Task 9.13s, R13s-3: a picture whose reason only the log has (its site's certificate was refused) says where to read
// it, in the upgrade's and restore's lines and in Removed pictures, for one and for several.
func TestAPictureWithItsReasonInTheLogSaysWhereToRead(t *testing.T) {
	const inLogs = "(Settings › Logs has the technical reason, until HOPS next restarts)"
	if got, want := RemovalWhy(removalOther, "https://pictures.example.com/a.png"), "HOPS couldn't copy it. Settings › Logs has the technical reason, until HOPS next restarts"; got != want {
		t.Errorf("Removed pictures: %q, want %q", got, want)
	}
	tile := Change{Kind: ChangeOutsideRemoved, Place: Place{Kind: KindLink, Dashboard: "Home", Tab: "Apps", Name: "NAS"}, Field: "iconUrl", Reason: removalOther}
	list := Change{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "Mine", New: "https://pictures.example.com/a.png", Reason: removalOther}
	for _, c := range []Change{tile, list} {
		if w := pageLine(c); !strings.Contains(w, "HOPS couldn't copy it "+inLogs+", so it was removed") {
			t.Errorf("a line: %q", w)
		}
	}
	slide := Change{Kind: ChangeOutsideRemoved, Place: Place{Kind: "tab", Dashboard: "Home", Tab: "Apps"}, ID: "t1", Field: "images", Reason: removalOther, ShowsNow: reasonSlideGone}
	if items := alikeAsOne([]Change{slide, slide}); len(items) != 1 || !strings.Contains(sentenceOf(items[0].Words), "HOPS couldn't copy them "+inLogs+", so they were removed") {
		t.Errorf("2 pictures of one slideshow: %v", items)
	}
}
