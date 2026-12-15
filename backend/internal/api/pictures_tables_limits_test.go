package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.12 b5a2: limits and failures of the tables' picture routes the old code's tests checked: Preview's rate
// limit, From address's body limits, adds at the same moment (run these with -race), and a category icon check
// that fails.

// noisePNG is a w×w PNG of random pixels (it barely compresses: its size is about w×w×4 bytes).
func noisePNG(t *testing.T, w int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(rng.IntN(256))
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Preview is the lookup's rate limit: past it, each kind says in its own words to wait a minute; nothing is stored.
func TestTablesFromAddressPreviewRateLimit(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{200, 10, 10, 255}))
	before := tableCount(t, db, `SELECT count(*) FROM picture_files`)
	for i := range lookupPerMinute {
		if code, b := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.png"}, session, csrf); code != http.StatusOK {
			t.Fatalf("preview %d (within the limit): %d %v", i+1, code, b)
		}
	}
	for _, tc := range []struct{ route, want string }{
		{"/api/icons/from-address", "Too many icon addresses were tried in the last minute. Wait a minute, then try again."},
		{"/api/backgrounds/from-address", "Too many background addresses were tried in the last minute. Wait a minute, then try again."},
	} {
		code, b := send(t, h, http.MethodPost, tc.route, map[string]any{"url": srv.URL + "/logo.png"}, session, csrf)
		if msg, _ := b["error"].(string); code != http.StatusTooManyRequests || msg != tc.want || b["dataUrl"] != nil {
			t.Errorf("%s past the limit: %d %v", tc.route, code, b)
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files`); n != before {
		t.Fatalf("previews stored %d pictures", n-before)
	}
}

// From address takes a data: address bigger than the 1 MB every other route allows, up to the upload limit; a
// picture over the limit, or a body too big to hold one within it, is 413 in the upload's words, and nothing is
// stored.
func TestTablesFromAddressBodyLimits(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	files := func() int { return tableCount(t, db, `SELECT count(*) FROM picture_files`) }

	pic := noisePNG(t, 520) // about 1.08 MB: its data: address is about 1.44 MB
	big := pngDataURL(pic)
	if len(big) <= int(defaultBodyCap) || len(pic) >= 2*settings.MB {
		t.Fatalf("set-up: a %d-byte picture in a %d-byte data: address", len(pic), len(big))
	}
	before := files()
	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		if code, b := send(t, h, http.MethodPost, route, map[string]any{"dataUrl": big, "name": "Noise"}, session, csrf); code != http.StatusOK {
			t.Fatalf("%s with a %d-byte data: address: %d %v", route, len(big), code, b)
		}
	}
	if n := files(); n != before+2 { // the icon is made a 128×128 PNG: a file of its own
		t.Fatalf("the Adds as an icon and as a background stored %d files, want 2", n-before)
	}

	setUploadLimit(t, r, settings.KeyUploadMaxBytesIcon, settings.MB)
	setUploadLimit(t, r, settings.KeyUploadMaxBytesBackground, settings.MB)
	other := noisePNG(t, 515) // a new picture just over 1 MB, whose body is within what the limit lets in
	overPic := pngDataURL(other)
	bodyCap := settings.MB*4/3 + multipartOverhead
	if len(other) <= settings.MB || len(overPic)+64 >= bodyCap {
		t.Fatalf("set-up: a %d-byte picture in a %d-byte data: address (body cap %d)", len(other), len(overPic), bodyCap)
	}
	tooBig := pngDataURL(noisePNG(t, 800)) // a body past what the limit lets in
	before = files()
	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		for _, tc := range []struct{ what, dataURL string }{{"a picture over the limit", overPic}, {"a body over the limit", tooBig}} {
			code, b := send(t, h, http.MethodPost, route, map[string]any{"dataUrl": tc.dataURL, "name": "Too big"}, session, csrf)
			msg, _ := b["error"].(string)
			if code != http.StatusRequestEntityTooLarge || !strings.Contains(msg, "Settings › Global settings › Uploads") || !strings.Contains(msg, "1 MB") {
				t.Errorf("%s, %s: %d %q", route, tc.what, code, msg)
			}
		}
	}
	if n := files(); n != before {
		t.Fatalf("refused Adds stored %d pictures", n-before)
	}
}

// at sends reqs to h all at once and gives each answer, in order.
func at(h http.Handler, reqs []*http.Request) []*httptest.ResponseRecorder {
	out := make([]*httptest.ResponseRecorder, len(reqs))
	var start, done sync.WaitGroup
	start.Add(1)
	for i, req := range reqs {
		out[i] = httptest.NewRecorder()
		done.Add(1)
		go func() {
			defer done.Done()
			start.Wait()
			h.ServeHTTP(out[i], req)
		}()
	}
	start.Done()
	done.Wait()
	return out
}

func jsonRequest(t *testing.T, method, path string, body any, session, csrf string) *http.Request {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return authedRequest(method, path, bytes.NewReader(b), session, csrf)
}

// Adds at the same moment: every category is kept, one picture sent eight times is one entry and one file, and
// the category limit holds.
func TestTablesPicturesAddedAtOnce(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)

	// 30 background categories at once: all kept, each its own.
	var reqs []*http.Request
	for i := range 30 {
		reqs = append(reqs, jsonRequest(t, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("Trip %02d", i)}, session, csrf))
	}
	refs := map[string]bool{}
	for i, w := range at(h, reqs) {
		var b map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &b)
		ref, _ := b["ref"].(string)
		if w.Code != http.StatusOK || ref == "" {
			t.Fatalf("category %d: %d %s", i, w.Code, w.Body.String())
		}
		refs[ref] = true
	}
	if n := tableCount(t, db, `SELECT count(*) FROM background_categories WHERE builtin_key IS NULL AND name LIKE 'Trip %'`); len(refs) != 30 || n != 30 {
		t.Fatalf("30 categories added at once: %d refs, %d kept", len(refs), n)
	}

	// One picture added from its address 8 times at once: one entry, one file.
	pic := solidPNG(t, color.RGBA{30, 160, 90, 255})
	sum := sha256.Sum256(pic)
	sha := hex.EncodeToString(sum[:])
	reqs = nil
	for range 8 {
		reqs = append(reqs, jsonRequest(t, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": pngDataURL(pic), "name": "Green"}, session, csrf))
	}
	added, entries := 0, map[string]bool{}
	for i, w := range at(h, reqs) {
		var b map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &b)
		if w.Code != http.StatusOK {
			t.Fatalf("Add %d: %d %s", i, w.Code, w.Body.String())
		}
		entries[entryOf(t, b)["ref"].(string)] = true
		if b["reused"] == false {
			added++
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, sha); n != 1 || added != 1 || len(entries) != 1 {
		t.Fatalf("one picture added 8 times at once: %d entries, %d said added, %d refs", n, added, len(entries))
	}
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, sha); n != 1 {
		t.Fatalf("one picture added 8 times at once: %d file rows", n)
	}

	// The limit: 5 short of it, 20 at once: 5 kept, 15 refused in words.
	have := tableCount(t, db, `SELECT count(*) FROM background_categories WHERE builtin_key IS NULL`)
	for i := have; i < store.MaxCategories-5; i++ {
		if code, b := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("Fill %03d", i)}, session, csrf); code != http.StatusOK {
			t.Fatalf("filling to the limit, %d: %d %v", i, code, b)
		}
	}
	reqs = nil
	for i := range 20 {
		reqs = append(reqs, jsonRequest(t, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": fmt.Sprintf("Last %02d", i)}, session, csrf))
	}
	kept, refused := 0, 0
	for i, w := range at(h, reqs) {
		switch {
		case w.Code == http.StatusOK:
			kept++
		case w.Code == http.StatusBadRequest && strings.Contains(w.Body.String(), fmt.Sprintf("you have %d categories here, the most HOPS keeps. Delete one first", store.MaxCategories)):
			refused++
		default:
			t.Errorf("Add at the limit %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM background_categories WHERE builtin_key IS NULL`); kept != 5 || refused != 15 || n != store.MaxCategories {
		t.Fatalf("20 at once, 5 short of the limit: %d kept, %d refused, %d categories now (limit %d)", kept, refused, n, store.MaxCategories)
	}
}

// A category icon HOPS can't check (its icons can't be read) is a failure in plain words, 500, never taken as the
// icon being gone and never stored: Add category and Edit… alike.
func TestTablesCategoryIconCheckFailure(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, c := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Servers"}, session, csrf)
	ref, _ := c["ref"].(string)
	if ref == "" {
		t.Fatalf("set-up: %v", c)
	}
	before := tableCount(t, db, `SELECT count(*) FROM icon_categories`)
	mustExecT(t, db, `ALTER TABLE icons RENAME TO icons_gone`)
	for _, tc := range []struct {
		what, method, path string
		body               map[string]any
	}{
		{"Add category", http.MethodPost, "/api/icon-categories", map[string]any{"name": "Routers", "icon": "mdi:router"}},
		{"Add category, an icon of yours", http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "Routers", "icon": "yours:1"}},
		{"Edit…", http.MethodPut, "/api/icon-categories/" + ref, map[string]any{"icon": "mdi:server"}},
	} {
		code, b := send(t, h, tc.method, tc.path, tc.body, session, csrf)
		msg, _ := b["error"].(string)
		if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't make the change, nothing was changed.") ||
			!strings.Contains(msg, "Settings › Global settings") || strings.Contains(msg, "icons_gone") || strings.Contains(msg, "SQL") {
			t.Errorf("%s: %d %q", tc.what, code, msg)
		}
	}
	mustExecT(t, db, `ALTER TABLE icons_gone RENAME TO icons`)
	if n := tableCount(t, db, `SELECT count(*) FROM icon_categories`); n != before {
		t.Fatalf("a failed check stored %d categories", n-before)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM icon_categories WHERE id = ? AND icon_id IS NOT NULL`, strings.TrimPrefix(ref, "yours:")); n != 0 {
		t.Fatal("a failed check changed the category's icon")
	}
}
