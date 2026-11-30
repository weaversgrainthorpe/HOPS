package store

import (
	"path/filepath"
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
