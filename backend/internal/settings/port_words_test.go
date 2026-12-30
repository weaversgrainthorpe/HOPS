package settings

import (
	"strings"
	"testing"
)

// Task 7.30: no port number "always works": another program may use it, and Windows keeps some for itself. Port's own
// lines say what is true, and what to pick; word for word.
func TestPortSaysWhichNumbersToPick(t *testing.T) {
	const want = "The number after the colon in your HOPS address (http://your-server:8080). After you change it and restart HOPS, " +
		"open HOPS at the new number and update your bookmarks. Pick a number that nothing else on this computer uses. " +
		"Numbers from 1024 to 65535 need no special permission (lower ones may), though Windows keeps some of them for itself. " +
		"HOPS checks the number is free before saving it. " +
		"If HOPS still can't use it when it starts, it goes back to the last port that worked and says so at the top of this page."
	if d, ok := Lookup(KeyServerPort); !ok || d.Description != want {
		t.Errorf("Port:\ngot  %s\nwant %s", d.Description, want)
	}
}

// HOPS hides only the secrets it recognises (internal/logbuf), so this never says that none is sent (Task 8.24).
// SECURITY.md, Logs, and Settings › Logs say the same.
func TestSyslogSaysThatAPasswordCanSlipThrough(t *testing.T) {
	const want = " HOPS hides the passwords and keys it recognises before it sends a line, but one in an unusual place can slip through. "
	if d, ok := Lookup(KeySyslogEnabled); !ok || !strings.Contains(d.Description, want) || strings.Contains(d.Description, "never sent") {
		t.Errorf("Send logs to a syslog server:\ngot  %s\nwant %s", d.Description, want)
	}
}

// Over TCP or TLS a syslog server that is switched off, or loses its network, sends no goodbye, so HOPS can take many
// minutes to notice, and what it sent until then is lost: the setting said only "a line sent just as the server stops"
// could be (A19-4). Each line is in HOPS's own log whatever happens on the way.
func TestSyslogSaysThatLinesCanBeLostUntilHopsNotices(t *testing.T) {
	d, _ := Lookup(KeySyslogProtocol)
	for _, want := range []string{
		"When the server's computer is switched off or loses its network, HOPS can take many minutes to notice, and the lines it sends until then may be lost.",
		"Whichever you choose, each line is also in HOPS's own log, whose newest lines are on Settings › Logs.",
	} {
		if !strings.Contains(d.Description, want) {
			t.Errorf("Protocol says %q, want it to say %q", d.Description, want)
		}
	}
	if strings.Contains(d.Description, "a line sent just as the server stops") {
		t.Errorf("Protocol still says only a line can be lost: %q", d.Description)
	}
}
