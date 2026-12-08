package api

import (
	"fmt"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// noticeSampleInvalid is the sticky warning shown when the built-in Sample
// (what a fresh install and a factory reset write) fails the checks a save
// through the API applies. It goes when a build with a valid Sample runs.
const noticeSampleInvalid = "sample-fails-save-checks"

// sampleSaveProblem runs, on every dashboard of the built-in Sample, the same
// checks a dashboard save applies (dashboard_v3.go handlePutDashboardV3 and
// the settings endpoint): a safe, unreserved path no other dashboard uses,
// name bounds, VerifyDashboard and the settings overrides. database.SampleDoc
// has already checked ids and the layout version. nil means the Sample would
// be accepted by a save exactly as it ships.
func sampleSaveProblem(svc settings.Reader) error {
	doc, err := database.SampleDoc()
	if err != nil {
		return err
	}
	return saveChecksProblem(svc, doc)
}

// saveChecksProblem is sampleSaveProblem's checks on any v3 document.
func saveChecksProblem(svc settings.Reader, doc configdoc.Obj) error {
	ds, _ := doc["dashboards"].([]any)
	for _, x := range ds {
		d, _ := x.(configdoc.Obj)
		id, _ := d["id"].(string)
		p, _ := d["path"].(string)
		if pe := unsafePathError(d); pe != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, pe)
		}
		if ce := pathClash(doc, id, p); ce != nil {
			return fmt.Errorf("sample dashboard %q: %v", id, ce.body["detail"])
		}
		if ne := nameBoundsError(d); ne != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, ne)
		}
		if de := descriptionBoundsError(d, nil); de != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, de)
		}
		if ie := iconURLBoundsError(d, nil); ie != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, ie)
		}
		if we := outsidePictureError(d); we != nil { // Task 195: never an outside picture
			return fmt.Errorf("sample dashboard %q: %w", id, we)
		}
		if err := configdoc.VerifyDashboard(d); err != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, err)
		}
		s, _ := d["settings"].(configdoc.Obj)
		if err := configdoc.ValidateOverrides(svc, s); err != nil {
			return fmt.Errorf("sample dashboard %q: %w", id, err)
		}
	}
	return nil
}

// checkSample runs sampleSaveProblem at start-up; a failure is logged at
// ERROR and kept for the sticky notice (sampleNotice), never only logged.
func (r *Router) checkSample() {
	if err := sampleSaveProblem(r.settings); err != nil {
		slog.Error("the built-in Sample fails the save checks; a fresh install or factory reset would write it", "component", "api", "error", err)
		r.sampleErr = err
	}
}

func (r *Router) sampleNotice() (notice, bool) {
	if r.sampleErr == nil {
		return notice{}, false
	}
	// Plain words, where to report it; the raw error only in HOPS's log, where checkSample wrote it (review 3.6c list r7,
	// R7-4; fix round 25: no Details).
	return notice{
		ID: noticeSampleInvalid,
		Text: "The built-in Sample dashboard in this build fails HOPS's own checks, so Factory reset is refused until a " +
			"fixed build is installed. Your own dashboards are not affected. Please report it in " + plainerr.ReportWhere + ".",
		Level:  "warning",
		Sticky: true,
	}, true
}

// noticeSampleAddFailed is the warning shown when the first start of 3.2 couldn't add the new
// sample dashboards (database.AddSampleOnce). It goes when a later start adds them.
const noticeSampleAddFailed = "sample-3-2-add-failed"

// SetSampleAddProblem records why the one-time add of the 3.2 sample failed at start (main.go), so
// GET /api/config says so (sampleAddNotice), never only the log. Nothing was added; the next start
// tries again.
func (r *Router) SetSampleAddProblem(err error) {
	if err != nil {
		// The page gets plain words (plainCause), the log the raw error (PW3-16).
		slog.Error("couldn't add the Sample dashboards", "component", "api", "error", err)
		r.sampleAddProblem = plainCause(err)
		if r.sampleAddProblem == "" {
			r.sampleAddProblem = "the details are in Settings › Logs"
		}
	}
}

func (r *Router) sampleAddNotice() (notice, bool) {
	if r.sampleAddProblem == "" {
		return notice{}, false
	}
	return notice{
		ID: noticeSampleAddFailed,
		Text: "HOPS couldn't add its Sample dashboards: " + r.sampleAddProblem + ". Your own dashboards are unchanged. " +
			"HOPS tries again when it next starts: " + restartHow + ".",
		Level: "warning",
		// It can't be dismissed: it goes when a start adds the sample.
		Sticky: true,
	}, true
}
