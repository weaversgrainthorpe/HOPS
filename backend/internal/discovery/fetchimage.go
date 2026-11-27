package discovery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// FetchImage is the icon picker's "From address": one admin-pasted image
// address, fetched once by the server the lookup's way (lookupClient: the
// shared SSRF policy, no environment proxy, no credentials, at most
// LookupMaxRedirects redirects each re-checked, LookupTimeout in all). No new
// fetch code: it is lookupFetch with a picture's checks on the answer.
//
// It reads at most max+1 bytes, so a picture over max is seen as too large
// (Size is then max+1 and Data is nil). Every refusal is an *ImageFetchError
// in words, saying what happened and what to do next.

// FetchedImage is a picture an address returned.
type FetchedImage struct {
	// ContentType is the picture's type, from its bytes (image/png, image/jpeg,
	// image/gif, image/webp, image/svg+xml or image/x-icon).
	ContentType string
	Data        []byte
}

// ImageFetchError is why an address gave no usable picture, in words.
type ImageFetchError struct {
	Words string
	// Reason is what went wrong as a short clause, without what to do next
	// ("no answer within 10 seconds", "it is a web page, not a picture"), for a
	// line that names the address itself (a background HOPS copies in by itself).
	Reason string
	// Unreached: the network wasn't reachable: the name couldn't be found, the connection was refused
	// or there is no route. A site that accepted the connection and then hung or timed out, answered
	// with something that isn't a usable picture, or an address HOPS refuses, is not.
	Unreached bool
	// TooLarge: the picture is over the limit (the caller words the limit).
	TooLarge bool
	// Status is the site's HTTP status when it answered with an error (else 0): 404 and 410 say the
	// picture isn't there (Task 195).
	Status int
	// NotPicture: the site answered, but with something that isn't a picture HOPS can use (a web page,
	// nothing, another type).
	NotPicture bool
}

func (e *ImageFetchError) Error() string { return e.Words }

// copyImageAddress is the "what to do next" for an address that is not a picture.
const copyImageAddress = "Copy the image's own address: right-click the picture › Copy image address."

// FetchImage fetches u (an http(s) address from ParseLookupURL) and returns the
// picture, or an *ImageFetchError.
func FetchImage(ctx context.Context, u *url.URL, max int64, lookup netguard.LookupFunc) (*FetchedImage, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	snap, _, err := lookupFetchAccept(ctx, lookupClient(lookup), u.String(), max+1, acceptPicture)
	if err != nil {
		slog.Warn("icon from address: fetch failed", "component", "icons", "host", u.Hostname(), "error", err)
		reason, unreached := fetchErrorReason(err)
		return nil, &ImageFetchError{Reason: reason, Unreached: unreached, Words: "Couldn't get the picture from that address: " + lookupErrorText(err) + ". Check the address, or save the picture and upload it instead."}
	}
	if snap.Status < 200 || snap.Status > 299 {
		return nil, &ImageFetchError{Status: snap.Status, Reason: fmt.Sprintf("the site answered with an error (HTTP %d %s)", snap.Status, http.StatusText(snap.Status)), Words: fmt.Sprintf("That address answered with an error (HTTP %d %s), not a picture. Check the address: open it in your browser, then right-click the picture › Copy image address.", snap.Status, http.StatusText(snap.Status))}
	}
	if int64(len(snap.Body)) > max {
		return nil, &ImageFetchError{TooLarge: true, Reason: "the picture is too large", Words: "the picture is too large"}
	}
	if len(snap.Body) == 0 {
		return nil, &ImageFetchError{NotPicture: true, Reason: "the site returned nothing", Words: "That address returned nothing (an empty answer), not a picture. " + copyImageAddress}
	}
	if ct := guessFaviconContentType(snap.Body); ct != "" && (ct != "image/svg+xml" || strings.Contains(string(snap.Body[:min(len(snap.Body), 4096)]), "<svg")) {
		return &FetchedImage{ContentType: ct, Data: snap.Body}, nil
	}
	declared := strings.ToLower(strings.TrimSpace(snap.Headers["content-type"]))
	if i := strings.Index(declared, ";"); i >= 0 {
		declared = strings.TrimSpace(declared[:i])
	}
	switch {
	case declared == "text/html" || declared == "application/xhtml+xml" || looksLikeHTML(snap.Body):
		return nil, &ImageFetchError{NotPicture: true, Reason: "it is a web page, not a picture", Words: "That address didn't return a picture (it returned a web page). " + copyImageAddress}
	case strings.HasPrefix(declared, "image/"):
		return nil, &ImageFetchError{NotPicture: true, Reason: fmt.Sprintf("it is a picture of a type HOPS can't use (%s)", declared), Words: fmt.Sprintf("That address returned a picture of a type HOPS can't use (%s). HOPS takes PNG, JPEG, GIF, WebP, SVG and ICO: save the picture in one of those and upload it instead.", declared)}
	case declared != "":
		return nil, &ImageFetchError{NotPicture: true, Reason: fmt.Sprintf("it isn't a picture (it is %s)", declared), Words: fmt.Sprintf("That address didn't return a picture (it returned %s). %s", declared, copyImageAddress)}
	}
	return nil, &ImageFetchError{NotPicture: true, Reason: "it isn't a picture HOPS can read", Words: "That address didn't return a picture HOPS can read. " + copyImageAddress}
}

// looksLikeHTML: a page sent without (or with a wrong) type. A byte-order
// mark and leading comments are skipped; a page that is only a script inside
// <html> or a doctype counts (single-page apps).
func looksLikeHTML(b []byte) bool {
	head := strings.ToLower(string(b[:min(len(b), 4096)]))
	head = strings.TrimLeft(head, "\ufeff \t\r\n")
	for strings.HasPrefix(head, "<!--") {
		end := strings.Index(head, "-->")
		if end < 0 {
			return false
		}
		head = strings.TrimLeft(head[end+3:], " \t\r\n")
	}
	switch {
	case strings.HasPrefix(head, "<!doctype html"), strings.HasPrefix(head, "<html"):
		return true
	case strings.HasPrefix(head, "<!doctype") && strings.Contains(head, "<script"):
		return true
	}
	return strings.Contains(head, "<head") || strings.Contains(head, "<body")
}

// IsImageFetchError reports whether err is a worded FetchImage refusal.
func IsImageFetchError(err error) (*ImageFetchError, bool) {
	var e *ImageFetchError
	ok := errors.As(err, &e)
	return e, ok
}

// fetchErrorReason is a failed fetch's short reason, and whether the network wasn't reachable (owner
// ruling, Task 156): a DNS failure, a refused connection or no route. A name the DNS answered doesn't
// exist (NXDOMAIN) is an answer: "that site's name doesn't exist" (fix round 2, M5).
func fetchErrorReason(err error) (string, bool) {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return "that site's name doesn't exist", false
	}
	unreached := errors.As(err, &dnsErr) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH)
	return lookupErrorText(err), unreached
}
