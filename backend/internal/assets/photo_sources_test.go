package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

// Every built-in background photo has its source on record: one row in the "Background photos" table of
// THIRD_PARTY_NOTICES.md, with the photographer's name, the photo's own page and the address the picture came
// from. A photo added without one of them fails here.

const (
	photoOriginals     = "../../../scripts/presets/jpeg-originals"
	photoNotices       = "../../../THIRD_PARTY_NOTICES.md"
	photoSection       = "## Background photos"
	photoPagePrefix    = "https://unsplash.com/photos/"
	photoAddressPrefix = "https://images.unsplash.com/photo-"
)

// photoRow is one row of the table: who took the photo, and where it came from.
type photoRow struct{ photographer, source string }

// hasAddress says whether the row's source gives an address, written <like this>, that starts with prefix and
// goes on after it.
func (r photoRow) hasAddress(prefix string) bool {
	_, rest, found := strings.Cut(r.source, "<"+prefix)
	address, _, closed := strings.Cut(rest, ">")
	return found && closed && address != ""
}

// namesPhotographer says whether the row gives a name: not empty, not a dash, not "Not recorded".
func (r photoRow) namesPhotographer() bool {
	return strings.ContainsFunc(r.photographer, unicode.IsLetter) && !strings.EqualFold(r.photographer, "Not recorded")
}

// photoRows reads the section's table: its rows by the file they name (more than one when a file is named
// twice).
func photoRows(t *testing.T, notices string) map[string][]photoRow {
	t.Helper()
	rows := map[string][]photoRow{}
	inSection := false
	for _, line := range strings.Split(notices, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			inSection = line == photoSection
			continue
		}
		if !inSection || !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		first := strings.TrimSpace(cells[0])
		if first == "Background" || strings.Trim(first, "-: ") == "" {
			continue // the heading and the line under it
		}
		if len(cells) != 4 {
			t.Errorf("this row of the Background photos table has %d cells, want 4 (Background, File, Photographer, Source): %s", len(cells), line)
			continue
		}
		file := strings.Trim(strings.TrimSpace(cells[1]), "`")
		rows[file] = append(rows[file], photoRow{photographer: strings.TrimSpace(cells[2]), source: cells[3]})
	}
	return rows
}

func TestEveryBackgroundPhotoHasItsSourceOnRecord(t *testing.T) {
	entries, err := os.ReadDir(photoOriginals)
	if err != nil {
		t.Fatalf("can't read the folder of background photos, so their sources can't be checked: %v", err)
	}
	notices, err := os.ReadFile(photoNotices)
	if err != nil {
		t.Fatalf("can't read THIRD_PARTY_NOTICES.md, so the photos' sources can't be checked: %v", err)
	}
	rows := photoRows(t, string(notices))

	photos := map[string]bool{}
	for _, e := range entries {
		if strings.EqualFold(filepath.Ext(e.Name()), ".jpg") {
			photos[e.Name()] = true
		}
	}
	if len(photos) == 0 {
		t.Fatalf("no .jpg files in %s: the background photos have moved, or are missing", photoOriginals)
	}

	for file := range photos {
		found := rows[file]
		if len(found) == 0 {
			t.Errorf("add a row for %s to the Background photos table in THIRD_PARTY_NOTICES.md: where the photo came from and its licence", file)
			continue
		}
		if len(found) > 1 {
			t.Errorf("%s has %d rows in the Background photos table in THIRD_PARTY_NOTICES.md: keep 1", file, len(found))
			continue
		}
		if !found[0].namesPhotographer() {
			t.Errorf("the row for %s in the Background photos table in THIRD_PARTY_NOTICES.md names no photographer (it says %q): give the name from the photo's own page, or use a photo that has one", file, found[0].photographer)
		}
		if !found[0].hasAddress(photoPagePrefix) {
			t.Errorf("the row for %s in the Background photos table in THIRD_PARTY_NOTICES.md has no page address: add the photo's own page (one that starts %s), or use a photo that has one", file, photoPagePrefix)
		}
		if !found[0].hasAddress(photoAddressPrefix) {
			t.Errorf("the row for %s in the Background photos table in THIRD_PARTY_NOTICES.md has no picture address: add the one the picture was downloaded from (it starts %s)", file, photoAddressPrefix)
		}
	}
	for file := range rows {
		if !photos[file] {
			t.Errorf("the Background photos table in THIRD_PARTY_NOTICES.md has a row for %s, but there is no such photo in scripts/presets/jpeg-originals: remove the row or correct its file name", file)
		}
	}
}
