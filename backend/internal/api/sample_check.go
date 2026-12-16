package api

import (
	"context"
	"errors"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// noticeSampleInvalid is the sticky warning shown when the built-in Sample can't be put back in this build: the one
// Sample check (store.SampleProblem), which the factory reset runs first and refuses on. It goes when a build whose
// Sample passes runs.
const noticeSampleInvalid = "sample-fails-save-checks"

// checkSample runs the one Sample check at start-up; a failure is logged at ERROR and kept for the sticky notice
// (sampleNotice), never only logged.
func (r *Router) checkSample() {
	if err := r.backups.SampleProblem(context.Background()); err != nil {
		slog.Error("the built-in Sample can't be put back; a factory reset is refused", "component", "api", "error", err)
		r.sampleErr = err
	}
}

func (r *Router) sampleNotice() (notice, bool) {
	if r.sampleErr == nil {
		return notice{}, false
	}
	// Plain words, where to report it; the raw error only in HOPS's log, where checkSample wrote it (review 3.6c list r7,
	// R7-4; fix round 25: no Details).
	text := "Factory reset can't be used in this build: the built-in Sample dashboards it puts back don't pass HOPS's " +
		"own checks, so a factory reset refuses before changing anything. Your own dashboards and everything else are " +
		"not affected. " + plainerr.FaultInHOPS + ": please report it" + plainerr.ReportWithLogs + "."
	if !errors.Is(r.sampleErr, store.ErrSampleBroken) {
		text = "HOPS couldn't check its built-in Sample dashboards when it started, so a factory reset is refused until " +
			"it can. Your own dashboards and everything else are not affected. To check again, " + restartHow + "; " +
			plainerr.IfItKeepsHappening + "."
	}
	return notice{ID: noticeSampleInvalid, Text: text, Level: "warning", Sticky: true}, true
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
			r.sampleAddProblem = plainerr.LogsHaveReason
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
