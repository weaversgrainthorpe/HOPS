package api

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The icon order of every "new tile from an address" route ends with the
// page's own icon: a candidate until a tile is made, then saved once (by its
// bytes) into the icon library's "Found on your network", and the tile uses
// the library's address, never the device's.

func solidPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := 0; x < 16; x++ {
		for y := 0; y < 16; y++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// siteWithIcon is a plain page (no app recognised) with a PNG favicon.
func siteWithIcon(icon []byte) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(icon)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>Plain box</title>"))
	})
	return httptest.NewServer(mux)
}

func foundIconCount(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE category_id = ?", database.FoundIconsCategoryID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFoundIcon_SameLibraryIconByEveryRoute(t *testing.T) {
	_, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	icon := solidPNG(t, color.RGBA{200, 30, 30, 255})
	srv := siteWithIcon(icon)
	defer srv.Close()

	// The lookup (tile dialog, Add to HOPS): the page's icon, as a candidate; nothing saved yet.
	code, look := c.do("POST", "/api/lookup", map[string]any{"url": srv.URL + "/"})
	dataURL, _ := look["iconUrl"].(string)
	if code != 200 || look["iconSource"] != "page" || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("lookup: %d %v", code, look)
	}
	if n := foundIconCount(t, db); n != 0 {
		t.Fatalf("a lookup saved %d icons; a cancelled dialog must leave nothing", n)
	}
	// Saving the tile (tile dialog, Add to HOPS): one library icon.
	code, saved := c.do("POST", "/api/icons/found", map[string]any{"dataUrl": dataURL, "name": "Plain box"})
	libURL, _ := saved["url"].(string)
	if code != 200 || !strings.HasPrefix(libURL, "/icons/found-") || saved["created"] != true {
		t.Fatalf("found icon: %d %v", code, saved)
	}

	// Discovery: two rows with the same favicon (as a scan stores it).
	st := discovery.NewStore(db)
	scanID := "scan-found-1"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", "", 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"row-a", "row-b"} {
		if err := st.InsertResult(&discovery.Result{
			ID: id, ScanID: scanID, Host: "192.0.2.50", Port: 80, DetectorID: "core/http-fallback",
			Confidence: "medium", Category: discovery.CategoryOther, SuggestedName: "Plain box " + id,
			SuggestedURL: "http://192.0.2.50/" + id, CurateState: discovery.CuratePending,
			RawFingerprint: map[string]interface{}{"favicon_data_url": discovery.FaviconDataURL("image/png", icon)},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	_, scan := c.do("GET", "/api/discovery/scans/"+scanID, nil)
	row := scan["results"].([]any)[0].(map[string]any)
	if row["tileIconUrl"] != dataURL {
		t.Fatalf("the row shows %v, want the page's icon as found", row["tileIconUrl"])
	}
	body := promoteBody("row-a")
	body["resultIds"] = []string{"row-a", "row-b"}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", body); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	for _, tile := range otherFolderTiles(t, db) {
		if tile["iconUrl"] != libURL {
			t.Errorf("tile %v has icon %v, want the library's %s", tile["name"], tile["iconUrl"], libURL)
		}
	}
	if n := foundIconCount(t, db); n != 1 {
		t.Fatalf("%d library icons for one picture, want 1", n)
	}
}

func otherFolderTiles(t *testing.T, db *sql.DB) []configdoc.Obj {
	t.Helper()
	root := storedDash(t, db, "d1")["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	var out []configdoc.Obj
	for _, ch := range root["children"].([]any) {
		f := ch.(configdoc.Obj)
		if f["kind"] == "folder" && f["name"] == "Other" {
			for _, k := range f["content"].(configdoc.Obj)["children"].([]any) {
				out = append(out, k.(configdoc.Obj))
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no tiles in Other")
	}
	return out
}

// A refused Add leaves no library icon behind.
func TestFoundIcon_RefusedAddSavesNothing(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	st := discovery.NewStore(db)
	scanID := "scan-found-2"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", "", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertResult(&discovery.Result{
		ID: "row-x", ScanID: scanID, Host: "192.0.2.51", Port: 80, DetectorID: "core/http-fallback",
		Confidence: "medium", Category: discovery.CategoryOther, SuggestedName: "Box",
		SuggestedURL: "http://192.0.2.51/", CurateState: discovery.CuratePending,
		CurateOverrides: map[string]interface{}{"awayUrl": "javascript:alert(1)"},
		RawFingerprint:  map[string]interface{}{"favicon_data_url": discovery.FaviconDataURL("image/png", solidPNG(t, color.Black))},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	if code, _ := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody("row-x")); code != 400 {
		t.Fatalf("promote: %d, want 400", code)
	}
	if n := foundIconCount(t, db); n != 0 {
		t.Fatalf("%d library icons after a refused Add", n)
	}
}

// ICO favicons (the usual kind): a PNG inside is used as it is, a bitmap is read.
func TestFoundIcon_ICO(t *testing.T) {
	inner := solidPNG(t, color.RGBA{0, 0, 255, 255})
	ico := func(pic []byte, w, h byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.LittleEndian, []uint16{0, 1, 1})
		b.Write([]byte{w, h, 0, 0})
		_ = binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
		_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(pic)), 22})
		b.Write(pic)
		return b.Bytes()
	}
	if got, err := icoImage(ico(inner, 16, 16)); err != nil || !bytes.Equal(got, inner) {
		t.Fatalf("PNG in ICO: %v", err)
	}
	// A 2×2 32-bit bitmap (BITMAPINFOHEADER, height doubled, then the AND mask).
	var dib bytes.Buffer
	_ = binary.Write(&dib, binary.LittleEndian, []int32{40, 2, 4})
	_ = binary.Write(&dib, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&dib, binary.LittleEndian, []uint32{0, 16, 0, 0, 0, 0})
	for i := 0; i < 4; i++ {
		dib.Write([]byte{0, 255, 0, 255})
	}
	dib.Write(make([]byte, 8)) // AND mask: 2 rows of 4 bytes
	out, err := icoImage(ico(dib.Bytes(), 2, 2))
	if err != nil {
		t.Fatalf("bitmap in ICO: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 2 || img.Bounds().Dy() != 2 {
		t.Fatalf("decoded %v %v", img, err)
	}
	if _, err := icoImage([]byte("not an icon")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestFoundIcon_RefusesWhatAnUploadRefuses(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	for _, tc := range []struct{ data, want string }{
		{"data:text/html;base64,PGI+", "type HOPS can't use"},
		{"data:image/png;base64,bm90IGEgcG5n", "isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"},
		{"https://example.invalid/x.png", "not an image"},
	} {
		code, resp := c.do("POST", "/api/icons/found", map[string]any{"dataUrl": tc.data, "name": "x"})
		msg, _ := resp["error"].(string)
		if code != 400 || !strings.Contains(msg, tc.want) || strings.Contains(msg, "image:") || strings.Contains(msg, "unknown format") {
			t.Errorf("%s: %d %v (want words, never the decoder's text)", tc.data, code, resp)
		}
	}
}

// Taking back an icon saved for a failed Add never removes one that a tile
// uses meanwhile (another Add or a tile dialog got the same picture).
func TestFoundIcon_TakeBackKeepsAnIconInUse(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	data := discovery.FaviconDataURL("image/png", solidPNG(t, color.White))
	_, saved := c.do("POST", "/api/icons/found", map[string]any{"dataUrl": data, "name": "Box"})
	url, _ := saved["url"].(string)
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	d := storedDashboards(doc)["d1"]
	tab := d["tabs"].([]any)[0].(configdoc.Obj)
	root := tab["root"].(configdoc.Obj)
	root["children"] = append(root["children"].([]any), configdoc.Obj{"id": "tile-used", "kind": "tile", "name": "Box", "url": "http://192.0.2.9/", "iconUrl": url, "size": "medium", "placement": configdoc.Obj{"x": 40, "y": 40, "w": 4, "h": 4}})
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	r.removeFoundIcon(url)
	if n := foundIconCount(t, db); n != 1 {
		t.Fatalf("an icon in use was removed (%d left)", n)
	}
}
