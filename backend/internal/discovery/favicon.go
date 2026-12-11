package discovery

import (
	"encoding/base64"
	"fmt"
	"strings"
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
