package syslogsend

import (
	"errors"
	"testing"
)

// Review r30, R30-4: a failure after connecting whose cause HOPS has no phrase for says what to do and where the
// technical reason is, as the couldn't-connect fallback does.
func TestSyslogWriteFailureWithAnUnknownCauseHasAStep(t *testing.T) {
	c := Config{Host: "192.168.1.5", Port: 514, Protocol: ProtoTCP}
	err := &writeError{err: errors.New("write tcp 192.168.1.9:40000->192.168.1.5:514: sendmsg: some odd kernel words")}
	want := "Connected to 192.168.1.5:514, but sending failed: an unexpected network fault. Check that the server is running, " +
		"then click Send a test line on Settings › Global settings. Settings › Logs has the technical reason, until HOPS next restarts."
	if got := Describe(c, err); got != want {
		t.Errorf("Describe: %q, want %q", got, want)
	}
}
