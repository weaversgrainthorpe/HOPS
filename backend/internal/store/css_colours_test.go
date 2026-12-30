package store

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Background › Colour was a free text box drawn as CSS in every release, so a colour's name, rgb() and an 8-digit code
// worked there: the upgrade and an import keep them, as HOPS's one code (Task 9.02, A02-2).
func TestConvertCSSColours(t *testing.T) {
	for in, want := range map[string]string{
		"black": "#000000", " Navy ": "#000080", "RebeccaPurple": "#663399", "lightgoldenrodyellow": "#fafad2",
		"rgb(20,30,40)": "#141e28", "RGB( 20 30 40 )": "#141e28", "rgb(100%, 50%, 0%)": "#ff8000", "rgb(300, 0, 0)": "#ff0000",
		"rgba(20, 30, 40, 1)": "#141e28", "rgb(20 30 40 / 100%)": "#141e28", "#1E293Bff": "#1e293b", "#abcf": "#aabbcc",
		"#ABC": "#abc",
	} {
		got := mustConvert(t, doc3(t, "", `"background": {"type": "color", "value": `+jsonText(in)+`, "opacity": 0.5, "overlayBlur": 3}`), nil)
		bg := dash(t, got).Background
		if bg == nil || bg.Color != want || *bg.Opacity != 0.5 || *bg.OverlayBlur != 3 {
			t.Errorf("%q: %+v, want %s", in, bg, want)
		}
		noChangeFor(t, got, "d") // it looks the same (Task 5.B1b, S1)
	}
}

// One you could partly see through is kept solid, and said.
func TestConvertASeeThroughColourIsKeptAndListed(t *testing.T) {
	for _, in := range []string{"rgba(20,30,40,0.5)", "rgba(20, 30, 40, 50%)", "#141e2880"} {
		got := mustConvert(t, doc3(t, link("a", "0", `"color": `+jsonText(in)),
			`"background": {"type": "color", "value": `+jsonText(in)+`}`), nil)
		if bg := dash(t, got).Background; bg == nil || bg.Color != "#141e28" {
			t.Errorf("%q: %+v", in, bg)
		}
		if c := itemOf(t, got, "a").Color; c != "#141e28" {
			t.Errorf("%q: the tile's colour %q", in, c)
		}
		c := changeOf(t, got, "d", "value")
		if w := c.Words(); !c.LookAt() || w != `Dashboard "Home": the dashboard's background had a see-through colour. HOPS 3.2.0 keeps the `+
			"colour, but not how see-through it was, so the dashboard may look a little different. To choose another: open the "+
			"dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, and choose a background" {
			t.Errorf("%q", w)
		}
		if w := wordsFor(t, got, "a", "color"); !strings.Contains(w, `the tile "A" had its colour set to a see-through colour. HOPS 3.2.0 `+
			"keeps the colour, but not how see-through it was, so the tile may look a little different. To choose a colour: ") {
			t.Errorf("%q", w)
		}
	}
}

// One HOPS can't read is removed, and the words are true of a background: no default colour shows there.
func TestConvertABackgroundColourItCantRead(t *testing.T) {
	for _, in := range []string{"blurple", "rgb(1,2)", "rgb(1,2,3,4,5)", "rgb(a,b,c)", "#12345", "hsl(1, 2%, 3%)", "rgba(1,2,3,0)", "transparent"} {
		doc := doc3(t, "", `"background": {"type": "color", "value": `+jsonText(in)+`}`)
		tab := doc["dashboards"].([]any)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)
		tab["background"] = map[string]any{"type": "color", "value": in}
		got := mustConvert(t, doc, nil)
		if d := dash(t, got); d.Background != nil || d.Tabs[0].Background != nil {
			t.Errorf("%q was kept: %+v %+v", in, d.Background, d.Tabs[0].Background)
		}
		const step = " now shows what's behind it. To choose another: open the dashboard, click the pencil in the top bar, then "
		for id, want := range map[string]string{
			"d": `Dashboard "Home": the dashboard's background was a colour HOPS couldn't read, so it was removed and the dashboard` + step +
				"Dashboard in the bar at the bottom, and choose a background",
			"t": `Dashboard "Home", tab "Main": the tab's background was a colour HOPS couldn't read, so it was removed and the tab` + step +
				"the pencil next to the tab's name, and choose a background",
		} {
			if w := wordsFor(t, got, id, "value"); w != want {
				t.Errorf("%q: %q, want %q", in, w, want)
			}
		}
	}
}

func TestImportKeepsACSSColour(t *testing.T) {
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	doc["dashboards"].([]any)[0].(map[string]any)["background"] = map[string]any{"type": "color", "value": "rgb(20,30,40)"}
	file, _ := importedRows(t, envelope(t, doc))
	if !slices.ContainsFunc(file.Dashboards, func(d *Dashboard) bool { return d.Background != nil && d.Background.Color == "#141e28" }) {
		t.Fatal("no dashboard has the file's background colour")
	}
}

func jsonText(s string) string { b, _ := json.Marshal(s); return string(b) }
