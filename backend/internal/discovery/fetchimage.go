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

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// FetchImage is the icon picker's "From address": one admin-pasted image
// address, fetched once by the server the lookup's way (lookupClient: the
// shared SSRF policy, an internet address's certificate checked, no environment
// proxy, no credentials, at most LookupMaxRedirects redirects each re-checked,
// LookupTimeout in all). No new fetch code: it is lookupFetch with a picture's
// checks on the answer.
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
	return fetchImageWith(ctx, lookupClient(lookup), u, max)
}

// NotInternetIconReason: why FetchInternetImage didn't fetch a picture whose address leads into your home network.
const NotInternetIconReason = "its address leads into your home network, and HOPS gets an internet site's icon only from the internet"

// CertNotValidIconReason: why a picture wasn't fetched from an internet site whose security certificate isn't valid
// (owner ruling 2026-12-12; R17).
const CertNotValidIconReason = "its site's security certificate isn't valid"

// OwnNetworksIconReason: why a picture wasn't fetched from an address that isn't a private one, when HOPS couldn't read
// its own computer's network addresses (it can't tell your home network from the internet).
const OwnNetworksIconReason = "HOPS couldn't read the network addresses of the computer it runs on, so it can't tell " +
	"your home network from the internet"

// FetchInternetImage fetches u as FetchImage does, but only from the internet, as a file check fetches an internet
// site's icon (3.7c review S1): u's name is looked up once and dialled only at its internet addresses, pinned
// (never your home network, HOPS's own computer or the networks it is connected to: ownNetworks, read now), and
// followed through one redirect at most, to the same name, its certificate verified (owner ruling 2026-12-12). Add uses it
// for an internet site's page icon HOPS no longer holds. Refused: an *ImageFetchError whose Reason is
// NotInternetIconReason, OwnNetworksIconReason, CertNotValidIconReason or, when HOPS couldn't check the certificate, why
// (ErrCertNotChecked).
func FetchInternetImage(ctx context.Context, u *url.URL, max int64) (*FetchedImage, error) {
	own, err := ownNetworks()
	if err != nil {
		slog.Error("icon from an internet site: couldn't read this computer's network addresses", "component", "icons", "error", err)
		return nil, &ImageFetchError{Reason: OwnNetworksIconReason, Words: OwnNetworksIconReason}
	}
	fr := newFileResolver()
	fr.own = own
	return fetchImageWith(ctx, fileFollowClient(fr.dialIn(FileZoneInternet), fileTLS(FileZoneInternet)), u, max)
}

// takenPictureTypes are the types HOPS takes, as a site may call them.
var takenPictureTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/jpg": true, "image/gif": true, "image/webp": true, "image/svg+xml": true,
	"image/x-icon": true, "image/vnd.microsoft.icon": true,
}

// fetchImageWith is FetchImage over client.
func fetchImageWith(ctx context.Context, client *http.Client, u *url.URL, max int64) (*FetchedImage, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	snap, _, err := lookupFetchAccept(ctx, client, u.String(), max+1, acceptPicture)
	if errors.Is(err, errNotInternet) {
		slog.Info("icon from an internet site: not fetched, its address leads into the home network", "component", "icons", "host", u.Hostname())
		return nil, &ImageFetchError{Reason: NotInternetIconReason, Words: NotInternetIconReason}
	}
	if certNotValid(err) && noAuthorities() {
		err = fmt.Errorf("%w: no certificate authorities on this computer: %v", ErrCertNotChecked, err)
	}
	if err != nil {
		slog.Warn("icon from address: fetch failed", "component", "icons", "host", u.Hostname(), "error", err)
		reason, unreached := fetchErrorReason(err)
		next := "Check the address, or save the picture and upload it instead."
		switch {
		case errors.Is(err, ErrSentOnBlocked), sentOnCertNotValid(err), errors.Is(err, ErrOwnNetworks):
			// The address was fine; where it sent HOPS on to wasn't (Task 5.A4c), or HOPS couldn't check: checking the
			// address won't help.
			next = "Save the picture and upload it instead."
		case errors.Is(err, ErrCertNotChecked):
			next = "Save the picture and upload it instead, or " + NoAnswerNext(causeCertNotChecked) + "."
		}
		return nil, &ImageFetchError{Reason: reason, Unreached: unreached, Words: "Couldn't get the picture from that address: " + lookupErrorText(err) + ". " + next}
	}
	if snap.Status < 200 || snap.Status > 299 {
		return nil, &ImageFetchError{Status: snap.Status, Reason: fmt.Sprintf("the site answered with an error (%s)", httpStatusWords(snap.Status)), Words: fmt.Sprintf("That address answered with an error (%s), not a picture. Check the address: open it in your browser, then right-click the picture › Copy image address.", httpStatusWords(snap.Status))}
	}
	if int64(len(snap.Body)) > max {
		return nil, &ImageFetchError{TooLarge: true, Reason: "the picture is too large", Words: "the picture is too large"}
	}
	if len(snap.Body) == 0 {
		return nil, &ImageFetchError{NotPicture: true, Reason: "the site returned nothing", Words: "That address returned nothing (an empty answer), not a picture. " + copyImageAddress}
	}
	if ct := guessFaviconContentType(snap.Body); ct != "" {
		return &FetchedImage{ContentType: ct, Data: snap.Body}, nil
	}
	declared := strings.ToLower(strings.TrimSpace(snap.Headers["content-type"]))
	if i := strings.Index(declared, ";"); i >= 0 {
		declared = strings.TrimSpace(declared[:i])
	}
	switch {
	case declared == "text/html" || declared == "application/xhtml+xml" || looksLikeHTML(snap.Body):
		return nil, &ImageFetchError{NotPicture: true, Reason: "it is a web page, not a picture", Words: "That address didn't return a picture (it returned a web page). " + copyImageAddress}
	case strings.HasPrefix(declared, "image/") && !takenPictureTypes[declared]:
		return nil, &ImageFetchError{NotPicture: true, Reason: fmt.Sprintf("it is a picture of a type HOPS can't use (%s)", declared), Words: fmt.Sprintf("That address returned a picture of a type HOPS can't use (%s). HOPS takes PNG, JPEG, GIF, WebP, SVG and ICO: save the picture in one of those and upload it instead.", declared)}
	case declared != "" && !takenPictureTypes[declared]:
		return nil, &ImageFetchError{NotPicture: true, Reason: fmt.Sprintf("it isn't a picture (it is %s)", declared), Words: fmt.Sprintf("That address didn't return a picture (it returned %s). %s", declared, copyImageAddress)}
	}
	return nil, &ImageFetchError{NotPicture: true, Reason: "it isn't a picture HOPS can read", Words: "That address didn't return a picture HOPS can read. " + copyImageAddress}
}

// httpStatusWords is an HTTP status with its name, when it has one: "HTTP 404 Not Found", "HTTP 520".
func httpStatusWords(status int) string {
	return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", status, http.StatusText(status)))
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
	unreached := errors.As(err, &dnsErr) || plainerr.ConnRefused(err) ||
		plainerr.HostUnreachable(err) || plainerr.NetUnreachable(err)
	return lookupErrorText(err), unreached
}
