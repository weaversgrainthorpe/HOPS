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
)

// The icon order of every "new tile from an address" route ends with the
// page's own icon: a candidate until a tile is made, then saved once (by its
// bytes) into the icon library's "Discovered", and the tile uses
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
