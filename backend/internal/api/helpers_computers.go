package api

import (
	"context"
	"errors"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// tableComputers is where script runs read the paired computers: the tables (store/helpers.go).
type tableComputers struct{ r *Router }

func (c tableComputers) Computer(id string) (helpers.Computer, error) {
	h, err := store.GetHelper(context.Background(), c.r.storeDB, id)
	if errors.Is(err, store.ErrNoHelper) {
		return helpers.Computer{}, helpers.ErrNotFound
	}
	if err != nil {
		return helpers.Computer{}, err
	}
	return helpers.Computer{ID: h.ID, Name: h.Name, OS: h.Facts.OS, Protocol: h.Protocol, Uninstalled: h.UninstalledAt != 0}, nil
}

func (c tableComputers) Computers() ([]helpers.Computer, error) {
	list, err := store.ListHelpers(context.Background(), c.r.storeDB)
	if err != nil {
		return nil, err
	}
	out := make([]helpers.Computer, len(list))
	for i, h := range list {
		out[i] = helpers.Computer{ID: h.ID, Name: h.Name, OS: h.Facts.OS, Protocol: h.Protocol, Uninstalled: h.UninstalledAt != 0}
	}
	return out, nil
}
