package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The Discovery categories as Settings › Discovery › Detectors' Manage categories and every Discovery Category
// drop-down read them (3.7b step b13): HOPS's built-ins in HOPS's order, then yours, each with its icon as an entry
// (a pointer drawn as everywhere else, as the Icons and Backgrounds categories send theirs) and what uses it.
//
// What uses each is counted apart from the list: the drop-downs need the list even when the counts can't be read
// (a damaged detector fails the detectors' read), so a count that fails is said in UsesError and every category's
// Uses is absent (unknown), never 0. The list itself failing is an error, never fewer categories.

// DiscoveryCategoriesAnswer is GET /api/discovery/categories' answer.
type DiscoveryCategoriesAnswer struct {
	Categories []ListedDiscoveryCategory `json:"categories"`
	// UsesError: what uses each category couldn't be counted (every Uses is absent); "" when they were.
	UsesError string `json:"usesError,omitempty"`
	// UsesDetail is why, in technical words, for the log only.
	UsesDetail string `json:"-"`
}

// ListedDiscoveryCategory is one Discovery category.
type ListedDiscoveryCategory struct {
	// Ref is how the category is named: a built-in's key ("media"), or "yours:<id>".
	Ref     string `json:"ref"`
	Name    string `json:"name"`
	BuiltIn bool   `json:"builtIn"`
	// Icon is the category's own icon as a draft entry (Ref "" when none is chosen); NoIcon: No icon was chosen.
	Icon   PictureEntry `json:"icon"`
	NoIcon bool         `json:"noIcon,omitempty"`
	// Uses is what is in it; absent when it couldn't be counted (UsesError says why).
	Uses *DiscoveryCategoryUses `json:"uses,omitempty"`
}

// DiscoveryCategoryUses is what is in a Discovery category: detectors (HOPS's built-ins, your copies of them and
// yours) and the latest scan's results. A delete moves the results and the detectors that are rows of the tables
// (yours, and your copies); a built-in category can't be deleted.
type DiscoveryCategoryUses struct {
	Detectors int `json:"detectors"`
	Results   int `json:"results"`
}

// discoveryUsesUncounted: what uses each Discovery category couldn't be counted (LoadError shows it whole).
const discoveryUsesUncounted = "Couldn't count what uses each category. If Retry doesn't help, restart HOPS from " +
	"Settings › Global settings."

// ReadDiscoveryCategories reads the Discovery categories and what uses each, in one read transaction.
func ReadDiscoveryCategories(ctx context.Context, db *sql.DB) (*DiscoveryCategoriesAnswer, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(discoveryCategoriesReadFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	cats, err := listCategories(ctx, tx, DiscoveryCategories)
	if err != nil {
		return nil, failure(discoveryCategoriesReadFailed, "reading the Discovery categories", err)
	}
	out := &DiscoveryCategoriesAnswer{Categories: make([]ListedDiscoveryCategory, 0, len(cats.ordered))}
	for _, c := range cats.ordered {
		icon := []PictureEntry{c.icon}
		if err := FillBuiltInAddresses(icon, nil); err != nil {
			return nil, failure(discoveryCategoriesReadFailed, "reading HOPS's built-in icons", err)
		}
		out.Categories = append(out.Categories, ListedDiscoveryCategory{Ref: c.ref, Name: c.name, BuiltIn: c.builtIn, Icon: icon[0],
			NoIcon: c.noIcon})
	}
	uses, detail := discoveryCategoryUses(ctx, tx, cats)
	if detail != "" {
		out.UsesError, out.UsesDetail = discoveryUsesUncounted, detail
		return out, nil
	}
	for i := range out.Categories {
		u := uses[out.Categories[i].Ref]
		out.Categories[i].Uses = &u
	}
	return out, nil
}

// discoveryCategoryUses counts what is in each category by its ref, or says why it couldn't (detail, technical). A
// detector or result with no category, or one in a category the list doesn't have, is in Other, as each is shown.
func discoveryCategoryUses(ctx context.Context, q querier, cats *listCats) (map[string]DiscoveryCategoryUses, string) {
	out := map[string]DiscoveryCategoryUses{}
	in := func(ref string) string {
		if _, ok := cats.byRef[ref]; ok {
			return ref
		}
		return discovery.CategoryOther
	}
	stored, err := ReadDetectors(ctx, q)
	if err != nil {
		var f *Failure
		if errors.As(err, &f) {
			return nil, f.Detail()
		}
		return nil, "reading the detectors: " + err.Error()
	}
	copies := map[string]bool{}
	for _, d := range stored {
		if !d.Changed {
			continue // a built-in only switched off: counted below, in its own category
		}
		if d.BuiltinKey != "" && !d.Unknown {
			copies[d.BuiltinKey] = true
		}
		u := out[in(d.Category)]
		u.Detectors++
		out[in(d.Category)] = u
	}
	for _, b := range discovery.BuiltInDefinitions() {
		if copies[b.BuiltinKey] {
			continue // counted as your copy of it
		}
		u := out[in(b.Category)]
		u.Detectors++
		out[in(b.Category)] = u
	}
	err = eachRow(ctx, q, `SELECT category_id, count(*) FROM scan_results GROUP BY category_id`, func(rows scanner) error {
		var id sql.NullInt64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		ref := discovery.CategoryOther
		if c, ok := cats.byID[id.Int64]; id.Valid && ok {
			ref = c.ref
		}
		u := out[in(ref)]
		u.Results += n
		out[in(ref)] = u
		return nil
	})
	if err != nil {
		return nil, "counting the latest scan's results by category: " + err.Error()
	}
	return out, ""
}
