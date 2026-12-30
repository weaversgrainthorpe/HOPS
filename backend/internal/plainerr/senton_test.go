package plainerr

import "testing"

// The words for a site that sends visitors to a place that doesn't open, each cause with its own next step (tenet 12;
// Task 6.1, R5-4): the tile's status words and Look up share them.
func TestSentOnWords(t *testing.T) {
	const at = "sends visitors to http://nas.example.lan (port 80), which "
	for cause, want := range map[SentOnCause]string{
		SentOnTimeout:         at + "didn't answer (no answer in 3 seconds); check that the service at that address is running",
		SentOnRefused:         at + "didn't answer (nothing is listening at that address); check that the service at that address is running",
		SentOnCutOff:          at + "cut the connection off before it answered; check that the service at that address is running",
		SentOnClosedNoAnswer:  at + "closed the connection without an answer; check that the service at that address is running",
		SentOnUnreachable:     at + "didn't answer (HOPS can't reach that address from the computer it runs on); check that the computer at that address is switched on and connected",
		SentOnNameNotFound:    at + "has a name that couldn't be found; check the address the site sends visitors to, in the site's own settings",
		SentOnNameNotLookedUp: at + "has a name that couldn't be looked up; check that the computer HOPS runs on can look up names",
		SentOnReadFailed:      at + "started to send the page, then the connection broke; check that the service at that address is running",
		SentOnPlainHTTP:       at + "answers, but not over https; check the address the site sends visitors to, in the site's own settings",
		SentOnNotSecure:       at + "answers, but HOPS couldn't set up a secure (https) connection to it; check the address the site sends visitors to, in the site's own settings",
		SentOnCertNotValid:    at + "has a security certificate that isn't valid, so HOPS didn't use its name or icon; check the address the site sends visitors to, in the site's own settings",
		SentOnUnknown:         at + "HOPS couldn't connect to. Settings › Logs has the technical reason, until HOPS next restarts",
	} {
		if got := SentOnWords("http://nas.example.lan", cause, "no answer in 3 seconds"); got != want {
			t.Errorf("cause %d:\n got %q\nwant %q", cause, got, want)
		}
	}
}

func TestWithPort(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:8999": "http://127.0.0.1:8999 (port 8999)",
		"http://nas.lan":        "http://nas.lan (port 80)",
		"https://nas.lan":       "https://nas.lan (port 443)",
	} {
		if got := WithPort(in); got != want {
			t.Errorf("WithPort(%q) = %q, want %q", in, got, want)
		}
	}
}
