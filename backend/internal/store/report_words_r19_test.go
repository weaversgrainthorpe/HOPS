package store

import "testing"

// Review 3.6c list r18, R18-1 (R29 7, R5, tenet 12): the store's requests for a report say where, in the one wording.
func TestStoreReportsSayWhere(t *testing.T) {
	const where = "About HOPS (the ⓘ in the top bar) › Report issue"
	_, todo := restoreCauseWords(RestoreStepConvert)
	for _, c := range []struct{ what, got, want string }{
		{"a scan holding a value HOPS doesn't know", scanBadValue, "it holds a value HOPS doesn't know. This is a fault in HOPS: restart HOPS from Settings › Global settings, and if it keeps happening, please report it: " + where},
		{"a restore's conversion failed (the notice)", todo, "Please report the problem, with the Details: " + where},
		{"a restore's conversion failed", restoreConvertFailed, "the backup is from an older HOPS, and HOPS couldn't convert it to the form it uses now, so nothing was restored. Please report the problem, with the Details: " + where},
		{"a value HOPS has no rule for", couldntCheckWords("address"), "HOPS couldn't check its address; please report this: " + where},
	} {
		t.Logf("REPORT (%s): %s", c.what, c.got)
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.what, c.got, c.want)
		}
	}
}
