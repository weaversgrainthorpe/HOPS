package store

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The whole-code check, area 17 (Task 9.17).

// slideFiles are the addresses of n uploaded backgrounds of an older HOPS, each a picture of its own.
func slideFiles(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = fmt.Sprintf("/backgrounds/holiday-%03d.jpg", i+1)
	}
	return out
}

// hops2Slideshow is HOPS 2's dashboards with the first tab's background a slideshow of images.
func hops2Slideshow(t *testing.T, images []any) configdoc.Obj {
	t.Helper()
	doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
	tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
	tab["background"] = configdoc.Obj{"type": "slideshow", "images": images, "interval": 30.0}
	return doc
}

const longSlideshowLine = `Dashboard "Home", tab "Main": the tab's slideshow had 205 backgrounds, more than the 200 a slideshow ` +
	`can hold, so HOPS kept its first 200 and left out the last 5, which are still on Settings › Backgrounds. To choose ` +
	`which backgrounds to show: open the dashboard, click the pencil in the top bar, then the pencil next to the tab's ` +
	`name, then Background…, and look at Selected backgrounds`

// A17-1 (owner, 2026-12-30): HOPS 2 had no limit on a slideshow. One longer than HOPS now allows keeps its first 200, in
// their order, the upgrade goes on and says so in one line, and every background it left out is still one of yours.
func TestUpgradeKeepsTheFirst200OfALongSlideshow(t *testing.T) {
	for _, n := range []int{200, 205} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			testClock(t)
			in := oldInstall(t, "v2.2.1", "")
			images := slideFiles(n)
			raw, err := json.Marshal(hops2Slideshow(t, images))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, string(raw)); err != nil {
				t.Fatal(err)
			}
			var listed []any
			for i, a := range images {
				in.put(strings.TrimPrefix(a.(string), "/"), jpegBytes(fmt.Sprint("holiday ", i)))
				listed = append(listed, map[string]any{"id": fmt.Sprint("h", i), "name": fmt.Sprintf("Holiday %03d", i+1), "url": a,
					"category": "uploaded", "source": "uploaded"})
			}
			in.putJSON("backgrounds.json", map[string]any{"categories": []any{}, "images": listed})
			in.mustUpgrade()

			var want []string
			for i := range MaxSlides {
				want = append(want, fmt.Sprintf("%d Holiday %03d", i, i+1))
			}
			wantRows(t, in.db, `SELECT sp.position || ' ' || b.name FROM slideshow_pictures sp JOIN backgrounds b ON b.id = sp.picture_id
ORDER BY sp.position`, want...)
			if got := count(t, in.db, `SELECT count(*) FROM backgrounds WHERE name LIKE 'Holiday %'`); got != n {
				t.Errorf("%d of the %d backgrounds are still yours", got, n)
			}
			var said []string
			for _, l := range listingLines(t, in.db) {
				if strings.Contains(l.Words, "slideshow") {
					said = append(said, l.Words)
					if !l.LookAt {
						t.Errorf("not one to look at: %q", l.Words)
					}
				}
			}
			if n == 200 && len(said) != 0 {
				t.Errorf("a slideshow of 200 is untouched, but the list says %q", said)
			}
			if n == 205 && (len(said) != 1 || said[0] != longSlideshowLine) {
				t.Errorf("got  %q\nwant %q", said, longSlideshowLine)
			}
		})
	}
}

// The same data imported as a file: the same rows, the same line, never a refusal that blames HOPS.
func TestImportKeepsTheFirst200OfALongSlideshow(t *testing.T) {
	for _, n := range []int{200, 201, 205} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			images := slideFiles(n)
			doc := hops2Slideshow(t, images)
			assets := map[string]any{}
			for i, a := range images {
				assets[a.(string)] = map[string]any{"contentType": "image/jpeg",
					"data": base64.StdEncoding.EncodeToString(jpegBytes(fmt.Sprint("holiday ", i)))}
			}
			doc["assets"] = assets
			b, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			db, p := created(t), newPictures(t)
			got := importFile(t, db, p, b)
			if c := count(t, db, `SELECT count(*) FROM slideshow_pictures`); c != MaxSlides {
				t.Errorf("%d in the slideshow, want %d", c, MaxSlides)
			}
			if c := count(t, db, `SELECT count(*) FROM backgrounds WHERE name LIKE 'holiday-%'`); c != n {
				t.Errorf("%d of the %d backgrounds are in HOPS", c, n)
			}
			lookAt, _ := ImportChangeLines(got.Changes, "")
			said := ""
			for _, l := range lookAt {
				if strings.Contains(l, "slideshow") {
					said += l
				}
			}
			want := map[int]string{200: "", 205: longSlideshowLine + ".",
				201: strings.NewReplacer("had 205", "had 201", "the last 5, which are", "the last one, which is").Replace(longSlideshowLine) + "."}[n]
			if said != want {
				t.Errorf("got  %q\nwant %q", said, want)
			}
		})
	}
}

// The step names what is on the screen: a dashboard's dialog has a Background tab, a tab's and a folder's a Background… button.
func TestALongSlideshowsStepNamesWhatIsOnScreen(t *testing.T) {
	for _, c := range []struct {
		place Place
		want  string
	}{
		{dashPlace, `Dashboard "Home": the dashboard's slideshow had 201 backgrounds, more than the 200 a slideshow can hold, so HOPS ` +
			`kept its first 200 and left out the last one, which is still on Settings › Backgrounds. To choose which backgrounds ` +
			`to show: open the dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, then ` +
			`Background, and look at Selected backgrounds`},
		{folderPlace, `Dashboard "Home", tab "Apps": the slideshow of the folder "Tools" had 201 backgrounds, more than the 200 a ` +
			`slideshow can hold, so HOPS kept its first 200 and left out the last one, which is still on Settings › ` +
			`Backgrounds. To choose which backgrounds to show: open the dashboard, click the pencil in the top bar, then the ` +
			`folder's pencil, then Background…, and look at Selected backgrounds`},
	} {
		wantLine(t, Change{Kind: ChangeClamped, Place: c.place, Field: "images", Old: 201.0, New: 200.0}, c.want+".")
	}
}

// A HOPS 2 tile that carries a remote script tile's field, which HOPS 2 never wrote, stays the link it was, and the list names
// the field: it is never taken over without a word.
func TestAScriptFieldOnAHOPS2TileIsListed(t *testing.T) {
	doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
	tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
	tile := tab["groups"].([]any)[0].(configdoc.Obj)["entries"].([]any)[0].(configdoc.Obj)
	tile["action"] = "backup"
	up, _, _, _, err := configdoc.MigrateV2WithLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, up, nil)
	if c := changeOf(t, got, tile["id"].(string), "action"); c.Kind != ChangeUnknownField {
		t.Errorf("listed as %s: %s", c.Kind, c.Words())
	}
	if it := itemOf(t, got, tile["id"].(string)); it.Link == nil || it.Script != nil {
		t.Errorf("it isn't the link it was: %+v", it)
	}
}
