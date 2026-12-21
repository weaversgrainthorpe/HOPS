package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Task 5.A7: an export of everything is written as it goes (WriteExport), never made whole in memory first. A
// 148 MB export took HOPS's memory to 755 MB on the load test's computer; a Pi Zero (512 MB) would have stopped
// HOPS partway. These pin that the file written is byte for byte the file HOPS has always made.

// writtenExport is what WriteExport writes for file, and the size ExportSize said it would be.
func writtenExport(t *testing.T, file *Export) ([]byte, int64, []byte) {
	t.Helper()
	size, shape, err := ExportSize(file)
	if err != nil {
		t.Fatalf("ExportSize: %v", err)
	}
	var buf bytes.Buffer
	if err := WriteExport(&buf, file); err != nil {
		t.Fatalf("WriteExport: %v", err)
	}
	return buf.Bytes(), size, shape
}

// The written file is the pinned one (testdata/export_small.json, which json.MarshalIndent made), and its size is
// known before a byte of it is written.
func TestWriteExportIsThePinnedFile(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	b, size, _ := writtenExport(t, got.File)
	want, err := os.ReadFile(filepath.Join("testdata", "export_small.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(b, '\n'), want) {
		t.Fatalf("the written export isn't the pinned file:\n got %s", b)
	}
	if size != int64(len(b)) {
		t.Fatalf("ExportSize = %d, the file written is %d bytes", size, len(b))
	}
}

// All the dashboards, every picture, and a file with no pictures at all: each written file is what
// json.MarshalIndent makes of it, with the size said beforehand, and its shape (each picture's bytes left out) has
// the same entries and depth for the import's limits check.
func TestWriteExportIsMarshalIndent(t *testing.T) {
	f := newExportFixture(t)
	all := f.export(t, ExportScope{})
	none := *all.File
	none.ExportContent.Pictures = map[string]ExportPicture{}
	for name, file := range map[string]*Export{"all": all.File, "no pictures": &none} {
		b, size, shape := writtenExport(t, file)
		want, err := json.MarshalIndent(file, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, want) {
			t.Fatalf("%s: the written export isn't json.MarshalIndent's:\n got %s\nwant %s", name, b, want)
		}
		if size != int64(len(b)) {
			t.Fatalf("%s: ExportSize = %d, the file written is %d bytes", name, size, len(b))
		}
		var back Export
		if err := json.Unmarshal(shape, &back); err != nil {
			t.Fatalf("%s: the shape isn't JSON: %v\n%s", name, err, shape)
		}
		if len(back.Pictures) != len(file.Pictures) || len(back.Dashboards) != len(file.Dashboards) {
			t.Fatalf("%s: the shape has %d pictures and %d dashboards, the file %d and %d", name, len(back.Pictures),
				len(back.Dashboards), len(file.Pictures), len(file.Dashboards))
		}
	}
	if len(all.File.Pictures) < 2 {
		t.Fatalf("the fixture's export has %d pictures; the test needs several", len(all.File.Pictures))
	}
}

// ExportFile keeps no picture's bytes: they are read again as the file is written.
func TestExportFileKeepsNoPictureBytes(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{})
	for sha, p := range got.File.Pictures {
		if p.bytes != nil {
			t.Fatalf("the export holds the bytes of picture %s in memory", sha)
		}
		if p.file == "" || p.size <= 0 {
			t.Fatalf("picture %s has no file to read it from (%+v)", sha, p)
		}
	}
}

// A picture whose file changes between the check and the writing stops the writing with an error, never a file
// with other bytes under the picture's fingerprint.
func TestWriteExportPictureChangedMeanwhile(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	plexSHA := fingerprint(pngBytes("icon Plex"))
	if _, has := got.File.Pictures[plexSHA]; !has {
		t.Fatal("the fixture's export has no Plex picture")
	}
	if err := os.WriteFile(f.p.path(plexSHA, "image/png"), pngBytes("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	err := WriteExport(&buf, got.File)
	if err == nil {
		t.Fatal("the export was written with a picture whose file changed after the check")
	}
	var fl *Failure
	if !errors.As(err, &fl) {
		t.Fatalf("the error isn't HOPS's own: %v", err)
	}
	plainWords(t, fl.Plain())
	if bytes.Contains(buf.Bytes(), []byte(`"`+plexSHA+`": "`)) && bytes.HasSuffix(buf.Bytes(), []byte("}")) {
		t.Fatal("a whole file was written anyway")
	}
}
