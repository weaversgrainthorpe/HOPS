package hopstime

import (
	"strings"
	"time"
)

// DownloadName is THE name of a file HOPS offers for download: "hops-<what>-<date>.<ext>", with the time after the
// date ("-062311") where several a day are likely (a log, a backup), the date and time in the HOPS time zone as the
// screen shows them, with no zone letter (owner, 2026-12-05: "HOPS's time zone, as on screen"; TENETS.md tenet 13).
// A file HOPS keeps for itself (the backups folder) is named by FileStamp instead: UTC, with a Z. `what` is made
// safe for a file name; a name with no letters or digits HOPS can use ("Дом") gets `fallback` ("dashboard"), else
// "file".
//
// Twin of the browser's downloadName (frontend/src/lib/utils/download.ts) and fileDateStamp (dateTime.ts), for a
// download whose name the server gives; shared cases: backend/internal/hopstime/testdata/download_name_cases.json.
func DownloadName(what, ext string, at time.Time, withTime bool, fallback string) string {
	safe := downloadSlug(what)
	if safe == "" {
		safe = downloadSlug(fallback)
	}
	if safe == "" {
		safe = "file"
	}
	layout := "2006-01-02"
	if withTime {
		layout = "2006-01-02-150405"
	}
	return "hops-" + safe + "-" + at.In(Zone()).Format(layout) + "." + ext
}

// downloadSlug is `what` for a file name: lower case, each run of spaces one "-", only a–z, 0–9 and "-" kept, no "-"
// twice or at either end (the browser's: t.toLowerCase(), /\s+/ → "-", /[^a-z0-9-]/ dropped).
func downloadSlug(what string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(what) {
		if jsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte('-')
			space = false
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if space {
		b.WriteByte('-')
	}
	out := b.String()
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return strings.Trim(out, "-")
}

// jsSpace is a JavaScript \s character (which isn't quite Go's unicode.IsSpace: it has U+FEFF and not U+0085).
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// OldPictureDownload is THE one exception to DownloadName (owner, 2026-12-10, review 3.6e-g H1 "a and a", moved to the
// picture's name by review 3.6e-h J1 "a"): an old icon or background downloaded from Settings › Backups › Old files HOPS
// no longer uses is named after its picture's name, when HOPS still knows it (pictureName: "Router" → "Router.png"), so
// Upload icons or Upload backgrounds, which name a picture from its file's name, name it as it was. Every released HOPS
// saved an uploaded picture under a code ("3fa9c0e1….png"), its name only in the database. The name is made safe for a
// file name (OldPictureStem); one with nothing left, or no name (""), keeps the file's own name (fileName). The ending
// is the file's own when it is its picture kind's (ext: "png", "jpg" …), else ext, so the upload accepts it. Nothing else
// HOPS offers is named this way. Twin of the browser's oldPictureDownload (download.ts); shared cases:
// backend/internal/hopstime/testdata/download_name_cases.json (oldPictureCases).
func OldPictureDownload(pictureName, fileName, ext string) string {
	own := ownName(fileName, ext)
	stem := OldPictureStem(pictureName)
	if stem == "" {
		return own
	}
	return stem + own[strings.LastIndex(own, "."):]
}

// OldPictureStem is a picture's name made safe for a file name: its letters and case kept, each character a file name
// can't hold on Windows, macOS or Linux (/ \ : * ? " < > | and control characters) a space, each run of spaces one, and
// spaces and dots taken from both ends. "" when nothing is left: HOPS then doesn't name the download after it.
func OldPictureStem(name string) string {
	var b strings.Builder
	space := false
	for _, r := range name {
		if r < 0x20 || r >= 0x7f && r <= 0x9f || strings.ContainsRune(`/\:*?"<>|`, r) || jsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return strings.Trim(b.String(), ". ")
}

// ownName is an old file's own name, with its picture kind's ending (ext) added only when its name ends with another
// or none (review 3.6e-g H1).
func ownName(name, ext string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		end := strings.ToLower(name[dot+1:])
		if end == ext || (ext == "jpg" && end == "jpeg") {
			return name
		}
	}
	return name + "." + ext
}
