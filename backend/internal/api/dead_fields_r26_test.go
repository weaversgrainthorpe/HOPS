package api

import (
	"reflect"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review R24-7 (fix round 26; no dead fields): the technical words of a failed upgrade or migration are logged where
// the failure happens; no field carries them on to a page that shows none (owner, 2026-12-08: "failure technical
// details should go").
func TestNoFailureCarriesTechnicalWordsNothingShows(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeOf(UpgradeOutcome{}), reflect.TypeOf(configdoc.MigrationResult{})} {
		if _, ok := typ.FieldByName("Detail"); ok {
			t.Errorf("%s still has Detail: nothing shows it (each failure logs its own technical words)", typ)
		}
	}
}
