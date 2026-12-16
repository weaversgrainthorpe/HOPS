package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Every refusal's log detail names the rule and the value it met (b5f part 10): a save's address another dashboard
// uses, a save over the item limit, and older data over a size limit at an upgrade or an import, in a save's words.

// A save whose address another dashboard has: the detail names the rule, the address and the dashboard using it.
func TestSaveAddressUsedDetail(t *testing.T) {
	db := created(t)
	mustSave(t, db, sample(), 0)
	d := &Dashboard{ID: "x", Name: "X", Path: "/home", Tabs: []*Tab{{ID: "xt", Name: "XT", Items: []*Item{}}}}
	_, err := SaveDashboard(bg, db, d, 0)
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if want := "dashboards.path: one dashboard each (given /home, used by d)"; r.Detail() != want {
		t.Fatalf("detail\n got %q\nwant %q", r.Detail(), want)
	}
}

// A save of more tiles and folders than one dashboard may hold: the detail names the limit and the count reached.
func TestSaveTooManyItemsDetail(t *testing.T) {
	items := make([]*Item, MaxDashboardNodes+1)
	for i := range items {
		items[i] = &Item{ID: fmt.Sprintf("i%d", i), Kind: KindLink, Name: "T", Placement: &Placement{X: 0, Y: i},
			Link: &Link{URL: "https://t.example.com"}}
	}
	d := &Dashboard{ID: "big", Name: "Big", Path: "/big", Tabs: []*Tab{{ID: "t", Name: "Main", Items: items}}}
	var r *Refusal
	if err := CheckDashboard(d); !errors.As(err, &r) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if want := "items: at most 5000 on one dashboard (given 5001)"; r.Detail() != want {
		t.Fatalf("detail\n got %q\nwant %q", r.Detail(), want)
	}
	if !strings.Contains(r.Plain(), "it has more than 5,000 tiles and folders, the most one dashboard can have") {
		t.Fatalf("words: %q", r.Plain())
	}
}

// 3.0/3.1 data over a size limit is refused before its layout is upgraded, with the save's detail: the limit and
// the count reached, never an empty detail.
func TestConvertBoundsRefusalDetail(t *testing.T) {
	tile := func(i int) string {
		return fmt.Sprintf(`{"id": "i%d", "kind": "tile", "name": "T", "url": "https://t.example.com", "placement": {"x": 0, "y": %d, "w": 4, "h": 4}}`, i, i)
	}
	tab := func(id, children string) string {
		return `{"id": "` + id + `", "name": "Main", "root": {"columns": 24, "children": [` + children + `]}}`
	}
	var many, extraTabs []string
	for i := 0; i <= MaxDashboardNodes; i++ {
		many = append(many, tile(i))
	}
	for i := 0; i <= MaxTabs; i++ {
		extraTabs = append(extraTabs, tab(fmt.Sprintf("t%d", i), ""))
	}
	nested := tile(0)
	for i := 0; i < MaxNestingDepth; i++ {
		nested = fmt.Sprintf(`{"id": "f%d", "kind": "folder", "name": "F", "placement": {"x": 0, "y": 0, "w": 4, "h": 4}, "content": {"columns": 24, "children": [%s]}}`, i, nested)
	}
	for _, tc := range []struct{ name, tabs, want string }{
		{"over the tab limit", strings.Join(extraTabs, ", "), "tabs: at most 200 on one dashboard (given 201)"},
		{"over the item limit", tab("t", strings.Join(many, ", ")), "items: at most 5000 on one dashboard (given 5001)"},
		{"folders too deep", tab("t", nested), "items: at most 12 folders deep (given 13)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc configdoc.Obj
			src := `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [{"id": "d", "name": "Home", "path": "/home", "tabs": [` + tc.tabs + `]}]}`
			if err := json.Unmarshal([]byte(src), &doc); err != nil {
				t.Fatal(err)
			}
			_, _, err := CurrentForm(doc)
			var refused *ConvertRefusal
			if !errors.As(err, &refused) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if refused.Detail() != tc.want {
				t.Fatalf("detail\n got %q\nwant %q", refused.Detail(), tc.want)
			}
		})
	}
}
