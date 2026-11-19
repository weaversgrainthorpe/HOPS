package discovery

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// Favicon hash and data: addresses. A scan stashes two values per result in
// raw_fingerprint:
//   - favicon_data_url: the page's own icon (the one favicon rule,
//     pageicon.go: its declared icon, else /favicon.ico) as a data: address
//     (at most ~32 KB) so the UI can show it without another request.
//   - favicon_mmh3:     the icon number (iconNumber, probe.go): the
//     Shodan-compatible MurmurHash3-32 of /favicon.ico when it has one, else
//     the same hash of the page icon shown (favicon_data_url). It is what
//     icon fingerprints and detectors' faviconHashes match against, so the
//     number Diagnostics shows is the number the next scan matches.
//   - favicon_failed:   true when there is no icon number because an icon
//     request failed (the row then says its icon couldn't be read).

// faviconReadCap bounds how many bytes we'll read from a favicon
// response. The vast majority are <8 KB; we cap higher to catch
// occasional larger PNG/SVG icons while still preventing pathological
// servers from sending us 100 MB.
const faviconReadCap = 32 * 1024

// FaviconDataURL is a favicon as a data: address (how a scan stores it and the
// lookup returns it).
func FaviconDataURL(contentType string, body []byte) string {
	return fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(body))
}

// faviconHashOf is the Shodan-convention MMH3 hash of favicon bytes:
// Shodan's MMH3 input is the base64 string with newlines every 76 chars
// (Python's `base64.encodebytes` default). Matching that lines our
// hashes up with the published Shodan corpus.
func faviconHashOf(body []byte) int32 {
	wrapped := wrapBase64ForShodan(base64.StdEncoding.EncodeToString(body))
	return murmur3_32([]byte(wrapped), 0)
}

// wrapBase64ForShodan inserts a "\n" every 76 chars and one at the end —
// the encoding Python's `base64.encodebytes` produces and the input
// `mmh3.hash` consumes when Shodan publishes their favicon corpus.
func wrapBase64ForShodan(b64 string) string {
	const lineLen = 76
	var out strings.Builder
	out.Grow(len(b64) + len(b64)/lineLen + 1)
	for i := 0; i < len(b64); i += lineLen {
		end := i + lineLen
		if end > len(b64) {
			end = len(b64)
		}
		out.WriteString(b64[i:end])
		out.WriteByte('\n')
	}
	return out.String()
}

// guessFaviconContentType sniffs the first few bytes when the server
// didn't bother to set Content-Type. Cheap; covers the formats that
// actually show up as favicons (ICO, PNG, GIF, SVG).
func guessFaviconContentType(b []byte) string {
	if len(b) >= 4 && b[0] == 0x00 && b[1] == 0x00 && b[2] == 0x01 && b[3] == 0x00 {
		return "image/x-icon"
	}
	if len(b) >= 8 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4e && b[3] == 0x47 {
		return "image/png"
	}
	if len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a") {
		return "image/gif"
	}
	// SVG: leading whitespace then "<?xml" or "<svg"
	trimmed := strings.TrimLeft(string(b[:min(len(b), 64)]), " \t\r\n")
	if strings.HasPrefix(trimmed, "<?xml") || strings.HasPrefix(trimmed, "<svg") {
		return "image/svg+xml"
	}
	if len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return "image/jpeg"
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "image/webp"
	}
	return ""
}

// murmur3_32 is the 32-bit MurmurHash3 (x86 variant) that Shodan uses
// to fingerprint favicons. Returns the signed 32-bit form so the result
// matches `mmh3.hash(..., signed=True)` in Python.
//
// Inlined here (~30 lines) instead of pulling in a third-party murmur3
// dep — the algorithm is small and stable, and we'd rather not adopt a
// new go.mod entry for what amounts to a single function call.
func murmur3_32(data []byte, seed uint32) int32 {
	const c1 = 0xcc9e2d51
	const c2 = 0x1b873593

	h := seed
	nblocks := len(data) / 4
	for i := 0; i < nblocks; i++ {
		k := uint32(data[i*4]) | uint32(data[i*4+1])<<8 |
			uint32(data[i*4+2])<<16 | uint32(data[i*4+3])<<24
		k *= c1
		k = (k << 15) | (k >> 17)
		k *= c2
		h ^= k
		h = (h << 13) | (h >> 19)
		h = h*5 + 0xe6546b64
	}

	var k uint32
	tail := data[nblocks*4:]
	switch len(tail) {
	case 3:
		k ^= uint32(tail[2]) << 16
		fallthrough
	case 2:
		k ^= uint32(tail[1]) << 8
		fallthrough
	case 1:
		k ^= uint32(tail[0])
		k *= c1
		k = (k << 15) | (k >> 17)
		k *= c2
		h ^= k
	}

	h ^= uint32(len(data)) // #nosec G115 -- value bounded by construction or masked/shifted to one byte (parsing/encoding), no overflow possible
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16

	return int32(h) // #nosec G115 -- value bounded by construction or masked/shifted to one byte (parsing/encoding), no overflow possible
}
