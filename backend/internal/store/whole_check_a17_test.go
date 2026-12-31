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

// A16-15 (owner, 2026-12-30: "yes"): 7 built-in icon categories, and the built-in icon Virtualisation, are spelled the UK way
// with a capital on the first word only: on a new install, and after an upgrade, which never takes a release's own name
// for one the admin gave. A category the admin renamed keeps that name.
func TestBuiltInIconCategoryNamesAreUKSpelling(t *testing.T) {
	want := map[string]string{"media": "Media & streaming", "storage": "Storage & cloud", "os": "Operating systems", "cloud": "Cloud providers",
		"virtualization": "Virtualisation", "cameras": "Cameras & surveillance", "sensors": "Smart home & sensors"}
	for key, name := range want { // the name every list shows: a new install's, and any other without a name of the admin's
		if c, ok := BuiltInCategory(IconCategories, key); !ok || c.Name != name {
			t.Errorf("%s is named %q, want %q", key, c.Name, name)
		}
	}
	if c, _ := BuiltInCategory(DiscoveryCategories, "virtualization"); c.Name != "Virtualisation" {
		t.Errorf("Discovery's category is named %q", c.Name)
	}
	if ic, _, err := BuiltInIcon("mdi:server-network"); err != nil || ic.Name != "Virtualisation" {
		t.Errorf("the icon is named %q (%v)", ic.Name, err)
	}
	for _, old := range []struct {
		release string
		form    OldForm
	}{{"v2.2.1", OldHOPS2}, {"v3.0.1", OldHOPS3}, {"v3.1.0", OldHOPS3}} {
		t.Run(old.release, func(t *testing.T) {
			db := oldDB(t, old.release, adminRow)
			out := mustUpgradeOld(t, db, old.form)
			wantRows(t, db, `SELECT builtin_key FROM icon_categories WHERE name IS NOT NULL`) // none has a name of its own
			wantRows(t, db, `SELECT builtin_key FROM icons WHERE name IS NOT NULL`)
			if c := changesOf(out, ChangeBuiltInKept); len(c) != 0 {
				t.Errorf("listed as changed by the admin: %+v", c)
			}
			db = oldDB(t, old.release, adminRow, `UPDATE icon_categories SET name = 'My systems' WHERE id = 'os'`)
			out = mustUpgradeOld(t, db, old.form)
			wantRows(t, db, `SELECT builtin_key || '=' || name FROM icon_categories WHERE name IS NOT NULL`, "os=My systems")
			if c := changesOf(out, ChangeBuiltInKept); len(c) != 1 || !strings.Contains(c[0].Words(), `built-in icon category "Operating systems"`) {
				t.Errorf("the renamed one: %+v", c)
			}
		})
	}
}

// A tile whose name has the old spelling still gets the icon it got.
func TestATileNamedVirtualizationKeepsItsIcon(t *testing.T) {
	m, err := readIconLibrary(t.Context(), created(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Virtualization", "Virtualisation"} {
		if hit, ok := m.Match(name); !ok || hit.Ref != "mdi:server-network" {
			t.Errorf("a tile named %s gets %+v, %v", name, hit, ok)
		}
	}
}
