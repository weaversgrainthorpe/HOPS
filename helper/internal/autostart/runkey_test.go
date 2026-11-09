package autostart

import "testing"

func TestWindowsRunValue(t *testing.T) {
	exe := `C:\Users\Jo Smith\AppData\Local\Programs\HOPS helper\hops-helper.exe`
	if got, want := runCommand(exe), `"`+exe+`"`; got != want {
		t.Errorf("runCommand = %s, want %s", got, want)
	}
	if runKey != `Software\Microsoft\Windows\CurrentVersion\Run` || runValue != "HOPS helper" {
		t.Errorf("Run key %q value %q", runKey, runValue)
	}
}
