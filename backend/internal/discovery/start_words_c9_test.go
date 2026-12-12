package discovery

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// R3.7c c9: a start that failed says what to do where it is read, word for word. The answer to Start scan, Re-scan
// or Check file is read on the page whose button was just clicked (New scan, Settings › Discovery, Sites from a
// file), where the form or the chosen file is still there: "Try again". A scan or check the tables keep as failed to
// start is read on Settings › Discovery and Diagnostics, so its words say where to start one again.
func TestAStartThatFailedSaysWhatToDoWhereItIsRead(t *testing.T) {
	tail := "; " + plainerr.IfItKeepsHappening + "."
	for _, c := range []struct{ name, got, want string }{
		{"kept scan", StartFailedText, "HOPS couldn't start this scan, so it didn't run. To scan again, click New scan " +
			"on Settings › Discovery" + tail},
		{"kept check", StartFileFailedText, "HOPS couldn't start checking the addresses in your file, so none of them " +
			"were checked. To check them, give HOPS the file again on Settings › Discovery › Sites from a file" + tail},
		{"answer, scan", StartFailedAnswerText, "HOPS couldn't start this scan, so it didn't run. Try again" + tail},
		{"answer, check", StartFileFailedAnswerText, "HOPS couldn't start checking the addresses in your file, so none " +
			"of them were checked. Try again" + tail},
		{"answer, scan, nothing changed", StartNothingChangedText, "HOPS couldn't start the new scan, so it didn't " +
			"run, and your latest scan or check is still there, as it was. Try again" + tail},
		{"answer, check, nothing changed", StartFileNothingChangedText, "HOPS couldn't start checking the addresses " +
			"in your file, so none of them were checked, and your latest scan or check is still there, as it was. " +
			"Try again" + tail},
	} {
		if c.got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, c.got, c.want)
		}
	}
	for _, c := range []struct {
		e    StartError
		want string
	}{
		{StartError{}, StartFailedAnswerText},
		{StartError{File: true}, StartFileFailedAnswerText},
		{StartError{NothingChanged: true}, StartNothingChangedText},
		{StartError{File: true, NothingChanged: true}, StartFileNothingChangedText},
	} {
		if got := c.e.Words(); got != c.want {
			t.Errorf("%+v answers %q, want %q", c.e, got, c.want)
		}
	}
}
