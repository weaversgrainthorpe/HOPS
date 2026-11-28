package api

import (
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The new schema's removed_pictures.reason list (store.RemovalReasons) holds the same kinds as the
// picture copy writes today, until the phase that moves the picture copy onto the store package.
func TestRemovalReasonsMatchTheStoreList(t *testing.T) {
	here := []string{whyMissing, whySiteError, whyNotPicture, whyTooBig, whyUnreached, whyTimeout, whySave,
		whyByCheck, whyOther}
	there := slices.Clone(store.RemovalReasons)
	slices.Sort(here)
	slices.Sort(there)
	if !slices.Equal(here, there) {
		t.Errorf("the picture copy's kinds %v differ from store.RemovalReasons %v", here, there)
	}
}
