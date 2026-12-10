package hopstime

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// testdata/download_name_cases.json is THE name of a downloaded file: the browser's downloadName
// (frontend/src/lib/utils/download.ts) runs the same file (decision 16).
func TestDownloadName_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/download_name_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			What, Ext, At, Zone, Fallback, Name string
			Time                                bool
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	was := Current()
	defer Restore(was)
	for _, c := range table.Cases {
		ApplyWith(c.Zone, "", "test")
		if Current().Name != c.Zone {
			t.Fatalf("zone %q not applied", c.Zone)
		}
		at, err := time.Parse(time.RFC3339Nano, c.At)
		if err != nil {
			t.Fatal(err)
		}
		if got := DownloadName(c.What, c.Ext, at, c.Time, c.Fallback); got != c.Name {
			t.Errorf("%q %s %s: %q, want %q", c.What, c.At, c.Zone, got, c.Name)
		}
	}
}

// Owner, 2026-12-10 (review 3.6e-h J1, "a"): an old icon or background downloaded from Old files HOPS no longer uses is
// named after its picture's name when HOPS still knows it, else keeps its own file name; the browser's
// oldPictureDownload runs the same cases.
func TestOldPictureDownload_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/download_name_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			PictureName string `json:"pictureName"`
			Name        string `json:"name"`
			Ext         string `json:"ext"`
			Download    string `json:"download"`
		} `json:"oldPictureCases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) < 20 {
		t.Fatalf("%d cases", len(table.Cases))
	}
	for _, c := range table.Cases {
		if got := OldPictureDownload(c.PictureName, c.Name, c.Ext); got != c.Download {
			t.Errorf("%q %q %s: %q, want %q", c.PictureName, c.Name, c.Ext, got, c.Download)
		}
	}
}
