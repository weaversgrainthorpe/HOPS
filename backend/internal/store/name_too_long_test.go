package store

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.9 b13d (controller): HOPS 2 had no limit on a dashboard's or a tab's name, and 3.0's and 3.1's upgrades from
// HOPS 2 (and 3.0's import of a HOPS 2 file) kept such names whole, so data from any released HOPS can hold one longer
// than HOPS now allows (MaxDashboardNameRunes). The start-up upgrade keeps it whole, never shortened, and lists it: which
// dashboard (and tab), that its name is longer than HOPS now allows, that it was kept as it was, and to shorten it
// before the next change of that dashboard, with where.

// longNamed is the made-up 2.2.1-, 3.0- or 3.1-form document docFile with its first dashboard's name dash and its
// first tab's name tab.
func longNamed(t *testing.T, docFile, dash, tab string) configdoc.Obj {
	t.Helper()
	doc := rawFixture(t, docFile)
	ds, _ := doc["dashboards"].([]any)
	d, _ := ds[0].(configdoc.Obj)
	d["name"] = dash
	tabs, _ := d["tabs"].([]any)
	tabs[0].(configdoc.Obj)["name"] = tab
	return doc
}

func TestUpgradeKeepsANameTooLongAndSaysSo(t *testing.T) {
	shortBudget(t)
	dash := strings.Repeat("Living room lights ", 12) + "and the rest" // 240 characters
	tab := strings.Repeat("é", 230)
	if utf8.RuneCountInString(dash) <= MaxDashboardNameRunes || utf8.RuneCountInString(tab) <= MaxDashboardNameRunes {
		t.Fatal("the fixture's names fit")
	}
	for _, r := range upgradeReleases {
		if r.form == OldHOPS32Dev {
			continue // never released
		}
		t.Run(r.file, func(t *testing.T) {
			in := oldInstall(t, r.file, "")
			doc := longNamed(t, r.doc, dash, tab)
			raw := configRow(t, doc)
			if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, raw); err != nil {
				t.Fatal(err)
			}
			in.mustUpgrade()
			// Kept whole.
			wantRows(t, in.db, `SELECT count(*) FROM dashboards WHERE name = '`+dash+`'`, "1")
			wantRows(t, in.db, `SELECT count(*) FROM tabs WHERE name = '`+tab+`'`, "1")
			// Listed, one line each, as lines to look at.
			short := dash[:57] + "…"
			wantDash := `Dashboard "` + short + `": its name is longer than 200 characters, the most HOPS now allows; it was ` +
				`kept as it was. Before you next change the dashboard, shorten the dashboard's name, or HOPS won't save ` +
				`the change. To shorten it: open the dashboard, click the pencil in the top bar, then Dashboard in the bar ` +
				`at the bottom, and change Dashboard name to 200 characters or fewer`
			wantTab := `Dashboard "` + short + `", tab "` + strings.Repeat("é", 57) + `…": its name is longer than 200 ` +
				`characters, the most HOPS now allows; it was kept as it was. Before you next change the dashboard, shorten the ` +
				`tab's name, or HOPS won't save the change. To shorten it: open the dashboard, click the pencil in the top ` +
				`bar, then the pencil next to the tab's name, and change Name to 200 characters or fewer`
			found := map[string]bool{}
			for _, l := range listingLines(t, in.db) {
				switch l.Words {
				case wantDash, wantTab:
					found[l.Words] = true
					if !l.LookAt {
						t.Errorf("a line that asks something is not one to look at: %q", l.Words)
					}
				}
			}
			if !found[wantDash] || !found[wantTab] {
				t.Fatalf("the long names aren't listed as wanted:\n%s", strings.Join(listing(t, in.db), "\n"))
			}
		})
	}
}

// A name that fits, 200 characters exactly, is not listed.
func TestUpgradeNameOfTheMostAllowedIsNotListed(t *testing.T) {
	shortBudget(t)
	r := upgradeReleases[0]
	in := oldInstall(t, r.file, "")
	doc := longNamed(t, r.doc, strings.Repeat("d", MaxDashboardNameRunes), strings.Repeat("é", MaxDashboardNameRunes))
	if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, configRow(t, doc)); err != nil {
		t.Fatal(err)
	}
	in.mustUpgrade()
	for _, c := range storedChanges(t, in.db) {
		if c.Kind == ChangeNameTooLong {
			t.Fatalf("a name that fits is listed: %q", c.Words())
		}
	}
}

// configRow is doc as the config row holds it.
func configRow(t *testing.T, doc configdoc.Obj) string {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
