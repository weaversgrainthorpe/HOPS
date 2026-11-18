package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

const fpPath = "/api/discovery/fingerprints"

func errText(out map[string]interface{}) string {
	s, _ := out["error"].(string)
	return s
}

func TestFingerprintCRUD(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES ('fp-cat', 'Cat', 'mdi:cat', 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)", "mywiki", "My Wiki", "x", "fp-cat"); err != nil {
		t.Fatal(err)
	}

	code, out := c.do("GET", fpPath, nil)
	if code != 200 || out["limit"].(float64) != 5000 {
		t.Fatalf("list: %d %v", code, out)
	}
	if l, ok := out["fingerprints"].([]interface{}); !ok {
		t.Fatalf("fingerprints must be an array, got %v", out["fingerprints"])
	} else if n := adminFingerprintRows(l); n != 0 {
		t.Fatalf("expected no admin rows (built-ins only), got %d: %v", n, l)
	}

	code, out = c.do("POST", fpPath, map[string]interface{}{"hash": -12345, "name": "My Wiki", "category": "other", "icon": "mdi:book-open-variant", "hint": "behind proxy"})
	if code != 201 || out["source"] != "added" || out["enabled"] != true || out["name"] != "My Wiki" {
		t.Fatalf("add: %d %v", code, out)
	}
	code, out = c.do("GET", fpPath+"/-12345", nil)
	if code != 200 || out["hint"] != "behind proxy" {
		t.Fatalf("get: %d %v", code, out)
	}
	code, out = c.do("PATCH", fpPath+"/-12345", map[string]interface{}{"name": "Renamed"})
	if code != 200 || out["name"] != "Renamed" || out["hint"] != "behind proxy" || out["icon"] != "mdi:book-open-variant" {
		t.Fatalf("patch should overlay only sent fields: %d %v", code, out)
	}
	code, out = c.do("POST", fpPath, map[string]interface{}{"hash": -12345, "name": "Dup", "category": "other"})
	if code != 409 || !strings.Contains(errText(out), "Renamed") {
		t.Fatalf("dup add: %d %v", code, out)
	}
	code, _ = c.do("PATCH", fpPath+"/777", map[string]interface{}{"name": "x"})
	if code != 404 {
		t.Fatalf("patch unknown: %d", code)
	}
	code, _ = c.do("DELETE", fpPath+"/-12345", nil)
	if code != 200 {
		t.Fatalf("delete: %d", code)
	}
	code, _ = c.do("DELETE", fpPath+"/-12345", nil)
	if code != 404 {
		t.Fatalf("delete again: %d", code)
	}
	code, _ = c.do("GET", fpPath+"/-12345", nil)
	if code != 404 {
		t.Fatalf("get deleted: %d", code)
	}
}

func TestAddUnknownCategoryRefused(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 5, "name": "X", "category": "no-such-category"})
	if code != 400 || !strings.Contains(errText(out), "unknown category") {
		t.Fatalf("%d %v", code, out)
	}
}

func TestAddUnknownIconRefused(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 5, "name": "X", "category": "other", "icon": "nope"})
	if code != 400 || !strings.Contains(errText(out), discovery.UnknownIconWords) {
		t.Fatalf("%d %v", code, out)
	}
}

func TestAddMissingHashRefused(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", fpPath, map[string]interface{}{"name": "X", "category": "other"})
	if code != 400 || !strings.Contains(errText(out), "icon number") {
		t.Fatalf("%d %v", code, out)
	}
}

func TestLookupReportsDetectorClaim(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, det := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "Claimer", "ports": []int{8123}, "faviconHashes": []int32{424242}, "enabled": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create detector: %d %v", code, det)
	}
	code, out := c.do("GET", fpPath+"/424242", nil)
	if code != 200 || out["source"] != "detector" || out["name"] != "Claimer" || out["detectorId"] != det["id"] {
		t.Fatalf("lookup: %d %v", code, out)
	}
	// Adding that hash is refused, naming the detector.
	code, out = c.do("POST", fpPath, map[string]interface{}{"hash": 424242, "name": "X", "category": "other"})
	if code != 409 || !strings.Contains(errText(out), "Claimer") {
		t.Fatalf("add claimed: %d %v", code, out)
	}
	code, _ = c.do("GET", fpPath+"/1", nil)
	if code != 404 {
		t.Fatalf("unknown: %d", code)
	}
}

func TestHashPathMustBeInt32(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	for _, p := range []string{"/99999999999", "/abc", "/99999999999/builtin"} {
		code, out := c.do("GET", fpPath+p, nil)
		if p == "/99999999999/builtin" {
			code, out = c.do("POST", fpPath+p, map[string]interface{}{"off": true})
		}
		if code != 400 || errText(out) == "" {
			t.Errorf("%s: %d %v", p, code, out)
		}
	}
}

func TestSwitchBuiltinBadBody(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, _ := c.do("POST", fpPath+"/5/builtin", map[string]interface{}{})
	if code != 400 {
		t.Fatalf("missing off: %d", code)
	}
	code, _ = c.do("POST", fpPath+"/5/builtin", map[string]interface{}{"off": true})
	if code != 404 {
		t.Fatalf("unknown builtin: %d", code)
	}
}

func TestFingerprintsRequireAuthAndCSRF(t *testing.T) {
	h, _ := setupTestRouter(t)
	for _, tc := range [][2]string{{"GET", fpPath}, {"POST", fpPath}, {"GET", fpPath + "/5"}, {"PATCH", fpPath + "/5"}, {"DELETE", fpPath + "/5"}, {"POST", fpPath + "/5/builtin"}, {"POST", fpPath + "/import"}, {"GET", fpPath + "/export"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("anon %s %s: %d", tc[0], tc[1], w.Code)
		}
	}
	tok, _ := loginTestUserWithCSRF(t, h)
	for _, tc := range [][2]string{{"POST", fpPath}, {"PATCH", fpPath + "/5"}, {"DELETE", fpPath + "/5"}, {"POST", fpPath + "/5/builtin"}, {"POST", fpPath + "/import"}} {
		req := httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("no csrf %s %s: %d", tc[0], tc[1], w.Code)
		}
	}
}

func TestFingerprintIconForms(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	names, err := shippedDashboardIcons()
	if err != nil || len(names) == 0 {
		t.Fatalf("no packaged icons: %v", err)
	}
	slug := names[0]
	hash := 100
	add := func(icon string) (int, map[string]interface{}) {
		hash++
		return c.do("POST", fpPath, map[string]interface{}{"hash": hash, "name": "N", "category": "other", "icon": icon})
	}
	if code, out := add(slug); code != 201 {
		t.Errorf("packaged slug %q: %d %v", slug, code, out)
	}
	if code, out := add("mdi:server-network"); code != 201 {
		t.Errorf("iconify: %d %v", code, out)
	}
	for _, bad := range []string{"foo:", ":bar", "a:b:c", "no-such-packaged-icon-zzz", "Mdi:Foo Bar"} {
		if code, out := add(bad); code != 400 || !strings.Contains(errText(out), discovery.UnknownIconWords) {
			t.Errorf("%q should be refused: %d %v", bad, code, out)
		}
	}
	// The pictures the icon editor gives: a packaged Dashboard Icons picture, and a picture of the
	// icon library (kept as it is: a file name's case matters). A picture that isn't one is refused.
	if code, out := add("/api/icons/dashboard/" + slug + ".svg"); code != 201 || out["icon"] != "/api/icons/dashboard/"+slug+".svg" {
		t.Errorf("packaged picture: %d %v", code, out)
	}
	db.Exec("INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('addr-Ab12','A','', 'uploads','/icons/addr-Ab12.png')")
	if code, out := add("/icons/addr-Ab12.png"); code != 201 || out["icon"] != "/icons/addr-Ab12.png" {
		t.Errorf("library picture: %d %v", code, out)
	}
	for _, bad := range []string{"/icons/not-in-the-library.png", "/api/icons/dashboard/no-such-packaged-icon-zzz.svg", "/etc/passwd", "/icons/../x.png"} {
		if code, out := add(bad); code != 400 || !strings.Contains(errText(out), discovery.UnknownIconWords) {
			t.Errorf("%q should be refused: %d %v", bad, code, out)
		}
	}
	// Mixed case is stored lowercase.
	code, out := add("MDI:Server")
	if code != 201 || out["icon"] != "mdi:server" {
		t.Errorf("mixed case: %d %v", code, out)
	}
	// PATCH: a stored icon that is no longer known says so.
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES ('c2','C','x',0)")
	db.Exec("INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('gone','G','','c2','/icons/gone.png')")
	if code, out := add("/icons/gone.png"); code != 201 {
		t.Fatalf("library picture: %d %v", code, out)
	}
	goneHash := hash
	// A bare icon id is refused (a tile made from it would draw nothing).
	if code, out := add("gone"); code != 400 || !strings.Contains(errText(out), discovery.UnknownIconWords) {
		t.Errorf("bare icon id: %d %v", code, out)
	}
	db.Exec("DELETE FROM icons WHERE id = 'gone'")
	code, out = c.do("PATCH", fpPath+"/"+strconv.Itoa(goneHash), map[string]interface{}{"name": "Renamed"})
	if code != 400 || !strings.Contains(errText(out), "no longer exists. Choose another icon, or No icon") {
		t.Errorf("patch stale icon: %d %v", code, out)
	}
}

func fpMultipart(t *testing.T, files ...[]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for i, f := range files {
		fw, err := mw.CreateFormFile("file", fmt.Sprintf("f%d.csv", i))
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(f)
	}
	mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

func TestImportAndExportRoundTrip(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	body, ct := fpMultipart(t, []byte("hash,name,category,icon\r\n5,Alpha,other,mdi:cat\r\n\r\nx,Bad,other,\r\n5,Dup,other,\r\n"))
	w := c.rawReq("POST", fpPath+"/import", body, ct)
	if w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	var rep map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep["added"] != 1.0 || rep["refused"] != 1.0 || rep["skipped"] != 1.0 || rep["blankLines"] != 1.0 ||
		!strings.Contains(rep["summary"].(string), "blank lines ignored: 1") || len(rep["lines"].([]interface{})) != 3 {
		t.Fatalf("report: %v", rep)
	}
	if v, ok := rep["storeErrors"]; !ok || v != 0.0 {
		t.Fatalf("storeErrors missing from report: %v", rep)
	}
	w = c.rawReq("GET", fpPath+"/export", nil, "")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
		w.Header().Get("Content-Disposition") != `attachment; filename="hops-icon-fingerprints.csv"` ||
		w.Body.String() != "hash,name,category,icon\n5,Alpha,other,mdi:cat\n" {
		t.Fatalf("export: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}

func TestImportBadHeaderIs400(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	body, ct := fpMultipart(t, []byte("a,b\n1,2\n"))
	w := c.rawReq("POST", fpPath+"/import", body, ct)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "hash,name,category,icon") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImportOver1MBIs413(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	big := append([]byte("hash,name,category,icon\n"), bytes.Repeat([]byte("x"), 1<<20)...)
	body, ct := fpMultipart(t, big)
	if w := c.rawReq("POST", fpPath+"/import", body, ct); w.Code != 413 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	// Far over the cap: refused without reading it all.
	body, ct = fpMultipart(t, bytes.Repeat([]byte("x"), 3<<20))
	if w := c.rawReq("POST", fpPath+"/import", body, ct); w.Code != 413 {
		t.Fatalf("huge: %d %s", w.Code, w.Body.String())
	}
}

func TestImportTwoFilesRefused(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	f := []byte("hash,name,category,icon\n1,A,other,\n")
	body, ct := fpMultipart(t, f, f)
	w := c.rawReq("POST", fpPath+"/import", body, ct)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "one file") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if code, out := c.do("GET", fpPath, nil); code != 200 || adminFingerprintRows(out["fingerprints"].([]interface{})) != 0 {
		t.Fatalf("rows were imported: %v", out)
	}
}

// adminFingerprintRows counts the listed rows that are not built-ins (the
// shipped built-in table is not empty, so tests about admin rows skip it).
func adminFingerprintRows(l []interface{}) int {
	n := 0
	for _, r := range l {
		if r.(map[string]interface{})["source"] != "builtin" {
			n++
		}
	}
	return n
}

// Task 74 fix round 1 (review RT6): ?preview=1 over HTTP reports and stores nothing; any other preview value
// is refused (never a real import); the preview needs auth and CSRF like the import.
func TestImportPreviewStoresNothingAndRefusesOtherValues(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	csv := []byte("hash,name,category,icon\r\n5,Alpha,other,mdi:cat\r\n")
	exported := func() string {
		w := c.rawReq("GET", fpPath+"/export", nil, "")
		if w.Code != 200 {
			t.Fatalf("export: %d", w.Code)
		}
		return w.Body.String()
	}
	empty := exported()

	body, ct := fpMultipart(t, csv)
	w := c.rawReq("POST", fpPath+"/import?preview=1", body, ct)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"added":1`) {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	if got := exported(); got != empty {
		t.Fatalf("the preview stored something: %q", got)
	}

	for _, q := range []string{"?preview=true", "?preview=", "?preview=yes", "?preview=1&preview=1"} {
		body, ct := fpMultipart(t, csv)
		w := c.rawReq("POST", fpPath+"/import"+q, body, ct)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "nothing was imported") {
			t.Errorf("%s: %d %s", q, w.Code, w.Body.String())
		}
		if got := exported(); got != empty {
			t.Fatalf("%s imported: %q", q, got)
		}
	}

	tok, _ := loginTestUserWithCSRF(t, h)
	body, ct = fpMultipart(t, csv)
	req := httptest.NewRequest("POST", fpPath+"/import?preview=1", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("preview without CSRF: %d", rec.Code)
	}
}
