package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"hash"
	"image"
	"image/png"
	"math/rand/v2"
	"net/http"
	"strconv"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// countingWriter is an answer that keeps only its length and fingerprint, never its bytes: a test of how much memory
// the server uses to write an answer mustn't hold that answer itself (httptest's recorder keeps it all).
type countingWriter struct {
	header http.Header
	code   int
	n      int64
	sum    hash.Hash
}

func newCountingWriter() *countingWriter {
	return &countingWriter{header: http.Header{}, sum: sha256.New()}
}

func (w *countingWriter) Header() http.Header { return w.header }
func (w *countingWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}
func (w *countingWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	w.n += int64(len(b))
	w.sum.Write(b)
	return len(b), nil
}

// seededNoisePNG is a real PNG of about size bytes, its noise from seed (so each is a different picture), stored
// uncompressed.
func seededNoisePNG(t *testing.T, size int, seed uint64) []byte {
	t.Helper()
	side := 1
	for side*side*4 < size {
		side++
	}
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	r := rand.New(rand.NewPCG(seed, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Uint32())
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Task 5.A7: an export of everything never takes HOPS past the Pi Zero's memory (tenet 4), however big the setup's
// pictures make it. The load test's export of 148 MB (100 backgrounds, 500 icons) took HOPS's memory from about
// 60 MB to 862 MB: the whole file was made in memory, beside every picture's bytes, before a byte was sent. Here 8
// backgrounds of 12 MB make a 128 MB export; HOPS's memory may grow by no more than piZeroImportBudget while it
// writes it, and the answer says its length first (the browser can tell a download that stopped partway) and is
// that long.
func TestAnExportOfEverythingStaysInsideThePiZeroBudget(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	var refs []string
	var pictures int
	for i := range 8 {
		b := seededNoisePNG(t, 12<<20, uint64(i+1))
		pictures += len(b)
		added, err := r.pictureStore().AddBackground(ctx, r.storeDB, store.NewPicture{AddedBy: store.AddedByUpload,
			Bytes: b, Name: "Big " + strconv.Itoa(i+1)})
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, added.Ref)
	}
	id := indexIDs(t, r)[0]
	tree, err := store.Assemble(ctx, r.storeDB, id)
	if err != nil {
		t.Fatal(err)
	}
	tree.Dashboard.Background = &store.Background{Kind: "slideshow", Images: refs}
	if _, err := store.SaveDashboard(ctx, r.storeDB, tree.Dashboard, tree.Dashboard.Revision); err != nil {
		t.Fatal(err)
	}
	session, _ := loginTestUserWithCSRF(t, h)
	req := authedRequest(http.MethodGet, "/api/config/export?scope=dashboards", nil, session, "")
	w := newCountingWriter()
	grew := peakGrowth(t, func() { h.ServeHTTP(w, req) })
	t.Logf("an export of %d MB (pictures %d MB): memory grew %d MB at its peak", w.n>>20, pictures>>20, grew>>20)
	if w.code != http.StatusOK {
		t.Fatalf("export: %d", w.code)
	}
	if w.n < int64(pictures)*4/3 {
		t.Fatalf("the export is %d bytes, smaller than its pictures in base64 (%d)", w.n, int64(pictures)*4/3)
	}
	if got := w.header.Get("Content-Length"); got != strconv.FormatInt(w.n, 10) {
		t.Errorf("Content-Length %q, the answer is %d bytes", got, w.n)
	}
	if grew > piZeroImportBudget {
		t.Errorf("memory grew %d MB at its peak, over the Pi Zero's %d MB", grew>>20, piZeroImportBudget>>20)
	}
}
