package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// HOPS's own Sample holds no hidden values and no 2.x leftovers, so a fresh install (old code seeds the Sample,
// then the upgrade converts it) lists nothing for the admin (plan 3.2, "From phase 2.1").
func TestSampleConvertsWithNothingListed(t *testing.T) {
	doc, err := sampleplace.SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	db := created(t)
	pics := NewPictures(filepath.Join(t.TempDir(), "pictures"))
	var conv *Converted
	err = pics.WithPictures(context.Background(), db, func(tx *sql.Tx, add *Adder) (err error) {
		conv, _, err = ConvertAndSave(context.Background(), tx, add, doc, &dirPictures{dir: t.TempDir()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range conv.Changes {
		t.Errorf("listed: %s", c.Words())
	}
}
