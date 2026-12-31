package discovery

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// Favicon data: addresses. A scan holds the picture of a result's own page
// icon (the one favicon rule, pageicon.go: its declared icon, else
// /favicon.ico; at most ~32 KB) in memory while it is the latest scan
// (Orchestrator.FoundIcon), and stores only its address; Look up returns it
// as a data: address (FoundIcon.DataURL) so the page can show it without
// another request.
//
// No picture is simply no picture: a site with no icon is normal, and the
// row's placeholder says "This site has no icon" (Task 114).

// faviconReadCap bounds how many bytes we'll read from a favicon
// response. The vast majority are <8 KB; we cap higher to catch
// occasional larger PNG/SVG icons while still preventing pathological
// servers from sending us 100 MB.
const faviconReadCap = 32 * 1024

// FaviconDataURL is a picture as a data: address (Look up's page icon, and the pictures the icon and
// background pages fetch from an address).
func FaviconDataURL(contentType string, body []byte) string {
	return fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(body))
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
	if IsSVG(b) {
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

// SVGText is b without its byte order mark, and as UTF-8 when that mark says it is UTF-16 (R05-3): what IsSVG and
// the picture store read. A picture's own bytes are always the ones kept.
func SVGText(b []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xfe")):
		order = binary.LittleEndian
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		order = binary.BigEndian
	default:
		return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	}
	units := make([]uint16, 0, len(b)/2)
	for b = b[2:]; len(b) > 1; b = b[2:] {
		units = append(units, order.Uint16(b))
	}
	return []byte(string(utf16.Decode(units)))
}

// IsSVG: an SVG picture's text starts (after a byte-order mark, an XML declaration, a DOCTYPE, comments and white
// space) with <svg. The one rule for it: a picture fetched from an address and one uploaded (store) are told alike.
func IsSVG(b []byte) bool {
	s := SVGText(b)
	for {
		s = bytes.TrimLeft(s, " \t\r\n")
		switch {
		case bytes.HasPrefix(s, []byte("<?xml")), bytes.HasPrefix(s, []byte("<!--")), bytes.HasPrefix(s, []byte("<!DOCTYPE svg")):
			end := []byte(">")
			if bytes.HasPrefix(s, []byte("<!--")) {
				end = []byte("-->")
			} else if open, close := bytes.IndexByte(s, '['), bytes.IndexByte(s, '>'); bytes.HasPrefix(s, []byte("<!DOCTYPE")) && open >= 0 && open < close {
				// A DOCTYPE with declarations of its own ([…]): still an SVG, so svgReadable can say why it is refused.
				end = []byte("]")
			}
			i := bytes.Index(s, end)
			if i < 0 {
				return false
			}
			s = s[i+len(end):]
			if bytes.Equal(end, []byte("]")) {
				if s = bytes.TrimLeft(s, " \t\r\n"); !bytes.HasPrefix(s, []byte(">")) {
					return false
				}
				s = s[1:]
			}
		default:
			return bytes.HasPrefix(s, []byte("<svg")) && len(s) > 4 && strings.ContainsRune(" \t\r\n>", rune(s[4]))
		}
	}
}
