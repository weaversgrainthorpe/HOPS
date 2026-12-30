package sampleplace

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Owner, 2026-12-09 ("yes"): the two dashboards are always "Sample 3.2" at /sample-3-2 and "Admin tools 3.2" at
// /admin-tools-3-2, whichever way HOPS adds them: a fresh install (store's TestFreshInstallReadsAsANewInstall), an
// upgrade's one-time add (store's TestTheUpgradeAddsTheSampleOnce) and a factory reset (store's TestFactoryResetPutsBackOnlyTheSampleDashboards,
// phase 3.9 b9). The Sample's own words that point at a dashboard stay true when the clash rule gives it the next free
// name: they say "this dashboard", never a name.
func TestSampleWordsSayThisDashboard(t *testing.T) {
	if strings.Contains(SampleConfig, "beside Admin tools") || !strings.Contains(SampleConfig, "beside this dashboard") {
		t.Fatal("the Admin tools note must point at its row by \"this dashboard\", which stays true under any name")
	}
}

// Task 9.18 (A18-8): on its Folders tab, each folder's description is the look's own name in the folder dialog's Look, so whoever
// likes one finds it there. (Its Rounded folders, the plain look, say what else they show.)
func TestSampleNamesEachFolderLookAsTheDialogDoes(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "components", "editor", "FolderEditModal.svelte"))
	if err != nil {
		t.Fatal(err)
	}
	_, labels, _ := strings.Cut(string(raw), "const SHAPE_LABELS: Record<FolderShape, string> = {")
	labels, _, _ = strings.Cut(labels, "}")
	names := map[string]string{}
	for _, m := range regexp.MustCompile(`'?([a-z-]+)'?: '([^']+)'`).FindAllStringSubmatch(labels, -1) {
		names[m[1]] = m[2]
	}
	if len(names) != 7 {
		t.Fatalf("read %d looks from the folder dialog, want its 7: %v", len(names), names)
	}
	sample, _ := sampleDashes(t)
	doc := configdoc.Obj{"dashboards": []any{configdoc.Obj{"tabs": []any{tabNamed(t, sample, "Folders")}}}}
	seen := map[string]bool{}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		shape, _ := n["shape"].(string)
		if said, ok := n["description"].(string); ok && shape != "" && shape != "rounded" && n["kind"] == "folder" {
			seen[shape] = true
			if said != names[shape] {
				t.Errorf("the folder %q says %q, and the dialog calls that look %q", n["name"], said, names[shape])
			}
		}
		return true
	})
	if len(seen) != len(names)-1 {
		t.Errorf("the Folders tab names %d looks, want each but Rounded: %v", len(seen), seen)
	}
}

// Task 9.18 (A18-8): the note about a tab's look names each click, as the Sample's other notes do.
func TestSampleSaysHowToChangeATabsPicture(t *testing.T) {
	const how = "To change a tab's picture, click the pencil (top right), then the pencil next to the tab's name, then Background… in its dialog."
	if !strings.Contains(SampleConfig, how) {
		t.Errorf("no note says %q", how)
	}
}
