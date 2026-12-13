package api

import (
	"context"
	"errors"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// tableComputers is where script runs read the paired computers: the tables (store/helpers.go), once start-up has
// handed them over (SetStore). Before that, every read fails, never "not set up on this HOPS".
type tableComputers struct{ r *Router }

var errNoTables = errors.New("HOPS has no tables open")

func (c tableComputers) Computer(id string) (helpers.Computer, error) {
	if c.r.storeDB == nil {
		return helpers.Computer{}, errNoTables
	}
	h, err := store.GetHelper(context.Background(), c.r.storeDB, id)
	if errors.Is(err, store.ErrNoHelper) {
		return helpers.Computer{}, helpers.ErrNotFound
	}
	if err != nil {
		return helpers.Computer{}, err
	}
	return helpers.Computer{ID: h.ID, Name: h.Name, Protocol: h.Protocol}, nil
}

func (c tableComputers) Computers() ([]helpers.Computer, error) {
	if c.r.storeDB == nil {
		return nil, errNoTables
	}
	list, err := store.ListHelpers(context.Background(), c.r.storeDB)
	if err != nil {
		return nil, err
	}
	out := make([]helpers.Computer, len(list))
	for i, h := range list {
		out[i] = helpers.Computer{ID: h.ID, Name: h.Name, Protocol: h.Protocol}
	}
	return out, nil
}
