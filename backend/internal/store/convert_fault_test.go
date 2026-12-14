package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// When HOPS's own conversion of HOPS 2 data fails its own check, it is HOPS's fault, never the file's or the data's:
// the import and the upgrade both say so, ask for a report, and point to Settings › Logs for the technical reason
// (was the old copy's TestHOPS2ConversionCheckFailureIsHOPSsFault; phase 3.9 b12t).
func TestHOPS2ConversionCheckFailureIsHOPSsFault(t *testing.T) {
	v2CheckForTest = func(_, _ configdoc.Obj) error {
		return &configdoc.VerifyError{Problems: []string{`tab "Main" ("t1"): folder count 3, want 4`}}
	}
	t.Cleanup(func() { v2CheckForTest = nil })
	fault := "This is a fault in HOPS, not in your file: please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason

	db, p := created(t), newPictures(t)
	refusedImport(t, db, p, fixtureBytes(t, "configdoc/testdata/v2_basic.json"), fault)
	_, err := ImportFile(t.Context(), db, p, fixtureBytes(t, "configdoc/testdata/v2_basic.json"), ImportOptions{})
	var pl interface{ Plain() string }
	if errors.As(err, &pl) {
		t.Logf("IMPORT refusal: %s", pl.Plain())
		for _, never := range []string{"Choose another file", "folder count", "t1"} {
			if strings.Contains(pl.Plain(), never) {
				t.Errorf("the import's refusal says %q: %s", never, pl.Plain())
			}
		}
	}

	_, _, err = CurrentForm(rawFixture(t, "configdoc/testdata/v2_basic.json"))
	var cr *ConvertRefusal
	if !errors.As(err, &cr) {
		t.Fatalf("upgrade: %v, want a ConvertRefusal", err)
	}
	t.Logf("UPGRADE refusal: %s", cr.Plain())
	if want := "This is a fault in HOPS, not in your data: please report it in " + plainerr.ReportWhere; !strings.Contains(cr.Plain(), want) ||
		!strings.Contains(cr.Plain(), "Settings › Logs") || !strings.Contains(cr.Detail(), "folder count 3") {
		t.Errorf("upgrade: %q (detail %q), want %q and Settings › Logs", cr.Plain(), cr.Detail(), want)
	}
	if !strings.Contains(cr.ImportPlain(), fault) {
		t.Errorf("ImportPlain: %q", cr.ImportPlain())
	}
}
