package discovery

import "net/http"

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
