package discovery

import (
	"context"
	"io"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// StreamPicture fetches the picture at raw (an http(s) address from ParseLookupURL) the lookup's way
// (lookupClient: the shared SSRF policy, an internet address's certificate checked, no environment proxy, no credentials, at most LookupMaxRedirects
// redirects each re-checked), writing its bytes to w as they arrive, so no whole picture is held in memory
// (tenet 4; the one-time copy of old pictures, tenet 10). The caller bounds the time with ctx and the size
// with w (a write fails once the picture is bigger than HOPS takes), and checks what the bytes are.
//
// status is the site's HTTP status. A status outside 200-299 is not an error here: nothing is written, and
// the caller says what it means (404 and 410: the picture isn't there).
func StreamPicture(ctx context.Context, raw string, w io.Writer, lookup netguard.LookupFunc) (status int, err error) {
	u, err := ParseLookupURL(raw)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "HOPS-Lookup/1.0")
	req.Header.Set("Accept", acceptPicture)
	resp, err := doFollowing(lookupClient(lookup), req)
	if err != nil {
		return 0, lookupFailed{words: lookupErrorText(err), cause: err}
	}
	defer func() { _ = resp.Body.Close() }() // read only; a read error is returned below
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, nil
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return resp.StatusCode, err
	}
	return resp.StatusCode, nil
}

// lookupFailed is a fetch that got no answer: Look up's words for it (lookupErrorText), keeping its cause, so a
// caller can still tell an address HOPS never connects to (errors.Is netguard.ErrBlocked, a host name refused at the
// dial) from a site it couldn't reach, one the address sent HOPS on to (errors.Is ErrSentOnBlocked) from the
// address itself, and a certificate that isn't valid (ErrCertNotValid) from one it couldn't check (ErrCertNotChecked).
type lookupFailed struct {
	words string
	cause error
}

func (e lookupFailed) Error() string { return e.words }
func (e lookupFailed) Unwrap() error { return e.cause }
