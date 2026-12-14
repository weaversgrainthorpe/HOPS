package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/gif"
	"image/png"
	"slices"
	"strings"
	"testing"
)

// An export of this HOPS (the current form) gets exactly an upload's checks on each picture it carries (phase 3.9
// b12p, upload_checks.go): a PNG whose header claims 65535×65535 is refused before any decode, and a GIF the file says
// is a JPEG background is refused as a background upload refuses it; neither is stored, each is listed with the
// upload's reason, and what used it shows the plain icon or loses that picture.
func TestImportCurrentFilePicturesGetTheUploadChecks(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{DashboardID: "d"}).File
	swap := func(entries []ExportEntry, name string, b []byte) {
		for i := range entries {
			if entries[i].Name == name {
				delete(file.Pictures, entries[i].Picture)
				entries[i].Picture = fingerprint(b)
				file.Pictures[entries[i].Picture] = base64.StdEncoding.EncodeToString(b)
				return
			}
		}
		t.Fatalf("no entry %q in the file", name)
	}
	swap(file.Icons, "Plex", pngClaimingSize(t, 65535, 65535))
	var g bytes.Buffer
	if err := gif.Encode(&g, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	swap(file.Backgrounds, "Sea", g.Bytes()) // its entry still says image/jpeg
	db, p := created(t), newPictures(t)
	// The preview names each first (phase 3.9 b12q), with the same reason, before anything is changed.
	pv, err := ImportFilePreview(context.Background(), db, fileBytes(t, file), false)
	if err != nil {
		t.Fatal(err)
	}
	wantPreview := []ImportRefusedPicture{
		{List: "icons", Name: "Plex", Refusal: "its size (65535×65535) is too large: at most 2048 pixels per side and 4.2 megapixels"},
		{List: "backgrounds", Name: "Sea", Refusal: "it's really a GIF but says it is a JPEG"},
	}
	if !slices.Equal(pv.Refused, wantPreview) {
		t.Errorf("preview refused %+v, want %+v", pv.Refused, wantPreview)
	}
	got := importFile(t, db, p, fileBytes(t, file))
	want := []ImportMissing{
		{List: "backgrounds", Name: "Sea", Uses: 1, Refusal: "it's really a GIF but says it is a JPEG"},
		{List: "icons", Name: "Plex", Uses: 1, Refusal: "its size (65535×65535) is too large: at most 2048 pixels per side and 4.2 megapixels"},
	}
	if !slices.Equal(got.Missing, want) {
		t.Fatalf("missing %+v, want %+v", got.Missing, want)
	}
	for _, q := range []string{`SELECT count(*) FROM icons WHERE name = 'Plex'`, `SELECT count(*) FROM backgrounds WHERE name = 'Sea'`} {
		if n := count(t, db, q); n != 0 {
			t.Errorf("%s: %d, want 0 (refused, never stored)", q, n)
		}
	}
	if slices.Contains(got.Icons.Added, "Plex") || slices.Contains(got.Backgrounds.Added, "Sea") {
		t.Fatalf("a refused picture is listed as added: %v %v", got.Icons.Added, got.Backgrounds.Added)
	}
}

// pngClaimingSize is a PNG whose header claims w×h but which holds a 1×1 picture's data: a decode would fail (or
// take more memory than a Pi Zero has), so only a header check refuses it by its size.
func pngClaimingSize(t *testing.T, w, h uint32) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	binary.BigEndian.PutUint32(raw[16:], w)
	binary.BigEndian.PutUint32(raw[20:], h)
	binary.BigEndian.PutUint32(raw[29:], crc32.ChecksumIEEE(raw[12:29]))
	if !strings.HasPrefix(string(raw[12:16]), "IHDR") {
		t.Fatal("not an IHDR chunk")
	}
	return raw
}

// Phase 3.9 b12q: the preview's lines for the pictures an upload's checks refuse: one for each kind and reason,
// counted, each picture named once, in the order first met; the reason in the upload's words, as the import's line
// says it; none for none.
func TestImportRefusedPreviewLines(t *testing.T) {
	const unreadable = "it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"
	got := RefusedPreviewLines([]ImportRefusedPicture{
		{List: "icons", Name: "a.png", Refusal: unreadable},
		{List: "backgrounds", Name: "sea.png", Refusal: "it's really a GIF but says it is a PNG"},
		{List: "icons", Name: "b.html", Refusal: unreadable},
		{List: "icons", Name: "a.png", Refusal: unreadable},
	})
	want := []string{
		`2 icons in the file can't be added: "a.png" and "b.html". The reason for each: ` + unreadable +
			`. If you bring in a dashboard that uses one, the import lists where each is used and what to do.`,
		`1 background in the file can't be added: "sea.png". The reason: it's really a GIF but says it is a PNG. If you bring in a dashboard ` +
			`that uses it, the import lists where it is used and what to do.`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n got %q\nwant %q", got, want)
	}
	if got := RefusedPreviewLines(nil); len(got) != 0 {
		t.Errorf("none refused: %q", got)
	}
}
