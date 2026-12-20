package api

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// Task 5.A5b item 8 (pen test C4, C5): a picture's refusal says its lead once, and says what is really wrong.
func TestPictureRefusalsSayTheirLeadOnceAndWhatIsReallyWrong(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	once := func(what, words, lead string) {
		t.Helper()
		if n := strings.Count(strings.ToLower(words), lead); n != 1 {
			t.Errorf("%s: %q says %q %d times, want once", what, words, lead, n)
		}
	}
	// C4: an icon over the pixel limit, uploaded and added from an address's picture.
	code, body := uploadTo(t, h, "/api/icons/upload", "huge.png", "image/png", shadePNG(t, 61, 2049, 1), map[string]string{"name": "Huge"}, session, csrf)
	errorSays(t, "an icon over the pixel limit", code, body, http.StatusBadRequest, "This icon can't be used: its size (2049×1) is too large")
	words, _ := body["error"].(string)
	once("the upload", words, "can't be used")
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(shadePNG(t, 62, 2049, 1))
	code, body = send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL, "name": "Huge"}, session, csrf)
	errorSays(t, "From address, an icon over the pixel limit", code, body, http.StatusBadRequest, "The icon couldn't be added: its size (2049×1) is too large")
	words, _ = body["error"].(string)
	once("From address", words, "couldn't be added")

	// C5: a real PNG named .svg, added as a background: the name says SVG, the file is a PNG picture.
	code, body = uploadTo(t, h, "/api/backgrounds", "realpng.svg", "image/svg+xml", shadePNG(t, 63, 40, 30), map[string]string{"name": "Real"}, session, csrf)
	errorSays(t, "a PNG named .svg", code, body, http.StatusBadRequest,
		"This background can't be used: its name says it is an SVG picture, but the file is a PNG picture. Rename the file to end in .png, then upload it again.")
	// And a GIF named .png: the same words, for that pair.
	code, body = uploadTo(t, h, "/api/backgrounds", "gif.png", "image/png", gifBytes(t), map[string]string{"name": "Gif"}, session, csrf)
	errorSays(t, "a GIF named .png", code, body, http.StatusBadRequest,
		"This background can't be used: its name says it is a PNG picture, but the file is a GIF picture. Rename the file to end in .gif, then upload it again.")
	// A real SVG is still refused as a kind no background can be.
	code, body = uploadTo(t, h, "/api/backgrounds", "real.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`), map[string]string{"name": "Svg"}, session, csrf)
	errorSays(t, "a real SVG", code, body, http.StatusBadRequest, "it is of a type a background can't be (SVG)")
}
