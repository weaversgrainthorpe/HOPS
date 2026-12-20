package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// piZeroImportBudget is how much an import may add to HOPS's memory at its peak: tenet 4's 256 MB, less the about
// 100 MB HOPS holds at rest (the pen test measured 99 MB before its import; Task 5.A5 C3).
const piZeroImportBudget = 150 << 20

// bigBackgroundPNG is a real PNG of about size bytes (noise, stored uncompressed), a picture a background may be.
func bigBackgroundPNG(t *testing.T, size int) []byte {
	t.Helper()
	side := 1
	for side*side*4 < size {
		side++
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Uint32())
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Task 5.A5b item 3 (pen test F3, C3): no import the limits allow may push HOPS past the Pi Zero's memory (tenet 4).
// Each file is inside the default Largest import (50 MB), and each is read as the server reads it: a 45 MB text
// in an otherwise real export (the pen test's file: HOPS went from 99 MB to 373 MB on its preview), a 5 MB YAML list of
// 2.6 million tiny values (450 MB before it was refused), and this HOPS's own export of a dashboard with a
// 37 MB background, just inside the limit (the biggest real file: a background may be 25 MB uploaded, up to 100 MB
// inside a backup). The most HOPS's
// memory grows while it reads each one, as a preview and as an import, stays inside piZeroImportBudget.
func TestAnImportInsideTheLimitStaysInsideThePiZeroBudget(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	var doc map[string]any
	if err := json.Unmarshal(c.export("?scope=dashboards"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["padding"] = strings.Repeat("B", 45<<20)
	hugeText, _ := json.Marshal(doc)
	delete(doc, "padding")

	big := bigBackgroundPNG(t, 36<<20+700<<10)
	added, err := r.pictureStore().AddBackground(context.Background(), db, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: big, Name: "Big"})
	if err != nil {
		t.Fatal(err)
	}
	big = nil
	if _, err := db.Exec(`INSERT INTO background_choices (dashboard_id, kind, picture_id, fit) VALUES ('d1', 'picture', ?, 'cover')`, added.ID); err != nil {
		t.Fatal(err)
	}
	withBackground := c.export("?scope=dashboards")
	if len(withBackground) < 48<<20 || len(withBackground) > 50<<20 {
		t.Fatalf("the export with its background is %d MB, want 48 to 50 MB (just inside the default limit)", len(withBackground)>>20)
	}

	for _, f := range []struct {
		name string
		file []byte
		ok   bool // imported (else refused, in words)
	}{
		{"a 45 MB text in a real export", hugeText, true},
		{"a 5 MB YAML list of tiny values", []byte("[" + strings.Repeat("a,", 5<<19) + "a]"), false},
		{"this HOPS's export with a 37 MB background", withBackground, true},
	} {
		for _, path := range []string{"/api/config/import?preview=true", "/api/config/import"} {
			code, resp, grew := importMeasuredAt(t, c, path, f.file)
			t.Logf("%s (%d MB), %s: %d, memory grew %d MB at its peak", f.name, len(f.file)>>20, path, code, grew>>20)
			if f.ok && code != http.StatusOK || !f.ok && code != http.StatusBadRequest {
				t.Errorf("%s, %s: %d %.300v", f.name, path, code, resp)
			}
			if grew > piZeroImportBudget {
				t.Errorf("%s, %s: memory grew %d MB at its peak, over the Pi Zero's %d MB", f.name, path, grew>>20, piZeroImportBudget>>20)
			}
		}
	}
}
