package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 3.12 b9b (R22: no migration code for a format no release wrote): an older-form 3.x file, a "hops-export"
// envelope or a bare 3.x document, at a layout no release wrote (above the one 3.0 and 3.1 wrote: only a 3.2
// development build wrote one) is refused in the words a newer HOPS's file gets, as the start refuses such data (b8).
// Nothing is changed and nothing is saved; the preview refuses it the same way.
func TestImportRefusesAnOldFormFileAtALayoutNoReleaseWrote(t *testing.T) {
	if configdoc.UpgradesFromLayoutVersion != 2 {
		t.Fatalf("the layout 3.0 and 3.1 wrote is %d, want 2 (git show v3.1.0:backend/internal/configdoc/layout.go)",
			configdoc.UpgradesFromLayoutVersion)
	}
	doc := doc3(t, link("a", "0", `"iconUrl": "/icons/found-0a1b.png"`), "")
	if n, _ := configdoc.LayoutVersionOf(doc); n != 3 {
		t.Fatalf("the document's layout is %d, want 3", n)
	}
	bare, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg := configdoc.Obj{}
	for k, v := range doc {
		if k != "schemaVersion" {
			cfg[k] = v
		}
	}
	wrapped, err := json.Marshal(map[string]any{"format": "hops-export", "schemaVersion": 3, "exportedAt": "2026-01-02T03:04:05Z",
		"exportType": "full", "config": cfg}) // as envelope, but kept at layout 3
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range map[string][]byte{"hops-export at layout 3": wrapped, "a bare 3.x document at layout 3": bare} {
		t.Run(name, func(t *testing.T) {
			f := newExportFixture(t) // a HOPS with dashboards, pictures and categories of its own
			before := canonical(t, f.export(t, ExportScope{}).File)
			refusedImport(t, f.db, f.p, file, importNewer)
			if after := canonical(t, f.export(t, ExportScope{}).File); after != before {
				t.Fatalf("a refused import changed the dashboards:\nbefore %s\n after %s", before, after)
			}
			_, err := ImportFilePreview(context.Background(), f.db, file)
			var r *Refused
			if !errors.As(err, &r) || r.Plain() != importNewer {
				t.Fatalf("the preview: %v, want %q", err, importNewer)
			}
		})
	}
}
