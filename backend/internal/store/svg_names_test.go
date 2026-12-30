package store

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// svgNaming is an SVG that declares names of its own (decls) before its picture (body).
func svgNaming(decls, body string) string {
	return `<?xml version="1.0"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [` +
		decls + `]>` + body
}

// refusedAsUnreadable: the door refuses svg as an icon, in plain words.
func refusedAsUnreadable(t *testing.T, what, svg string) {
	t.Helper()
	var r *Refused
	if err := TakesIcon([]byte(svg)); !errors.As(err, &r) {
		t.Errorf("%s: %v, want it refused", what, err)
	} else {
		plainWords(t, r.Plain())
	}
}

// What HOPS refuses in an SVG it refuses behind a name the SVG declares too, written as it stands or by its
// characters' numbers, one name inside another, in the picture or in one of its settings.
func TestAnSVGsOwnNamesHideNothingHOPSRefuses(t *testing.T) {
	for what, c := range map[string]struct{ decls, body, writtenOut string }{
		"a part never closed":      {`<!ENTITY a "<g>">`, `<svg>&a;</svg>`, `<svg><g></svg>`},
		"a part closed twice":      {`<!ENTITY a "</g>">`, `<svg>&a;</svg>`, `<svg></g></svg>`},
		"halves of 2 parts":        {`<!ENTITY a "</g><g>">`, `<svg><g>&a;</g></svg>`, ``},
		"the picture's own end":    {`<!ENTITY a "</svg><svg>">`, `<svg>&a;</svg>`, `<svg></svg><svg></svg>`},
		"cut short":                {`<!ENTITY a "<rect width='4'">`, `<svg>&a;</svg>`, `<svg><rect width='4'</svg>`},
		"by numbers":               {`<!ENTITY a "&#60;g&#x3e;">`, `<svg>&a;</svg>`, `<svg><g></svg>`},
		"inside another name":      {`<!ENTITY a "<g>"><!ENTITY b "&a;">`, `<svg>&b;</svg>`, `<svg><g></svg>`},
		"declared after its use":   {`<!ENTITY b "&a;"><!ENTITY a "<g>">`, `<svg>&b;</svg>`, `<svg><g></svg>`},
		"a second picture":         {`<!ENTITY a "<svg></svg>">`, `<svg></svg>&a;`, `<svg></svg><svg></svg>`},
		"text after the picture":   {`<!ENTITY a "words">`, `<svg></svg>&a;`, `<svg></svg>words`},
		"nothing after it":         {`<!ENTITY a "">`, `<svg></svg>&a;`, ``},
		"text before the picture":  {`<!ENTITY a "words">`, `&a;<svg></svg>`, `words<svg></svg>`},
		"a part inside a setting":  {`<!ENTITY a "<g/>">`, `<svg><rect width="&a;"/></svg>`, `<svg><rect width="<g/>"/></svg>`},
		"the same, a name deeper":  {`<!ENTITY a "<g/>"><!ENTITY b "4&a;">`, `<svg><rect width="&b;"/></svg>`, `<svg><rect width="4<g/>"/></svg>`},
		"in a setting of its own":  {`<!ENTITY a "<g/>"><!ENTITY b "<rect width='&a;'/>">`, `<svg>&b;</svg>`, `<svg><rect width='<g/>'/></svg>`},
		"a name never declared":    {`<!ENTITY a "&nope;">`, `<svg>&a;</svg>`, `<svg>&nope;</svg>`},
		"the same, in the picture": {`<!ENTITY a "b">`, `<svg>&nope;</svg>`, `<svg>&nope;</svg>`},
		"a bare &":                 {`<!ENTITY a "this &#38; that">`, `<svg>&a;</svg>`, `<svg>this & that</svg>`},
		"a character no text has":  {`<!ENTITY a "&#1;">`, `<svg>&a;</svg>`, "<svg>\x01</svg>"},
		"another encoding":         {`<!ENTITY a "<?xml version='1.0' encoding='x'?>">`, `<svg>&a;</svg>`, ``},
		"itself":                   {`<!ENTITY a "&a;">`, `<svg>&a;</svg>`, ``},
		"2 names in a circle":      {`<!ENTITY a "&b;&b;"><!ENTITY b "&a;&a;">`, `<svg>&a;</svg>`, ``},
		"the first of 2 the same":  {`<!ENTITY a "<g>"><!ENTITY a "fine">`, `<svg>&a;</svg>`, `<svg><g></svg>`},
		"a name for declarations":  {`<!ENTITY % p "<!ENTITY a '<g>'>">%p;`, `<svg></svg>`, ``},
		"a note to a program":      {`<?x <!-- ?><!ENTITY a "<g>"><?y --> ?><!ENTITY a "fine">`, `<svg>&a;</svg>`, `<svg><g></svg>`},
		"a second list of names":   {`<!ENTITY a "fine">`, `<!DOCTYPE svg [<!ENTITY b "<g>">]><svg>&b;</svg>`, `<svg><g></svg>`},
		"names inside the picture": {``, `<svg><!DOCTYPE svg [<!ENTITY b "b">]>&b;</svg>`, ``},
		"an unfinished one":        {`<!ENTITY a "b"`, `<svg>&a;</svg>`, ``},
	} {
		refusedAsUnreadable(t, what, svgNaming(c.decls, c.body))
		if c.writtenOut != "" {
			refusedAsUnreadable(t, what+", written out", c.writtenOut)
		}
	}
}

// A name that points outside the file, at a file or an address, is never opened: such an SVG is refused, whether it
// uses the name or not.
func TestAnSVGsNamesFromOutsideAreNeverOpened(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte("fine"))
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "fine.txt") // had it been read, the picture would be a good one
	if err := os.WriteFile(file, []byte("fine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"file://" + file, file, srv.URL + "/fine.txt"} {
		for what, decl := range map[string]string{
			"SYSTEM":                `<!ENTITY a SYSTEM "` + at + `">`,
			"PUBLIC":                `<!ENTITY a PUBLIC "-//W3C//ENTITIES" "` + at + `">`,
			"not a text":            `<!NOTATION n SYSTEM "x"><!ENTITY a SYSTEM "` + at + `" NDATA n>`,
			"a name for more names": `<!ENTITY % a SYSTEM "` + at + `">%a;`,
		} {
			refusedAsUnreadable(t, what+" "+at, svgNaming(decl, `<svg><title>&a;</title></svg>`))
			refusedAsUnreadable(t, what+" "+at+", not used", svgNaming(decl, `<svg></svg>`))
		}
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("the address was asked %d times", n)
	}
}

// An SVG that is small as a file and huge once its names are written out is refused at once, HOPS writing out nothing.
func TestAnSVGThatGrowsHugeFromItsNamesIsRefusedAtOnce(t *testing.T) {
	const tenOf = "&%;&%;&%;&%;&%;&%;&%;&%;&%;&%;"
	laughs := `<!ENTITY a0 "lol">`
	for _, n := range strings.Split("1 2 3 4 5 6 7 8 9", " ") {
		laughs += `<!ENTITY a` + n + ` "` + strings.ReplaceAll(tenOf, "%", "a"+string(n[0]-1)) + `">`
	}
	long := `<!ENTITY a "` + strings.Repeat("lol", 30_000) + `">`
	var deep strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&deep, `<!ENTITY a%d "&a%d;">`, i, i+1)
	}
	for what, svg := range map[string]string{
		"a billion laughs":               svgNaming(laughs, `<svg><title>&a9;</title></svg>`),
		"the same, in a setting":         svgNaming(laughs, `<svg id="&a9;"></svg>`),
		"the same, for every part":       svgNaming(laughs+`<!ATTLIST g id CDATA "&a5;">`, `<svg>`+strings.Repeat("<g/>", 10_000)+`</svg>`),
		"one long name, used many times": svgNaming(long, `<svg><title>`+strings.Repeat("&a;", 30_000)+`</title></svg>`),
		"the same, in Latin letters": "<?xml version=\"1.0\" encoding=\"iso-8859-1\"?><!DOCTYPE svg [" +
			strings.Replace(long, "ENTITY a", "ENTITY \xe9", 1) + "]><svg><title>" + strings.Repeat("&\xe9;", 30_000) + "</title></svg>",
		"100,000 names, one in another": svgNaming(deep.String(), `<svg></svg>`),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		refusedAsUnreadable(t, what, svg)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		if used := after.TotalAlloc - before.TotalAlloc; took > 5*time.Second || used > 100<<20 {
			t.Errorf("%s (%d bytes): it took %s and %d bytes of memory", what, len(svg), took, used)
		}
	}
}

// illustratorSVG is an SVG as Adobe Illustrator saves one by default: it declares names for the addresses it uses, and
// uses them all over (owner 2026-12-30: HOPS takes it at every door).
func illustratorSVG(title string) string {
	return `<?xml version="1.0" encoding="iso-8859-1"?>
<!-- Generator: Adobe Illustrator 16.0.0, SVG Export Plug-In . SVG Version: 6.00 Build 0)  -->
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [
	<!ENTITY ns_extend "http://ns.adobe.com/Extensibility/1.0/">
	<!ENTITY ns_ai "http://ns.adobe.com/AdobeIllustrator/10.0/">
	<!ENTITY ns_graphs "http://ns.adobe.com/Graphs/1.0/">
	<!ENTITY ns_sfw "http://ns.adobe.com/SaveForWeb/1.0/">
	<!ENTITY ns_svg "http://www.w3.org/2000/svg">
	<!ENTITY ns_xlink "http://www.w3.org/1999/xlink">
]>
<svg version="1.1" id="Layer_1" xmlns:x="&ns_extend;" xmlns:i="&ns_ai;" xmlns:graph="&ns_graphs;" xmlns="&ns_svg;" xmlns:xlink="&ns_xlink;"
	 x="0px" y="0px" width="9px" height="9px" viewBox="0 0 9 9" xml:space="preserve">
<title>` + title + `</title>
<metadata><sfw xmlns="&ns_sfw;"><slices></slices></sfw></metadata>
<switch>
	<foreignObject requiredExtensions="&ns_ai;" x="0" y="0" width="1" height="1"><i:pgfRef xlink:href="#adobe_illustrator_pgf"/></foreignObject>
	<g i:extraneous="self"><rect width="9" height="9"/></g>
</switch>
</svg>
`
}

// svgsWithNames are good SVGs that declare names of their own.
var svgsWithNames = map[string]string{
	"Illustrator's":               illustratorSVG("Caf\xe9"),
	"a part of the picture":       svgNaming(`<!ENTITY star "<path d='M0 0'/>"><!ENTITY row '&star;<g>&star; &#38;#38; &#169;</g>'>`, `<svg><g>&row;&row;</g></svg>`),
	"a name for a letter":         svgNaming(`<!ENTITY lt "&#38;#60;"><!ENTITY nbsp "&#160;">`, `<svg id="&lt;&nbsp;">&lt;&nbsp;</svg>`),
	"what its parts take":         svgNaming("\n<!-- it's <!ENTITY a '<g>'> -->\n"+`<!ATTLIST svg xmlns:a CDATA #IMPLIED id CDATA "x>y"><!ENTITY a "fine">`+"\n", `<svg>&a;</svg>`),
	"names it doesn't use":        svgNaming(`<!ENTITY a "">`, `<svg></svg>`),
	"a second, ignored meaning":   svgNaming(`<!ENTITY a "fine"><!ENTITY a "<g>">`, `<svg>&a;</svg>`),
	"one name in 40 others":       svgNaming(namesInside(40), `<svg>&a1;</svg>`),
	"an ordinary use, many times": svgNaming(`<!ENTITY a "<rect width='1' height='1'/>">`, `<svg>`+strings.Repeat("&a;", 5_000)+`</svg>`),
}

// namesInside is n names, each but the last standing for the next.
func namesInside(n int) string {
	var b strings.Builder
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, `<!ENTITY a%d "&a%d;">`, i, i+1)
	}
	fmt.Fprintf(&b, `<!ENTITY a%d "fine">`, n)
	return b.String()
}

// Upload icons: a whole SVG that declares its own names is taken, its own bytes kept; cut short, it is refused as any
// other is (R05-1).
func TestDoorTakesSVGsThatDeclareTheirOwnNames(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for what, svg := range svgsWithNames {
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte(svg), Name: what}); err != nil {
			t.Errorf("%s: %v (%s)", what, err, detailOf(err))
		} else if got, err := os.ReadFile(filepath.Join(p.Dir(), fingerprint([]byte(svg))+".svg")); err != nil || string(got) != svg {
			t.Errorf("%s: its own bytes aren't kept: %v", what, err)
		}
		var r *Refused
		if err := TakesIcon([]byte(svg[:strings.LastIndex(svg, "</svg>")])); !errors.As(err, &r) || !strings.Contains(r.Plain(), pictureSVGUnreadable) {
			t.Errorf("%s, cut short: %v; want it refused, saying so", what, err)
		}
	}
	refusedAsUnreadable(t, "one name in 41 others", svgNaming(namesInside(42), `<svg></svg>`))
}

// The upgrade keeps such an icon an older HOPS copied from a website too (its own files: see
// TestUpgradeKeepsTheSVGIconsAnOlderHOPSDrew), and one that is cut short is removed and listed with the true reason.
func TestUpgradeChecksAnSVGThatDeclaresItsOwnNames(t *testing.T) {
	short, _, _ := strings.Cut(illustratorSVG("short"), "</switch>")
	row := func(id, name, address string) string {
		return `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('` + id + `', '` + name + `', '', 'containers', '', '` + address + `', 0)`
	}
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json",
		row("svg-1", "From a site", "https://illustrator.example.com/i.svg"), row("svg-2", "Cut short", "/icons/short.svg"))
	in.put("icons/short.svg", []byte(short))
	in.mustUpgrade()
	if n := count(t, in.db, `SELECT count(*) FROM icons WHERE name = 'From a site' AND picture_sha256 = '`+
		fingerprint([]byte(illustratorSVG("from a site")))+`'`); n != 1 {
		t.Errorf("the icon copied from a website is gone: %q", listing(t, in.db))
	}
	if n := count(t, in.db, `SELECT count(*) FROM icons WHERE name = 'Cut short'`); n != 0 {
		t.Error("the icon that is cut short was kept")
	}
	if !listed(t, in.db, `your icon "Cut short" wasn't a picture HOPS can use, so it was removed`) {
		t.Errorf("no line for the icon that is cut short in %q", listing(t, in.db))
	}
}

// A file an older HOPS exported brings such an icon in too, from the file and from a website, and its preview says so
// first; one that is cut short is left out and listed (R05-1; review of 9.05, finding 2).
func TestImportOfAnOlderFileTakesAnSVGThatDeclaresItsOwnNames(t *testing.T) {
	whole := illustratorSVG("whole")
	short, _, _ := strings.Cut(illustratorSVG("short"), "</switch>")
	doc := as31(t, doc3(t, link("a", "0", `"iconUrl": "/icons/whole.svg"`)+", "+link("b", "4", `"iconUrl": "/icons/short.svg"`)+", "+
		link("c", "8", `"iconUrl": "https://illustrator.example.com/i.svg"`), ""))
	asset := func(svg string) map[string]any {
		return map[string]any{"contentType": "image/svg+xml", "data": base64.StdEncoding.EncodeToString([]byte(svg))}
	}
	doc["assets"] = map[string]any{"/icons/whole.svg": asset(whole), "/icons/short.svg": asset(short)}
	file := envelope(t, doc)
	db, p := created(t), newPictures(t)
	pv, err := ImportFilePreview(context.Background(), db, file)
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(append(DamagedPreviewLines(pv.Damaged), RefusedPreviewLines(pv.Refused)...), "\n")
	if strings.Contains(said, "whole.svg") || !strings.Contains(said, "short.svg") {
		t.Errorf("the preview names %q; want only short.svg", said)
	}
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: new(fakeFetch).fetch, FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	for name, svg := range map[string]string{"A": whole, "C": illustratorSVG("from a site")} {
		if n := count(t, db, `SELECT count(*) FROM items i JOIN icons c ON c.id = i.icon_id WHERE i.name = ? AND c.picture_sha256 = ?`,
			name, fingerprint([]byte(svg))); n != 1 {
			t.Errorf("the tile %q lost its icon: %+v, %+v", name, im.FilePictures, im.Changes)
		}
	}
	const why = `The icon "short.svg" couldn't be added: it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO).`
	if len(im.FilePictures) != 1 || !strings.HasPrefix(im.FilePictures[0].Line(), why) {
		t.Errorf("left out: %+v; want only short.svg, as an SVG that can't be read", im.FilePictures)
	} else {
		plainWords(t, im.FilePictures[0].Line())
	}
}

// Such an icon kept by the upgrade whose file has gone from HOPS's folder is put back with its own file, by Replace
// picture and by Upload icons, as Check database says to; with its file there, Upload icons says it is already one of
// yours (R05-2; review of 9.05, finding 1).
func TestAnUpgradedSVGThatDeclaresItsOwnNamesCanBePutBack(t *testing.T) {
	ctx := context.Background()
	svg := []byte(illustratorSVG("kept"))
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('svg-1', 'Kept', '', 'containers', '', '/icons/kept.svg', 0)`)
	in.put("icons/kept.svg", svg)
	in.mustUpgrade()
	var id int64
	if err := in.db.QueryRow(`SELECT id FROM icons WHERE picture_sha256 = ?`, fingerprint(svg)).Scan(&id); err != nil {
		t.Fatalf("the upgrade didn't keep it: %v", err)
	}
	p := NewPictures(in.path("pictures"))
	file := in.path("pictures/" + fingerprint(svg) + ".svg")
	upload := func() error {
		a, err := p.AddIcon(ctx, in.db, NewPicture{AddedBy: AddedByUpload, Bytes: svg, Name: "Kept"})
		if err == nil && (a.ID != id || !strings.Contains(a.Notice, "already one of your icons")) {
			return fmt.Errorf("%+v, want the icon it is", a)
		}
		return err
	}
	for what, put := range map[string]func() error{
		"Upload icons": upload,
		"Replace picture": func() error {
			_, err := p.ReplaceIconPicture(ctx, in.db, id, svg, nil)
			return err
		},
	} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := put(); err != nil {
			t.Errorf("%s: %v", what, err)
		}
		if got, err := os.ReadFile(file); err != nil || string(got) != string(svg) {
			t.Errorf("%s: its file wasn't put back: %v", what, err)
			in.put("pictures/"+filepath.Base(file), svg)
		}
	}
	if err := upload(); err != nil {
		t.Errorf("Upload icons, its file there: %v", err)
	}
}

// A sound SVG HOPS can't use for the way its names are written is refused at Upload icons and Replace picture in words of
// its own, with what to do, never as damaged (owner, 2026-12-30; R05b-2); one that is cut short, or whose name holds a
// broken part, is still said to be that.
func TestAnSVGRefusedForTheWayItIsWrittenSaysSo(t *testing.T) {
	ctx := context.Background()
	const written = "HOPS can't use the way this SVG picture is written. Open it in your drawing program, save it again as a " +
		"plain SVG, then upload that"
	db, p := created(t), newPictures(t)
	yours, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte(`<svg><title>yours</title></svg>`), Name: "Yours"})
	if err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct{ svg, want string }{
		"a name from outside":          {svgNaming(`<!ENTITY a SYSTEM "a.txt">`, `<svg></svg>`), written},
		"names that grow too long":     {svgNaming(`<!ENTITY a "`+strings.Repeat("lol", 30_000)+`">`, `<svg>`+strings.Repeat("&a;", 30)+`</svg>`), written},
		"names too deep":               {svgNaming(namesInside(42), `<svg></svg>`), written},
		"a declaration HOPS can't use": {svgNaming(`<!ENTITY a "b"><!ATTLIST svg id CDATA "&a;">`, `<svg></svg>`), written},
		"cut short":                    {`<svg><g>`, pictureSVGUnreadable},
		"with names, cut short":        {strings.TrimSuffix(strings.TrimSpace(illustratorSVG("short")), "</svg>"), pictureSVGUnreadable},
		"a name holding a broken part": {svgNaming(`<!ENTITY a "<g>">`, `<svg>&a;</svg>`), pictureSVGUnreadable},
	} {
		_, added := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte(c.svg), Name: what})
		_, replaced := p.ReplaceIconPicture(ctx, db, yours.ID, []byte(c.svg), nil)
		for door, err := range map[string]error{"Upload icons": added, "Replace picture": replaced} {
			var r *Refused
			if !errors.As(err, &r) || !strings.HasSuffix(r.Plain(), "nothing was changed: "+c.want) {
				t.Errorf("%s, %s: %v; want it refused with %q", what, door, err, c.want)
				continue
			}
			plainWords(t, r.Plain())
		}
	}
}
