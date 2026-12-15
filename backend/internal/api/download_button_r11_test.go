package api

import (
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Review 3.6c list r10, R10-3: a damaged copy that can't be cleaned for download tells the admin to try the icon-only
// Download again by its look (database.DownloadButton), on its route.
func TestDamagedCopyDownloadRefusalNamesTheDownArrowButton(t *testing.T) {
	for _, f := range []string{"backups_tables.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "click Download again") || !strings.Contains(string(src), `click "+database.DownloadButton+" on its row again`) {
			t.Errorf("%s: the refusal doesn't name %q", f, database.DownloadButton)
		}
	}
}
