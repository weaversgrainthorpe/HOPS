package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 1 of phase 2.1: the findings whose test needs what the fixes added (Change as facts, the one
// transaction). Against 9b79bc25 these don't build (Place, Reason and ConvertAndSave are new).

// I8 (item 5a): a Change is facts only. Its kind, field and reason are keys (no sentence), its place holds
// names from the data, and every reason has its words; the words come from WordsFor when shown.
func TestRound1ChangesAreFacts(t *testing.T) {
	for _, name := range convertFixtures {
		got, err := convertFixture(t, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range got.conv.Changes {
			for _, key := range []string{c.Kind, c.Field, c.Reason} {
				if strings.ContainsAny(key, " ,;") {
					t.Errorf("%s: %q is a sentence, not a key: %+v", name, key, c)
				}
			}
			if c.Reason != "" {
				if _, ok := changeReasonWords[c.Reason]; !ok && c.Reason != reasonNotAPicture && c.Reason != reasonUnreadable &&
					c.Reason != reasonTooBig && c.Reason != reasonOpacityCarried && c.Reason != reasonOwnOpacityKept &&
					c.Reason != reasonHasOwnColour && c.Reason != reasonNoAddress && c.Reason != reasonAddressTaken &&
					c.Reason != reasonAddressTakenAgain && c.Reason != reasonAddressUnusable {
					t.Errorf("%s: reason %q has no words", name, c.Reason)
				}
			}
			// The place's names are the data's names: none of them is a made-up phrase.
			b, _ := json.Marshal(c.Place)
			if strings.Contains(string(b), "the dashboard") || strings.Contains(string(b), " tab of ") {
				t.Errorf("%s: a sentence in the place: %s", name, b)
			}
		}
	}
	// A wording change reaches an old listing: the same stored fact, worded again, follows the words.
	c := Change{Kind: ChangeHidden, Place: Place{Kind: KindNote, Name: "N", Dashboard: "D", Tab: "T"}, Field: "iconOpacity", Reason: reasonNoIconToShow, Old: 0.5}
	stored, _ := json.Marshal(c)
	var back Change
	if err := json.Unmarshal(stored, &back); err != nil {
		t.Fatal(err)
	}
	if back.Words() != c.Words() || !strings.Contains(back.Words(), `Dashboard "D", tab "T": the note "N" had its icon opacity saved, though it never showed`) {
		t.Fatalf("%q", back.Words())
	}
}

// I9: the pictures and every dashboard go in one transaction: a later dashboard refused (two tiles in one place)
// leaves no row of the earlier one and no picture file.
func TestRound1ConvertAndSaveIsOneTransaction(t *testing.T) {
	doc := doc3(t, link("a", "0", `"iconUrl": "/icons/one.png"`), "")
	second := configdoc2(t, `{"id": "d2", "name": "Two", "path": "/two", "tabs": [{"id": "t2", "name": "T2", "root": {"columns": 48,
		"children": [{"id": "s", "kind": "tile", "type": "link", "name": "S", "url": "http://192.168.1.2/",
		"placement": {"x": 0, "y": 0, "w": 4, "h": 4}}, {"id": "s2", "kind": "tile", "type": "link", "name": "S2",
		"url": "http://192.168.1.3/", "placement": {"x": 0, "y": 0, "w": 4, "h": 4}}]}}]}`)
	doc["dashboards"] = append(doc["dashboards"].([]any), second)
	db := created(t)
	before := dump(t, db)
	old := &dirPictures{dir: t.TempDir()}
	old.put(t, "/icons/one.png", pngBytes("one"))
	pics := NewPictures(filepath.Join(t.TempDir(), "pictures"))
	err := pics.WithPictures(context.Background(), db, func(tx *sql.Tx, add *Adder) error {
		_, _, err := ConvertAndSave(context.Background(), tx, add, doc, old)
		return err
	})
	if err == nil {
		t.Fatal("converted; want the second dashboard (two tiles in one place) refused")
	}
	if dump(t, db) != before {
		t.Fatal("rows were left behind")
	}
	if f := filesIn(t, pics.Dir()); len(f) != 0 {
		t.Fatalf("picture files left behind: %v", f)
	}
}

func configdoc2(t *testing.T, src string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(src), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// I7: the HOPS 2 conversion's closing layout upgrade is listed. No valid HOPS 2 data makes that report
// say anything (its groups hold no folders; a 2.x leftover on a group fails HOPS 2's own verifier), so
// the test gives the HOPS 2 step (through its nil seam, v2LayoutForTest) the report of a real layout-2 document (the Showcase export, whose
// upgrade closes 6 inner folders) and checks the HOPS 2 path lists it.
func TestRound1V2LayoutUpgradeListed(t *testing.T) {
	up, lu, err := configdoc.UpgradeLayout(rawFixture(t, "configdoc/testdata/v3_showcase_export.json"))
	if err != nil || lu.InnerFoldersClosed == 0 {
		t.Fatalf("the layout-2 document must make the upgrade report something: %+v %v", lu, err)
	}
	_ = up
	t.Cleanup(func() { v2LayoutForTest = nil })
	v2LayoutForTest = func(configdoc.LayoutUpgrade) configdoc.LayoutUpgrade { return lu }
	_, changes, err := CurrentForm(rawFixture(t, "configdoc/testdata/v2_basic.json")) // real HOPS 2 data
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range changes {
		if c.Kind == ChangeInnerClosed {
			n += c.Count
		}
	}
	if n != lu.InnerFoldersClosed {
		t.Fatalf("%d inner folders closed listed by the HOPS 2 path, want %d", n, lu.InnerFoldersClosed)
	}
}

// M8: the meaning test excuses a difference only with a change that names that value: an opacity that
// changed is not excused by the folder colour change unless that change says it carried the opacity.
func TestRound1MeaningNeedsTheValuesOwnChange(t *testing.T) {
	m := &meaning{t: t, listed: map[string]map[string][]Change{"f": {"background": {
		{Kind: ChangeFolderColour, ID: "f", Field: "background", Reason: reasonOwnOpacityKept}}}}, used: map[string]bool{}}
	m.same("f", "opacity", 0.3, 0.5, "opacity", "background:"+reasonOpacityCarried)
	if len(m.bad) != 1 {
		t.Fatalf("an opacity changed by a change that kept it was excused: %v", m.bad)
	}
	m.listed["f"]["background"][0].Reason = reasonOpacityCarried
	m.bad = nil
	m.same("f", "opacity", nil, 0.5, "opacity", "background:"+reasonOpacityCarried)
	if len(m.bad) != 0 {
		t.Fatalf("a carried opacity wasn't excused: %v", m.bad)
	}
}
