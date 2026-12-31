package api

import (
	"bytes"
	"image"
	"image/gif"
	"image/png"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// TestRestoreAssetsAppliesTheUploadChecks (the old copy's restoreAssetsTracked) is ported to the tables as
// TestImportTablesPicturesGetTheUploadChecks (asset_import_tables_test.go; phase 3.9 b12p).

// A raster icon over the icon cap is refused with a
// clear 400 from its header alone, before any decode.
func TestIconUploadOverCapRefusedBeforeDecode(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	// 3000×3000 is under the archive/background cap but over the icon cap.
	// The file holds only a 4×4 image's data, so a decode would fail with a
	// different error: "too large" proves the header check refused it first.
	w := uploadPart(t, c, "/api/icons/upload", "big.png", "image/png", pngClaiming(t, 3000, 3000))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "too large") || !strings.Contains(w.Body.String(), "2,048") {
		t.Fatalf("over-cap icon: %d %s", w.Code, w.Body.String())
	}
	if _, err := store.CheckImageHeader(pngClaiming(t, 3000, 3000)); err != nil {
		t.Fatalf("3000×3000 must still pass the background cap: %v", err)
	}
	// At the cap it is accepted (a real 2048×2048 image).
	img := image.NewGray(image.Rect(0, 0, store.MaxIconImageSide, store.MaxIconImageSide))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if w := uploadPart(t, c, "/api/icons/upload", "ok.png", "image/png", b.Bytes()); w.Code != 200 {
		t.Fatalf("at-cap icon: %d %s", w.Code, w.Body.String())
	}
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
