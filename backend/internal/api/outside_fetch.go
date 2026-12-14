package api

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// FetchOutsidePicture is the copy of an older file's picture at another website (tenet 10): HOPS's guarded lookup
// client, streamed (never whole in memory). An address that isn't a picture's, and a site's answer that the picture
// isn't there or an error, are named failures; anything else is "couldn't reach it" (store.Fetch). The upgrade, a
// restore and an import (import_tables.go) all copy with it.
func FetchOutsidePicture(ctx context.Context, address string, w io.Writer) error {
	status, err := discovery.StreamPicture(ctx, address, w, nil)
	switch {
	case errors.Is(err, discovery.ErrLookupAddress):
		return &store.FetchFailed{Reason: "not-picture", Detail: err.Error()}
	case err != nil:
		return err
	case status == 404 || status == 410:
		return &store.FetchFailed{Reason: "missing", Detail: fmt.Sprintf("the site answered %d", status)}
	case status < 200 || status > 299:
		return &store.FetchFailed{Reason: "site-error", Detail: fmt.Sprintf("the site answered %d", status)}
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
