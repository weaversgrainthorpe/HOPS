package discovery

import (
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
)

// iconFetchFailed says whether an icon request failed, as opposed to
// answering: no answer (err, or nothing), or an answer that is neither the
// icon (2xx) nor "there is none" (404, 410).
func iconFetchFailed(snap *HTTPSnapshot, err error) bool {
	if err != nil || snap == nil {
		return true
	}
	switch {
	case snap.Status >= 200 && snap.Status < 300, snap.Status == http.StatusNotFound, snap.Status == http.StatusGone:
		return false
	}
	return true
}

// iconVariant is a shipped icon's colour variant suffix.
var iconVariant = regexp.MustCompile(`-(light|dark|white)$`)

// displayNameFromIcon is the icon library's naming of a shipped icon (as
// database.formatDisplayName): words split on - and _, each capitalised.
func displayNameFromIcon(name string) string {
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
	}
	return strings.Join(words, " ")
}

// dataURLBytes is the picture in a base64 data: address ("" or another kind gives nil).
func dataURLBytes(dataURL string) []byte {
	rest, ok := strings.CutPrefix(dataURL, "data:")
	if !ok {
		return nil
	}
	meta, b64, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(meta, ";base64") {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil
	}
	return b
}
