package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// Made-up pictures, each a real one-pixel picture that carries s as a text note, so each s is a picture of its own: HOPS
// tells a picture's kind by its first bytes, and an import gives each picture an upload's checks, which read it
// (upload_checks.go; phase 3.9 b12p).
func pngBytes(s string) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		panic(err)
	}
	raw := b.Bytes()
	end := len(raw) - 12 // the IEND chunk: the note goes before it
	text := append([]byte("Comment\x00"), s...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(text)))
	chunk = append(chunk, "tEXt"...)
	chunk = append(chunk, text...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append(append(append([]byte{}, raw[:end]...), chunk...), raw[end:]...)
}

func jpegBytes(s string) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		panic(err)
	}
	raw := b.Bytes()
	com := []byte{0xff, 0xfe, byte((len(s) + 2) >> 8), byte(len(s) + 2)}
	return append(append(append(append([]byte{}, raw[:2]...), com...), s...), raw[2:]...)
}
func svgBytes(s string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><title>` + s + `</title></svg>`)
}
func webmBytes() []byte { return []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01webm") }

func fingerprint(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// pictureFiles is every file in the pictures folder.
func pictureFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// newPictures is a pictures folder under the test's own temporary folder.
func newPictures(t *testing.T) *Pictures {
	t.Helper()
	return NewPictures(filepath.Join(t.TempDir(), "pictures"))
}

// Adding the same bytes twice gives one file and one entry, and the second add says which entry HOPS
// used (ruling "one picture, one id": "if at point of loading new logos we can identify an existing
// logo we should - and inform admin").
func TestDoorSameBytesTwice(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("plex")
	first, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Plex"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Reused || first.Notice != "" || first.Ref != YoursRef(first.ID) || first.Name != "Plex" {
		t.Fatalf("first add = %+v", first)
	}
	sha := fingerprint(b)
	if got := pictureFiles(t, p.Dir()); !slices.Equal(got, []string{sha + ".png"}) {
		t.Fatalf("files after the first add: %v", got)
	}
	again, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: slices.Clone(b), Name: "Another name"})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Reused || again.ID != first.ID || again.Name != "Plex" {
		t.Fatalf("second add = %+v; want the first entry, reused", again)
	}
	if want := `This picture is already one of your icons, "Plex"; HOPS used that one`; again.Notice != want {
		t.Fatalf("notice %q; want %q", again.Notice, want)
	}
	plainWords(t, again.Notice)
	if got := pictureFiles(t, p.Dir()); len(got) != 1 {
		t.Fatalf("files after the second add: %v", got)
	}
	if n := count(t, db, `SELECT count(*) FROM icons`); n != 1 {
		t.Fatalf("%d icon entries; want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, sha); n != 1 {
		t.Fatalf("%d picture rows; want 1", n)
	}
	// The same file as a background: a background entry of its own, still one file.
	bg, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Plex wall"})
	if err != nil {
		t.Fatal(err)
	}
	if bg.Reused {
		t.Fatalf("a background add reused %+v; Your backgrounds had no such entry", bg)
	}
	again, err = p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "x"})
	if err != nil || again.Notice != `This background is already one of your backgrounds, "Plex wall"; HOPS used that one` {
		t.Fatalf("second background add = %+v, %v", again, err)
	}
	if got := pictureFiles(t, p.Dir()); len(got) != 1 {
		t.Fatalf("files after the background adds: %v", got)
	}
	// Different bytes are a different picture, however alike.
	other, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("plex "), Name: "Plex"})
	if err != nil || other.Reused || other.ID == first.ID {
		t.Fatalf("a different picture = %+v, %v", other, err)
	}
	if got := pictureFiles(t, p.Dir()); len(got) != 2 {
		t.Fatalf("files after a different picture: %v", got)
	}
}

// Each kind of picture gets its own file ending; the entry goes in the category asked for, or the
// list's built-in Uploads category (a thin row, decision 2).
func TestDoorKindsAndCategories(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for _, c := range []struct {
		b    []byte
		want string
	}{{jpegBytes("a"), ".jpg"}, {svgBytes("b"), ".svg"}, {[]byte("GIF89a....."), ".gif"}, {[]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), ".webp"}} {
		a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: c.b, Name: "N"})
		if err != nil {
			t.Fatalf("%s: %v", c.want, err)
		}
		if _, err := os.Stat(filepath.Join(p.Dir(), fingerprint(c.b)+c.want)); err != nil {
			t.Fatalf("%s: %v (entry %+v)", c.want, err, a)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE c.builtin_key = 'uploads' AND c.name IS NULL`); n != 4 {
		t.Fatalf("%d icons in the built-in Uploads category; want 4", n)
	}
	a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("media"), Name: "Jellyfin", Category: "media"})
	if err != nil {
		t.Fatal(err)
	}
	var key string
	if err := db.QueryRow(`SELECT c.builtin_key FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE i.id = ?`, a.ID).Scan(&key); err != nil || key != "media" {
		t.Fatalf("category %q, %v", key, err)
	}
	mine, err := AddCategory(ctx, db, IconCategories, "Mine", "")
	if err != nil {
		t.Fatal(err)
	}
	a, err = p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("mine"), Name: "M", Category: mine.Ref})
	if err != nil {
		t.Fatal(err)
	}
	var cat int64
	if err := db.QueryRow(`SELECT category_id FROM icons WHERE id = ?`, a.ID).Scan(&cat); err != nil || cat != mine.ID {
		t.Fatalf("category %d, %v; want %d", cat, err, mine.ID)
	}
	b, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: webmBytes(), Name: "Moving"})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM backgrounds b JOIN background_categories c ON c.id = b.category_id WHERE b.id = ? AND c.builtin_key = 'uploaded'`, b.ID); n != 1 {
		t.Fatal("a background of yours isn't in the built-in Uploads background category")
	}
}

// What the door refuses, in plain words, with nothing written.
func TestDoorRefusals(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	before := dump(t, db)
	for _, c := range []struct {
		name string
		add  func() (*Added, error)
		says string
	}{
		{"empty", func() (*Added, error) { return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Name: "N"}) }, "the file is empty"},
		{"not a picture", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte("hello there"), Name: "N"})
		}, "isn't a picture HOPS can use"},
		{"html", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte("<html><svg></svg></html>"), Name: "N"})
		}, "isn't a picture HOPS can use"},
		{"video icon", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: webmBytes(), Name: "N"})
		}, "isn't a picture HOPS can use"},
		// N2 (R3.4 review): an SVG that declares its own entities is refused, saying why and what to do; one that uses
		// them too.
		{"svg declaring entities", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Name: "N", Bytes: []byte(`<!DOCTYPE svg [<!ENTITY a "b">]><svg xmlns="http://www.w3.org/2000/svg"></svg>`)})
		}, "this SVG declares its own entities, which HOPS doesn't accept. Save it again without them, then upload it"},
		{"svg using its entities", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Name: "N", Bytes: []byte(`<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY a "b">]><svg xmlns="http://www.w3.org/2000/svg"><title>&a;</title></svg>`)})
		}, "this SVG declares its own entities, which HOPS doesn't accept. Save it again without them, then upload it"},
		{"blank name", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("x"), Name: "  "})
		}, "needs a name"},
		{"unknown built-in category", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("x"), Name: "N", Category: "no-such-category"})
		}, "isn't there any more"},
		{"category of yours gone", func() (*Added, error) {
			return p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("x"), Name: "N", Category: "yours:99"})
		}, "isn't there any more"},
		{"another list's built-in category", func() (*Added, error) {
			return p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("x"), Name: "N", Category: "uploads"})
		}, "isn't there any more"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.add()
			var r *Refused
			if !errors.As(err, &r) {
				t.Fatalf("got %v; want a refusal", err)
			}
			if !strings.Contains(r.Plain(), c.says) {
				t.Fatalf("%q doesn't say %q", r.Plain(), c.says)
			}
			plainWords(t, r.Plain())
			if dump(t, db) != before || len(pictureFiles(t, p.Dir())) != 0 {
				t.Fatal("a refused add changed something")
			}
		})
	}
}

// Writing the file fails partway: no row, and no file or half file left.
func TestDoorWriteFailsPartway(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	p.ops.write = func(f *os.File, b []byte) (int, error) {
		n, _ := f.Write(b[:len(b)/2])
		return n, errors.New("no space left on device")
	}
	before := dump(t, db)
	_, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("half"), Name: "N"})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Plain(), "couldn't add the picture, nothing was changed") ||
		!strings.Contains(f.Detail(), "no space left") {
		t.Fatalf("got %v; want a failure naming the cause in its detail", err)
	}
	plainWords(t, f.Plain())
	if got := pictureFiles(t, p.Dir()); len(got) != 0 {
		t.Fatalf("left behind: %v", got)
	}
	if dump(t, db) != before {
		t.Fatal("a failed add changed the database")
	}
}

// The row write fails after the file is written: the file the door wrote is removed again, never
// left without its row.
func TestDoorRowFailsAfterTheFile(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	if _, err := db.Exec(`CREATE TRIGGER forced BEFORE INSERT ON icons BEGIN SELECT RAISE(ABORT, 'forced failure'); END`); err != nil {
		t.Fatal(err)
	}
	before := dump(t, db)
	_, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("row"), Name: "N"})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Detail(), "forced failure") {
		t.Fatalf("got %v; want a failure", err)
	}
	if got := pictureFiles(t, p.Dir()); len(got) != 0 {
		t.Fatalf("an orphan file is left: %v", got)
	}
	if dump(t, db) != before {
		t.Fatal("a failed add changed the database")
	}
	// A file that was there before (another entry's) is never removed by a failed add.
	if _, err := db.Exec(`DROP TRIGGER forced`); err != nil {
		t.Fatal(err)
	}
	b := pngBytes("shared")
	if _, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Wall"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER forced BEFORE INSERT ON icons BEGIN SELECT RAISE(ABORT, 'forced failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "N"}); err == nil {
		t.Fatal("the forced failure didn't fail the add")
	}
	if got := pictureFiles(t, p.Dir()); !slices.Equal(got, []string{fingerprint(b) + ".png"}) {
		t.Fatalf("the background's file went with a failed icon add: %v", got)
	}
}

// Inside a WithPictures transaction (an import, a restore, Discovery's Add): the file stays only if the
// transaction commits; a panic in the caller's work rolls back and settles the file too.
func TestDoorInsideTheCallersTransaction(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("tx")
	stop := errors.New("the caller's own work failed")
	var a *Added
	err := p.WithPictures(ctx, db, func(tx *sql.Tx, add *Adder) (err error) {
		if a, err = add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "In"}); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) || len(pictureFiles(t, p.Dir())) != 0 || count(t, db, `SELECT count(*) FROM icons WHERE id = ?`, a.ID) != 0 {
		t.Fatalf("rolled back: %v, files %v", err, pictureFiles(t, p.Dir()))
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the panic didn't come through")
			}
		}()
		_ = p.WithPictures(ctx, db, func(tx *sql.Tx, add *Adder) error {
			if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "In"}); err != nil {
				t.Fatal(err)
			}
			panic("the caller's own work panicked")
		})
	}()
	filesMu.Lock()
	left := len(inFlight)
	filesMu.Unlock()
	if left != 0 || len(pictureFiles(t, p.Dir())) != 0 || count(t, db, `SELECT count(*) FROM icons`) != 0 {
		t.Fatalf("after a panic: %d files still in flight, files %v", left, pictureFiles(t, p.Dir()))
	}
	// The connection was given back: this would wait for ever on HOPS's one connection otherwise.
	var adder *Adder
	err = p.WithPictures(ctx, db, func(tx *sql.Tx, add *Adder) (err error) {
		adder = add
		if a, err = add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "In"}); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE icons SET name = 'Used' WHERE id = ?`, a.ID)
		return err
	})
	if err != nil || len(pictureFiles(t, p.Dir())) != 1 || count(t, db, `SELECT count(*) FROM icons WHERE name = 'Used'`) != 1 {
		t.Fatalf("committed: %v, files %v", err, pictureFiles(t, p.Dir()))
	}
	_, err = adder.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("late"), Name: "Late"})
	var late *Failure
	if !errors.As(err, &late) || !strings.Contains(late.Detail(), "after its transaction ended") {
		t.Fatalf("an adder used after its transaction ended: %v; want the door's own refusal", err)
	}
}

// A picture whose file has gone from disk is written again when the same bytes are added.
func TestDoorWritesAMissingFileAgain(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := svgBytes("again")
	a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Again"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Dir(), fingerprint(b)+".svg")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Again"})
	if err != nil || !again.Reused || again.ID != a.ID {
		t.Fatalf("re-add = %+v, %v", again, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(b) {
		t.Fatalf("the file wasn't written again: %v", err)
	}
}

// Replace picture with the file an entry already shows puts that file back when it is missing or damaged (A05-3), with a
// new name saved in the same Edit…; it is refused only when the file is really there.
func TestReplacePictureWithItsOwnFilePutsAMissingOneBack(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("own")
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Router"})
	if err != nil {
		t.Fatal(err)
	}
	bg, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Sea"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Dir(), fingerprint(b)+".png")
	for _, c := range []struct {
		what    string
		harm    func() error
		replace func() (*Replaced, error)
		name    string
	}{
		{"an icon's missing file", func() error { return os.Remove(path) }, func() (*Replaced, error) {
			return p.ReplaceIconPicture(ctx, db, icon.ID, b, &EntryEdit{Name: "Main router", Category: "uploads"})
		}, "Main router"},
		{"a background's missing file", func() error { return os.Remove(path) }, func() (*Replaced, error) {
			return p.ReplaceBackgroundPicture(ctx, db, bg.ID, b, nil)
		}, "Sea"},
		{"a damaged file", func() error { return os.WriteFile(path, []byte("damaged"), 0o600) }, func() (*Replaced, error) {
			return p.ReplaceIconPicture(ctx, db, icon.ID, b, nil)
		}, "Main router"},
	} {
		if err := c.harm(); err != nil {
			t.Fatal(err)
		}
		got, err := c.replace()
		if err != nil || got.Name != c.name || got.Address != icon.Address {
			t.Errorf("%s: %+v, %v", c.what, got, err)
			continue
		}
		if now, err := os.ReadFile(path); err != nil || string(now) != string(b) {
			t.Errorf("%s: it wasn't put back: %v", c.what, err)
		}
	}
	var r *Refused
	if _, err := p.ReplaceIconPicture(ctx, db, icon.ID, b, nil); !errors.As(err, &r) || !strings.Contains(r.Plain(), "already what") {
		t.Errorf("the file is there: %v, want the refusal", err)
	}
}

// An SVG whose text can't be read (not well-formed, or no <svg> picture inside) is refused in one plain
// sentence, nothing stored: the browser couldn't draw it, so it is never kept as a broken picture.
func TestDoorRefusesUnreadableSVG(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	before := dump(t, db)
	for name, svg := range map[string]string{
		"cut short":      `<svg xmlns="http://www.w3.org/2000/svg"><rect width="4"`,
		"unclosed":       `<svg xmlns="http://www.w3.org/2000/svg"><g><rect/></svg>`,
		"two pictures":   `<svg xmlns="http://www.w3.org/2000/svg"></svg><svg></svg>`,
		"text after":     `<svg xmlns="http://www.w3.org/2000/svg"></svg> trailing words`,
		"bad entity use": `<svg xmlns="http://www.w3.org/2000/svg"><text>&nope;</text></svg>`,
	} {
		for _, add := range []func(NewPicture) (*Added, error){
			func(in NewPicture) (*Added, error) { return p.AddIcon(ctx, db, in) },
			func(in NewPicture) (*Added, error) { return p.AddBackground(ctx, db, in) },
		} {
			_, err := add(NewPicture{AddedBy: AddedByUpload, Bytes: []byte(svg), Name: "N"})
			var r *Refused
			if !errors.As(err, &r) || !strings.Contains(r.Plain(), "SVG") || strings.Count(r.Plain(), ". ") > 1 {
				t.Fatalf("%s: %v, want one plain refusal naming the SVG", name, err)
			}
			plainWords(t, r.Plain())
		}
	}
	if dump(t, db) != before || len(pictureFiles(t, p.Dir())) != 0 {
		t.Fatal("a refused SVG changed something")
	}
	ok := `<?xml version="1.0"?><!-- a comment --><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4"/></svg>`
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte(ok), Name: "Fine"}); err != nil {
		t.Fatalf("a readable SVG: %v", err)
	}
}

// svgsBrowsersDraw are good SVGs whose first line isn't the usual one: older drawing programs wrote them, and a browser
// draws each.
var svgsBrowsersDraw = map[string]string{
	"iso-8859-1": "<?xml version=\"1.0\" encoding=\"iso-8859-1\"?>\n<!-- Generator: Adobe Illustrator 16.0.0 -->\n" +
		`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` +
		"<svg xmlns=\"http://www.w3.org/2000/svg\"><title>Caf\xe9</title></svg>",
	"windows-1252": "<?xml version=\"1.0\" encoding=\"windows-1252\"?><svg xmlns=\"http://www.w3.org/2000/svg\"><title>\x93Plex\x94</title></svg>",
	"utf8":         "<?xml version=\"1.0\" encoding=\"utf8\"?><svg xmlns=\"http://www.w3.org/2000/svg\"><title>Café</title></svg>",
	"version 1.1":  `<?xml version="1.1" encoding="UTF-8" standalone="no"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	"byte mark":    "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"utf-8\"?><svg xmlns=\"http://www.w3.org/2000/svg\"></svg>",
	"utf-16":       svgAsUTF16(binary.LittleEndian),
	"utf-16 big":   svgAsUTF16(binary.BigEndian),
}

// svgAsUTF16 is an SVG saved as UTF-16 (a choice in Illustrator's Save as SVG), its byte order mark first (R05-3).
func svgAsUTF16(order binary.AppendByteOrder) string {
	var b []byte
	for _, u := range utf16.Encode([]rune("\ufeff<?xml version=\"1.0\" encoding=\"utf-16\"?><svg xmlns=\"http://www.w3.org/2000/svg\"><title>Café 中</title></svg>")) {
		b = order.AppendUint16(b, u)
	}
	return string(b)
}

// Each is taken as an icon, its own bytes kept (A05-1); one cut short is still refused, whatever its first line says.
func TestDoorTakesSVGsWithAnOlderFirstLine(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for name, svg := range svgsBrowsersDraw {
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: []byte(svg), Name: name}); err != nil {
			t.Errorf("%s: %v (%s)", name, err, detailOf(err))
		} else if got, err := os.ReadFile(filepath.Join(p.Dir(), fingerprint([]byte(svg))+".svg")); err != nil || string(got) != svg {
			t.Errorf("%s: its own bytes aren't kept: %v", name, err)
		}
		if err := TakesIcon([]byte(svg[:len(svg)-len("</svg>")])); err == nil {
			t.Errorf("%s: cut short, it was taken", name)
		}
	}
}

// A disk that is full says so in its plain words: what to check, not only that it failed.
func TestDoorDiskFullSaysWhatToCheck(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	p.ops.write = func(f *os.File, b []byte) (int, error) { return 0, errors.New("no space left on device") }
	_, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("full"), Name: "N"})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Plain(), "has room") || !strings.Contains(f.Plain(), "nothing was changed") {
		t.Fatalf("got %v; want the disk named", err)
	}
	// Any other write failure names the data folder, never the room (dispatch 3.6e item 6).
	p.ops.write = func(f *os.File, b []byte) (int, error) { return 0, errors.New("input/output error") }
	_, err = p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("io"), Name: "N2"})
	if !errors.As(err, &f) || strings.Contains(f.Plain(), "has room") || !strings.Contains(f.Plain(), "Check that HOPS can use its data folder (About HOPS, ") {
		t.Fatalf("got %v; want the data folder named, not the room", err)
	}
	if len(pictureFiles(t, p.Dir())) != 0 {
		t.Fatal("a half file left")
	}
}

// Uploads land in Uploads, pictures Discovery found in Discovered (owner 2026-11-29), unless the caller names a
// category.
func TestDoorDefaultCategoryByOrigin(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for _, c := range []struct {
		by, want string
	}{{AddedByUpload, "uploads"}, {AddedByAddress, "uploads"}, {AddedByDiscovery, "found"}} {
		a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: c.by, Bytes: pngBytes("origin " + c.by), Name: c.by})
		if err != nil {
			t.Fatal(err)
		}
		var key string
		if err := db.QueryRow(`SELECT c.builtin_key FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE i.id = ?`, a.ID).Scan(&key); err != nil || key != c.want {
			t.Fatalf("%s went to %q (%v), want %q", c.by, key, err, c.want)
		}
	}
}
