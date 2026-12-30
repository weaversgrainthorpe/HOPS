package api

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// FetchOutsidePicture is the copy of an older file's picture at another website (tenet 10): HOPS's guarded lookup
// client, streamed (never whole in memory). An address that isn't a picture's, and a site's answer that the picture
// isn't there or an error, are named failures; anything else is "couldn't reach it" (store.Fetch). The upgrade, a
// restore and an import (import_tables.go) all copy with it.
func FetchOutsidePicture(ctx context.Context, address string, w io.Writer) error {
	return fetchOutsidePicture(ctx, address, w, nil)
}

// fetchOutsidePicture is FetchOutsidePicture with its resolver (nil: the system's; a test's stub). A host name that
// resolves to an address HOPS never connects to is refused at the dial (netguard), and is the same refusal as one
// written as an address (store: "refused"), never "couldn't reach it". An address that sends HOPS on to one is
// "refused-redirect". An internet site's certificate is checked (Ruling R17).
func fetchOutsidePicture(ctx context.Context, address string, w io.Writer, lookup netguard.LookupFunc) error {
	status, err := discovery.StreamPicture(ctx, address, w, lookup)
	switch {
	case errors.Is(err, discovery.ErrSentOnBlocked):
		// The address was fine; it sent HOPS on to an address HOPS never connects to (Task 5.A4c).
		return &store.FetchFailed{Reason: whyRefusedRedirect, Detail: err.Error()}
	case errors.Is(err, netguard.ErrBlocked):
		return &store.FetchFailed{Reason: whyRefused, Detail: err.Error()}
	case errors.Is(err, discovery.ErrCertNotValid), errors.Is(err, discovery.ErrCertNotChecked):
		// The site answered, so never "couldn't reach it". The database's list of reasons has none for a certificate:
		// it is listed as "HOPS couldn't copy it" with where to read why, and the log says why.
		return &store.FetchFailed{Reason: whyOther, Detail: err.Error(), CertRefused: true}
	case errors.Is(err, discovery.ErrLookupAddress):
		return &store.FetchFailed{Reason: whyNotPicture, Detail: err.Error()}
	case err != nil:
		return err
	case status == 404 || status == 410:
		return &store.FetchFailed{Reason: whyMissing, Detail: fmt.Sprintf("the site answered %d", status)}
	case status < 200 || status > 299:
		return &store.FetchFailed{Reason: whySiteError, Detail: fmt.Sprintf("the site answered %d", status)}
	}
	return nil
}

// outsideFetch is the import's fetch: FetchOutsidePicture, unless a test gave its own.
func (r *Router) outsideFetch() store.Fetch {
	if r.importFetch != nil {
		return r.importFetch
	}
	return FetchOutsidePicture
}
