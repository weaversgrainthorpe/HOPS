package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// eachReleaseFixture runs set over every dashboard of every fixture of a released form (and the Sample), in
// today's 3.2 form, then check over what was converted.
func eachReleaseFixture(t *testing.T, set func(i int, d configdoc.Obj), check func(t *testing.T, got *converted, ids []string)) {
	for _, name := range convertFixtures {
		t.Run(filepath.Base(name), func(t *testing.T) {
			doc, _, err := CurrentForm(rawFixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			list, _ := doc["dashboards"].([]any)
			if len(list) == 0 {
				t.Fatal("the fixture has no dashboards")
			}
			var ids []string
			for i, x := range list {
				d, _ := x.(configdoc.Obj)
				set(i, d)
				ids = append(ids, str(d, "id"))
			}
			check(t, mustConvert(t, doc, nil), ids)
		})
	}
}

// The header's left side (owner, 2026-11-30: "Keep it"): switched off it stays off ("none", its text listed as
// hidden); its own text is "own"; neither, the HOPS logo (absent). Every released form.
func TestConvertHeaderLeftSideEveryRelease(t *testing.T) {
	eachReleaseFixture(t, func(i int, d configdoc.Obj) {
		switch i % 3 {
		case 0:
			d["header"] = configdoc.Obj{"showLeft": false, "leftText": "Gone"}
		case 1:
			d["header"] = configdoc.Obj{"leftText": "Ours"}
		default:
			d["header"] = configdoc.Obj{"showLeft": true}
		}
	}, func(t *testing.T, got *converted, ids []string) {
		for i, id := range ids {
			h := got.trees[id].Dashboard.Header
			want := [3]Header{{Left: "none"}, {Left: "own", LeftText: "Ours"}, {}}[i%3]
			if h.Left != want.Left || h.LeftText != want.LeftText {
				t.Errorf("dashboard %s: header %+v, want %+v", id, h, want)
			}
			if i%3 == 0 {
				if c := changeOf(t, got, id, "leftText"); c.Kind != ChangeHidden || c.Old != "Gone" {
					t.Errorf("dashboard %s: the hidden left text listed as %+v", id, c)
				}
			}
		}
	})
}

// A colour background (converter audit B1 and B2, every released form): its overlay showed, so it is kept
// (owner, 2026-11-30: "Allow it, with sliders"), while its fit is listed as hidden; one with no colour showed
// dark slate, so that colour is chosen, with its opacity, and listed. On a dashboard and on its first tab.
func TestConvertColourBackgroundEveryRelease(t *testing.T) {
	tabIDs := map[string]string{}
	eachReleaseFixture(t, func(i int, d configdoc.Obj) {
		if i%2 == 0 {
			d["background"] = configdoc.Obj{"type": "color", "value": "#123456", "overlayOpacity": 0.3, "overlayBlur": float64(2), "fit": "cover"}
		} else {
			d["background"] = configdoc.Obj{"type": "color", "opacity": 0.5}
		}
		tabs, _ := d["tabs"].([]any)
		if len(tabs) > 0 {
			tab, _ := tabs[0].(configdoc.Obj)
			tab["background"] = configdoc.Obj{"type": "color", "value": ""}
			tabIDs[str(d, "id")] = str(tab, "id")
		}
	}, func(t *testing.T, got *converted, ids []string) {
		for i, id := range ids {
			d := got.trees[id].Dashboard
			b := d.Background
			if b == nil || b.Kind != BackgroundColour {
				t.Fatalf("dashboard %s: background %+v, want a colour", id, b)
			}
			if i%2 == 0 {
				if b.Color != "#123456" || b.OverlayOpacity == nil || *b.OverlayOpacity != 0.3 || b.OverlayBlur == nil ||
					*b.OverlayBlur != 2 || b.Fit != "" {
					t.Errorf("dashboard %s: %+v, want the colour with its overlay 0.3 and 2, no fit", id, b)
				}
				if c := changeOf(t, got, id, "fit"); c.Kind != ChangeHidden || c.Reason != reasonColourNoFit {
					t.Errorf("dashboard %s: fit listed as %+v", id, c)
				}
				for _, f := range []string{"overlayOpacity", "overlayBlur"} {
					for _, c := range got.conv.Changes {
						if c.ID == id && c.Field == f {
							t.Errorf("dashboard %s: its %s, kept, is listed: %s", id, f, c.Words())
						}
					}
				}
				continue
			}
			if b.Color != colourShownForNone || b.Opacity == nil || *b.Opacity != 0.5 {
				t.Errorf("dashboard %s: %+v, want dark slate at 0.5", id, b)
			}
			if c := changeOf(t, got, id, "value"); c.Kind != ChangeColourWritten || c.Reason != reasonColourFilled ||
				!strings.Contains(c.Words(), "the dashboard's background had no colour chosen, so HOPS showed dark slate. That colour is now chosen") {
				t.Errorf("dashboard %s: the filled colour listed as %+v (%s)", id, c, c.Words())
			}
		}
		for _, id := range ids {
			tid, ok := tabIDs[id]
			if !ok {
				continue
			}
			for _, tab := range got.trees[id].Dashboard.Tabs {
				if tab.ID == tid && (tab.Background == nil || tab.Background.Color != colourShownForNone) {
					t.Errorf("dashboard %s tab %s: background %+v, want dark slate", id, tid, tab.Background)
				}
			}
			if c := changeOf(t, got, tid, "value"); c.Reason != reasonColourFilled {
				t.Errorf("tab %s: %+v", tid, c)
			}
		}
	})
}
