package api

import (
	"encoding/binary"
	"os"
	"testing"
	"unicode/utf16"
)

// A16-2: a file saved with a mark at its start (Notepad's "UTF-8 with BOM") is read as the file it is, and named so.
func TestImport_AFileWithAByteOrderMarkIsRead(t *testing.T) {
	own, err := os.ReadFile("../store/testdata/export_small.json")
	if err != nil {
		t.Fatal(err)
	}
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	for name, f := range map[string]struct {
		data []byte
		kind string
	}{
		"Heimdall's list": {[]byte(`[{"title":"Plex","url":"https://plex.example.lan","tags":[]}]`), "A Heimdall export"},
		"a HOPS 2 export": {v2File(v2Dash("a", "Alpha", "/alpha")), "A HOPS 2 export"},
		"a 3.2.0 export":  {own, "A HOPS 3.2.0 export"},
	} {
		data := append([]byte("\xef\xbb\xbf"), f.data...)
		code, res := c.importFileWith(data, map[string]string{"preview": "true"})
		if code != 200 || res["kind"] != f.kind {
			t.Errorf("%s, preview: %d %v, want %q", name, code, res["error"], f.kind)
		}
		if code, res := c.importFile(data); code != 200 || res["imported"] == float64(0) {
			t.Errorf("%s, import: %d %v", name, code, res)
		}
	}
}

// A16-2: a JSON file saved as UTF-16 (Windows PowerShell's >) can't be read, and the refusal says that and what to do,
// never that it isn't Heimdall's list.
func TestImport_AFileInUTF16IsRefusedForThat(t *testing.T) {
	for name, order := range map[string]binary.AppendByteOrder{"little-endian": binary.LittleEndian, "big-endian": binary.BigEndian} {
		t.Run(name, func(t *testing.T) {
			data := make([]byte, 0, 200)
			for _, u := range utf16.Encode([]rune("\ufeff" + `[{"title":"Plex","url":"https://plex.example.lan","tags":[]}]`)) {
				data = order.AppendUint16(data, u)
			}
			body, ct := importBody(t, data)
			want := "Not imported: this file is saved as UTF-16, as Windows PowerShell saves one, and HOPS can't read it like that. " +
				"Open it in Notepad, click File › Save as, set Encoding to UTF-8, click Save, then import the file again. Nothing was imported."
			if got := importRefused(t, body, ct); got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}
