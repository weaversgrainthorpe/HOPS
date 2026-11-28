package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
)

// The built-in Uploads background category is written in two places until the data rework's phase 3.4
// moves today's backgrounds code onto the new store: here (defaultCategories, for backgrounds.json) and
// assets.UploadsBackgroundCategory (the store's built-in catalogue). They must agree; 3.4 deletes this
// copy and this test.
func TestUploadsBackgroundCategoryAgreesWithAssets(t *testing.T) {
	want := assets.UploadsBackgroundCategory
	for _, c := range defaultCategories {
		if c.ID == want.ID {
			if c.Name != want.Name || c.Icon != want.Icon {
				t.Fatalf("api's Uploads category is %q %q %q; assets has %q %q %q", c.ID, c.Name, c.Icon, want.ID, want.Name, want.Icon)
			}
			return
		}
	}
	t.Fatalf("api's built-in background categories have no %q", want.ID)
}
