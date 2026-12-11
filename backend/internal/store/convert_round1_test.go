package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 1 of phase 2.1 (2026-11-29), each finding as a test. These use only what the converter offered
// before the fixes (ConvertAny through convertInto, Words), so each was run against 9b79bc25 first and
// failed there.

func allWords(got *converted) string {
	var w []string
	for _, c := range got.conv.Changes {
		w = append(w, c.Words())
	}
	return strings.Join(w, "\n")
}

func wordsFor(t *testing.T, got *converted, id, field string) string {
	t.Helper()
	return changeOf(t, got, id, field).Words()
}

// I1 (R4): no colour code in any listing words.
func TestRound1NoColourCodeInWords(t *testing.T) {
	got := mustConvert(t, doc3(t,
		link("a", "0", `"color": "#ABC", "iconBgColor": "rgb(1,2,3)"`)+", "+
			folder3("f", "4", `"background": {"type": "color", "value": "teal"}`, "")+", "+
			folder3("g", "18", `"color": "#123456", "background": {"type": "color", "value": "#AbCdEf"}`, ""), ""), nil)
	w := allWords(got)
	for _, code := range []string{"#ABC", "#abc", "rgb(", "teal", "#123456", "#AbCdEf", "#abcdef"} {
		if strings.Contains(w, code) {
			t.Errorf("the words show the colour %q:\n%s", code, w)
		}
	}
	if !strings.Contains(wordsFor(t, got, "a", "color"), "had its colour written in a way HOPS now tidies. The tile looks exactly as before. Nothing to do") {
		t.Errorf("%q", wordsFor(t, got, "a", "color"))
	}
	if !strings.Contains(wordsFor(t, got, "a", "iconBgColor"), "set to a colour HOPS couldn't read, so it was removed and the default colour shows instead. To choose a colour:") {
		t.Errorf("%q", wordsFor(t, got, "a", "iconBgColor"))
	}
}

// I2: the folder's own opacity is kept; only with none of its own does the background's come; listed
// either way, saying which.
func TestRound1FolderColourOpacity(t *testing.T) {
	got := mustConvert(t, doc3(t,
		folder3("own", "0", `"opacity": 0.3, "background": {"type": "color", "value": "#ab3", "opacity": 0.5}`, "")+", "+
			folder3("none", "14", `"background": {"type": "color", "value": "#ab3", "opacity": 0.5}`, ""), ""), nil)
	if op := itemOf(t, got, "own").Opacity; op == nil || *op != 0.3 {
		t.Fatalf("own opacity %v, want 0.3 kept", op)
	}
	if w := wordsFor(t, got, "own", "background"); !strings.Contains(w, "is now its own colour, at its own opacity (30%). The folder looks exactly as before. Nothing to do") {
		t.Errorf("%q", w)
	}
	if op := itemOf(t, got, "none").Opacity; op == nil || *op != 0.5 {
		t.Fatalf("carried opacity %v, want 0.5", op)
	}
	if w := wordsFor(t, got, "none", "background"); !strings.Contains(w, "at 50% opacity, as the background showed it") {
		t.Errorf("%q", w)
	}
}

// I3: a slideshow whose every picture is missing is what's behind, and the words say so.
func TestRound1SlideshowAllMissing(t *testing.T) {
	got := mustConvert(t, doc3(t, "", `"background": {"type": "slideshow", "images": ["/backgrounds/a.jpg", "/backgrounds/b.jpg"], "interval": 9}`),
		func(p *dirPictures) {
			for _, ref := range []string{"/backgrounds/a.jpg", "/backgrounds/b.jpg"} {
				removeFile(t, p.file(ref))
			}
		})
	if bg := dash(t, got).Background; bg != nil {
		t.Fatalf("an empty slideshow was kept: %+v", bg)
	}
	w := allWords(got)
	if strings.Contains(w, "the slideshow goes on without it") || strings.Count(w, "with no backgrounds left in it, the dashboard now shows what's behind it") != 2 {
		t.Fatalf("%s", w)
	}
}

// I4: a picture kept inside the data (data:image) comes in through the one door, named after what uses
// it; one that can't be read is removed with true words; its data never reaches the words.
func TestRound1DataPictures(t *testing.T) {
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes("inline"))
	got := mustConvert(t, doc3(t,
		link("a", "0", `"iconUrl": "`+png+`"`)+", "+link("b", "4", `"iconUrl": "data:image/png;base64,@@@not-base64@@@"`),
		`"background": {"type": "image", "value": "`+png+`"}`), nil)
	ic := itemOf(t, got, "a").Icon
	id, mine := parseYours(ic)
	if !mine {
		t.Fatalf("icon %q, want one of yours", ic)
	}
	var name string
	if err := got.db.QueryRow(`SELECT name FROM icons WHERE id = ?`, id).Scan(&name); err != nil || name != "Picture from A" {
		t.Fatalf("named %q (%v), want \"Picture from A\"", name, err)
	}
	if bg := dash(t, got).Background; bg == nil || !strings.HasPrefix(bg.Picture, "yours:") {
		t.Fatalf("background %+v", bg)
	}
	if itemOf(t, got, "b").Icon != "" {
		t.Fatal("an unreadable picture was kept")
	}
	w := allWords(got)
	if strings.Contains(w, "base64") || strings.Contains(w, "data:") || strings.Contains(w, "not-base64") {
		t.Fatalf("the words show a picture's data:\n%s", w)
	}
	if !strings.Contains(wordsFor(t, got, "b", "iconUrl"), "couldn't be read, so it was removed") {
		t.Fatalf("%q", wordsFor(t, got, "b", "iconUrl"))
	}
	for _, a := range got.old.asked {
		if strings.Contains(a, "data:") {
			t.Fatalf("OldPictures was asked for a data: picture: %s", a)
		}
	}
}

// I5: dashboards of the wrong type are refused; none at all converts, and is said.
func TestRound1NoOrWrongDashboards(t *testing.T) {
	var bad configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": {}}`), &bad); err != nil {
		t.Fatal(err)
	}
	if _, err := convertInto(t, created(t), bad, nil); err == nil || !strings.Contains(err.Error(), "dashboards aren't a list") {
		t.Fatalf("got %v, want a refusal", err)
	}
	for _, src := range []string{`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": []}`, `{"schemaVersion": 3, "layoutVersion": 3}`} {
		var doc configdoc.Obj
		if err := json.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		got := mustConvert(t, doc, nil)
		if w := allWords(got); w != "Your dashboards: there were no dashboards in your old data, so HOPS starts with none of yours. If you "+
			"expected some, to restore an earlier backup: on Settings › Backups, click the circular-arrow button (Restore) on the row of the backup you want" {
			t.Fatalf("%s: %q", src, w)
		}
	}
}

// M1: a value HOPS doesn't know but still reads as it did says so, never "removed".
func TestRound1UnknownValueReadAsBefore(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("f", "0", `"statusChecksEnabled": "no"`, ""), `"settings": {"statusCheckIntervalMinutes": 0}`), nil)
	for _, w := range [][3]string{{"f", "statusChecksEnabled", "the checks stay stopped here, as they were"},
		{"d", "statusCheckIntervalMinutes", "it follows the global setting, as it did"}} {
		field, want := w[1], w[2]
		w := wordsFor(t, got, w[0], field)
		if !strings.Contains(w, want) || strings.Contains(w, "removed") {
			t.Errorf("%s: %q", field, w)
		}
	}
}

// M2: no Go formatting of a group or list in the words.
func TestRound1NoGoFormatting(t *testing.T) {
	got := mustConvert(t, doc3(t, link("a", "0", `"textOpacity": {"a": 1}, "noIcon": ["x", "y"]`), ""), nil)
	w := allWords(got)
	if strings.Contains(w, "map[") || strings.Contains(w, "[x y]") {
		t.Fatalf("%s", w)
	}
}

// M3: nothing goes quietly: what went with an unreadable folder colour background, and a key of HOPS
// 2's theme or settings that HOPS doesn't read.
func TestRound1NoQuietDrops(t *testing.T) {
	doc := doc3(t, folder3("f", "0", `"background": {"type": "color", "value": "teal", "fit": "cover", "interval": 5}`, ""), "")
	doc["theme"] = configdoc.Obj{"mode": "dark", "accent": "red"}
	got := mustConvert(t, doc, nil)
	for _, field := range []string{"fit", "interval"} {
		changeOf(t, got, "f", field)
	}
	if !strings.Contains(allWords(got), `Your dashboards: your old data had a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept`) {
		t.Fatalf("%s", allWords(got))
	}
}

// M4: a dashboard with no address whose /<id> is another's gets a free address (listed), not a refusal;
// no refusal tells the admin to reload a page or try again.
func TestRound1AddressRepairedAndRefusalWords(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [
		{"id": "a", "name": "A", "path": "/b", "tabs": []}, {"id": "b", "name": "B", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, doc, nil)
	if p := got.trees["b"].Dashboard.Path; p != "/b-2" {
		t.Fatalf("address %q, want /b-2", p)
	}
	if w := wordsFor(t, got, "b", "path"); !strings.Contains(w, "so it now has /b-2. A bookmark to it opens the other dashboard. To choose another address:") {
		t.Fatalf("%q", w)
	}
	// A refusal (two tiles in one place; a script tile with no computer is now removed and listed, F6).
	_, err := convertInto(t, created(t), doc3(t, link("a", "0", "")+", "+link("b", "0", ""), ""), nil)
	if err == nil {
		t.Fatal("converted")
	}
	for _, bad := range []string{"reload", "try again", "choose one", "then try"} {
		if strings.Contains(strings.ToLower(err.Error()), bad) {
			t.Fatalf("%q tells the admin to %q", err.Error(), bad)
		}
	}
	if !strings.Contains(err.Error(), "The upgrade stopped and changed nothing") {
		t.Fatalf("%q", err.Error())
	}
}

// M5: a folder's icon nothing shows is decided before the door: no entry of yours is added for it.
func TestRound1HiddenFolderIconAddsNothing(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("f", "0", `"showTitle": false, "iconUrl": "/icons/hidden.png"`, ""), ""), nil)
	if n := count(t, got.db, `SELECT count(*) FROM icons`); n != 0 {
		t.Fatalf("%d icons added for an icon nothing shows", n)
	}
	changeOf(t, got, "f", "iconUrl")
}

// M6: an opacity reads as a percent; a long reference is shortened.
func TestRound1PercentAndShortReferences(t *testing.T) {
	long := "https://pictures.example.com/" + strings.Repeat("a", 120) + ".png"
	got := mustConvert(t, doc3(t, link("a", "0", `"opacity": 7, "iconUrl": "`+long+`"`), ""), nil)
	if w := wordsFor(t, got, "a", "opacity"); !strings.Contains(w, "set to 700%") || !strings.Contains(w, "it is now 100%") {
		t.Errorf("%q", w)
	}
	if w := wordsFor(t, got, "a", "iconUrl"); strings.Contains(w, long) {
		t.Errorf("the whole address is in the words: %q", w)
	}
}

// M7: LinksWithNoAddress that can't read says so: an error, never an empty list.
func TestRound1LinksWithNoAddressCouldntCheck(t *testing.T) {
	db := created(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	found, err := LinksWithNoAddress(context.Background(), db)
	if err == nil || found != nil {
		t.Fatalf("got %v, %v; want an error and no list", found, err)
	}
}

func removeFile(t *testing.T, f string) {
	t.Helper()
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
}
