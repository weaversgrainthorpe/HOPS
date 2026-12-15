package api

import (
	"bytes"
	"strings"
	"testing"
)

// Review 3.6c list r18.
// R18-1 (R29 7, R5, tenet 12): every "please report it" says where: About HOPS (the ⓘ in the top bar) › Report issue.
// R18-2 (R29 4 + 7, R27): Discovery's fault sentence ends with no "change it" when nothing the admin can change caused it.
// R18-3 (R2, R29 4): HOPS's own check's problems are logged exactly once for each refusal.
// R18-4 (R29 2, 3, 7): the restore and upload refusals in plain words with a next step.
// R18-5 (R29 4, R27): HOPS's own conversion of a HOPS 2 file failing its check is HOPS's fault, never the file's.
// R18-6 (no internal id reaches a reader): the three old-document places say one plain sentence.

const r19Where = "About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue"

// loggedOnce fails unless problem is in the log exactly once.
func loggedOnce(t *testing.T, what string, logs *bytes.Buffer, problem string) {
	t.Helper()
	if n := strings.Count(logs.String(), problem); n != 1 {
		t.Errorf("%s: %q is in the log %d times, want once:\n%s", what, problem, n, logs.String())
	}
}

// TestDuplicateFaultIsPlain (R18-6 + R18-3: Duplicate of a dashboard stored with its first thing half a step across,
// in the old document) is deleted (Task 3.12 b5f part 9): the tables can't hold that (a place is a whole number in
// its column). A Duplicate whose copy HOPS refuses is said, with nothing written, in
// TestDuplicateDashboard_RefusalsSayWhyAndWriteNothing; the store's copy is store TestDuplicateDashboard.

// TestFactoryResetSampleRefusalSaysWhere (the old copy's reset) is retired: a damaged built-in Sample can't happen
// (owner, 2026-12-08; TestSample_PassesSaveChecks), and a reset on the tables has no such refusal (phase 3.9 b12r).

// R18-1: the icon sets' notices say where to report, in the one wording.
func TestIconSetNoticesSayWhereToReport(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	r.iconSetsBad.add("mdi")
	r.iconSetsBad.mu.Lock()
	r.iconSetsBad.cats = true
	r.iconSetsBad.mu.Unlock()
	for _, n := range []func() (notice, bool){r.iconSetsNotice, r.iconSetCategoriesNotice} {
		got, ok := n()
		t.Logf("NOTICE (an icon set can't be read): %s", got.Text)
		if !ok || !strings.HasSuffix(got.Text, "if that doesn't fix it, please report it in "+r19Where+". Settings › Logs has the technical reason, until HOPS next restarts.") {
			t.Errorf("got %v %q", ok, got.Text)
		}
	}
}
