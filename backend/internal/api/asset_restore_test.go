package api

import (
	"bytes"
	"image"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// TestRestoreAssetsAppliesTheUploadChecks (the old copy's restoreAssetsTracked) is ported to the tables as
// TestImportTablesPicturesGetTheUploadChecks (asset_import_tables_test.go; phase 3.9 b12p).

// Files already on disk that aren't images are never served (e.g. planted
// by an import before this check existed).
func TestAssetRoutesServeOnlyImages(t *testing.T) {
	dir := t.TempDir()
	_, h, _ := setupTestRouterInDir(t, dir)
	for _, k := range []string{"icons", "backgrounds"} {
		if err := os.MkdirAll(filepath.Join(dir, k), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, k, "x.html"), []byte("<html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, k, "x.png"), pngBytes(t), 0o644); err != nil {
			t.Fatal(err)
		}
		if code := served(t, h, "/"+k+"/x.html"); code != 404 {
			t.Errorf("/%s/x.html: %d, want 404", k, code)
		}
		if code := served(t, h, "/"+k+"/x.png"); code != 200 {
			t.Errorf("/%s/x.png: %d, want 200", k, code)
		}
	}
}

// A raster icon over the icon cap is refused with a
// clear 400 from its header alone, before any decode.
func TestIconUploadOverCapRefusedBeforeDecode(t *testing.T) {
	dir := t.TempDir()
	_, router, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, router)
	// 3000×3000 is under the archive/background cap but over the icon cap.
	// The file holds only a 4×4 image's data, so a decode would fail with a
	// different error: "too large" proves the header check refused it first.
	w := uploadIconForm(t, c, "big.png", pngClaiming(t, 3000, 3000), nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "too large") || !strings.Contains(w.Body.String(), "2048") {
		t.Fatalf("over-cap icon: %d %s", w.Code, w.Body.String())
	}
	if _, err := checkImageHeader(pngClaiming(t, 3000, 3000)); err != nil {
		t.Fatalf("3000×3000 must still pass the background cap: %v", err)
	}
	// At the cap it is accepted (a real 2048×2048 image).
	img := image.NewGray(image.Rect(0, 0, store.MaxIconImageSide, store.MaxIconImageSide))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if w := uploadIconForm(t, c, "ok.png", b.Bytes(), nil); w.Code != 200 {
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
