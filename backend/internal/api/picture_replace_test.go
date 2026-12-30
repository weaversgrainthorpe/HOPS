package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 5.A8b, U4 (owner 2026-12-22: "replace picture"): an icon's Edit… has Replace picture; every use shows the new
// picture, the icon keeps its name, category and uses, the old picture stays while a backup needs it, and the new file
// meets the upload's checks in the upload's words.

// replaceTo sends file to path as Replace picture does (PUT, multipart: file and the fields), signed in.
func replaceTo(t *testing.T, h http.Handler, path, filename, contentType string, data []byte, fields map[string]string, session, csrf string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	part, err := mw.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="` + filename + `"`},
		"Content-Type":        {contentType},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	req := authedRequest(http.MethodPut, path, &buf, session, csrf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestReplacePictureKeepsTheIconAndItsUses(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, up)
	}
	ref := entryOf(t, up)["ref"].(string)
	var id int64
	var oldSHA, cat string
	if err := db.QueryRow(`SELECT id, picture_sha256, category_id FROM icons WHERE name = 'router'`).Scan(&id, &oldSHA, &cat); err != nil {
		t.Fatal(err)
	}
	// A tile shows it.
	d := wireOf(t, h, session, "d1")
	tile := itemByID(d, "e1")
	tile["icon"] = ref
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}

	code, body := replaceTo(t, h, iconReplacePrefix+ref, "new.png", "image/png", shadePNG(t, 90, 6, 6), nil, session, csrf)
	if code != http.StatusOK || body["ok"] != true || body["name"] != "router" || !strings.HasPrefix(body["address"].(string), "/pictures/") {
		t.Fatalf("replace: %d %v", code, body)
	}
	var newSHA, newCat, name string
	if err := db.QueryRow(`SELECT picture_sha256, category_id, name FROM icons WHERE id = ?`, id).Scan(&newSHA, &newCat, &name); err != nil {
		t.Fatal(err)
	}
	if newSHA == oldSHA || newCat != cat || name != "router" {
		t.Fatalf("after the replace: picture %s (was %s), category %s (was %s), name %q", newSHA, oldSHA, newCat, cat, name)
	}
	if !strings.Contains(body["address"].(string), newSHA) {
		t.Fatalf("the answer's address %v isn't the new picture %s", body["address"], newSHA)
	}
	// The tile still points at the icon, so it shows the new picture.
	if got := itemByID(wireOf(t, h, session, "d1"), "e1")["icon"]; got != ref {
		t.Fatalf("the tile's icon is %v, want %s", got, ref)
	}
	// The backup before the replace needs the old picture: its row and file stay.
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, oldSHA); n != 1 {
		t.Fatalf("the old picture's row went while a backup needs it")
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backup_set_pictures p JOIN backups b ON b.picture_set_id = p.set_id
  WHERE p.picture_sha256 = ? AND b.before_change = 'replacing the picture of the icon "router"'`, oldSHA); n != 1 {
		t.Fatalf("the backup before the replace doesn't name it or doesn't need the old picture (%d)", n)
	}
	matches, _ := filepath.Glob(filepath.Join(r.config.DataDir, "pictures", oldSHA+".*"))
	if len(matches) != 1 {
		t.Fatalf("the old picture's file: %v", matches)
	}
}

// svgWithItsOwnNames is an SVG that declares names of its own, as Adobe Illustrator saves one by default.
const svgWithItsOwnNames = `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [
	<!ENTITY ns_ai "http://ns.adobe.com/AdobeIllustrator/10.0/">
	<!ENTITY ns_svg "http://www.w3.org/2000/svg">
]>
<svg xmlns:i="&ns_ai;" xmlns="&ns_svg;" viewBox="0 0 9 9"><g i:extraneous="self"><rect width="9" height="9"/></g></svg>`

// Upload icons and Replace picture take an SVG that declares its own names (Task 9.05b, R05-1), and HOPS serves its own
// bytes.
func TestUploadAndReplaceTakeAnSVGWithItsOwnNames(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	served := func(address string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, address, nil))
		return w.Body.String()
	}
	code, up := uploadTo(t, h, "/api/icons/upload", "a.svg", "image/svg+xml", []byte(svgWithItsOwnNames), map[string]string{"name": "logo"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("Upload icons: %d %v", code, up)
	}
	if served(entryOf(t, up)["address"].(string)) != svgWithItsOwnNames {
		t.Fatal("Upload icons: HOPS doesn't serve the file's own bytes")
	}
	_, png := uploadTo(t, h, "/api/icons/upload", "b.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	other := strings.Replace(svgWithItsOwnNames, "<rect", "<circle/><rect", 1)
	code, re := replaceTo(t, h, iconReplacePrefix+entryOf(t, png)["ref"].(string), "c.svg", "image/svg+xml", []byte(other), nil, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("Replace picture: %d %v", code, re)
	}
	if served(re["address"].(string)) != other {
		t.Fatal("Replace picture: HOPS doesn't serve the file's own bytes")
	}
}

// A bad file is refused in the upload's own words, and the icon keeps its picture.
func TestReplacePictureRefusesABadFileInTheUploadsWords(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	ref := entryOf(t, up)["ref"].(string)
	picture := func() string {
		var s string
		if err := db.QueryRow(`SELECT picture_sha256 FROM icons WHERE name = 'router'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := picture()
	backups := tableCount(t, db, `SELECT count(*) FROM backups`)
	for _, c := range []struct {
		what, file, ct string
		data           []byte
	}{
		{"not a picture", "notes.txt", "text/plain", []byte("shopping list")},
		{"over the pixel limit", "huge.png", "image/png", shadePNG(t, 61, 2049, 1)},
		{"an SVG that declares its own names, cut short", "e.svg", "image/svg+xml", []byte(svgWithItsOwnNames[:len(svgWithItsOwnNames)-6])},
	} {
		uc, ub := uploadTo(t, h, "/api/icons/upload", c.file, c.ct, c.data, map[string]string{"name": "x"}, session, csrf)
		rc, rb := replaceTo(t, h, iconReplacePrefix+ref, c.file, c.ct, c.data, nil, session, csrf)
		if rc != uc || rc < 400 || rb["error"] == nil || rb["error"] != ub["error"] {
			t.Errorf("%s: replace %d %v; the upload says %d %v", c.what, rc, rb["error"], uc, ub["error"])
		}
	}
	// Over the upload limit: the upload's words too.
	big := append(pngBytes(t), make([]byte, 3<<20)...)
	uc, ub := uploadTo(t, h, "/api/icons/upload", "big.png", "image/png", big, nil, session, csrf)
	rc, rb := replaceTo(t, h, iconReplacePrefix+ref, "big.png", "image/png", big, nil, session, csrf)
	if rc != http.StatusRequestEntityTooLarge || rc != uc || rb["error"] != ub["error"] {
		t.Errorf("too big: replace %d %v; the upload says %d %v", rc, rb["error"], uc, ub["error"])
	}
	if picture() != before {
		t.Fatal("a refused replace changed the picture")
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups`); n != backups {
		t.Fatalf("refused replaces left %d backups (was %d)", n, backups)
	}
}

// The same picture, another icon's picture, a built-in, an icon that's gone: refused, saying why, nothing changed.
func TestReplacePictureRefusalsSayWhy(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	ref := entryOf(t, up)["ref"].(string)
	other := shadePNG(t, 33, 5, 5)
	if code, b := uploadTo(t, h, "/api/icons/upload", "switch.png", "image/png", other, map[string]string{"name": "switch"}, session, csrf); code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, b)
	}
	cases := []struct {
		what, path string
		data       []byte
		code       int
		says       string
	}{
		{"the same picture", iconReplacePrefix + ref, pngBytes(t), http.StatusBadRequest, `that file is already what "router" shows, so nothing was changed`},
		{"another icon's picture", iconReplacePrefix + ref, other, http.StatusBadRequest, `that file is already your icon "switch", so "router" can't show it too: nothing was changed. Use "switch" where you want it, or choose another file`},
		{"a built-in", iconReplacePrefix + "mdi:home", other, http.StatusBadRequest, "built-in icons, which can't be replaced"},
		{"gone", iconReplacePrefix + "yours:9999", shadePNG(t, 44, 5, 5), http.StatusBadRequest, "isn't there any more"},
	}
	for _, c := range cases {
		code, body := replaceTo(t, h, c.path, "x.png", "image/png", c.data, nil, session, csrf)
		words, _ := body["error"].(string)
		if code != c.code || !strings.Contains(words, c.says) {
			t.Errorf("%s: %d %q, want %d saying %q", c.what, code, words, c.code, c.says)
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != 2 {
		t.Fatalf("%d icons of yours", n)
	}
}

// A name or category the same Edit… saves goes with the new picture, all or nothing: a refused name leaves the old
// picture, and says so.
func TestReplacePictureWithANameIsAllOrNothing(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	ref := entryOf(t, up)["ref"].(string)
	var before string
	_ = db.QueryRow(`SELECT picture_sha256 FROM icons WHERE name = 'router'`).Scan(&before)
	code, body := replaceTo(t, h, iconReplacePrefix+ref, "n.png", "image/png", shadePNG(t, 55, 5, 5),
		map[string]string{"name": "   ", "category": "uploads"}, session, csrf)
	if code != http.StatusBadRequest || body["error"] == nil {
		t.Fatalf("a blank name: %d %v", code, body)
	}
	var after string
	_ = db.QueryRow(`SELECT picture_sha256 FROM icons WHERE name = 'router'`).Scan(&after)
	if after != before {
		t.Fatal("the picture changed though the name was refused")
	}
	code, body = replaceTo(t, h, iconReplacePrefix+ref, "n.png", "image/png", shadePNG(t, 55, 5, 5),
		map[string]string{"name": "gateway", "category": "uploads"}, session, csrf)
	if code != http.StatusOK || body["name"] != "gateway" {
		t.Fatalf("with a new name: %d %v", code, body)
	}
}

// A failure partway (HOPS can't write the new picture into its data folder): nothing changed, and said.
func TestReplacePictureThatCantBeWrittenChangesNothing(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, up := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf)
	ref := entryOf(t, up)["ref"].(string)
	var before string
	_ = db.QueryRow(`SELECT picture_sha256 FROM icons WHERE name = 'router'`).Scan(&before)
	dir := filepath.Join(r.config.DataDir, "pictures")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	code, body := replaceTo(t, h, iconReplacePrefix+ref, "n.png", "image/png", shadePNG(t, 66, 5, 5), nil, session, csrf)
	words, _ := body["error"].(string)
	if code < 400 || !strings.Contains(words, "nothing was changed") {
		t.Fatalf("a picture that can't be written: %d %q", code, words)
	}
	var after string
	_ = db.QueryRow(`SELECT picture_sha256 FROM icons WHERE name = 'router'`).Scan(&after)
	if after != before {
		t.Fatal("the icon has a picture HOPS couldn't write")
	}
}

// A background's Edit… replaces its picture the same way (the one Edit picture dialog and the one door).
func TestReplacePictureOfABackground(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, up := uploadTo(t, h, "/api/backgrounds", "sky.png", "image/png", shadePNG(t, 70, 40, 30), map[string]string{"name": "Sky"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, up)
	}
	ref := entryOf(t, up)["ref"].(string)
	code, body := replaceTo(t, h, backgroundReplacePrefix+ref, "sky2.png", "image/png", shadePNG(t, 71, 40, 30), nil, session, csrf)
	if code != http.StatusOK || body["name"] != "Sky" {
		t.Fatalf("replace: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backgrounds WHERE name = 'Sky'`); n != 1 {
		t.Fatalf("%d backgrounds called Sky", n)
	}
}

// An upload whose name one of your icons already has says so, and how to replace that icon's picture instead.
func TestAnUploadSaysWhenItsNameIsTaken(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, b := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", pngBytes(t), map[string]string{"name": "router"}, session, csrf); code != http.StatusOK || b["sameName"] != nil {
		t.Fatalf("the first: %d %v", code, b)
	}
	code, b := uploadTo(t, h, "/api/icons/upload", "router.png", "image/png", shadePNG(t, 12, 5, 5), map[string]string{"name": "Router"}, session, csrf)
	want := `You already had an icon called "Router", so now 2 have that name. To give the one you had this file instead: ` +
		`delete the new one, then click Edit… on the other and use Replace picture`
	if code != http.StatusOK || b["sameName"] != want {
		t.Fatalf("the second: %d %v", code, b["sameName"])
	}
}

// Task 6.1, R5-11: a failed Replace names the thing as its button does.
func TestReplaceWordsNameABackgroundAsOne(t *testing.T) {
	if got := replaceWords(iconRoutes); got != "replace the picture" {
		t.Errorf("an icon: %q", got)
	}
	if got := replaceWords(backgroundRoutes); got != "replace the background" {
		t.Errorf("a background: %q", got)
	}
}
